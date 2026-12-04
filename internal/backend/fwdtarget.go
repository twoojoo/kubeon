package backend

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	v1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/twoojoo/kubeon/third_party/k9s/client"
)

// ForwardTarget is what a tunnel points at: a pod, or a workload or service
// whose pod is chosen on every (re)connection.
type ForwardTarget struct {
	GVR, Path string
	// Exact keeps a pod tunnel on that pod: it is never moved to another
	// pod of the same workload (e.g. one StatefulSet replica).
	Exact bool
}

const (
	podGVR = "v1/pods"
	svcGVR = "v1/services"
	dpGVR  = "apps/v1/deployments"
	rsGVR  = "apps/v1/replicasets"
	stsGVR = "apps/v1/statefulsets"
	dsGVR  = "apps/v1/daemonsets"
	jobGVR = "batch/v1/jobs"
)

var errNoSelector = errors.New("no pod selector")

func (c *Cluster) getPod(path string) (*v1.Pod, error) {
	u, err := c.getU(podGVR, path)
	if err != nil {
		return nil, err
	}
	var p v1.Pod
	if err := toTyped(u, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

func (c *Cluster) exists(gvr, path string) bool {
	_, err := c.getU(gvr, path)
	return err == nil
}

// podUsable: a pod a tunnel can be (re)opened on.
func podUsable(p *v1.Pod) bool {
	return p.DeletionTimestamp == nil && p.Status.Phase == v1.PodRunning
}

func podReady(p *v1.Pod) bool {
	for _, c := range p.Status.Conditions {
		if c.Type == v1.PodReady {
			return c.Status == v1.ConditionTrue
		}
	}
	return false
}

// ForwardOwner returns the workload that manages pod (Deployment through its
// ReplicaSet, StatefulSet, DaemonSet, Job), if it is one a tunnel can follow.
func (c *Cluster) ForwardOwner(pod string) (ForwardTarget, bool) {
	p, err := c.getPod(pod)
	if err != nil {
		return ForwardTarget{}, false
	}
	return c.ownerOf(p.Namespace, metav1.GetControllerOf(p))
}

func (c *Cluster) ownerOf(ns string, ref *metav1.OwnerReference) (ForwardTarget, bool) {
	if ref == nil {
		return ForwardTarget{}, false
	}
	path := nsPath(ns, ref.Name)
	switch ref.Kind {
	case "ReplicaSet":
		u, err := c.getU(rsGVR, path)
		if err != nil {
			return ForwardTarget{}, false
		}
		if dp := metav1.GetControllerOf(u); dp != nil && dp.Kind == "Deployment" {
			return ForwardTarget{GVR: dpGVR, Path: nsPath(ns, dp.Name)}, true
		}
		return ForwardTarget{GVR: rsGVR, Path: path}, true
	case "StatefulSet":
		return ForwardTarget{GVR: stsGVR, Path: path}, true
	case "DaemonSet":
		return ForwardTarget{GVR: dsGVR, Path: path}, true
	case "Job":
		return ForwardTarget{GVR: jobGVR, Path: path}, true
	}
	return ForwardTarget{}, false
}

// ForwardServices lists the services (ns/name) whose selector matches pod.
func (c *Cluster) ForwardServices(pod string) []string {
	p, err := c.getPod(pod)
	if err != nil {
		return nil
	}
	oo, err := c.factory.List(client.NewGVR(svcGVR), p.Namespace, true, labels.Everything())
	if err != nil {
		return nil
	}
	var out []string
	for _, o := range oo {
		u, ok := o.(*unstructured.Unstructured)
		if !ok {
			continue
		}
		sel, _, _ := unstructured.NestedStringMap(u.Object, "spec", "selector")
		if len(sel) > 0 && labels.SelectorFromSet(sel).Matches(labels.Set(p.Labels)) {
			out = append(out, nsPath(u.GetNamespace(), u.GetName()))
		}
	}
	sort.Strings(out)
	return out
}

// legacyOwner guesses the workload of a pod that no longer exists from its
// name (tunnels saved on a pod before they followed workloads):
// web-5d6c76c8dc-x7k2p → ReplicaSet web-5d6c76c8dc → its Deployment (or
// Deployment web), db-0 → StatefulSet db, agent-x7k2p → DaemonSet agent.
func (c *Cluster) legacyOwner(pod string) (ForwardTarget, bool) {
	ns, name := client.Namespaced(pod)
	parts := strings.Split(name, "-")
	n := len(parts)
	if n < 2 {
		return ForwardTarget{}, false
	}
	base := strings.Join(parts[:n-1], "-")
	if _, err := strconv.Atoi(parts[n-1]); err == nil && c.exists(stsGVR, nsPath(ns, base)) {
		return ForwardTarget{GVR: stsGVR, Path: nsPath(ns, base)}, true
	}
	if t, ok := c.ownerOf(ns, &metav1.OwnerReference{Kind: "ReplicaSet", Name: base}); ok {
		return t, true
	}
	if n >= 3 {
		if dp := strings.Join(parts[:n-2], "-"); c.exists(dpGVR, nsPath(ns, dp)) {
			return ForwardTarget{GVR: dpGVR, Path: nsPath(ns, dp)}, true
		}
	}
	for _, g := range []string{dsGVR, dpGVR, jobGVR} {
		if c.exists(g, nsPath(ns, base)) {
			return ForwardTarget{GVR: g, Path: nsPath(ns, base)}, true
		}
	}
	return ForwardTarget{}, false
}

// selectorOf returns the namespace and pod selector of a workload or service.
func (c *Cluster) selectorOf(t ForwardTarget) (string, labels.Selector, error) {
	switch t.GVR {
	case svcGVR, dpGVR, rsGVR, stsGVR, dsGVR, jobGVR:
	default:
		return "", nil, errNoSelector
	}
	u, err := c.getU(t.GVR, t.Path)
	if err != nil {
		return "", nil, err
	}
	if t.GVR == svcGVR {
		m, _, _ := unstructured.NestedStringMap(u.Object, "spec", "selector")
		if len(m) == 0 {
			return "", nil, fmt.Errorf("service %s has no selector", t.Path)
		}
		return u.GetNamespace(), labels.SelectorFromSet(m), nil
	}
	raw, ok, _ := unstructured.NestedMap(u.Object, "spec", "selector")
	if !ok {
		return "", nil, errNoSelector
	}
	var ls metav1.LabelSelector
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(raw, &ls); err != nil {
		return "", nil, err
	}
	sel, err := metav1.LabelSelectorAsSelector(&ls)
	if err != nil {
		return "", nil, err
	}
	if sel.Empty() {
		return "", nil, errNoSelector
	}
	return u.GetNamespace(), sel, nil
}

// workloadPod picks the pod a tunnel on a workload or service uses: running
// and not terminating, ready first, newest first (during a rollout the old
// pods are the ones going away). avoid skips the pod being replaced.
func (c *Cluster) workloadPod(t ForwardTarget, avoid string) (string, error) {
	ns, sel, err := c.selectorOf(t)
	if errors.Is(err, errNoSelector) {
		return c.PodFor(t.GVR, t.Path)
	}
	if err != nil {
		return "", err
	}
	oo, err := c.factory.List(client.PodGVR, ns, true, sel)
	if err != nil {
		return "", err
	}
	var pods []*v1.Pod
	for _, o := range oo {
		u, ok := o.(*unstructured.Unstructured)
		if !ok {
			continue
		}
		var p v1.Pod
		if toTyped(u, &p) != nil || !podUsable(&p) || nsPath(p.Namespace, p.Name) == avoid {
			continue
		}
		pods = append(pods, &p)
	}
	if len(pods) == 0 {
		return "", fmt.Errorf("no running pod for %s %s", singularKind(t.GVR), t.Path)
	}
	sort.SliceStable(pods, func(i, j int) bool {
		a, b := pods[i], pods[j]
		if ra, rb := podReady(a), podReady(b); ra != rb {
			return ra
		}
		if !a.CreationTimestamp.Equal(&b.CreationTimestamp) {
			return b.CreationTimestamp.Before(&a.CreationTimestamp)
		}
		return a.Name < b.Name
	})
	return nsPath(pods[0].Namespace, pods[0].Name), nil
}

func singularKind(gvr string) string {
	i := strings.LastIndex(gvr, "/")
	return strings.TrimSuffix(gvr[i+1:], "s")
}

// resolveForward returns the pod to open a tunnel on. A pod target whose pod
// is gone falls back to its workload: moved is that workload when it was
// guessed from the pod name (the saved tunnel should be re-attached to it).
func (c *Cluster) resolveForward(t ForwardTarget, avoid string) (pod string, moved *ForwardTarget, err error) {
	if t.GVR != podGVR {
		pod, err = c.workloadPod(t, avoid)
		return pod, nil, err
	}
	p, err := c.getPod(t.Path)
	switch {
	case err == nil && podUsable(p) && t.Path != avoid:
		return t.Path, nil, nil
	case t.Exact && err != nil:
		return "", nil, err
	case t.Exact:
		return "", nil, fmt.Errorf("pod %s is not running", t.Path)
	case err == nil: // terminating or not running: use a pod of its workload
		if w, ok := c.ownerOf(p.Namespace, metav1.GetControllerOf(p)); ok {
			pod, err = c.workloadPod(w, avoid)
			return pod, nil, err
		}
		return "", nil, fmt.Errorf("pod %s is not running", t.Path)
	case apierrors.IsNotFound(err) || strings.Contains(err.Error(), "not found"):
		if w, ok := c.legacyOwner(t.Path); ok {
			pod, err = c.workloadPod(w, avoid)
			return pod, &w, err
		}
		return "", nil, fmt.Errorf("pod %s no longer exists", t.Path)
	}
	return "", nil, err
}
