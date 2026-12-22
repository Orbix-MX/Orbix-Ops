package core

import (
	"bytes"
	"fmt"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Manifest represents the optional declarative orbix.yaml file inside an application repository.
// Security rule: plaintext secrets are strictly forbidden in orbix.yaml (only RequiredSecrets keys allowed).
// Precedence rule: explicit administrative configuration on Application ALWAYS overrides orbix.yaml defaults.
type Manifest struct {
	Version int `yaml:"version"`

	Application struct {
		Name        string `yaml:"name"`
		Description string `yaml:"description"`
		WorkingDir  string `yaml:"working_dir"`
	} `yaml:"application"`

	Source struct {
		Branch string `yaml:"branch"`
	} `yaml:"source"`

	Runtime struct {
		Type    string `yaml:"type"`
		Version string `yaml:"version"`
	} `yaml:"runtime"`

	Build struct {
		InstallCommand string   `yaml:"install_command"`
		BuildCommand   string   `yaml:"build_command"`
		Commands       []string `yaml:"commands"`
	} `yaml:"build"`

	Run struct {
		Command string `yaml:"command"`
	} `yaml:"run"`

	HealthCheck struct {
		Path     string `yaml:"path"`
		Interval string `yaml:"interval"`
		Timeout  string `yaml:"timeout"`
		Retries  int    `yaml:"retries"`
	} `yaml:"healthcheck"`

	Deployment struct {
		Strategy     string `yaml:"strategy"`
		KeepReleases int    `yaml:"keep_releases"`
	} `yaml:"deployment"`

	// Non-secret default environment variables only.
	Env map[string]string `yaml:"env"`

	// Names of secrets that MUST be configured via Secret Manager before deployment.
	RequiredSecrets []string `yaml:"required_secrets"`

	// Explicitly decoded solely to REJECT manifests attempting to embed plaintext secrets.
	ForbiddenSecrets map[string]any `yaml:"secrets"`
}

func ParseManifest(raw []byte) (Manifest, error) {
	var m Manifest
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&m); err != nil {
		return Manifest{}, fmt.Errorf("%w: invalid orbix.yaml: %v", ErrValidation, err)
	}
	if err := m.Validate(); err != nil {
		return Manifest{}, err
	}
	return m, nil
}

func (m Manifest) Validate() error {
	if m.Version != 1 {
		return NewValidationError("version", "orbix.yaml version must be 1")
	}
	if len(m.ForbiddenSecrets) > 0 {
		return NewValidationError("secrets", "plaintext secrets are forbidden in orbix.yaml; declare secret names under 'required_secrets' and store values via 'orbix secrets set'")
	}
	if m.Application.WorkingDir != "" {
		if err := validateWorkingDir(m.Application.WorkingDir); err != nil {
			return err
		}
	}
	if m.Runtime.Type != "" {
		switch RuntimeType(m.Runtime.Type) {
		case RuntimeAuto, RuntimePython, RuntimeGo, RuntimeNode:
		default:
			return NewValidationError("runtime.type", "must be one of: auto, python, go, node")
		}
	}
	if m.Deployment.Strategy != "" {
		switch DeployStrategy(m.Deployment.Strategy) {
		case StrategyBlueGreen, StrategyRecreate:
		default:
			return NewValidationError("deployment.strategy", "must be one of: blue-green, recreate")
		}
	}
	if m.HealthCheck.Path != "" && !strings.HasPrefix(m.HealthCheck.Path, "/") {
		return NewValidationError("healthcheck.path", "must start with '/'")
	}
	for k := range m.Env {
		if err := ValidateEnvKey(k); err != nil {
			return err
		}
	}
	for _, k := range m.RequiredSecrets {
		if err := ValidateEnvKey(k); err != nil {
			return err
		}
	}
	return nil
}

// MergeIntoApplication applies orbix.yaml defaults ONLY where the administrative
// Application record has not explicitly configured an override.
func (m Manifest) MergeIntoApplication(app Application) Application {
	merged := app
	if merged.RuntimeType == RuntimeAuto && m.Runtime.Type != "" {
		merged.RuntimeType = RuntimeType(m.Runtime.Type)
	}
	if merged.RuntimeVersion == "" && m.Runtime.Version != "" {
		merged.RuntimeVersion = m.Runtime.Version
	}
	if merged.InstallCmd == "" {
		if m.Build.InstallCommand != "" {
			merged.InstallCmd = m.Build.InstallCommand
		} else if len(m.Build.Commands) > 0 {
			merged.InstallCmd = strings.Join(m.Build.Commands, " && ")
		}
	}
	if merged.BuildCmd == "" && m.Build.BuildCommand != "" {
		merged.BuildCmd = m.Build.BuildCommand
	}
	if merged.StartCmd == "" && m.Run.Command != "" {
		merged.StartCmd = m.Run.Command
	}
	if merged.HealthCheck.Path == "/health" && m.HealthCheck.Path != "" {
		merged.HealthCheck.Path = m.HealthCheck.Path
	}
	if d, err := time.ParseDuration(m.HealthCheck.Interval); err == nil && d >= time.Second {
		merged.HealthCheck.IntervalSec = int(d.Seconds())
	}
	if d, err := time.ParseDuration(m.HealthCheck.Timeout); err == nil && d >= time.Second {
		merged.HealthCheck.TimeoutSec = int(d.Seconds())
	}
	if m.HealthCheck.Retries > 0 {
		merged.HealthCheck.Retries = m.HealthCheck.Retries
	}
	return merged
}

// ValidateRequiredSecrets verifies all secret keys required by orbix.yaml exist in the resolved env map.
func (m Manifest) ValidateRequiredSecrets(resolvedEnv map[string]string) error {
	for _, key := range m.RequiredSecrets {
		if val, ok := resolvedEnv[key]; !ok || val == "" {
			return NewValidationError("required_secrets", fmt.Sprintf("missing required secret %q declared in orbix.yaml (set via 'orbix secrets set')", key))
		}
	}
	return nil
}
