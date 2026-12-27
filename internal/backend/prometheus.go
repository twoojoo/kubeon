package backend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// Usage history from the Prometheus of the cluster, read through the service
// proxy of the API server: no tunnel, the credentials of the kubeconfig, and
// GET requests only. Needs "get" on services/proxy.

// ErrNoPrometheus: none was found, and none is set for the context.
var ErrNoPrometheus = errors.New("no Prometheus found in this cluster")

// promService is a Prometheus-compatible server behind a service.
type promService struct {
	ns, name, port string
	path           string // prefix of the API, "" or "/prometheus"
}

func (p promService) String() string { return p.ns + "/" + p.name + ":" + p.port + p.path }

var promAddrRx = regexp.MustCompile(`^([a-z0-9](?:[-a-z0-9]*[a-z0-9])?)/([a-z0-9](?:[-a-z0-9]*[a-z0-9])?):([a-z0-9](?:[-a-z0-9]*[a-z0-9])?)((?:/[-_A-Za-z0-9]+)*)/?$`)

func parsePromAddr(s string) (promService, error) {
	m := promAddrRx.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return promService{}, fmt.Errorf("%q is not namespace/service:port", s)
	}
	return promService{ns: m[1], name: m[2], port: m[3], path: m[4]}, nil
}

// CheckPrometheusAddr validates an address typed by the user ("" = automatic).
func CheckPrometheusAddr(s string) error {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	_, err := parsePromAddr(s)
	return err
}

// promState remembers which server answers for the cluster.
type promState struct {
	mx     sync.Mutex
	addr   string // set by the user, "" = automatic
	found  *promService
	err    error
	nextAt time.Time // when a failed search may run again
}

// promRetry is how long a failed search is remembered.
const promRetry = time.Minute

// SetPrometheus sets the address (namespace/service:port[/path]) of the
// Prometheus to read; "" finds it from the labels of the services.
func (c *Cluster) SetPrometheus(addr string) {
	c.prom.mx.Lock()
	defer c.prom.mx.Unlock()
	if addr = strings.TrimSpace(addr); addr != c.prom.addr {
		c.prom.addr = addr
		c.prom.found, c.prom.err, c.prom.nextAt = nil, nil, time.Time{}
	}
}

// forget makes the next read search again: the server found has failed, it may
// have been replaced.
func (st *promState) forget(p promService) {
	st.mx.Lock()
	defer st.mx.Unlock()
	if st.found != nil && *st.found == p {
		st.found = nil
	}
}

func (c *Cluster) prometheus(ctx context.Context, cs kubernetes.Interface) (promService, error) {
	st := &c.prom
	st.mx.Lock()
	addr, found, err, wait := st.addr, st.found, st.err, time.Now().Before(st.nextAt)
	st.mx.Unlock()
	switch {
	case addr != "":
		return parsePromAddr(addr)
	case found != nil:
		return *found, nil
	case err != nil && wait:
		return promService{}, err
	}
	p, err := findPrometheus(ctx, cs)
	if ctx.Err() != nil {
		return promService{}, ctx.Err()
	}
	st.mx.Lock()
	defer st.mx.Unlock()
	if st.addr != addr { // set meanwhile
		return p, err
	}
	if err != nil {
		st.err, st.nextAt = err, time.Now().Add(promRetry)
		return p, err
	}
	st.found, st.err = &p, nil
	return p, nil
}

// promSelectors are the labels of the usual installations: the community
// charts, the operator, plain manifests, VictoriaMetrics and Thanos.
var promSelectors = []string{
	"app.kubernetes.io/name in (prometheus,vmsingle,victoria-metrics-single,thanos-query)",
	"operated-prometheus=true",
	"app in (prometheus,kube-prometheus-stack-prometheus,prometheus-server)",
}

// findPrometheus returns the first server that has container metrics.
func findPrometheus(ctx context.Context, cs kubernetes.Interface) (promService, error) {
	var cand []promService
	for _, sel := range promSelectors {
		l, err := cs.CoreV1().Services("").List(ctx, metav1.ListOptions{LabelSelector: sel})
		if err != nil {
			return promService{}, fmt.Errorf("%w: can't list the services: %w", ErrNoPrometheus, err)
		}
		for i := range l.Items {
			if p, ok := promPort(&l.Items[i]); ok && !slices.Contains(cand, p) {
				cand = append(cand, p)
			}
		}
	}
	var last error
	for _, p := range cand[:min(len(cand), 6)] {
		ss, err := p.query(ctx, cs, "query", url.Values{"query": {"count(container_cpu_usage_seconds_total)"}})
		if err != nil {
			last = err
			continue
		}
		if len(ss) > 0 {
			return p, nil
		}
		last = fmt.Errorf("%s has no container metrics", p)
	}
	if last != nil {
		return promService{}, fmt.Errorf("%w: %w", ErrNoPrometheus, last)
	}
	return promService{}, ErrNoPrometheus
}

// promPort picks the port of the HTTP API of a service.
func promPort(s *v1.Service) (promService, bool) {
	for _, ok := range []func(p v1.ServicePort) bool{
		func(p v1.ServicePort) bool { return slices.Contains([]string{"web", "http-web", "http-query"}, p.Name) },
		func(p v1.ServicePort) bool { return p.Port == 9090 || p.Port == 8428 || p.Port == 8429 },
		func(p v1.ServicePort) bool { return p.Name == "http" || p.Port == 80 },
	} {
		for _, p := range s.Spec.Ports {
			if ok(p) {
				return promService{ns: s.Namespace, name: s.Name, port: strconv.Itoa(int(p.Port))}, true
			}
		}
	}
	return promService{}, false
}

// MetricPoint is a sample.
type MetricPoint struct {
	T time.Time
	V float64
}

// MetricUnit tells how to write the values of a chart.
type MetricUnit int

const (
	UnitCores MetricUnit = iota
	UnitBytes
	UnitBytesPerSec
)

// Format writes a value of the unit.
func (u MetricUnit) Format(v float64) string {
	switch u {
	case UnitCores:
		if v > 0 && v < 0.001 {
			return "<1m"
		}
		return HumanMilli(int64(math.Round(v * 1000)))
	case UnitBytesPerSec:
		return HumanBytes(int64(math.Round(v))) + "/s"
	}
	return HumanBytes(int64(math.Round(v)))
}

// MetricSeries is a line of a chart; Points are ordered, missing samples are
// left out.
type MetricSeries struct {
	Name   string
	Points []MetricPoint
}

// MetricChart is one measure over time.
type MetricChart struct {
	Title  string
	Unit   MetricUnit
	Series []MetricSeries
}

// MetricHistory is the usage of an object, or of the cluster.
type MetricHistory struct {
	Source     string // namespace/service:port that answered
	Start, End time.Time
	Step       time.Duration
	Charts     []MetricChart
}

// Empty reports whether no series has samples.
func (h *MetricHistory) Empty() bool {
	for _, c := range h.Charts {
		for _, s := range c.Series {
			if len(s.Points) > 0 {
				return false
			}
		}
	}
	return true
}

// HasUsageHistory reports whether UsageHistory knows the kind.
func HasUsageHistory(gvr string) bool {
	_, ok := usageMatchers(gvr, "ns/name")
	return ok
}

// generated suffixes use this alphabet (k8s.io/apimachinery/pkg/util/rand)
const randChars = "[bcdfghjklmnpqrstvwxz2456789]"

// usageMatchers returns the label matchers of the containers of an object,
// alternatives in order of preference. Pods of a workload are matched by name:
// those already replaced are part of its history.
func usageMatchers(gvr, path string) ([]string, bool) {
	ns, name, namespaced := strings.Cut(path, "/")
	if gvr == "v1/nodes" {
		var out []string
		for _, l := range []string{"node", "instance", "kubernetes_io_hostname"} {
			out = append(out, `id="/",`+l+`=`+strconv.Quote(path))
		}
		return out, true
	}
	if !namespaced {
		return nil, false
	}
	rx := regexp.QuoteMeta(name)
	switch gvr {
	case "v1/pods":
	case "apps/v1/deployments":
		rx += "-" + randChars + "{1,10}-" + randChars + "{5}"
	case "apps/v1/statefulsets":
		rx += "-[0-9]+"
	case "apps/v1/daemonsets", "apps/v1/replicasets", "batch/v1/jobs":
		rx += "-" + randChars + "{5}"
	default:
		return nil, false
	}
	return []string{`namespace=` + strconv.Quote(ns) + `,pod=~` + strconv.Quote(rx)}, true
}

// usageQueries returns the charts of an object ("" and "" for the cluster),
// with one query per series.
func usageQueries(gvr, path, window string) ([]MetricChart, [][]string, error) {
	mm := []string{`id="/"`}
	whole := gvr == "" || gvr == "v1/nodes" // the root cgroup of the nodes
	if gvr != "" {
		var ok bool
		if mm, ok = usageMatchers(gvr, path); !ok {
			return nil, nil, fmt.Errorf("no usage history for %s", gvr)
		}
	}
	// the first alternative with data wins
	or := func(f func(m string) string, extra ...string) string {
		var qq []string
		for _, m := range mm {
			for _, x := range extra {
				qq = append(qq, f(m+x))
			}
		}
		return strings.Join(qq, " or ")
	}
	containers, network := []string{""}, []string{`,interface!~"lo|veth.*|cali.*|cni.*|cilium.*|lxc.*|docker.*|br-.*|flannel.*"`}
	if !whole {
		// some runtimes only report the pod as a whole (no container label)
		containers, network = []string{`,container!="",container!="POD"`, `,container=""`}, []string{""}
	}
	rate := func(metric string) func(string) string {
		return func(m string) string { return "sum(rate(" + metric + "{" + m + "}[" + window + "]))" }
	}
	charts := []MetricChart{
		{Title: "CPU", Unit: UnitCores, Series: []MetricSeries{{Name: "Usage"}}},
		{Title: "Memory", Unit: UnitBytes, Series: []MetricSeries{{Name: "Working set"}}},
		{Title: "Network", Unit: UnitBytesPerSec, Series: []MetricSeries{{Name: "In"}, {Name: "Out"}}},
	}
	return charts, [][]string{
		{or(rate("container_cpu_usage_seconds_total"), containers...)},
		{or(func(m string) string { return "sum(container_memory_working_set_bytes{" + m + "})" }, containers...)},
		{or(rate("container_network_receive_bytes_total"), network...), or(rate("container_network_transmit_bytes_total"), network...)},
	}, nil
}

// metricSamples is about how many samples a chart has.
const metricSamples = 120

// UsageHistory reads the CPU, memory and network of an object over the last
// span; gvr "" is the whole cluster.
func (c *Cluster) UsageHistory(ctx context.Context, gvr, path string, span time.Duration) (*MetricHistory, error) {
	cs, err := c.conn.Dial()
	if err != nil {
		return nil, err
	}
	p, err := c.prometheus(ctx, cs)
	if err != nil {
		return nil, err
	}
	step := max(span/metricSamples, 15*time.Second).Truncate(time.Second)
	end := time.Now().Truncate(step) // same samples on every refresh
	h := MetricHistory{Source: p.String(), Start: end.Add(-span), End: end, Step: step}
	window := strconv.Itoa(int(max(step, 5*time.Minute).Seconds())) + "s"
	charts, queries, err := usageQueries(gvr, path, window)
	if err != nil {
		return nil, err
	}
	var (
		wg   sync.WaitGroup
		mx   sync.Mutex
		fail error
	)
	for i := range charts {
		for j := range charts[i].Series {
			wg.Add(1)
			go func() {
				defer wg.Done()
				ss, err := p.query(ctx, cs, "query_range", url.Values{
					"query": {queries[i][j]},
					"start": {strconv.FormatInt(h.Start.Unix(), 10)},
					"end":   {strconv.FormatInt(h.End.Unix(), 10)},
					"step":  {strconv.Itoa(int(step.Seconds()))},
				})
				mx.Lock()
				defer mx.Unlock()
				if err != nil {
					fail = err
				} else if len(ss) > 0 {
					charts[i].Series[j].Points = ss[0]
				}
			}()
		}
	}
	wg.Wait()
	if fail != nil {
		if ctx.Err() == nil {
			c.prom.forget(p)
		}
		return nil, fail
	}
	h.Charts = charts
	return &h, nil
}

// query calls the HTTP API and returns the samples of each series.
func (p promService) query(ctx context.Context, cs kubernetes.Interface, call string, params url.Values) ([][]MetricPoint, error) {
	flat := map[string]string{}
	for k := range params {
		flat[k] = params.Get(k)
	}
	b, err := cs.CoreV1().Services(p.ns).ProxyGet("", p.name, p.port, p.path+"/api/v1/"+call, flat).DoRaw(ctx)
	if err != nil && len(b) == 0 {
		return nil, fmt.Errorf("prometheus %s: %w", p, err)
	}
	out, perr := parsePromResponse(b)
	if perr != nil {
		if err != nil { // not an answer of Prometheus: the proxy failed
			perr = err
		}
		return nil, fmt.Errorf("prometheus %s: %w", p, perr)
	}
	return out, nil
}

func parsePromResponse(b []byte) ([][]MetricPoint, error) {
	var r struct {
		Status, Error string
		Data          struct {
			Result []struct {
				Value  *promSample
				Values []promSample
			}
		}
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, errors.New("the answer is not of the Prometheus API")
	}
	if r.Status != "success" {
		if r.Error == "" {
			return nil, errors.New("the answer is not of the Prometheus API")
		}
		return nil, errors.New(r.Error)
	}
	var out [][]MetricPoint
	for _, s := range r.Data.Result {
		if s.Value != nil {
			s.Values = append(s.Values, *s.Value)
		}
		var pp []MetricPoint
		for _, v := range s.Values {
			if !math.IsNaN(v.V) && !math.IsInf(v.V, 0) {
				pp = append(pp, MetricPoint(v))
			}
		}
		out = append(out, pp)
	}
	return out, nil
}

// promSample is [ <unix time>, "<value>" ].
type promSample MetricPoint

func (s *promSample) UnmarshalJSON(b []byte) error {
	var t float64
	var v string
	if err := json.Unmarshal(b, &[]any{&t, &v}); err != nil {
		return err
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return err
	}
	s.T, s.V = time.UnixMilli(int64(t*1000)), f
	return nil
}
