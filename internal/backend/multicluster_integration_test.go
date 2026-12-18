//go:build integration && dev

package backend

import (
	"slices"
	"testing"
	"time"

	"github.com/twoojoo/kubeon/third_party/k9s/client"
)

const ctxB = "kind-kubeon-dev-b"

// Two clusters open at once: kinds, rows and lifetimes stay apart.
func TestTwoClusters(t *testing.T) {
	a := devCluster(t)
	names, _, err := Contexts(a.Kubeconfig)
	if err != nil || !slices.Contains(names, ctxB) {
		t.Skip("second dev cluster not running: make dev-up-b")
	}
	b, err := Connect(a.Kubeconfig, ctxB)
	if err != nil {
		t.Fatal(err)
	}
	closed := false
	defer func() {
		if !closed {
			b.Close()
		}
	}()
	const gadgets = "only-b.kubeon.dev/v1/gadgets"
	if _, ok := b.LookupAlias("gadgets"); !ok || b.IsNamespaced(gadgets) {
		t.Error("b misses its own CRD")
	}
	if _, ok := a.LookupAlias("gadgets"); ok {
		t.Error("b's CRD shows up in a")
	}
	if client.DialMetrics(a.conn).Connection == client.DialMetrics(b.conn).Connection {
		t.Error("metrics of both clusters come from one connection")
	}
	count := func(c *Cluster) int {
		ch := make(chan int, 64)
		w := c.Watch("v1/pods", "demo", func(s *Snapshot) {
			n := 0
			for _, r := range s.Rows {
				if len(r.ID) > 9 && r.ID[:9] == "demo/web-" {
					n++
				}
			}
			if !s.Loading && n > 0 {
				select {
				case ch <- n:
				default:
				}
			}
		})
		defer w.Close()
		select {
		case n := <-ch:
			return n
		case <-time.After(20 * time.Second):
			t.Fatalf("no pods on %s", c.Context)
			return 0
		}
	}
	if na, nb := count(a), count(b); nb != 1 || na < 2 {
		t.Errorf("web pods: a=%d b=%d, want a>=2 b=1", na, nb)
	}

	// a tunnel can't outlive (or be opened after) its cluster
	b.Close()
	closed = true
	if _, err := b.PortForward("v1/services", "demo/web", 0, 8080); err == nil {
		t.Error("tunnel opened on a closed cluster")
	}
	if n := len(b.PortForwards()); n != 0 {
		t.Errorf("%d tunnels left on a closed cluster", n)
	}
	if n := count(a); n < 2 {
		t.Errorf("closing b broke a: %d pods", n)
	}
}
