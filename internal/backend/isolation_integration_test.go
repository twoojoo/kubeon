//go:build integration && dev

package backend

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"helm.sh/helm/v3/pkg/chart"
	"helm.sh/helm/v3/pkg/release"
	"helm.sh/helm/v3/pkg/storage"
	"helm.sh/helm/v3/pkg/storage/driver"
	appsv1 "k8s.io/api/apps/v1"
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

// pinnedCluster connects to the first dev cluster through a private copy of
// the kubeconfig, then makes the same context name point to the second one
// (as a tool rewriting the file would do).
func pinnedCluster(t *testing.T) (a, b *Cluster) {
	t.Helper()
	dev := devCluster(t)
	cfg, err := clientcmd.LoadFromFile(dev.Kubeconfig)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Contexts[ctxB] == nil {
		t.Skip("second dev cluster not running: make dev-up-b")
	}
	kc := filepath.Join(t.TempDir(), "kubeconfig")
	if err := clientcmd.WriteToFile(*cfg, kc); err != nil {
		t.Fatal(err)
	}
	if a, err = Connect(kc, dev.Context); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	if b, err = Connect(dev.Kubeconfig, ctxB); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	cfg.Contexts[dev.Context] = cfg.Contexts[ctxB]
	if err := clientcmd.WriteToFile(*cfg, kc); err != nil {
		t.Fatal(err)
	}
	return a, b
}

// An open cluster stays the one it was opened on, whatever happens to the
// kubeconfig: every path that builds its own client is checked.
func TestClusterPinnedToItsServer(t *testing.T) {
	a, b := pinnedCluster(t)
	host := func(c *Cluster) string {
		d, err := c.conn.Dial()
		if err != nil {
			t.Fatal(err)
		}
		return d.CoreV1().RESTClient().Get().URL().Host
	}
	want, other := host(a), host(b)
	if want == other {
		t.Fatal("the two dev clusters share an address")
	}
	// exec, scale, port-forward
	cfg, err := a.conn.RestConfig()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(cfg.Host, want) {
		t.Errorf("exec/scale/tunnels go to %s, want %s", cfg.Host, want)
	}
	// describe and generic tables
	if cfg, err = a.cfg.Flags().ToRESTConfig(); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(cfg.Host, want) {
		t.Errorf("describe goes to %s, want %s", cfg.Host, want)
	}
	// replicas are read through the same client that scales
	na, err := a.Replicas("apps/v1/deployments", "demo/web")
	if err != nil {
		t.Fatal(err)
	}
	if nb, _ := b.Replicas("apps/v1/deployments", "demo/web"); na == nb {
		t.Errorf("a reads %d replicas, the same as b", na)
	}
}

// Same names on both clusters, and a kubeconfig that now points a's context
// to b: every kind of write made on a must reach a only.
func TestWritesStayOnTheirCluster(t *testing.T) {
	a, b := pinnedCluster(t)
	const ns, name, dp = "demo", "kubeon-isolation", "apps/v1/deployments"
	path := ns + "/" + name
	ctx := context.Background()
	cs := map[*Cluster]kubernetes.Interface{}
	for _, c := range []*Cluster{a, b} {
		// addressed on its own, not through the code under test
		file := c.Kubeconfig
		kctx := c.Context
		if c == a {
			file = devCluster(t).Kubeconfig
		}
		rc, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(
			&clientcmd.ClientConfigLoadingRules{ExplicitPath: file},
			&clientcmd.ConfigOverrides{CurrentContext: kctx}).ClientConfig()
		if err != nil {
			t.Fatal(err)
		}
		k, err := kubernetes.NewForConfig(rc)
		if err != nil {
			t.Fatal(err)
		}
		cs[c] = k
		store := storage.Init(driver.NewSecrets(k.CoreV1().Secrets(ns)))
		clean := func() {
			_ = k.AppsV1().Deployments(ns).Delete(ctx, name, metav1.DeleteOptions{})
			_ = k.CoreV1().ConfigMaps(ns).Delete(ctx, name, metav1.DeleteOptions{})
			_, _ = store.Delete(name, 1)
			_, _ = store.Delete(name, 2)
			_, _ = store.Delete(name, 3)
		}
		clean() // left by an interrupted run
		t.Cleanup(clean)
		zero := int32(0)
		l := map[string]string{"app": name}
		if _, err := k.AppsV1().Deployments(ns).Create(ctx, &appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{Name: name},
			Spec: appsv1.DeploymentSpec{Replicas: &zero, Selector: &metav1.LabelSelector{MatchLabels: l},
				Template: v1.PodTemplateSpec{ObjectMeta: metav1.ObjectMeta{Labels: l},
					Spec: v1.PodSpec{Containers: []v1.Container{{Name: "c", Image: "busybox:1.36", Command: []string{"sleep", "3600"}}}}}},
		}, metav1.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
		if _, err := k.CoreV1().ConfigMaps(ns).Create(ctx, &v1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: name},
			Data: map[string]string{"k": "old"}}, metav1.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
		for rev, st := range map[int]release.Status{1: release.StatusSuperseded, 2: release.StatusDeployed} {
			if err := store.Create(&release.Release{Name: name, Namespace: ns, Version: rev, Info: &release.Info{Status: st},
				Chart: &chart.Chart{Metadata: &chart.Metadata{Name: name, Version: "0.1.0", APIVersion: "v2"}}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	// state is what the writes below change, read directly from each server
	state := func(c *Cluster) string {
		d, err := cs[c].AppsV1().Deployments(ns).Get(ctx, name, metav1.GetOptions{})
		deploy := "deleted"
		if err == nil {
			_, restarted := d.Spec.Template.Annotations["kubectl.kubernetes.io/restartedAt"]
			deploy = fmt.Sprintf("replicas=%d restarted=%v", *d.Spec.Replicas, restarted)
		}
		cm, err := cs[c].CoreV1().ConfigMaps(ns).Get(ctx, name, metav1.GetOptions{})
		conf := "deleted"
		if err == nil {
			conf = cm.Data["k"]
		}
		ss, err := cs[c].CoreV1().Secrets(ns).List(ctx, metav1.ListOptions{LabelSelector: "owner=helm,name=" + name})
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("%s cm=%s helm=%d", deploy, conf, len(ss.Items))
	}
	initial := state(b)
	manifest := "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: " + name + ", namespace: " + ns + "}\ndata: {k: new}\n"
	for _, w := range []struct {
		what string
		run  func() error
		want string
	}{
		{"scale", func() error { return a.Scale(dp, path, 1) }, "replicas=1 restarted=false cm=old helm=2"},
		{"restart", func() error { return a.Restart(dp, path) }, "replicas=1 restarted=true cm=old helm=2"},
		{"apply", func() error { return a.Apply("v1/configmaps", manifest) }, "replicas=1 restarted=true cm=new helm=2"},
		{"rollback", func() error { return a.HelmRollback(path, "1") }, "replicas=1 restarted=true cm=new helm=3"},
		{"uninstall", func() error { return a.HelmUninstall(path) }, "replicas=1 restarted=true cm=new helm=0"},
		{"delete cm", func() error { return a.Delete("v1/configmaps", path, false) }, "replicas=1 restarted=true cm=deleted helm=0"},
		{"delete", func() error { return a.Delete(dp, path, false) }, "deleted cm=deleted helm=0"},
	} {
		if err := w.run(); err != nil {
			t.Errorf("%s: %v", w.what, err)
		}
		got := ""
		for range 40 {
			if got = state(a); got == w.want {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if got != w.want {
			t.Errorf("%s: a is %q, want %q", w.what, got, w.want)
		}
		if s := state(b); s != initial {
			t.Fatalf("%s on a changed b: %q, was %q", w.what, s, initial)
		}
	}

	// a shell and a tunnel opened on a answer from a
	pod, err := a.PodFor(dp, "demo/web")
	if err != nil {
		t.Fatal(err)
	}
	var mx sync.Mutex
	var out strings.Builder
	done := make(chan error, 1)
	if _, err := a.Exec(pod, "web", []string{"cat", "/etc/hostname"}, TermSize{80, 24}, writerFunc(func(p []byte) (int, error) {
		mx.Lock()
		defer mx.Unlock()
		return out.Write(p)
	}), func(err error) { done <- err }); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		mx.Lock()
		if err != nil || !strings.Contains(pod, strings.TrimSpace(out.String())) || out.Len() == 0 {
			t.Errorf("shell on %s: %q %v", pod, out.String(), err)
		}
		mx.Unlock()
	case <-time.After(20 * time.Second):
		t.Error("shell on a timed out")
	}
	pf, err := a.PortForward("v1/services", "demo/web", 0, 8080)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/", pf.Local))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if body, _ := io.ReadAll(resp.Body); strings.Contains(string(body), "cluster-b") {
		t.Error("the tunnel of a answers from b")
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

// Without a context name the current one is resolved once: "kubectl config
// use-context" must not move an open cluster.
func TestCurrentContextPinned(t *testing.T) {
	dev := devCluster(t)
	cfg, err := clientcmd.LoadFromFile(dev.Kubeconfig)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Contexts[ctxB] == nil {
		t.Skip("second dev cluster not running: make dev-up-b")
	}
	kc := filepath.Join(t.TempDir(), "kubeconfig")
	if err := clientcmd.WriteToFile(*cfg, kc); err != nil {
		t.Fatal(err)
	}
	c, err := Connect(kc, "")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	before, _ := c.conn.RestConfig()
	cfg.CurrentContext = ctxB
	if err := clientcmd.WriteToFile(*cfg, kc); err != nil {
		t.Fatal(err)
	}
	after, err := c.conn.RestConfig()
	if err != nil {
		t.Fatal(err)
	}
	if c.Context != dev.Context || before.Host != after.Host {
		t.Errorf("context %s moved from %s to %s", c.Context, before.Host, after.Host)
	}
	_ = os.Remove(kc)
	if after, err = c.conn.RestConfig(); err != nil || before.Host != after.Host {
		t.Errorf("kubeconfig removed: %v", err)
	}
}

// Trees of two clusters drawn at the same time never mix.
func TestXRayTwoClusters(t *testing.T) {
	a, b := pinnedCluster(t)
	names := func(c *Cluster) ([]string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		n, err := c.XRayOnce(ctx, "apps/v1/deployments", "demo")
		if err != nil {
			return nil, err
		}
		var out []string
		var walk func(*XNode)
		walk = func(x *XNode) {
			out = append(out, x.ID)
			for _, k := range x.Children {
				walk(k)
			}
		}
		walk(n)
		return out, nil
	}
	has := func(ids []string) bool {
		return slices.ContainsFunc(ids, func(s string) bool { return strings.Contains(s, "jsonlog") }) // only on a
	}
	var wg sync.WaitGroup
	var mx sync.Mutex
	mixed, runs, errs := 0, 0, 0
	run := func(c *Cluster, want bool) {
		defer wg.Done()
		for range 60 {
			ids, err := names(c)
			mx.Lock()
			runs++
			if err != nil {
				errs++
			} else if has(ids) != want {
				mixed++
			}
			mx.Unlock()
		}
	}
	wg.Add(4)
	go run(a, true)
	go run(b, false)
	go run(a, true)
	go run(b, false)
	wg.Wait()
	if mixed > 0 || errs > 0 {
		t.Errorf("%d of %d trees show the other cluster, %d errors", mixed, runs, errs)
	}
}
