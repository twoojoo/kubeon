package ui

import (
	"fmt"
	"image"
	"io"
	"sort"
	"strings"
	"time"

	"gioui.org/io/clipboard"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/twoojoo/kubeon/internal/backend"
)

const (
	tabDescribe = iota
	tabYAML
	tabData     // decoded secret data
	tabValues   // helm values
	tabOverview // structured details
	tabMetrics  // usage history
	tabCount
)

var tabNames = [tabCount]string{"Describe", "YAML", "Data", "Values", "Overview", "Metrics"}

// Drawer is the right-hand details panel: describe, YAML (editable),
// decoded secret data, helm values.
type Drawer struct {
	app       *session
	open      bool
	gvr, path string
	tab       int
	editing   bool
	dirty     bool
	original  string
	loading   bool
	errMsg    string
	detErr    string // why the details could not be read
	secErr    string // … the secret data
	seq       int

	refreshing bool      // a quiet reload is running
	nextAt     time.Time // next quiet reload
	gone       bool      // the object no longer exists (its last state is shown)
	rowPrint   string    // last seen table row, without its age

	describe widget.Editor
	yaml     widget.Editor
	details  *backend.Details
	detV     *detailsView
	yamlV    *yamlView
	valV     *yamlView
	valMsg   string
	valLine  int
	valWarn  string
	values   widget.Editor

	metrics *metricsView

	secret     []backend.SecretEntry
	revealed   map[string]bool
	revealAll  bool
	secretList widget.List
	keyCopy    map[string]*widget.Clickable
	keyEye     map[string]*widget.Clickable
	allValues  bool

	tabBtns                               [tabCount]widget.Clickable
	closeBtn, editBtn, saveBtn, revertBtn widget.Clickable
	revealBtn, envBtn, dlBtn, allValBtn   widget.Clickable
	refreshBtn                            widget.Clickable
}

func newDrawer(a *session) *Drawer {
	d := Drawer{app: a, revealed: map[string]bool{}, keyCopy: map[string]*widget.Clickable{}, keyEye: map[string]*widget.Clickable{}}
	d.detV = newDetailsView(a)
	d.metrics = newMetricsView(a)
	d.yamlV, d.valV = newYAMLView(a), newYAMLView(a)
	d.describe.ReadOnly = true
	d.yaml.ReadOnly = true
	d.values.ReadOnly = true
	d.secretList.Axis = layout.Vertical
	return &d
}

func isHelm(gvr string) bool { return gvr == backend.HelmGVR || gvr == backend.HelmHistoryGVR }

// tabs lists the tabs available for the current resource.
func (d *Drawer) tabs() []int {
	switch {
	case isHelm(d.gvr):
		return []int{tabDescribe, tabValues}
	case d.gvr == "v1/secrets":
		return []int{tabOverview, tabData, tabDescribe, tabYAML}
	case !strings.Contains(d.gvr, "/"):
		return []int{tabDescribe, tabYAML}
	case backend.HasUsageHistory(d.gvr):
		return []int{tabOverview, tabMetrics, tabDescribe, tabYAML}
	default:
		return []int{tabOverview, tabDescribe, tabYAML}
	}
}

func (d *Drawer) hasTab(t int) bool {
	for _, x := range d.tabs() {
		if x == t {
			return true
		}
	}
	return false
}

func (d *Drawer) focused(gtx C) bool {
	return d.open && (gtx.Focused(&d.yaml) && d.editing)
}

func (d *Drawer) show(gvr, path string, tab int, edit bool) {
	d.open = true
	if d.gvr != gvr || d.path != path {
		d.stashDraft()
		d.gvr, d.path = gvr, path
		d.revealed, d.revealAll = map[string]bool{}, false
		d.secret = nil
		d.load()
	}
	if !d.hasTab(tab) {
		tab = d.tabs()[0]
	}
	d.tab = tab
	if d.editing && d.dirty { // same object: its unsaved edits stay
		return
	}
	d.setEditing(edit && d.hasTab(tabYAML))
}

// follow tracks table selection while not editing.
func (d *Drawer) follow(gvr, path string) {
	if d.editing && d.dirty {
		return
	}
	d.setEditing(false)
	if d.gvr != gvr || d.path != path {
		d.gvr, d.path = gvr, path
		d.revealed, d.revealAll = map[string]bool{}, false
		d.secret = nil // never export the previous secret while loading
		d.load()
		if !d.hasTab(d.tab) {
			d.tab = d.tabs()[0]
		}
	}
}

// draftKey identifies the edited object across contexts.
func (d *Drawer) draftKey() string {
	if d.app.cluster == nil || d.gvr == "" {
		return ""
	}
	return d.app.cluster.Context + "|" + d.gvr + "|" + d.path
}

// stashDraft keeps unsaved YAML edits when the drawer leaves the object
// (navigation, links, esc): reopening the object restores them.
func (d *Drawer) stashDraft() {
	if !d.editing || !d.dirty {
		return
	}
	if k := d.draftKey(); k != "" {
		d.app.drafts[k] = d.yaml.Text()
		d.app.flash("Unsaved edits to "+d.path+" kept: reopen it to continue", false)
	}
}

func (d *Drawer) close() {
	d.stashDraft()
	d.open, d.editing, d.dirty = false, false, false
	d.gvr, d.path = "", ""
	d.seq++ // drop a reload in flight
	d.refreshing, d.gone = false, false
	d.secret = nil
	d.metrics.stop()
}

func (d *Drawer) setEditing(on bool) {
	d.editing = on
	d.valMsg, d.valLine, d.valWarn = "", 0, ""
	d.yaml.ReadOnly = !on
	if on {
		d.tab = tabYAML
	}
}

// drawerRefresh is how often an open drawer is read again. Changes of its
// table row are picked up at once.
const drawerRefresh = 10 * time.Second

// load reads the object for the first time.
func (d *Drawer) load() {
	d.loading, d.errMsg, d.dirty = true, "", false
	d.refreshing = false // superseded
	d.gone, d.rowPrint = false, ""
	d.read(false)
}

// reload reads the object again behind what is shown, keeping the scroll
// position, selections and unsaved edits.
func (d *Drawer) reload() {
	if d.open && !d.loading && !d.refreshing && d.path != "" {
		d.refreshing = true
		d.read(true)
	}
}

// rowChanged reloads when the table shows a new state of the object.
func (d *Drawer) rowChanged(r backend.Row, cols []backend.Column) {
	var b strings.Builder
	for i, c := range r.Cells {
		if i < len(cols) {
			switch n := cols[i].Name; {
			case n == "AGE" || n == "LAST SEEN", strings.Contains(n, "CPU"), strings.Contains(n, "MEM"):
				continue // changes all the time
			}
		}
		b.WriteString(c + "\x00")
	}
	prev := d.rowPrint
	d.rowPrint = b.String()
	if prev != "" && prev != d.rowPrint {
		d.reload()
	}
}

// setText replaces the text of a read-only viewer without moving its scroll
// position: the caret is put on a line in view, or the editor would scroll
// to it.
func setText(ed *widget.Editor, s string) {
	if ed.Text() == s {
		return
	}
	ed.SetText(s)
	off := sort.Search(ed.Len(), func(i int) bool {
		ed.SetCaret(i, i)
		return ed.CaretCoords().Y >= 40
	})
	ed.SetCaret(off, off)
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func (d *Drawer) read(quiet bool) {
	c := d.app.cluster
	if c == nil {
		d.refreshing = false
		return
	}
	d.seq++
	seq, gvr, path, all := d.seq, d.gvr, d.path, d.allValues
	go func() {
		desc, derr := c.Describe(gvr, path)
		var (
			det             *backend.Details
			detErr, secErrs error
		)
		if !isHelm(gvr) {
			det, detErr = c.Details(gvr, path)
		}
		var (
			y, vals string
			yerr    error
			sec     []backend.SecretEntry
		)
		if isHelm(gvr) {
			vals, yerr = c.HelmValues(path, all)
		} else {
			y, yerr = c.YAML(gvr, path)
		}
		if gvr == "v1/secrets" {
			sec, secErrs = c.SecretData(path)
		}
		d.app.post(func() {
			if seq != d.seq {
				return
			}
			d.loading, d.refreshing = false, false
			d.nextAt = time.Now().Add(drawerRefresh)
			if quiet {
				d.refreshed(desc, derr, det, detErr, y, vals, yerr, sec, secErrs)
				return
			}
			d.detErr, d.secErr = errText(detErr), errText(secErrs)
			if derr != nil {
				desc = derr.Error()
			}
			if yerr != nil {
				d.errMsg = yerr.Error()
			}
			d.describe.SetText(desc)
			d.details = det
			d.detV.reset()
			d.yaml.SetText(y)
			vals = helmValuesText(vals)
			d.values.SetText(vals)
			d.yamlV.set(y)
			d.valV.set(vals)
			d.original = y
			d.secret = sec
			if draft, ok := d.app.drafts[d.draftKey()]; ok && yerr == nil && !d.app.readOnly() {
				d.yaml.SetText(draft)
				d.setEditing(true)
				d.dirty = draft != y
				d.app.flash("Restored unsaved edits to "+d.path, false)
			}
		})
	}()
}

// refreshed shows the outcome of a quiet reload. What could not be read
// keeps its last value: the first load already reported lasting errors.
func (d *Drawer) refreshed(desc string, derr error, det *backend.Details, detErr error, y, vals string, yerr error, sec []backend.SecretEntry, secErr error) {
	if derr != nil && strings.Contains(derr.Error(), "not found") {
		d.gone = true
		return
	}
	d.gone = false
	if derr == nil && d.describe.SelectionLen() == 0 {
		setText(&d.describe, desc)
	}
	if detErr == nil && det != nil {
		d.details, d.detErr = det, ""
	}
	if secErr == nil && sec != nil {
		d.secret, d.secErr = sec, ""
	}
	if yerr != nil || d.editing { // edits are compared with what they started from
		return
	}
	d.errMsg = ""
	if isHelm(d.gvr) {
		if v := helmValuesText(vals); !d.valV.sel.active() {
			setText(&d.values, v)
			d.valV.set(v)
		}
		return
	}
	if !d.yamlV.sel.active() {
		d.original = y
		d.yaml.SetText(y)
		d.yamlV.set(y)
	}
}

func helmValuesText(vals string) string {
	if s := strings.TrimSpace(vals); s == "" || s == "{}" {
		return "# no user-supplied values"
	}
	return vals
}

// saveReviewed applies exactly the manifest shown and dry-run in the diff
// review, on the cluster it was reviewed against.
func (d *Drawer) saveReviewed(gvr, path, manifest string) func() {
	a, c := d.app, d.app.cluster
	key := d.draftKey()
	return func() {
		if a.stale(c) {
			return
		}
		a.do("Apply "+path, func() error {
			if err := c.Apply(gvr, manifest); err != nil {
				return err
			}
			a.post(func() {
				delete(d.app.drafts, key)
				if d.gvr == gvr && d.path == path {
					d.setEditing(false)
					d.load()
				}
			})
			return nil
		})
	}
}

func (d *Drawer) clickFor(m map[string]*widget.Clickable, k string) *widget.Clickable {
	c, ok := m[k]
	if !ok {
		c = new(widget.Clickable)
		m[k] = c
	}
	return c
}

// secretEnv renders the secret as KEY=value lines (binary values base64-free skipped).
func secretEnv(ee []backend.SecretEntry) string {
	var b strings.Builder
	for _, e := range ee {
		if e.Binary {
			continue
		}
		k := strings.ToUpper(strings.NewReplacer(".", "_", "-", "_").Replace(e.Key))
		v := string(e.Value)
		if strings.ContainsAny(v, " \n\"'$#") {
			v = "'" + strings.ReplaceAll(v, "'", `'\''`) + "'"
		}
		b.WriteString(k + "=" + v + "\n")
	}
	return b.String()
}

func copyText(gtx C, s string) {
	gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(s))})
}

// Layout draws the drawer.
func (d *Drawer) Layout(gtx C) D {
	th := d.app.th
	if d.refreshBtn.Clicked(gtx) {
		d.metrics.nextAt = time.Time{}
		d.reload()
	}
	if !d.loading && !d.refreshing && !d.gone && d.app.lost == nil {
		if wait := time.Until(d.nextAt); wait > 0 {
			gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(wait)})
		} else {
			d.reload()
		}
	}
	for i := range d.tabBtns {
		if d.tabBtns[i].Clicked(gtx) {
			d.tab = i
		}
	}
	if d.closeBtn.Clicked(gtx) {
		d.close()
		return D{}
	}
	if d.editBtn.Clicked(gtx) && d.app.allowMutation("Edit") {
		d.setEditing(true)
	}
	if d.revertBtn.Clicked(gtx) {
		d.yaml.SetText(d.original)
		delete(d.app.drafts, d.draftKey())
		d.dirty = false
		d.setEditing(false)
	}
	if d.saveBtn.Clicked(gtx) && d.dirty && d.valMsg == "" && d.app.allowMutation("Apply") {
		after := d.yaml.Text()
		d.app.openOverlay(newDiffReview(d.app, "Review changes", d.path, d.gvr, d.original, after, d.saveReviewed(d.gvr, d.path, after)))
		gtx.Execute(key.FocusCmd{}) // keystrokes must not keep editing under the review
	}
	if d.revealBtn.Clicked(gtx) {
		d.revealAll = !d.revealAll
		d.revealed = map[string]bool{}
	}
	if d.envBtn.Clicked(gtx) && len(d.secret) > 0 {
		copyText(gtx, secretEnv(d.secret))
		d.app.flash("Secret copied as .env ("+itoa(len(d.secret))+" keys)", false)
	}
	if d.dlBtn.Clicked(gtx) {
		d.downloadSecret()
	}
	if d.allValBtn.Clicked(gtx) {
		d.allValues = !d.allValues
		d.load()
	}
	for {
		ev, ok := d.yaml.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.ChangeEvent); ok && d.editing {
			d.dirty = d.yaml.Text() != d.original
			d.valMsg, d.valLine, d.valWarn = validateManifest(d.original, d.yaml.Text())
		}
	}
	fill(gtx, pal.Panel)
	var tabItems []layout.FlexChild
	for _, t := range d.tabs() {
		t := t
		tabItems = append(tabItems, layout.Rigid(func(gtx C) D { return d.tabButton(gtx, t) }))
	}
	tabItems = append(tabItems, layout.Flexed(1, layout.Spacer{}.Layout), layout.Rigid(d.layoutTabActions))

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return bg(gtx, pal.Header, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return insetHV(12, 8).Layout(gtx, func(gtx C) D {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx C) D {
							return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx C) D { return mdi(gtx, iconFor(d.gvr), pal.Accent, 18) }),
								layout.Rigid(layout.Spacer{Width: 8}.Layout),
								layout.Rigid(func(gtx C) D { return lbl(gtx, th, fontSans, 12, pal.TextDim, titleFor(d.gvr)) }),
								layout.Rigid(layout.Spacer{Width: 8}.Layout),
								layout.Flexed(1, func(gtx C) D { return lbl(gtx, th, fontSans, 14, pal.TextBright, d.path) }),
							)
						}),
						layout.Rigid(func(gtx C) D { return d.app.tipIcon(gtx, &d.refreshBtn, icRestart, 16, "Refresh  (Ctrl R)") }),
						layout.Rigid(func(gtx C) D { return d.app.tipIcon(gtx, &d.closeBtn, icClose, 16, "Close  (Esc)") }),
					)
				})
			})
		}),
		layout.Rigid(func(gtx C) D {
			if !d.gone {
				return D{}
			}
			return bg(gtx, withAlpha(pal.Warn, 0x30), func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return insetHV(12, 5).Layout(gtx, func(gtx C) D {
					return iconText(gtx, th, icWarning, 12, pal.Warn, "No longer exists: this is its last known state")
				})
			})
		}),
		layout.Rigid(func(gtx C) D {
			return insetHV(8, 4).Layout(gtx, func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx, tabItems...)
			})
		}),
		layout.Rigid(func(gtx C) D { return hline(gtx, pal.Border) }),
		layout.Flexed(1, func(gtx C) D {
			if d.loading {
				return layout.Center.Layout(gtx, func(gtx C) D {
					return lbl(gtx, th, fontSans, 13, pal.TextDim, "Loading…")
				})
			}
			gtx.Constraints.Min = gtx.Constraints.Max
			if d.tab == tabMetrics {
				d.metrics.show(d.gvr, d.path)
				return d.metrics.Layout(gtx)
			}
			if d.tab == tabData {
				return d.layoutSecret(gtx)
			}
			if d.tab == tabOverview {
				if d.details == nil && d.detErr != "" {
					return d.layoutError(gtx, "Cannot read the details: "+d.detErr)
				}
				return d.detV.Layout(gtx, d.details)
			}
			editing := d.editing && d.tab == tabYAML
			if editing {
				fill(gtx, pal.Bg)
			}
			if !editing && (d.tab == tabYAML || d.tab == tabValues) && d.errMsg == "" {
				v := d.yamlV
				if d.tab == tabValues {
					v = d.valV
				}
				return inset(8).Layout(gtx, func(gtx C) D { return v.Layout(gtx, th) })
			}
			if editing {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Flexed(1, func(gtx C) D {
						return inset(10).Layout(gtx, func(gtx C) D {
							e := material.Editor(th, &d.yaml, "")
							e.Font, e.TextSize, e.Color = fontMono, 12, pal.Text
							return e.Layout(gtx)
						})
					}),
					layout.Rigid(d.layoutValidation),
				)
			}
			return inset(10).Layout(gtx, func(gtx C) D {
				ed := &d.describe
				switch d.tab {
				case tabYAML:
					ed = &d.yaml
				case tabValues:
					ed = &d.values
				}
				e := material.Editor(th, ed, "")
				e.Font = fontMono
				e.TextSize = 12
				e.Color = pal.Text
				if (d.tab == tabYAML || d.tab == tabValues) && d.errMsg != "" {
					e.Hint = d.errMsg
				}
				return e.Layout(gtx)
			})
		}),
	)
}

func (d *Drawer) layoutTabActions(gtx C) D {
	th := d.app.th
	switch d.tab {
	case tabYAML:
		if d.app.readOnly() && !d.editing {
			return iconText(gtx, th, icLock, 12, pal.TextDim, "read-only")
		}
		if !d.editing {
			return pillButton(gtx, th, &d.editBtn, icEdit, "Edit", pal.Text, colorNRGBA{})
		}
		return layout.Flex{}.Layout(gtx,
			layout.Rigid(func(gtx C) D { return pillButton(gtx, th, &d.revertBtn, icClose, "Cancel", pal.Text, colorNRGBA{}) }),
			layout.Rigid(layout.Spacer{Width: 6}.Layout),
			layout.Rigid(func(gtx C) D {
				c := pal.Accent
				if !d.dirty || d.valMsg != "" {
					c = pal.Border
				}
				return pillButton(gtx, th, &d.saveBtn, icStatusDone, "Save & Apply", pal.TextBright, c)
			}),
		)
	case tabData:
		ic, txt := icEye, "Reveal"
		if d.revealAll {
			ic, txt = icEyeOff, "Hide"
		}
		return layout.Flex{}.Layout(gtx,
			layout.Rigid(func(gtx C) D { return pillButton(gtx, th, &d.revealBtn, ic, txt, pal.Text, colorNRGBA{}) }),
			layout.Rigid(func(gtx C) D { return pillButton(gtx, th, &d.envBtn, icCopyText, "Copy .env", pal.Text, colorNRGBA{}) }),
			layout.Rigid(func(gtx C) D { return pillButton(gtx, th, &d.dlBtn, icDownload, "Download", pal.Text, colorNRGBA{}) }),
		)
	case tabValues:
		return toggle(gtx, th, &d.allValBtn, "Computed (all) values", d.allValues)
	}
	return D{}
}

// layoutError tells a failed read from an object without data.
func (d *Drawer) layoutError(gtx C, msg string) D {
	return layout.Center.Layout(gtx, func(gtx C) D {
		return inset(16).Layout(gtx, func(gtx C) D {
			gtx.Constraints.Min = image.Point{}
			return d.app.selText(gtx, "drawererr", fontSans, 13, pal.Err, msg, 0)
		})
	})
}

func (d *Drawer) layoutSecret(gtx C) D {
	th := d.app.th
	if d.secErr != "" {
		return d.layoutError(gtx, "Cannot read the secret: "+d.secErr)
	}
	if len(d.secret) == 0 {
		return layout.Center.Layout(gtx, func(gtx C) D {
			return lbl(gtx, th, fontSans, 13, pal.TextDim, "Secret has no data")
		})
	}
	return inset(10).Layout(gtx, func(gtx C) D {
		return material.List(th, &d.secretList).Layout(gtx, len(d.secret), func(gtx C, i int) D {
			e := d.secret[i]
			eye, cp := d.clickFor(d.keyEye, e.Key), d.clickFor(d.keyCopy, e.Key)
			if eye.Clicked(gtx) {
				d.revealed[e.Key] = !d.shown(e.Key)
			}
			if cp.Clicked(gtx) {
				copyText(gtx, string(e.Value))
				d.app.flash("Copied "+e.Key+" to clipboard", false)
			}
			shown := d.shown(e.Key)
			return layout.Inset{Bottom: 8}.Layout(gtx, func(gtx C) D {
				return rbg(gtx, pal.Bg, 8, func(gtx C) D {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return inset(10).Layout(gtx, func(gtx C) D {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx C) D {
								return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
									layout.Rigid(func(gtx C) D { return mdi(gtx, icSecret, pal.Warn, 15) }),
									layout.Rigid(layout.Spacer{Width: 8}.Layout),
									layout.Flexed(1, func(gtx C) D { return lbl(gtx, th, fontMono, 13, pal.TextBright, e.Key) }),
									layout.Rigid(func(gtx C) D {
										return badge(gtx, th, itoa(len(e.Value))+" B", pal.TextDim, pal.Panel)
									}),
									layout.Rigid(layout.Spacer{Width: 6}.Layout),
									layout.Rigid(func(gtx C) D {
										ic := icEye
										if shown {
											ic = icEyeOff
										}
										return d.app.tipIcon(gtx, eye, ic, 15, "Show or hide the value")
									}),
									layout.Rigid(func(gtx C) D { return d.app.tipIcon(gtx, cp, icCopyText, 15, "Copy the value") }),
								)
							}),
							layout.Rigid(layout.Spacer{Height: 6}.Layout),
							layout.Rigid(func(gtx C) D {
								v := "••••••••••••"
								c := pal.TextDim
								switch {
								case e.Binary && shown:
									v = "<binary data, " + itoa(len(e.Value)) + " bytes>"
								case shown:
									v, c = string(e.Value), pal.Ok
								}
								return d.app.selText(gtx, "secret/"+d.path+"/"+e.Key, fontMono, 12, c, v, 12)
							}),
						)
					})
				})
			})
		})
	})
}

func (d *Drawer) shown(k string) bool {
	if v, ok := d.revealed[k]; ok {
		return v
	}
	return d.revealAll
}

func (d *Drawer) downloadSecret() {
	if len(d.secret) == 0 { // still loading the selected secret
		return
	}
	name := strings.ReplaceAll(d.path, "/", "_") + ".env"
	p, err := saveNew(name, []byte(secretEnv(d.secret)))
	if err != nil {
		d.app.flash("download failed: "+err.Error(), true)
		return
	}
	d.app.flash("Saved "+p+" (mode 600)", false)
}

func (d *Drawer) tabButton(gtx C, i int) D {
	th := d.app.th
	active := d.tab == i
	cl := &d.tabBtns[i]
	ic := icDescribe
	switch i {
	case tabYAML:
		ic = icYAML
	case tabData:
		ic = icSecret
	case tabValues:
		ic = icValues
	case tabOverview:
		ic = icInfo
	case tabMetrics:
		ic = icCPU
	}
	dims := cl.Layout(gtx, func(gtx C) D {
		c := pal.TextDim
		if active || cl.Hovered() {
			c = pal.TextBright
		}
		return insetHV(10, 7).Layout(gtx, func(gtx C) D {
			name := tabNames[i]
			if i == tabYAML && d.editing && d.dirty {
				name += " •" // unsaved edits
			}
			return iconText(gtx, th, ic, 13, c, name)
		})
	})
	if active {
		fillRRect(gtx, pal.Accent, rect(gtx.Dp(6), dims.Size.Y-gtx.Dp(2), dims.Size.X-gtx.Dp(6), dims.Size.Y), gtx.Dp(1))
	}
	return dims
}

// layoutValidation shows the live validation state while editing YAML.
func (d *Drawer) layoutValidation(gtx C) D {
	th := d.app.th
	ic, c, msg := icOK, pal.Ok, "Valid YAML"
	switch {
	case d.valMsg != "":
		ic, c, msg = icError, pal.Err, d.valMsg
		if d.valLine > 0 {
			msg = fmt.Sprintf("line %d: %s", d.valLine, d.valMsg)
		}
	case d.valWarn != "":
		ic, c, msg = icWarning, pal.Warn, d.valWarn
	case !d.dirty:
		ic, c, msg = icInfo, pal.TextDim, "No changes yet"
	}
	return bg(gtx, withAlpha(c, 0x1c), func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return insetHV(12, 6).Layout(gtx, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx C) D { return iconText(gtx, th, ic, 12, c, msg) }),
				layout.Rigid(func(gtx C) D {
					return lbl(gtx, th, fontSans, 11, pal.TextDim, "Save opens a diff + server dry run")
				}),
			)
		})
	})
}
