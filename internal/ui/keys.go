package ui

import (
	"gioui.org/io/event"
	"gioui.org/io/key"
)

// handleKeys implements k9s-style global shortcuts. Letter shortcuts are
// only active while no text input (filter, editor, terminal) has focus.
func (a *session) handleKeys(gtx C) {
	// a focused shell gets every key a terminal program can use: only
	// combinations without a terminal meaning stay global
	inShell := a.overlay == nil && a.dock.shellFocused(gtx)
	filters := []event.Filter{
		key.Filter{Name: "P", Required: key.ModShortcut | key.ModShift},
		key.Filter{Name: key.NameTab, Required: key.ModShortcut, Optional: key.ModShift},
		key.Filter{Name: ",", Required: key.ModShortcut},
		key.Filter{Name: "=", Required: key.ModShortcut, Optional: key.ModShift},
		key.Filter{Name: "+", Required: key.ModShortcut, Optional: key.ModShift},
		key.Filter{Name: "-", Required: key.ModShortcut},
		key.Filter{Name: "0", Required: key.ModShortcut},
	}
	if !inShell {
		filters = append(filters, key.Filter{Name: key.NameEscape}, key.Filter{Name: key.NameF1})
	}
	if !inShell || key.ModShortcut != key.ModCtrl { // Cmd never reaches a shell
		filters = append(filters,
			key.Filter{Name: "K", Required: key.ModShortcut},
			key.Filter{Name: "P", Required: key.ModShortcut},
			key.Filter{Name: "T", Required: key.ModShortcut},
			key.Filter{Name: "W", Required: key.ModShortcut},
			key.Filter{Name: "B", Required: key.ModShortcut},
		)
	}
	for i := range min(9, len(a.sessions)) {
		filters = append(filters, key.Filter{Name: key.Name(itoa(i + 1)), Required: key.ModShortcut})
	}
	nav := a.cluster != nil && !a.textFocused(gtx)
	if nav {
		filters = append(filters,
			key.Filter{Name: ":", Optional: key.ModShift},
			key.Filter{Name: ";", Required: key.ModShift},
			// "/" is Shift+7 on several layouts; "?" comes as Shift+/ on Windows
			key.Filter{Name: "/", Optional: key.ModShift},
			key.Filter{Name: "?", Optional: key.ModShift},
			key.Filter{Name: key.NameUpArrow}, key.Filter{Name: key.NameDownArrow},
			key.Filter{Name: key.NamePageUp}, key.Filter{Name: key.NamePageDown},
			key.Filter{Name: key.NameHome}, key.Filter{Name: key.NameEnd},
			key.Filter{Name: key.NameReturn}, key.Filter{Name: key.NameEnter},
			key.Filter{Name: "J"}, key.Filter{Name: "K"},
			key.Filter{Name: "G", Optional: key.ModShift},
			key.Filter{Name: "L"}, key.Filter{Name: "P"}, key.Filter{Name: "S"},
			key.Filter{Name: "Y"}, key.Filter{Name: "D"}, key.Filter{Name: "E"},
			key.Filter{Name: "W"}, key.Filter{Name: "N"}, key.Filter{Name: "R"},
			key.Filter{Name: "F", Required: key.ModShift},
			key.Filter{Name: "X"}, key.Filter{Name: "C"}, key.Filter{Name: "U"},
			key.Filter{Name: "V"}, key.Filter{Name: "B"}, key.Filter{Name: "A"},
			key.Filter{Name: key.NameLeftArrow}, key.Filter{Name: key.NameRightArrow},
			key.Filter{Name: key.NameSpace},
			key.Filter{Name: "A", Required: key.ModShortcut},
			key.Filter{Name: "M"},
			key.Filter{Name: "D", Required: key.ModCtrl},
			key.Filter{Name: "K", Required: key.ModCtrl},
			key.Filter{Name: "R", Required: key.ModCtrl},
			key.Filter{Name: "0"}, key.Filter{Name: "1"}, key.Filter{Name: "2"},
		)
	}
	for {
		ev, ok := gtx.Event(filters...)
		if !ok {
			break
		}
		e, ok := ev.(key.Event)
		if !ok || e.State != key.Press {
			continue
		}
		a.onKey(gtx, e, nav)
	}
}

func (a *session) onKey(gtx C, e key.Event, nav bool) {
	v := a.view
	ctrl := e.Modifiers.Contain(key.ModCtrl)
	sc := e.Modifiers.Contain(key.ModShortcut)
	switch {
	case e.Name == key.NameEscape:
		a.escape(gtx)
	case sc && (e.Name == "=" || e.Name == "+"):
		a.zoom(1)
	case sc && e.Name == "-":
		a.zoom(-1)
	case sc && e.Name == "0":
		a.zoom(0)
	case a.overlay != nil:
		// a dialog is open: nothing may change the state it acts on
		// (switching or closing tabs under a confirmation or a diff review)
		return
	case e.Modifiers.Contain(key.ModShortcut) && e.Name == "K",
		e.Modifiers.Contain(key.ModShortcut) && e.Name == "P":
		a.openPalette("")
	case e.Modifiers.Contain(key.ModShortcut) && e.Name == "T":
		a.newTab()
	case e.Modifiers.Contain(key.ModShortcut) && e.Name == "W":
		a.closeTab(a.tabIdx)
	case e.Modifiers.Contain(key.ModShortcut) && e.Name == key.NameTab:
		if e.Modifiers.Contain(key.ModShift) {
			a.cycleTab(-1)
		} else {
			a.cycleTab(1)
		}
	case e.Name == key.NameF1, !sc && nav && (e.Name == "?" || shiftSlashIsHelp && e.Name == "/" && e.Modifiers.Contain(key.ModShift)):
		a.openOverlay(newHelpPanel(a))
	case sc && e.Name == "B":
		a.toggleSidebar()
	case e.Modifiers.Contain(key.ModShortcut) && e.Name == ",":
		a.openOverlay(newPrefsPanel(a, prefsAppearance))
	case sc && len(e.Name) == 1 && e.Name[0] >= '1' && e.Name[0] <= '9':
		a.switchIndex(int(e.Name[0] - '1'))
	case !nav || !a.active(): // also: the cluster changed within this frame
		return
	case a.page == xrayPage && e.Name != ":" && e.Name != ";" && e.Name != "N" && e.Name != "0" && e.Name != "A":
		if e.Name == "B" {
			a.back()
			return
		}
		a.xray.onKey(e)
	case e.Name == ":" || e.Name == ";":
		a.openPalette("")
	case e.Name == "/":
		gtx.Execute(key.FocusCmd{Tag: &v.filter})
	case e.Name == key.NameUpArrow || e.Name == "K" && !ctrl:
		v.move(-1)
	case e.Name == key.NameDownArrow || e.Name == "J":
		v.move(1)
	case e.Name == key.NamePageUp:
		v.move(-v.pageSize())
	case e.Name == key.NamePageDown:
		v.move(v.pageSize())
	case e.Name == key.NameHome || e.Name == "G" && !e.Modifiers.Contain(key.ModShift):
		v.move(-1 << 30)
	case e.Name == key.NameEnd || e.Name == "G":
		v.move(1 << 30)
	case e.Name == key.NameReturn || e.Name == key.NameEnter:
		v.enter()
	case e.Name == "M":
		a.bookmarkCurrent()
	case e.Name == "A" && e.Modifiers.Contain(key.ModShortcut):
		v.markAll()
	case e.Name == key.NameSpace:
		if r, ok := v.selected(); ok {
			v.toggleMark(r.ID)
			v.move(1)
		}
	case e.Name == "D" && ctrl:
		v.bulkDelete()
	case e.Name == "K" && ctrl:
		v.confirmDelete()
	case e.Name == "R" && ctrl:
		v.refresh()
		a.drawer.reload()
	case e.Name == "L":
		v.logs(false)
	case e.Name == "P":
		v.logs(true)
	case e.Name == "S":
		v.shell()
	case e.Name == "Y":
		v.details(tabYAML)
	case e.Name == "D":
		v.details(tabDescribe)
	case e.Name == "E":
		v.edit()
	case e.Name == "W":
		v.toggleWide()
	case e.Name == "N":
		a.pickNamespace()
	case e.Name == "R" && v.gvr == "v1/nodes":
		v.drain()
	case e.Name == "R":
		v.bulkRestart()
	case e.Name == "F":
		v.portForward()
	case e.Name == "X":
		if v.gvr == "v1/secrets" {
			v.details(tabData)
		} else {
			v.xray()
		}
	case e.Name == "C" || e.Name == "U":
		verb, want := "Cordon", false
		if e.Name == "U" {
			verb, want = "Uncordon", true
		}
		r, ok := v.selected()
		switch {
		case !ok:
		case v.gvr != "v1/nodes":
			v.unsupported(verb)
		case nodeCordoned(r) != want:
			a.flash(r.ID+" is already "+map[bool]string{true: "schedulable", false: "cordoned"}[want], false)
		default:
			v.toggleCordon()
		}
	case e.Name == "V":
		if _, ok := v.selected(); ok && !isHelm(v.gvr) {
			v.unsupported("Values")
			return
		}
		v.details(tabValues)
	case e.Name == "B":
		a.back()
	case e.Name == "A":
		a.ai.toggle(gtx)
	case e.Name == "0":
		a.setNamespace("")
	}
}

func (a *session) escape(gtx C) {
	switch {
	case a.overlay != nil:
		a.overlay = nil
		gtx.Execute(key.FocusCmd{})
	case a.textFocused(gtx), a.selWasFocused || a.lineSelActive():
		gtx.Execute(key.FocusCmd{}) // also drops a text or line selection
		a.clearLineSels()
	case a.page != xrayPage && len(a.view.marked) > 0:
		a.view.clearMarks()
	case a.drawer.open:
		a.drawer.close()
	case a.page != xrayPage && a.view.filter.Len() > 0:
		a.view.filter.SetText("")
		a.view.applyFilter()
	default:
		a.back()
	}
}
