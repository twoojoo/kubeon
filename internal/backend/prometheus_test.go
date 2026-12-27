package backend

import (
	"regexp"
	"strings"
	"testing"

	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestParsePromAddr(t *testing.T) {
	for in, want := range map[string]string{
		"monitoring/prometheus:9090":       "monitoring/prometheus:9090",
		" monitoring/prom-server:http ":    "monitoring/prom-server:http",
		"obs/thanos-query:9090/prometheus": "obs/thanos-query:9090/prometheus",
		"obs/vm:8428/":                     "obs/vm:8428",
	} {
		if p, err := parsePromAddr(in); err != nil || p.String() != want {
			t.Errorf("%q: %v %v", in, p, err)
		}
	}
	for _, in := range []string{"prometheus:9090", "a/b", "http://a/b:1", "a/b:1/../../x", "a/b:1?x", "A/b:1", "a/b/c:1"} {
		if p, err := parsePromAddr(in); err == nil {
			t.Errorf("%q accepted as %v", in, p)
		}
	}
	if CheckPrometheusAddr(" ") != nil || CheckPrometheusAddr("x") == nil {
		t.Error("CheckPrometheusAddr")
	}
}

func TestPromPort(t *testing.T) {
	svc := func(pp ...v1.ServicePort) *v1.Service {
		return &v1.Service{ObjectMeta: metav1.ObjectMeta{Namespace: "m", Name: "p"}, Spec: v1.ServiceSpec{Ports: pp}}
	}
	for _, c := range []struct {
		s    *v1.Service
		want string
	}{
		{svc(v1.ServicePort{Name: "reloader-web", Port: 8080}, v1.ServicePort{Name: "http-web", Port: 9090}), "9090"},
		{svc(v1.ServicePort{Name: "grpc", Port: 10901}, v1.ServicePort{Name: "http", Port: 80}), "80"},
		{svc(v1.ServicePort{Name: "grpc", Port: 10901}), ""},
	} {
		if p, _ := promPort(c.s); p.port != c.want {
			t.Errorf("port %q, want %q", p.port, c.want)
		}
	}
}

func TestParsePromResponse(t *testing.T) {
	ss, err := parsePromResponse([]byte(`{"status":"success","data":{"resultType":"matrix","result":[{"metric":{},"values":[[1700000000,"0.5"],[1700000015.5,"NaN"],[1700000030,"2"]]}]}}`))
	if err != nil || len(ss) != 1 || len(ss[0]) != 2 || ss[0][1].V != 2 || ss[0][0].T.Unix() != 1700000000 {
		t.Errorf("%v %v", ss, err)
	}
	if ss, err := parsePromResponse([]byte(`{"status":"success","data":{"result":[{"value":[1,"7"]}]}}`)); err != nil || ss[0][0].V != 7 {
		t.Errorf("vector: %v %v", ss, err)
	}
	if _, err := parsePromResponse([]byte(`{"status":"error","error":"bad query"}`)); err == nil || err.Error() != "bad query" {
		t.Error(err)
	}
	for _, s := range []string{`<html>`, `{}`, `{"status":"success","data":{"result":[{"values":[["x"]]}]}}`} {
		if _, err := parsePromResponse([]byte(s)); err == nil {
			t.Errorf("%s accepted", s)
		}
	}
}

// Pods of a workload are found by name, without those of its neighbours.
func TestUsageMatchers(t *testing.T) {
	podRx := regexp.MustCompile(`pod=~"(.*)"`)
	for _, c := range []struct {
		gvr     string
		yes, no []string
	}{
		{"v1/pods", []string{"web"}, []string{"web-1", "xweb"}},
		{"apps/v1/deployments", []string{"web-7bc5bcfcd6-b9njj"}, []string{"web-api-b9njj", "web-api-7bc5bcfcd6-b9njj", "web-0", "web"}},
		{"apps/v1/statefulsets", []string{"web-0", "web-12"}, []string{"web-api-0", "web-b9njj"}},
		{"apps/v1/daemonsets", []string{"web-b9njj"}, []string{"web-7bc5bcfcd6-b9njj", "web-0"}},
	} {
		mm, ok := usageMatchers(c.gvr, "demo/web")
		if !ok || len(mm) != 1 || !strings.HasPrefix(mm[0], `namespace="demo",`) {
			t.Fatalf("%s: %q", c.gvr, mm)
		}
		rx := regexp.MustCompile("^(?:" + podRx.FindStringSubmatch(mm[0])[1] + ")$") // anchored, as Prometheus does
		for _, p := range c.yes {
			if !rx.MatchString(p) {
				t.Errorf("%s misses %s", c.gvr, p)
			}
		}
		for _, p := range c.no {
			if rx.MatchString(p) {
				t.Errorf("%s takes %s", c.gvr, p)
			}
		}
	}
	if mm, _ := usageMatchers("v1/pods", "demo/a.b"); !strings.Contains(mm[0], `"a\\.b"`) {
		t.Errorf("dots are not quoted: %s", mm[0])
	}
	if HasUsageHistory("v1/configmaps") || !HasUsageHistory("v1/nodes") {
		t.Error("HasUsageHistory")
	}
}

func TestMetricUnits(t *testing.T) {
	for _, c := range []struct {
		u    MetricUnit
		v    float64
		want string
	}{{UnitCores, 0.25, "250m"}, {UnitCores, 0.0002, "<1m"}, {UnitCores, 0, "0m"}, {UnitBytes, 1536 << 20, "1.5 GiB"}, {UnitBytesPerSec, 2048, "2 KiB/s"}} {
		if got := c.u.Format(c.v); got != c.want {
			t.Errorf("%v: %q, want %q", c.v, got, c.want)
		}
	}
}

// A server found by itself is searched again after it fails; one set by the
// user stays.
func TestPrometheusForget(t *testing.T) {
	a, b := promService{ns: "m", name: "a", port: "80"}, promService{ns: "m", name: "b", port: "80"}
	st := promState{found: &b}
	if st.forget(a); st.found == nil {
		t.Error("forgot the server found meanwhile")
	}
	if st.forget(b); st.found != nil {
		t.Error("the failed server is still used")
	}
}
