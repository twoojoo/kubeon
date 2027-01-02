package backend

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	apiextv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

func TestConnStateTransitions(t *testing.T) {
	var s connState
	fail := errors.New("no answer")
	for i, c := range []struct {
		err     error
		changed bool
		lost    bool
	}{
		{nil, false, false},
		{fail, false, false}, // one miss is not a lost connection
		{nil, false, false},
		{fail, false, false},
		{fail, true, true},
		{fail, false, true}, // told once
		{nil, true, false},
		{fail, false, false},
	} {
		if got := s.next(c.err); got != c.changed || s.lost != c.lost {
			t.Errorf("step %d: changed=%v lost=%v", i, got, s.lost)
		}
	}
}

func TestCRDKeys(t *testing.T) {
	crd := func(name string, st apiextv1.ConditionStatus) apiextv1.CustomResourceDefinition {
		return apiextv1.CustomResourceDefinition{
			ObjectMeta: metav1.ObjectMeta{Name: name},
			Spec:       apiextv1.CustomResourceDefinitionSpec{Versions: []apiextv1.CustomResourceDefinitionVersion{{Name: "v1", Served: true}, {Name: "v0"}}},
			Status:     apiextv1.CustomResourceDefinitionStatus{Conditions: []apiextv1.CustomResourceDefinitionCondition{{Type: apiextv1.Established, Status: st}}},
		}
	}
	got := crdKeys([]apiextv1.CustomResourceDefinition{crd("b.x", apiextv1.ConditionTrue), crd("a.x", apiextv1.ConditionTrue), crd("new.x", apiextv1.ConditionFalse)})
	if !slices.Equal(got, []string{"a.x/v1", "b.x/v1"}) {
		t.Errorf("got %v", got)
	}
}

func TestPing(t *testing.T) {
	code := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(code)
		_, _ = w.Write([]byte("{}"))
	}))
	clt, err := kubernetes.NewForConfig(&rest.Config{Host: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	p := &Pinger{clt: clt}
	for c, alive := range map[int]bool{200: true, 403: true, 401: false, 500: false} {
		code = c
		if err := p.Ping(context.Background()); (err == nil) != alive {
			t.Errorf("%d: %v", c, err)
		}
	}
	srv.Close()
	if p.Ping(context.Background()) == nil {
		t.Error("a closed server answers")
	}
}
