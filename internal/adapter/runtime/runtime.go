package runtime

import (
	"context"
	"fmt"
	"io"

	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

type BuildRequest struct {
	App        core.Application
	ReleaseDir string
	WorkDir    string
	Port       int
	Env        map[string]string
}

// Engine prepares dependencies, builds artifacts, and emits an OS-agnostic LaunchSpec.
// It MUST NOT start or manage OS processes (see ADR-0004).
type Engine interface {
	Type() core.RuntimeType
	Detect(workDir string) bool
	ValidateHost(ctx context.Context) error
	InstallDependencies(ctx context.Context, req BuildRequest, logWriter io.Writer) error
	Build(ctx context.Context, req BuildRequest, logWriter io.Writer) error
	ResolveLaunchSpec(req BuildRequest) (core.LaunchSpec, error)
}

type Registry struct {
	engines []Engine
	byType  map[core.RuntimeType]Engine
}

func NewRegistry(engines ...Engine) *Registry {
	byType := make(map[core.RuntimeType]Engine, len(engines))
	for _, e := range engines {
		byType[e.Type()] = e
	}
	return &Registry{
		engines: engines,
		byType:  byType,
	}
}

func (r *Registry) Engines() []Engine {
	out := make([]Engine, len(r.engines))
	copy(out, r.engines)
	return out
}

func (r *Registry) Resolve(requested core.RuntimeType, workDir string) (Engine, error) {
	if requested != "" && requested != core.RuntimeAuto {
		e, ok := r.byType[requested]
		if !ok {
			return nil, fmt.Errorf("%w: runtime %q is not registered", core.ErrValidation, requested)
		}
		return e, nil
	}
	for _, e := range r.engines {
		if e.Detect(workDir) {
			return e, nil
		}
	}
	return nil, fmt.Errorf("%w: could not auto-detect runtime in %s", core.ErrValidation, workDir)
}
