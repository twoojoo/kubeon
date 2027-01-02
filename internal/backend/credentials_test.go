//go:build !windows

package backend

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
)

func pluginConfig(t *testing.T, host, script string) *rest.Config {
	t.Helper()
	p := filepath.Join(t.TempDir(), "plugin")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+script), 0o700); err != nil {
		t.Fatal(err)
	}
	return &rest.Config{
		Host:            host,
		Timeout:         300 * time.Millisecond,
		TLSClientConfig: rest.TLSClientConfig{Insecure: true},
		ExecProvider: &clientcmdapi.ExecConfig{
			Command:         p,
			APIVersion:      "client.authentication.k8s.io/v1",
			InteractiveMode: clientcmdapi.NeverExecInteractiveMode,
		},
	}
}

// A plugin slower than the request timeout (password prompt) doesn't fail the
// requests, and the clients use the credentials it returned.
func TestSlowCredentialPlugin(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `{}`)
	}))
	defer srv.Close()
	const slow = `sleep 1
echo '{"apiVersion":"client.authentication.k8s.io/v1","kind":"ExecCredential","status":{"token":"tok"}}'
`
	for _, first := range []bool{false, true} {
		cfg := pluginConfig(t, srv.URL, slow)
		clt, err := kubernetes.NewForConfig(cfg)
		if err != nil {
			t.Fatal(err)
		}
		p := &Pinger{clt: clt}
		if first {
			p.cfg = cfg
		}
		if err := p.Ping(context.Background()); (err == nil) != first {
			t.Errorf("credentials first=%t: %v", first, err)
		}
	}
}

func TestFailedCredentialPlugin(t *testing.T) {
	err := authenticate(pluginConfig(t, "https://unused.invalid", "exit 1\n"))
	if err == nil || !strings.Contains(err.Error(), "exit code 1") {
		t.Errorf("got %v", err)
	}
	if err := authenticate(&rest.Config{}); err != nil {
		t.Errorf("no plugin: %v", err)
	}
}
