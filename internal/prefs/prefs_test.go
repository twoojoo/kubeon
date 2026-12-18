package prefs

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLooksProduction(t *testing.T) {
	for _, c := range []string{"prod", "eks-prod-eu", "gke_acme_production", "aks-prd", "live-cluster", "PROD"} {
		if !LooksProduction(c) {
			t.Errorf("%q should look like production", c)
		}
	}
	for _, c := range []string{"kind-kubeon-dev", "staging", "product-team-dev", "olive"} {
		if LooksProduction(c) {
			t.Errorf("%q should not look like production", c)
		}
	}
}

func TestRoundTrip(t *testing.T) {
	t.Setenv("KUBEON_CONFIG_DIR", t.TempDir())
	p := Load()
	if p.Theme != "dark" || !p.Protected("prod") || p.Protected("dev") {
		t.Fatal("defaults")
	}
	p.Theme = "light"
	p.SetPolicy("prod", false, true)
	p.SavePortForward(PortForward{Context: "c", GVR: "v1/pods", Path: "ns/p", Local: 8080, Remote: 80, AutoStart: true})
	p.SavePortForward(PortForward{Context: "c", GVR: "v1/pods", Path: "ns/p", Local: 9090, Remote: 80, AutoStart: true})
	p.AddBookmark(Bookmark{Name: "web pods", GVR: "v1/pods", Namespace: "demo", Filter: "web"})
	if err := p.Save(); err != nil {
		t.Fatal(err)
	}
	q := Load()
	if q.Theme != "light" || q.Protected("prod") || !q.ReadOnly("prod") {
		t.Fatalf("policy %+v", q.Contexts)
	}
	if f := q.SavedForwards("c"); len(f) != 1 || f[0].Local != 9090 {
		t.Fatalf("forwards %+v", f)
	}
	if b := q.BookmarksFor("any"); len(b) != 1 || b[0].Filter != "web" {
		t.Fatalf("bookmarks %+v", b)
	}
}

func TestMigrateLegacyDirs(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("XDG directories (and k9desk installs) only exist on Linux")
	}
	cfg, cache := t.TempDir(), t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("KUBEON_CONFIG_DIR", "")
	_ = os.MkdirAll(filepath.Join(cfg, "k9desk"), 0o700)
	_ = os.WriteFile(filepath.Join(cfg, "k9desk", "settings.json"), []byte(`{"theme":"light"}`), 0o600)
	_ = os.MkdirAll(filepath.Join(cache, "k9desk"), 0o700)
	_ = os.WriteFile(filepath.Join(cache, "k9desk", "k9desk.log"), []byte("x"), 0o600)
	MigrateLegacyDirs()
	if Load().Theme != "light" {
		t.Fatal("settings not migrated")
	}
	if _, err := os.Stat(filepath.Join(cache, "kubeon", "kubeon.log")); err != nil {
		t.Fatal("log not migrated")
	}
}

func TestBrokenSettingsQuarantined(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("KUBEON_CONFIG_DIR", dir)
	path := filepath.Join(dir, "settings.json")
	_ = os.WriteFile(path, []byte(`{"contexts": {"prod": {"readOnly": tru`), 0o600)
	p := Load()
	if p.LoadError == nil {
		t.Fatal("expected a load error")
	}
	if err := p.Save(); err != nil {
		t.Fatal(err)
	}
	m, _ := filepath.Glob(path + ".broken-*")
	if len(m) != 1 {
		t.Fatalf("broken file not kept: %v", m)
	}
	if st, _ := os.Stat(path); runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 { // no unix modes on Windows
		t.Fatalf("mode %v", st.Mode())
	}
}

func TestPortForwardNamesAndPins(t *testing.T) {
	p := &Prefs{Contexts: map[string]ContextPolicy{}}
	f := PortForward{Context: "c", GVR: "apps/v1/deployments", Path: "demo/web", Local: 8080, Remote: 80}

	// naming an unsaved tunnel remembers it, without pinning
	p.SetPortForwardName(f, "  Web \n demo  ")
	got, ok := p.FindPortForward(f)
	if !ok || got.Name != "Web demo" || got.AutoStart {
		t.Fatalf("named: %+v ok=%v", got, ok)
	}
	if p.PinnedForwards("c") != 0 || len(p.SavedForwards("c")) != 1 {
		t.Fatal("a named tunnel must not count as pinned")
	}
	// clearing the name of an unpinned tunnel forgets it
	p.SetPortForwardName(f, "")
	if _, ok := p.FindPortForward(f); ok {
		t.Fatal("unnamed + unpinned entry should be removed")
	}

	// pin, name, unpin: the named tunnel stays (unpinned)
	if !p.TogglePinPortForward(f) || p.PinnedForwards("c") != 1 {
		t.Fatal("pin failed")
	}
	p.SetPortForwardName(f, "Web")
	if p.TogglePinPortForward(f) {
		t.Fatal("second toggle should unpin")
	}
	got, ok = p.FindPortForward(f)
	if !ok || got.AutoStart || got.Name != "Web" {
		t.Fatalf("unpinned named: %+v ok=%v", got, ok)
	}
	// pin again keeps the name; unpin an unnamed pinned one removes it
	if !p.TogglePinPortForward(f) || p.ForwardLabel(f) != "Web" {
		t.Fatal("re-pin lost the name")
	}
	p.SetPortForwardName(f, "")
	p.TogglePinPortForward(f)
	if _, ok := p.FindPortForward(f); ok {
		t.Fatal("unnamed pinned entry should disappear when unpinned")
	}

	// the local port doesn't change a tunnel's identity
	p.SetPortForwardName(f, "A")
	f.Local = 9090
	p.SetPortForwardName(f, "B")
	if len(p.PortForwards) != 1 || p.PortForwards[0].Name != "B" {
		t.Fatalf("entries %+v", p.PortForwards)
	}
}

func TestCleanForwardName(t *testing.T) {
	long := strings.Repeat("é", MaxForwardName+10)
	if got := CleanForwardName(long); len([]rune(got)) != MaxForwardName {
		t.Fatalf("len %d", len([]rune(got)))
	}
	if CleanForwardName(" \t\n ") != "" || CleanForwardName("a   b") != "a b" {
		t.Fatal("whitespace handling")
	}
}

func TestLastNamespace(t *testing.T) {
	t.Setenv("KUBEON_CONFIG_DIR", t.TempDir())
	p := Load()
	if p.SetLastNamespace("c", "") || len(p.Contexts) != 0 {
		t.Fatal("all namespaces on an unknown context must not add an entry")
	}
	if !p.SetLastNamespace("c", "demo") || p.SetLastNamespace("c", "demo") {
		t.Fatal("changed reports")
	}
	p.SetPolicy("c", true, true)
	if err := p.Save(); err != nil {
		t.Fatal(err)
	}
	q := Load()
	if q.LastNamespace("c") != "demo" || !q.ReadOnly("c") || q.LastNamespace("other") != "" {
		t.Fatalf("contexts %+v", q.Contexts)
	}
	if !q.SetLastNamespace("c", "") || q.LastNamespace("c") != "" {
		t.Fatal("back to all namespaces")
	}
}

func TestPortForwardRetarget(t *testing.T) {
	t.Setenv("KUBEON_CONFIG_DIR", t.TempDir())
	p := Load()
	pod := PortForward{Context: "c", GVR: "v1/pods", Path: "demo/web-5d6c76c8dc-x7k2p", Local: 8080, Remote: 8080}

	// a named, unpinned pod tunnel pinned on its deployment: one entry, moved
	p.SetPortForwardName(pod, "Web")
	p.PinPortForwardAs(pod, "apps/v1/deployments", "demo/web", false)
	ss := p.SavedForwards("c")
	if len(ss) != 1 || ss[0].GVR != "apps/v1/deployments" || ss[0].Path != "demo/web" ||
		!ss[0].AutoStart || ss[0].Name != "Web" || ss[0].Local != 8080 || ss[0].Exact {
		t.Fatalf("pinned on workload: %+v", ss)
	}

	// "only this pod" keeps the pod, exact
	other := pod
	other.Path, other.Remote = "demo/db-0", 5432
	p.PinPortForwardAs(other, "v1/pods", "demo/db-0", true)
	got, ok := p.FindPortForward(other)
	if !ok || !got.Exact || !got.AutoStart {
		t.Fatalf("exact pod: %+v ok=%v", got, ok)
	}

	// a legacy entry (pinned on a pod now gone) re-attached to its workload;
	// merged with an existing entry for that workload (name kept)
	p.SavePortForward(PortForward{Context: "c", GVR: "v1/pods", Path: "demo/web-old-abcde", Local: 9000, Remote: 8080, AutoStart: true})
	if !p.ReattachPortForward(PortForward{Context: "c", GVR: "v1/pods", Path: "demo/web-old-abcde", Remote: 8080}, "apps/v1/deployments", "demo/web") {
		t.Fatal("reattach of a saved entry")
	}
	if p.ReattachPortForward(PortForward{Context: "c", GVR: "v1/pods", Path: "demo/nope", Remote: 1}, "apps/v1/deployments", "demo/x") {
		t.Fatal("reattach of an unsaved entry")
	}
	ss = p.SavedForwards("c")
	if len(ss) != 2 {
		t.Fatalf("entries: %+v", ss)
	}
	web, _ := p.FindPortForward(PortForward{Context: "c", GVR: "apps/v1/deployments", Path: "demo/web", Remote: 8080})
	if web.Local != 9000 || web.Name != "Web" || !web.AutoStart {
		t.Fatalf("merged: %+v", web)
	}

	// Exact survives a save/load
	if err := p.Save(); err != nil {
		t.Fatal(err)
	}
	if got, ok := Load().FindPortForward(other); !ok || !got.Exact {
		t.Fatalf("loaded: %+v ok=%v", got, ok)
	}
}

func TestOpenContexts(t *testing.T) {
	t.Setenv("KUBEON_CONFIG_DIR", t.TempDir())
	p := Load()
	if open, _ := p.RestoreContexts([]string{"a"}); open != nil {
		t.Fatalf("nothing saved, got %v", open)
	}
	if !p.SetOpenContexts([]string{"a", "gone", "b"}, "b") || p.SetOpenContexts([]string{"a", "gone", "b"}, "b") {
		t.Fatal("change detection")
	}
	if err := p.Save(); err != nil {
		t.Fatal(err)
	}
	p = Load()
	open, active := p.RestoreContexts([]string{"b", "a"})
	if len(open) != 2 || open[0] != "a" || open[1] != "b" || active != "b" {
		t.Fatalf("restored %v, active %s", open, active)
	}
	if open, active = p.RestoreContexts([]string{"a"}); len(open) != 1 || active != "a" {
		t.Fatalf("active context gone: %v, %s", open, active)
	}
}
