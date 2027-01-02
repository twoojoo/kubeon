package backend

import (
	"fmt"
	"net/http"

	"k8s.io/client-go/rest"
)

// authenticate runs the credential plugin of the kubeconfig (exec), if there
// is one and its last answer expired. client-go runs it inside the first
// request that needs it, against the timeout of that request: a plugin that
// waits for a password or a browser login would make it fail. Done before,
// the plugin takes the time it needs; its answer is shared by every client
// made from the same kubeconfig. Nothing is sent to the API server.
func authenticate(cfg *rest.Config) error {
	if cfg == nil || cfg.ExecProvider == nil {
		return nil
	}
	tc, err := cfg.TransportConfig()
	if err != nil {
		return err
	}
	if tc.WrapTransport == nil { // a token or certificate takes precedence
		return nil
	}
	req, err := http.NewRequest(http.MethodGet, "https://credentials.invalid/", http.NoBody)
	if err != nil {
		return err
	}
	res, err := tc.WrapTransport(noNetwork{}).RoundTrip(req)
	if err != nil {
		return fmt.Errorf("credential plugin: %w", err)
	}
	return res.Body.Close()
}

// noNetwork answers every request without sending it.
type noNetwork struct{}

func (noNetwork) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody, Request: r}, nil
}
