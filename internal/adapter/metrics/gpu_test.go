package metrics_test

import (
	"context"
	"testing"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/metrics"
)

func TestProbeNVIDIASafeWhenAbsentOrPresent(t *testing.T) {
	t.Parallel()
	// Must never panic or fail regardless of whether the host has an NVIDIA GPU.
	gpus := metrics.ProbeNVIDIA(context.Background())
	for _, g := range gpus {
		if g.Name == "" {
			t.Fatalf("expected non-empty GPU name, got %+v", g)
		}
	}
}
