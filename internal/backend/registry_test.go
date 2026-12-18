package backend

import (
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/twoojoo/kubeon/third_party/k9s/client"
	"github.com/twoojoo/kubeon/third_party/k9s/dao"
	"github.com/twoojoo/kubeon/third_party/k9s/watch"
)

func fakeCluster(gvr string, res *metav1.APIResource) *Cluster {
	conn := client.NewTestAPIClient()
	c := &Cluster{conn: conn, factory: watch.NewFactory(conn)}
	m := dao.NewMeta()
	m.RegisterMeta(gvr, res)
	dao.SetMeta(c.factory, m)
	return c
}

// Two open clusters never see each other's kinds.
func TestRegistriesAreSeparate(t *testing.T) {
	a := fakeCluster("example.com/v1/widgets", &metav1.APIResource{Name: "widgets", Kind: "Widget", Namespaced: true, Verbs: []string{"delete"}})
	b := fakeCluster("example.com/v1/gadgets", &metav1.APIResource{Name: "gadgets", Kind: "Gadget"})
	if _, ok := a.LookupAlias("widgets"); !ok {
		t.Error("a does not know its own kind")
	}
	if _, ok := b.LookupAlias("widgets"); ok {
		t.Error("b knows a kind of a")
	}
	if !a.CanVerb("example.com/v1/widgets", "delete") || b.CanVerb("example.com/v1/widgets", "delete") {
		t.Error("verbs leak between clusters")
	}
	if b.IsNamespaced("example.com/v1/gadgets") || !a.IsNamespaced("example.com/v1/widgets") {
		t.Error("wrong scope")
	}
	b.Close()
	if _, ok := a.LookupAlias("widgets"); !ok {
		t.Error("closing b dropped a's kinds")
	}
	if _, ok := b.LookupAlias("gadgets"); ok {
		t.Error("a closed cluster keeps its registry")
	}
}

// Every connection has its own metrics handle (and so its own cache).
func TestMetricsHandlePerConnection(t *testing.T) {
	a, b := client.NewTestAPIClient(), client.NewTestAPIClient()
	ma, mb := client.DialMetrics(a), client.DialMetrics(b)
	if ma == mb || ma.Connection != client.Connection(a) || mb.Connection != client.Connection(b) {
		t.Fatal("metrics handle shared between connections")
	}
	if client.DialMetrics(a) != ma {
		t.Fatal("handle (and its cache) not reused")
	}
	client.DropMetrics(a)
	if client.DialMetrics(a) == ma {
		t.Fatal("dropped handle still used")
	}
	client.DropMetrics(a)
	client.DropMetrics(b)
}
