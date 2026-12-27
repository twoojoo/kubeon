//go:build dev && integration

package ui

import (
	"testing"
	"time"

	"github.com/twoojoo/kubeon/internal/update"
)

func TestUIUpdateDialog(t *testing.T) {
	isolatedPrefs(t)
	if updatesAllowed() {
		t.Fatal("dev builds must never self-update")
	}
	h := newHarness(t, Options{Namespace: "demo", Resource: "deploy"})
	a := h.a
	a.upd.rel = &update.Release{Version: "9.9.9", PageURL: "https://example.invalid",
		Notes: "## What's new\n\n- Rollout history with diffs\n- Faster tables on big clusters\n\n**Fixes**: log streaming of Istio pods."}
	a.upd.plan = update.Plan{Kind: update.KindAppImage, Target: "/tmp/none"}
	a.upd.downloading, a.upd.done, a.upd.total = true, 12<<20, 36<<20
	a.overlay = newUpdateDialog(a.App)
	h.settle(120 * time.Millisecond)
	h.shot("61-update-dialog")

	a.upd.downloading, a.upd.ready = false, true
	a.overlay = nil
	h.settle(80 * time.Millisecond)
	h.shot("62-update-ready")
	a.updBtn.Click()
	h.frame()
	if _, ok := a.overlay.(*UpdateDialog); !ok {
		t.Fatalf("status chip should open the dialog, overlay %T", a.overlay)
	}
}

// The states of the dialog for .deb/.rpm installs; the download page opens
// only for copies that can't be updated in place.
func TestUIUpdateDialogPackages(t *testing.T) {
	isolatedPrefs(t)
	var opened []string
	old := openURL
	openURL = func(u string) error { opened = append(opened, u); return nil }
	defer func() { openURL = old }()

	h := newHarness(t, Options{Namespace: "demo", Resource: "deploy"})
	a := h.a
	u := &a.upd
	u.rel = &update.Release{Version: "9.9.9", Notes: "## What's new\n\n- Rollout history with diffs"}
	u.plan = update.Plan{Kind: update.KindDeb, Target: "/usr/bin/kubeon"}
	d := newUpdateDialog(a.App)
	a.overlay = d
	h.settle(120 * time.Millisecond)
	h.shot("63-update-package")
	// the release has no files: the update fails before asking anything
	d.installBtn.Click()
	h.waitFor("error", func() bool { return u.err != "" })
	h.settle(120 * time.Millisecond)
	if len(opened) != 0 {
		t.Errorf("opened %q", opened)
	}
	u.err, u.downloading, u.done, u.total = "", true, 5<<20, 5<<20
	h.settle(120 * time.Millisecond)
	h.shot("64-update-password")

	*u = updState{rel: u.rel, plan: update.Plan{Reason: "/opt is managed by the system: install the new version from the download page"}}
	h.settle(120 * time.Millisecond)
	h.shot("65-update-manual")
	d.pageBtn.Click()
	h.settle(120 * time.Millisecond)
	if len(opened) != 1 || opened[0] != update.DownloadPage {
		t.Errorf("opened %q", opened)
	}
}
