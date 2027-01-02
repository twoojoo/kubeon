package backend

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"k8s.io/cli-runtime/pkg/genericclioptions"

	"github.com/twoojoo/kubeon/third_party/k9s/client"
)

// An access review that times out (slow credential plugin, dead connection)
// must not count as a denial once the server answers again; real denials are
// still cached.
func TestFailedAccessReviewIsNotADenial(t *testing.T) {
	var hang, deny atomic.Bool
	var reviews atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/version":
			fmt.Fprint(w, `{"major":"1","minor":"34","gitVersion":"v1.34.0"}`)
		case r.URL.Path == "/api":
			fmt.Fprint(w, `{"kind":"APIVersions","versions":["v1"]}`)
		case r.URL.Path == "/apis":
			fmt.Fprint(w, `{"kind":"APIGroupList","apiVersion":"v1","groups":[{"name":"metrics.k8s.io","versions":[{"groupVersion":"metrics.k8s.io/v1beta1","version":"v1beta1"}]}]}`)
		case r.URL.Path == "/api/v1/namespaces":
			fmt.Fprint(w, `{"kind":"NamespaceList","apiVersion":"v1","items":[{"metadata":{"name":"demo"}}]}`)
		case strings.HasSuffix(r.URL.Path, "/selfsubjectaccessreviews"):
			reviews.Add(1)
			if hang.Load() {
				time.Sleep(time.Second)
			}
			w.WriteHeader(http.StatusCreated)
			fmt.Fprintf(w, `{"kind":"SelfSubjectAccessReview","apiVersion":"authorization.k8s.io/v1","status":{"allowed":%t}}`, !deny.Load())
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	t.Setenv("KUBECACHEDIR", dir)
	kc := filepath.Join(dir, "config")
	if err := os.WriteFile(kc, fmt.Appendf(nil, `apiVersion: v1
kind: Config
clusters: [{name: c, cluster: {server: %q}}]
contexts: [{name: c, context: {cluster: c, user: u}}]
users: [{name: u, user: {}}]
current-context: c
`, srv.URL), 0o600); err != nil {
		t.Fatal(err)
	}
	flags := genericclioptions.NewConfigFlags(true)
	timeout := "300ms"
	flags.KubeConfig, flags.Timeout = &kc, &timeout
	conn, err := client.InitConnection(client.NewConfig(flags), slog.Default())
	if err != nil {
		t.Fatal(err)
	}

	pods := client.NewGVR("v1/pods")
	hang.Store(true)
	if ok, err := conn.CanI("", pods, "", client.ListAccess); ok || err == nil {
		t.Fatalf("review in time: ok=%v err=%v", ok, err)
	}
	if _, err := conn.ValidNamespaceNames(); err == nil {
		t.Fatal("namespaces listed without a review")
	}
	hang.Store(false)
	if ok, err := conn.CanI("", pods, "", client.ListAccess); !ok || err != nil {
		t.Errorf("still denied after the server is back: ok=%v err=%v", ok, err)
	}
	if nn, err := conn.ValidNamespaceNames(); err != nil || len(nn) != 1 {
		t.Errorf("namespaces after the server is back: %v, %v", nn, err)
	}

	deny.Store(true)
	secrets := client.NewGVR("v1/secrets")
	before := reviews.Load()
	for range 2 {
		if ok, _ := conn.CanI("", secrets, "", client.ListAccess); ok {
			t.Error("denied access allowed")
		}
	}
	if n := reviews.Load() - before; n != 1 {
		t.Errorf("denial asked %d times, want 1 (cached)", n)
	}
}
