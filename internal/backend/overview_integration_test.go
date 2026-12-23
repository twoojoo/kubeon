//go:build dev && integration

package backend

import (
	"path/filepath"
	"testing"

	"k8s.io/client-go/tools/clientcmd"
)

// A user without permissions sees which lists failed, not zeros.
func TestOverviewWithoutPermissions(t *testing.T) {
	devCluster(t) // checks that the kind cluster is there
	cfg, err := clientcmd.LoadFromFile(filepath.Join("..", "..", ".dev", "kubeconfig"))
	if err != nil {
		t.Fatal(err)
	}
	const kctx = "kind-kubeon-dev"
	cfg.AuthInfos[cfg.Contexts[kctx].AuthInfo].Impersonate = "nobody"
	kc := filepath.Join(t.TempDir(), "kubeconfig")
	if err := clientcmd.WriteToFile(*cfg, kc); err != nil {
		t.Fatal(err)
	}
	c, err := Connect(kc, kctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	o := c.Overview("demo")
	for _, what := range []string{"nodes", "namespaces", "pods", "deployments", "events"} {
		if o.Errors[what] == nil {
			t.Errorf("no error for %s: %d nodes, %d pods", what, o.Nodes, o.Pods)
		}
	}
	if _, err := c.SecretData("demo/none"); err == nil {
		t.Error("reading a secret must fail")
	}
}
