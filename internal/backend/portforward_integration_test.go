//go:build integration && dev

package backend

import (
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/twoojoo/kubeon/third_party/k9s/client"
)

func kubectl(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command("../../scripts/dev-cluster.sh", append([]string{"kubectl"}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("kubectl %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// settleWeb waits until demo/web is back to 3 ready pods and none is
// terminating (other tests count its pods).
func settleWeb(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Minute)
	for time.Now().Before(deadline) {
		out := kubectl(t, "-n", "demo", "get", "pods", "-l", "app=web", "-o",
			`jsonpath={range .items[*]}{.metadata.deletionTimestamp}|{.status.containerStatuses[*].ready}{"\n"}{end}`)
		lines := strings.Split(strings.TrimSpace(out), "\n")
		ok := len(lines) == 3
		for _, l := range lines {
			ok = ok && strings.HasPrefix(l, "|") && !strings.Contains(l, "false")
		}
		if ok {
			return
		}
		time.Sleep(2 * time.Second)
	}
	t.Log("demo/web did not settle")
}

func get(port int) (string, error) {
	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/", port))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return string(b), err
}

// waitMoved waits until tunnel id serves from a pod other than old.
func waitMoved(t *testing.T, c *Cluster, id, old string) *PortForward {
	t.Helper()
	start := time.Now()
	for time.Since(start) < 2*time.Minute {
		for _, f := range c.PortForwards() {
			if f.ID == id && f.State == ForwardActive && f.Pod != old {
				body, err := get(f.Local)
				if err == nil && strings.Contains(body, "kubeon-ok") {
					t.Logf("moved %s → %s after %s", old, f.Pod, time.Since(start).Round(100*time.Millisecond))
					return f
				}
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
	t.Fatalf("tunnel %s did not move off %s: %+v", id, old, c.PortForwards())
	return nil
}

func TestForwardTargets(t *testing.T) {
	c := devCluster(t)
	settleWeb(t)
	pod, err := c.workloadPod(ForwardTarget{GVR: dpGVR, Path: "demo/web"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if w, ok := c.ForwardOwner(pod); !ok || w != (ForwardTarget{GVR: dpGVR, Path: "demo/web"}) {
		t.Fatalf("owner of %s: %+v %v", pod, w, ok)
	}
	if svcs := c.ForwardServices(pod); !slices.Contains(svcs, "demo/web") {
		t.Fatalf("services of %s: %v", pod, svcs)
	}
	if _, ok := c.ForwardOwner("demo/no-such-pod"); ok {
		t.Fatal("owner of a missing pod")
	}

	// a pod name from an older rollout: its ReplicaSet may be gone, the
	// deployment is found from the name
	_, name := client.Namespaced(pod)
	gone := "demo/" + name[:strings.LastIndex(name, "-")] + "-gone0"
	if w, ok := c.legacyOwner(gone); !ok || w.GVR != dpGVR || w.Path != "demo/web" {
		t.Fatalf("legacy owner of %s: %+v %v", gone, w, ok)
	}
	if w, ok := c.legacyOwner("demo/web-0123456789-gone0"); !ok || w.Path != "demo/web" {
		t.Fatalf("legacy owner without replicaset: %+v %v", w, ok)
	}
	if _, ok := c.legacyOwner("demo/nothing-here-abcde"); ok {
		t.Fatal("legacy owner of an unknown name")
	}

	// opening a tunnel on the gone pod lands on the deployment (Moved)
	pf, err := c.PortForwardTo(ForwardTarget{GVR: podGVR, Path: gone}, 0, 8080)
	if err != nil {
		t.Fatal(err)
	}
	defer c.StopPortForward(pf.ID)
	if !pf.Moved || pf.GVR != dpGVR || pf.Target != "demo/web" {
		t.Fatalf("legacy tunnel: %+v", pf)
	}
	if body, err := get(pf.Local); err != nil || !strings.Contains(body, "kubeon-ok") {
		t.Fatalf("legacy tunnel http: %q %v", body, err)
	}
	// …but never when the user asked for that pod only
	if _, err := c.PortForwardTo(ForwardTarget{GVR: podGVR, Path: gone, Exact: true}, 0, 8080); err == nil {
		t.Fatal("exact tunnel on a missing pod opened")
	}
}

func TestForwardFollowsReplacedPods(t *testing.T) {
	c := devCluster(t)
	settleWeb(t)
	t.Cleanup(func() { settleWeb(t) })

	var mx sync.Mutex
	var states []string
	c.OnForwardChange(func(f PortForward) {
		mx.Lock()
		states = append(states, f.State)
		mx.Unlock()
	})

	// a tunnel on the deployment and one on a pod (moved via its workload)
	dep, err := c.PortForward(dpGVR, "demo/web", 0, 8080)
	if err != nil {
		t.Fatal(err)
	}
	defer c.StopPortForward(dep.ID)
	other, err := c.workloadPod(ForwardTarget{GVR: dpGVR, Path: "demo/web"}, dep.Pod)
	if err != nil {
		t.Fatal(err)
	}
	pod, err := c.PortForwardTo(ForwardTarget{GVR: podGVR, Path: other}, 0, 8080)
	if err != nil {
		t.Fatal(err)
	}
	defer c.StopPortForward(pod.ID)

	_, n1 := client.Namespaced(dep.Pod)
	_, n2 := client.Namespaced(pod.Pod)
	kubectl(t, "-n", "demo", "delete", "pod", n1, n2, "--wait=false")

	d := waitMoved(t, c, dep.ID, dep.Pod)
	p := waitMoved(t, c, pod.ID, pod.Pod)
	if d.Local != dep.Local || p.Local != pod.Local {
		t.Fatalf("local ports changed: %d→%d, %d→%d", dep.Local, d.Local, pod.Local, p.Local)
	}
	if p.GVR != podGVR || p.Target != other {
		t.Fatalf("a moved pod tunnel keeps its target: %+v", p)
	}
	mx.Lock()
	defer mx.Unlock()
	if !slices.Contains(states, ForwardReconnecting) || !slices.Contains(states, ForwardActive) {
		t.Fatalf("state events: %v", states)
	}
}

func TestForwardExactWaitsForItsPod(t *testing.T) {
	c := devCluster(t)
	settleWeb(t)
	t.Cleanup(func() { settleWeb(t) })
	old := forwardRetryFor
	forwardRetryFor = 3 * time.Second
	t.Cleanup(func() { forwardRetryFor = old })

	lost := make(chan PortForward, 4)
	c.OnForwardChange(func(f PortForward) {
		if f.State == ForwardLost {
			lost <- f
		}
	})
	target, err := c.workloadPod(ForwardTarget{GVR: dpGVR, Path: "demo/web"}, "")
	if err != nil {
		t.Fatal(err)
	}
	pf, err := c.PortForwardTo(ForwardTarget{GVR: podGVR, Path: target, Exact: true}, 0, 8080)
	if err != nil {
		t.Fatal(err)
	}
	defer c.StopPortForward(pf.ID)
	_, name := client.Namespaced(target)
	kubectl(t, "-n", "demo", "delete", "pod", name, "--wait=false")

	// terminating with no other pod allowed: it stays until the pod exits,
	// then gives up (the pod never comes back under that name)
	time.Sleep(3 * time.Second)
	if fs := c.PortForwards(); len(fs) != 1 || fs[0].Pod != target {
		t.Fatalf("exact tunnel moved early: %+v", fs)
	}
	select {
	case f := <-lost:
		if f.ID != pf.ID || f.Err == "" {
			t.Fatalf("lost event: %+v", f)
		}
	case <-time.After(90 * time.Second):
		t.Fatalf("exact tunnel not given up: %+v", c.PortForwards())
	}
	if len(c.PortForwards()) != 0 {
		t.Fatal("lost tunnel still listed")
	}
}
