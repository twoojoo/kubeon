package backend

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"sync"
	"time"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/client-go/tools/portforward"
	"k8s.io/client-go/transport/spdy"

	"github.com/twoojoo/kubeon/third_party/k9s/client"
)

// Tunnel states.
const (
	ForwardActive       = "active"
	ForwardReconnecting = "reconnecting"
	ForwardLost         = "lost" // given up: only in OnForwardChange events
)

// How long a tunnel whose pod went away keeps trying to reconnect (a rollout
// brings the new pods up meanwhile), and how often its pod is checked.
var (
	forwardRetryFor = 5 * time.Minute
	forwardCheck    = 2 * time.Second
)

// PortForward is a snapshot of a local → pod tunnel.
type PortForward struct {
	ID     string
	GVR    string // target resource (pod, service, deployment…)
	Target string // target path (ns/name)
	Exact  bool   // pod tunnel never moved to another pod
	Pod    string // pod currently forwarded to
	Local  int
	Remote int
	State  string // ForwardActive, ForwardReconnecting
	Err    string // why the last reconnection attempt failed
	// Moved is set by PortForwardTo when a pod target no longer existed and
	// the tunnel was opened on the workload guessed from its name (GVR and
	// Target are that workload).
	Moved bool
}

func (p *PortForward) String() string {
	return fmt.Sprintf("localhost:%d → %s:%d", p.Local, p.Pod, p.Remote)
}

// tunnel is a live forward: its snapshot (guarded by forwards.mx), where
// reconnections look for a pod, and the channel that ends it for good.
type tunnel struct {
	PortForward
	via  ForwardTarget
	stop chan struct{}
}

type forwards struct {
	mx     sync.Mutex
	m      map[string]*tunnel
	seq    int
	notify func(PortForward)
	closed bool // the cluster was closed: no more tunnels
}

// add registers a tunnel; false when the cluster was closed while it opened.
func (f *forwards) add(t *tunnel) bool {
	f.mx.Lock()
	defer f.mx.Unlock()
	if f.closed {
		return false
	}
	if f.m == nil {
		f.m = map[string]*tunnel{}
	}
	f.seq++
	t.ID = fmt.Sprintf("pf%d", f.seq)
	f.m[t.ID] = t
	return true
}

func (f *forwards) remove(id string) *tunnel {
	f.mx.Lock()
	defer f.mx.Unlock()
	t := f.m[id]
	delete(f.m, id)
	return t
}

// update changes a tunnel under the lock and reports the new snapshot.
func (f *forwards) update(t *tunnel, change func(*PortForward)) {
	f.mx.Lock()
	change(&t.PortForward)
	snap, notify := t.PortForward, f.notify
	f.mx.Unlock()
	if notify != nil {
		notify(snap)
	}
}

// OnForwardChange sets a callback run (on a background goroutine) when a
// tunnel changes state: reconnecting, active again, or lost for good.
func (c *Cluster) OnForwardChange(f func(PortForward)) {
	c.pf.mx.Lock()
	c.pf.notify = f
	c.pf.mx.Unlock()
}

// PortForwards lists active forwards (snapshots).
func (c *Cluster) PortForwards() []*PortForward {
	c.pf.mx.Lock()
	defer c.pf.mx.Unlock()
	out := make([]*PortForward, 0, len(c.pf.m))
	for _, t := range c.pf.m {
		snap := t.PortForward
		out = append(out, &snap)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Local < out[j].Local })
	return out
}

// StopPortForward stops a forward by id.
func (c *Cluster) StopPortForward(id string) {
	if t := c.pf.remove(id); t != nil {
		close(t.stop)
	}
}

func (c *Cluster) stopAllForwards() {
	c.pf.mx.Lock()
	c.pf.closed = true
	c.pf.mx.Unlock()
	for _, p := range c.PortForwards() {
		c.StopPortForward(p.ID)
	}
}

// ContainerPorts returns declared container ports of a pod-backed resource.
func (c *Cluster) ContainerPorts(gvr, path string) ([]int, error) {
	pod, err := c.PodFor(gvr, path)
	if err != nil {
		return nil, err
	}
	o, err := c.factory.Get(client.PodGVR, pod, true, labels.Everything())
	if err != nil {
		return nil, err
	}
	u, ok := o.(*unstructured.Unstructured)
	if !ok {
		return nil, fmt.Errorf("unexpected %T", o)
	}
	var out []int
	cc, _, _ := unstructured.NestedSlice(u.Object, "spec", "containers")
	for _, co := range cc {
		m, _ := co.(map[string]any)
		pp, _, _ := unstructured.NestedSlice(m, "ports")
		for _, p := range pp {
			pm, _ := p.(map[string]any)
			if n, ok, _ := unstructured.NestedInt64(pm, "containerPort"); ok {
				out = append(out, int(n))
			}
		}
	}
	return out, nil
}

// PortForward opens localhost:local → pod(remote) on a pod, workload or
// service. local=0 picks a free port.
func (c *Cluster) PortForward(gvr, path string, local, remote int) (*PortForward, error) {
	return c.PortForwardTo(ForwardTarget{GVR: gvr, Path: path}, local, remote)
}

// PortForwardTo opens a tunnel on t. When its pod goes away the tunnel is
// re-opened on the same local port, on another pod of t (a pod target uses
// the workload that managed it), until StopPortForward.
func (c *Cluster) PortForwardTo(t ForwardTarget, local, remote int) (*PortForward, error) {
	pod, moved, err := c.resolveForward(t, "")
	if err != nil {
		return nil, err
	}
	if moved != nil {
		t = *moved
	}
	s, lp, err := c.dialForward(pod, local, remote)
	if err != nil {
		return nil, err
	}
	tn := &tunnel{
		PortForward: PortForward{GVR: t.GVR, Target: t.Path, Exact: t.Exact, Pod: pod,
			Local: lp, Remote: remote, State: ForwardActive, Moved: moved != nil},
		via:  c.reconnectVia(t, pod),
		stop: make(chan struct{}),
	}
	if !c.pf.add(tn) {
		s.close()
		return nil, errors.New("the cluster was closed")
	}
	go c.keepForward(tn, s)
	c.pf.mx.Lock()
	snap := tn.PortForward
	c.pf.mx.Unlock()
	return &snap, nil
}

// RetargetForward points the open tunnel id at t (its saved entry was
// re-attached): it keeps its pod and local port until it has to reconnect.
func (c *Cluster) RetargetForward(id string, t ForwardTarget) error {
	c.pf.mx.Lock()
	tn := c.pf.m[id]
	var pod string
	if tn != nil {
		pod = tn.Pod
	}
	c.pf.mx.Unlock()
	if tn == nil {
		return fmt.Errorf("port-forward %s is not open", id)
	}
	via := c.reconnectVia(t, pod)
	c.pf.update(tn, func(p *PortForward) {
		p.GVR, p.Target, p.Exact = t.GVR, t.Path, t.Exact
	})
	c.pf.mx.Lock()
	tn.via = via
	c.pf.mx.Unlock()
	return nil
}

// reconnectVia is where a tunnel on t finds its next pod: t itself, or for a
// pod that may be moved, the workload that manages it.
func (c *Cluster) reconnectVia(t ForwardTarget, pod string) ForwardTarget {
	if t.GVR != podGVR || t.Exact {
		return t
	}
	if w, ok := c.ForwardOwner(pod); ok {
		return w
	}
	return t
}

// session is one port-forward connection to one pod.
type session struct {
	stop chan struct{}
	errc chan error
	once sync.Once
}

func (s *session) close() { s.once.Do(func() { close(s.stop) }) }

// dialForward connects localhost:local to pod:remote; it returns the bound
// local port.
func (c *Cluster) dialForward(pod string, local, remote int) (*session, int, error) {
	ns, name := client.Namespaced(pod)
	cfg, err := c.conn.RestConfig()
	if err != nil {
		return nil, 0, err
	}
	cs, err := c.conn.Dial()
	if err != nil {
		return nil, 0, err
	}
	req := cs.CoreV1().RESTClient().Post().Resource("pods").Namespace(ns).Name(name).SubResource("portforward")
	tr, upgrader, err := spdy.RoundTripperFor(cfg)
	if err != nil {
		return nil, 0, err
	}
	dialer := spdy.NewDialer(upgrader, &http.Client{Transport: tr}, http.MethodPost, req.URL())

	s := &session{stop: make(chan struct{}), errc: make(chan error, 1)}
	ready := make(chan struct{})
	fw, err := portforward.NewOnAddresses(dialer, []string{"127.0.0.1"},
		[]string{fmt.Sprintf("%d:%d", local, remote)}, s.stop, ready, io.Discard, io.Discard)
	if err != nil {
		return nil, 0, err
	}
	go func() { s.errc <- fw.ForwardPorts() }()
	select {
	case err := <-s.errc:
		if err == nil {
			err = errors.New("port-forward closed")
		}
		return nil, 0, err
	case <-ready:
	}
	ports, err := fw.GetPorts()
	if err != nil || len(ports) == 0 {
		s.close()
		<-s.errc
		return nil, 0, fmt.Errorf("port-forward: %v", err)
	}
	return s, int(ports[0].Local), nil
}

// keepForward runs a tunnel until it is stopped: when its pod goes away
// (connection lost, or the pod terminating while another can take over) it
// reconnects on the same local port.
func (c *Cluster) keepForward(tn *tunnel, s *session) {
	tick := time.NewTicker(forwardCheck)
	defer tick.Stop()
	for {
		ended := false
		for !ended {
			select {
			case <-tn.stop:
				s.close()
				<-s.errc
				return
			case <-s.errc:
				ended = true
			case <-tick.C:
				if c.shouldMove(tn) {
					s.close()
					<-s.errc
					ended = true
				}
			}
		}
		if s = c.reconnect(tn); s == nil {
			return
		}
	}
}

// shouldMove reports whether a tunnel should leave its pod now: the pod is
// gone, or terminating and another pod can take over (a terminating pod
// usually still serves until it exits: without a replacement, keep it).
func (c *Cluster) shouldMove(tn *tunnel) bool {
	c.pf.mx.Lock()
	pod, exact, via := tn.Pod, tn.Exact, tn.via
	c.pf.mx.Unlock()
	p, err := c.getPod(pod)
	if err == nil && p.DeletionTimestamp == nil {
		return false
	}
	if err != nil {
		return true
	}
	if exact {
		return false
	}
	_, _, err = c.resolveForward(via, pod)
	return err == nil
}

// reconnect re-opens a tunnel on its local port; nil once stopped or given up.
func (c *Cluster) reconnect(tn *tunnel) *session {
	c.pf.update(tn, func(p *PortForward) { p.State = ForwardReconnecting })
	deadline := time.Now().Add(forwardRetryFor)
	wait := 300 * time.Millisecond
	for {
		select {
		case <-tn.stop:
			return nil
		case <-time.After(wait):
		}
		c.pf.mx.Lock()
		via, local, remote := tn.via, tn.Local, tn.Remote
		c.pf.mx.Unlock()
		pod, _, err := c.resolveForward(via, "")
		var s *session
		if err == nil {
			s, _, err = c.dialForward(pod, local, remote)
		}
		if err == nil {
			select {
			case <-tn.stop: // stopped while dialing
				s.close()
				<-s.errc
				return nil
			default:
			}
			c.pf.update(tn, func(p *PortForward) { p.Pod, p.State, p.Err = pod, ForwardActive, "" })
			return s
		}
		if time.Now().After(deadline) {
			if c.pf.remove(tn.ID) != nil {
				c.pf.update(tn, func(p *PortForward) { p.State, p.Err = ForwardLost, err.Error() })
			}
			return nil
		}
		if msg := err.Error(); msg != tn.errSnapshot(&c.pf) {
			c.pf.update(tn, func(p *PortForward) { p.Err = msg })
		}
		wait = min(2*wait, 3*time.Second)
	}
}

func (t *tunnel) errSnapshot(f *forwards) string {
	f.mx.Lock()
	defer f.mx.Unlock()
	return t.Err
}
