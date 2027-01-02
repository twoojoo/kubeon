package backend

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	apiextv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"

	"github.com/twoojoo/kubeon/third_party/k9s/client"
)

const (
	pingTimeout = 5 * time.Second
	pingMisses  = 2 // failures in a row before the connection counts as lost
)

// Pinger checks that the API server of a cluster still answers. The informer
// caches can't tell: they go on serving the last objects they saw.
type Pinger struct {
	clt kubernetes.Interface
	cfg *rest.Config // for the credential plugin; nil: none
}

// Pinger returns a pinger with a connection of its own.
func (c *Cluster) Pinger() (*Pinger, error) {
	cfg, err := c.conn.RestConfig()
	if err != nil {
		return nil, err
	}
	cfg = rest.CopyConfig(cfg)
	cfg.Timeout = pingTimeout
	clt, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}
	return &Pinger{clt, cfg}, nil
}

// Ping asks for the server version. Any answer counts, a refusal included,
// except rejected credentials: nothing works with those.
// Expired credentials are renewed first, however long the plugin takes.
func (p *Pinger) Ping(ctx context.Context) error {
	if err := authenticate(p.cfg); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()
	_, err := p.clt.Discovery().RESTClient().Get().AbsPath("/version").DoRaw(ctx)
	var st apierrors.APIStatus
	switch {
	case err == nil:
		return nil
	case apierrors.IsUnauthorized(err):
		return fmt.Errorf("credentials rejected: %w", err)
	case errors.As(err, &st) && st.Status().Code >= 400 && st.Status().Code < 500:
		return nil
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return fmt.Errorf("no answer in %s", pingTimeout)
	}
	return err
}

// connState turns ping results into transitions.
type connState struct {
	misses int
	lost   bool
}

// next reports whether the connection was just lost or restored.
func (s *connState) next(err error) (changed bool) {
	was := s.lost
	if err == nil {
		s.misses, s.lost = 0, false
	} else if s.misses++; s.misses >= pingMisses {
		s.lost = true
	}
	return s.lost != was
}

// WatchConnection pings the API server every interval and calls emit when
// the connection is lost (with the reason and the time of the last answer)
// and when it is back (nil). Blocks until ctx is done.
func (c *Cluster) WatchConnection(ctx context.Context, interval time.Duration, emit func(err error, last time.Time)) {
	p, err := c.Pinger()
	if err != nil {
		return
	}
	var st connState
	last := time.Now()
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		err := p.Ping(ctx)
		if ctx.Err() != nil {
			return
		}
		if st.next(err) {
			emit(err, last)
		}
		if err == nil {
			last = time.Now()
		}
	}
}

// WatchResources reloads the resource registry when custom resource
// definitions come, go or change, then calls emit. Blocks until ctx is done.
func (c *Cluster) WatchResources(ctx context.Context, interval time.Duration, emit func()) {
	var prev []string
	seeded := false
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		// no permission to list them: nothing to follow
		if crds, err := listTypedErr[apiextv1.CustomResourceDefinition](c, client.CrdGVR, client.ClusterScope); err == nil {
			cur := crdKeys(crds)
			switch {
			case !seeded:
				prev, seeded = cur, true
			case !slices.Equal(prev, cur) && c.RefreshResources() == nil:
				prev = cur
				if ctx.Err() == nil {
					emit()
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// crdKeys lists the served versions of the established definitions.
func crdKeys(crds []apiextv1.CustomResourceDefinition) []string {
	var out []string
	for _, d := range crds {
		established := slices.ContainsFunc(d.Status.Conditions, func(c apiextv1.CustomResourceDefinitionCondition) bool {
			return c.Type == apiextv1.Established && c.Status == apiextv1.ConditionTrue
		})
		if !established { // the server doesn't serve it yet
			continue
		}
		for _, v := range d.Spec.Versions {
			if v.Served {
				out = append(out, d.Name+"/"+v.Name)
			}
		}
	}
	slices.Sort(out)
	return out
}
