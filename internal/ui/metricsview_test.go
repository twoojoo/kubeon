package ui

import (
	"testing"
	"time"

	"github.com/twoojoo/kubeon/internal/backend"
)

func TestNiceMax(t *testing.T) {
	for _, c := range []struct {
		v    float64
		u    backend.MetricUnit
		want string
		half string
	}{
		{0, backend.UnitCores, "2m", "1m"},
		{0.0027, backend.UnitCores, "4m", "2m"},
		{0.058, backend.UnitCores, "60m", "30m"},
		{1.2, backend.UnitCores, "2 cores", "1 core"},
		{0, backend.UnitBytesPerSec, "2 B/s", "1 B/s"},
		{21, backend.UnitBytesPerSec, "40 B/s", "20 B/s"},
		{974 << 20, backend.UnitBytes, "1000 MiB", "500 MiB"},
		{1010 << 20, backend.UnitBytes, "2 GiB", "1 GiB"},
	} {
		top := niceMax(c.v, c.u)
		if top < c.v || c.u.Format(top) != c.want || c.u.Format(top/2) != c.half {
			t.Errorf("%v: %s and %s, want %s and %s", c.v, c.u.Format(top), c.u.Format(top/2), c.want, c.half)
		}
	}
}

func TestSplitRunsAndSampleAt(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0)
	at := func(s int) backend.MetricPoint {
		return backend.MetricPoint{T: t0.Add(time.Duration(s) * time.Second), V: float64(s)}
	}
	pp := []backend.MetricPoint{at(0), at(30), at(60), at(150), at(180)}
	if rr := splitRuns(pp, 30*time.Second); len(rr) != 2 || len(rr[0]) != 3 || len(rr[1]) != 2 {
		t.Errorf("runs %v", rr)
	}
	if rr := splitRuns(nil, time.Second); len(rr) != 0 {
		t.Errorf("runs of nothing: %v", rr)
	}
	if p, ok := sampleAt(pp, t0.Add(40*time.Second), 30*time.Second); !ok || p.V != 30 {
		t.Errorf("%v %v", p, ok)
	}
	if _, ok := sampleAt(pp, t0.Add(105*time.Second), 30*time.Second); ok {
		t.Error("a sample inside the gap")
	}
}
