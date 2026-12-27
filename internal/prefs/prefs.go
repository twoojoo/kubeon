// Package prefs persists user preferences in ~/.config/kubeon/settings.json:
// theme, per-context safety policies, saved port-forwards and bookmarks.
package prefs

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// ContextPolicy is the safety policy of a kube context.
type ContextPolicy struct {
	// Protected marks a production-like context: red frame, type-to-confirm
	// for destructive actions. nil = auto-detect from the context name.
	Protected *bool `json:"protected,omitempty"`
	// ReadOnly blocks every mutating action (UI and assistant proposals).
	ReadOnly bool `json:"readOnly,omitempty"`
	// Namespace is the last namespace opened on the context ("" = all).
	Namespace string `json:"namespace,omitempty"`
	// Prometheus is the service with the usage history, as
	// namespace/service:port[/path] ("" = found automatically).
	Prometheus string `json:"prometheus,omitempty"`
}

// PortForward is a saved tunnel. Pinned ones (AutoStart) are re-opened when
// the context connects; a named tunnel that isn't pinned is only remembered.
type PortForward struct {
	Context   string `json:"context"`
	GVR       string `json:"gvr"`
	Path      string `json:"path"`
	Local     int    `json:"local"`
	Remote    int    `json:"remote"`
	AutoStart bool   `json:"autoStart"`
	Name      string `json:"name,omitempty"` // user label
	// Exact keeps a tunnel saved on a pod on that pod: it is never moved to
	// another pod of its workload (set when the user pins "only this pod").
	Exact bool `json:"exact,omitempty"`
}

// MaxForwardName is the longest tunnel name kept.
const MaxForwardName = 60

// CleanForwardName trims a user-typed tunnel name: surrounding space gone,
// inner whitespace (newlines, tabs) collapsed, at most MaxForwardName runes.
func CleanForwardName(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > MaxForwardName {
		s = strings.TrimSpace(string(r[:MaxForwardName]))
	}
	return s
}

// Bookmark is a saved view.
type Bookmark struct {
	Name      string `json:"name"`
	Context   string `json:"context"` // "" = any context
	GVR       string `json:"gvr"`
	Namespace string `json:"namespace"`
	Filter    string `json:"filter,omitempty"`
}

// Prefs is the persisted state.
type Prefs struct {
	Theme        string                   `json:"theme,omitempty"` // "dark" | "light"
	Contexts     map[string]ContextPolicy `json:"contexts,omitempty"`
	PortForwards []PortForward            `json:"portForwards,omitempty"`
	Bookmarks    []Bookmark               `json:"bookmarks,omitempty"`
	CheckUpdates *bool                    `json:"checkUpdates,omitempty"` // nil = on
	// UIScale enlarges or shrinks the whole interface (1 = 100%).
	UIScale float64 `json:"uiScale,omitempty"`

	// Panel sizes (dp; the drawer as a fraction of the main area). 0 = default.
	SidebarWidth   float32 `json:"sidebarWidth,omitempty"`
	SidebarHidden  bool    `json:"sidebarHidden,omitempty"`
	AssistantWidth float32 `json:"assistantWidth,omitempty"`
	DrawerFraction float32 `json:"drawerFraction,omitempty"`

	// DesktopNotifications sends cluster events to the desktop; nil = on.
	DesktopNotifications *bool `json:"desktopNotifications,omitempty"`

	// OpenContexts are the clusters open in the window, in bar order;
	// ActiveContext is the one on screen. Both are restored on start.
	OpenContexts  []string `json:"openContexts,omitempty"`
	ActiveContext string   `json:"activeContext,omitempty"`

	// LoadError reports a settings file that could not be parsed.
	LoadError error `json:"-"`

	mx   sync.Mutex
	path string
}

// Dir returns the config directory ($KUBEON_CONFIG_DIR overrides).
func Dir() string {
	if d := os.Getenv("KUBEON_CONFIG_DIR"); d != "" {
		return d
	}
	d, err := os.UserConfigDir()
	if err != nil {
		d = "."
	}
	return filepath.Join(d, "kubeon")
}

// Load reads the preferences (missing file → defaults).
func Load() *Prefs {
	p := Prefs{path: filepath.Join(Dir(), "settings.json")}
	if b, err := os.ReadFile(p.path); err == nil {
		if err := json.Unmarshal(b, &p); err != nil {
			// keep the broken file (context policies!) instead of
			// overwriting it with defaults on the next save
			p = Prefs{path: p.path, LoadError: fmt.Errorf("%s is invalid (%v); moved to %s", p.path, err, Quarantine(p.path, err))}
		}
	}
	if p.Contexts == nil {
		p.Contexts = map[string]ContextPolicy{}
	}
	if p.Theme != "light" {
		p.Theme = "dark"
	}
	return &p
}

// Save writes the preferences (0600).
func (p *Prefs) Save() error {
	p.mx.Lock()
	defer p.mx.Unlock()
	if err := os.MkdirAll(filepath.Dir(p.path), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(p, "", "  ")
	return WriteFileAtomic(p.path, b)
}

// NotifyDesktop reports whether cluster events go to the desktop.
func (p *Prefs) NotifyDesktop() bool { return p.DesktopNotifications == nil || *p.DesktopNotifications }

// SetNotifyDesktop turns desktop notifications on or off.
func (p *Prefs) SetNotifyDesktop(on bool) { p.DesktopNotifications = &on }

var prodRx = regexp.MustCompile(`(?i)(^|[^a-z])(prod|production|prd|live)([^a-z]|$)`)

// LooksProduction guesses production contexts from their name.
func LooksProduction(ctx string) bool { return prodRx.MatchString(ctx) }

// Protected reports whether ctx is protected (explicit or auto-detected).
func (p *Prefs) Protected(ctx string) bool {
	if c, ok := p.Contexts[ctx]; ok && c.Protected != nil {
		return *c.Protected
	}
	return LooksProduction(ctx)
}

// ReadOnly reports whether ctx is read-only.
func (p *Prefs) ReadOnly(ctx string) bool { return p.Contexts[ctx].ReadOnly }

// UpdatesEnabled reports whether kubeon looks for new releases (default on).
func (p *Prefs) UpdatesEnabled() bool { return p.CheckUpdates == nil || *p.CheckUpdates }

// SetUpdates turns release checks on or off.
func (p *Prefs) SetUpdates(on bool) { p.CheckUpdates = &on }

// SetPolicy stores the policy of ctx.
func (p *Prefs) SetPolicy(ctx string, protected, readOnly bool) {
	c := p.Contexts[ctx]
	c.Protected, c.ReadOnly = &protected, readOnly
	p.Contexts[ctx] = c
}

// LastNamespace is the namespace last opened on ctx ("" = all).
func (p *Prefs) LastNamespace(ctx string) string { return p.Contexts[ctx].Namespace }

// SetLastNamespace remembers the namespace opened on ctx; it reports whether
// the value changed (i.e. whether the preferences need saving).
func (p *Prefs) SetLastNamespace(ctx, ns string) bool {
	c, ok := p.Contexts[ctx]
	if c.Namespace == ns && (ok || ns == "") {
		return false
	}
	c.Namespace = ns
	p.Contexts[ctx] = c
	return true
}

// Prometheus is the address set for ctx ("" = automatic).
func (p *Prefs) Prometheus(ctx string) string { return p.Contexts[ctx].Prometheus }

// SetPrometheus sets the address for ctx.
func (p *Prefs) SetPrometheus(ctx, addr string) {
	c := p.Contexts[ctx]
	c.Prometheus = strings.TrimSpace(addr)
	p.Contexts[ctx] = c
}

func samePF(a, b PortForward) bool {
	return a.Context == b.Context && a.Path == b.Path && a.Remote == b.Remote && a.GVR == b.GVR
}

// SavePortForward adds or updates a saved forward.
func (p *Prefs) SavePortForward(f PortForward) {
	for i := range p.PortForwards {
		if samePF(p.PortForwards[i], f) {
			p.PortForwards[i] = f
			return
		}
	}
	p.PortForwards = append(p.PortForwards, f)
}

// FindPortForward returns the saved entry for f (identified by context,
// resource and remote port), if any.
func (p *Prefs) FindPortForward(f PortForward) (PortForward, bool) {
	for _, x := range p.PortForwards {
		if samePF(x, f) {
			return x, true
		}
	}
	return PortForward{}, false
}

// SetPortForwardName names the tunnel f. An unsaved tunnel gets remembered
// (not pinned); clearing the name of one that isn't pinned forgets it.
func (p *Prefs) SetPortForwardName(f PortForward, name string) {
	name = CleanForwardName(name)
	cur, ok := p.FindPortForward(f)
	switch {
	case ok:
		cur.Name = name
		if name == "" && !cur.AutoStart {
			p.RemovePortForward(cur)
			return
		}
		p.SavePortForward(cur)
	case name != "":
		f.Name, f.AutoStart = name, false
		p.SavePortForward(f)
	}
}

// TogglePinPortForward pins f (re-opened on connect) or unpins it. Unpinning
// keeps a named tunnel and forgets an unnamed one. Returns the new state.
func (p *Prefs) TogglePinPortForward(f PortForward) bool {
	cur, ok := p.FindPortForward(f)
	switch {
	case !ok:
		f.AutoStart = true
		p.SavePortForward(f)
		return true
	case cur.AutoStart && cur.Name == "":
		p.RemovePortForward(cur)
		return false
	default:
		cur.AutoStart = !cur.AutoStart
		p.SavePortForward(cur)
		return cur.AutoStart
	}
}

// PinPortForwardAs pins tunnel f on another target: its workload, a service,
// or exactly its pod. The entry saved for f, if any, moves there with its
// name.
func (p *Prefs) PinPortForwardAs(f PortForward, gvr, path string, exact bool) {
	if cur, ok := p.FindPortForward(f); ok {
		p.RemovePortForward(cur)
		f = cur
	}
	f.AutoStart = true
	p.moveForward(f, gvr, path, exact)
}

// ReattachPortForward moves the entry saved for f, whose pod is gone, to the
// workload gvr/path, keeping its name and pin. It reports whether f was saved.
func (p *Prefs) ReattachPortForward(f PortForward, gvr, path string) bool {
	cur, ok := p.FindPortForward(f)
	if !ok {
		return false
	}
	p.RemovePortForward(cur)
	p.moveForward(cur, gvr, path, false)
	return true
}

// moveForward saves f under gvr/path, merged with an entry already there.
func (p *Prefs) moveForward(f PortForward, gvr, path string, exact bool) {
	f.GVR, f.Path, f.Exact = gvr, path, exact
	if prev, ok := p.FindPortForward(f); ok {
		if f.Name == "" {
			f.Name = prev.Name
		}
		f.AutoStart = f.AutoStart || prev.AutoStart
	}
	p.SavePortForward(f)
}

// ForwardLabel is the user's name of tunnel f, or "".
func (p *Prefs) ForwardLabel(f PortForward) string {
	cur, _ := p.FindPortForward(f)
	return cur.Name
}

// PinnedForwards counts the tunnels of ctx re-opened on connect.
func (p *Prefs) PinnedForwards(ctx string) int {
	n := 0
	for _, f := range p.SavedForwards(ctx) {
		if f.AutoStart {
			n++
		}
	}
	return n
}

// RemovePortForward deletes a saved forward.
func (p *Prefs) RemovePortForward(f PortForward) {
	p.PortForwards = slices.DeleteFunc(p.PortForwards, func(x PortForward) bool { return samePF(x, f) })
}

// SavedForwards returns saved forwards of ctx.
func (p *Prefs) SavedForwards(ctx string) []PortForward {
	var out []PortForward
	for _, f := range p.PortForwards {
		if f.Context == ctx {
			out = append(out, f)
		}
	}
	return out
}

// AddBookmark adds or replaces a bookmark (same name in the same context).
func (p *Prefs) AddBookmark(b Bookmark) {
	p.RemoveBookmark(b)
	p.Bookmarks = append(p.Bookmarks, b)
}

// RemoveBookmark deletes the bookmark with b's name and context.
func (p *Prefs) RemoveBookmark(b Bookmark) {
	p.Bookmarks = slices.DeleteFunc(p.Bookmarks, func(x Bookmark) bool { return x.Name == b.Name && x.Context == b.Context })
}

// BookmarksFor returns bookmarks usable on ctx.
func (p *Prefs) BookmarksFor(ctx string) []Bookmark {
	var out []Bookmark
	for _, b := range p.Bookmarks {
		if b.Context == "" || b.Context == ctx {
			out = append(out, b)
		}
	}
	return out
}

// MigrateLegacyDirs moves config and cache directories created under the
// previous application name (k9desk) to the kubeon locations, once.
func MigrateLegacyDirs() {
	move := func(base string) {
		if base == "" {
			return
		}
		oldDir, newDir := filepath.Join(base, "k9desk"), filepath.Join(base, "kubeon")
		if _, err := os.Stat(newDir); err == nil {
			return
		}
		if st, err := os.Stat(oldDir); err == nil && st.IsDir() {
			_ = os.Rename(oldDir, newDir)
			// the log file keeps its old name inside; rename it too
			_ = os.Rename(filepath.Join(newDir, "k9desk.log"), filepath.Join(newDir, "kubeon.log"))
		}
	}
	if os.Getenv("KUBEON_CONFIG_DIR") == "" {
		if d, err := os.UserConfigDir(); err == nil {
			move(d)
		}
	}
	if d, err := os.UserCacheDir(); err == nil {
		move(d)
	}
}

// SetOpenContexts remembers the clusters open and the one on screen; it
// reports whether something changed.
func (p *Prefs) SetOpenContexts(open []string, active string) bool {
	if slices.Equal(p.OpenContexts, open) && p.ActiveContext == active {
		return false
	}
	p.OpenContexts, p.ActiveContext = open, active
	return true
}

// RestoreContexts returns the clusters to re-open, limited to the contexts
// still available, and the one to show (always one of them).
func (p *Prefs) RestoreContexts(available []string) (open []string, active string) {
	for _, c := range p.OpenContexts {
		if slices.Contains(available, c) && !slices.Contains(open, c) {
			open = append(open, c)
		}
	}
	if len(open) == 0 {
		return nil, ""
	}
	if slices.Contains(open, p.ActiveContext) {
		return open, p.ActiveContext
	}
	return open, open[0]
}
