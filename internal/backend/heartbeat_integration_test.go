//go:build dev && integration

package backend

import (
	"context"
	"testing"
	"time"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

func TestPingCluster(t *testing.T) {
	p, err := devCluster(t).Pinger()
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	devCluster(t).WatchConnection(ctx, 100*time.Millisecond, func(err error, _ time.Time) {
		t.Errorf("a live cluster reported a change: %v", err)
	})
}

// Someone without permissions still counts as connected.
func TestPingWithoutPermissions(t *testing.T) {
	cfg, err := devCluster(t).conn.RestConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg = rest.CopyConfig(cfg)
	cfg.Impersonate = rest.ImpersonationConfig{UserName: "nobody"}
	clt, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := (&Pinger{clt: clt}).Ping(context.Background()); err != nil {
		t.Error(err)
	}
}
