package node

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	rt "github.com/orbix-deploy/orbix-deploy/internal/adapter/runtime"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

type Engine struct{}

func NewEngine() *Engine { return &Engine{} }

func (*Engine) Type() core.RuntimeType { return core.RuntimeNode }

func regular(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func (*Engine) Detect(dir string) bool { return regular(filepath.Join(dir, "package.json")) }

// Run the standard Windows npm CLI directly, avoiding shell quoting for paths with spaces.
func npm(args ...string) (string, []string, error) {
	path, err := exec.LookPath("npm")
	if err != nil {
		return "", nil, fmt.Errorf("npm missing from daemon PATH: %w", err)
	}
	if runtime.GOOS == "windows" && strings.EqualFold(filepath.Ext(path), ".cmd") {
		cli := filepath.Join(filepath.Dir(path), "node_modules", "npm", "bin", "npm-cli.js")
		if regular(cli) {
			return "node", append([]string{cli}, args...), nil
		}
		// Only fixed arguments from this adapter reach the wrapper.
		return "cmd.exe", append([]string{"/d", "/c", path}, args...), nil
	}
	return path, args, nil
}

func (e *Engine) ValidateHost(ctx context.Context) error { _, err := e.Diagnostics(ctx); return err }

func (*Engine) Diagnostics(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	nodeVersion, err := exec.CommandContext(ctx, "node", "--version").Output()
	if err != nil {
		return "", fmt.Errorf("check node in daemon PATH: %w", err)
	}
	bin, args, err := npm("--version")
	if err != nil {
		return "", err
	}
	npmVersion, err := exec.CommandContext(ctx, bin, args...).Output()
	if err != nil {
		return "", fmt.Errorf("check npm in daemon PATH: %w", err)
	}
	return fmt.Sprintf("Node.js %s, npm %s", strings.TrimSpace(string(nodeVersion)), strings.TrimSpace(string(npmVersion))), nil
}

func scripts(req rt.BuildRequest) (map[string]string, error) {
	data, err := os.ReadFile(filepath.Join(req.WorkDir, "package.json"))
	if err != nil {
		return nil, fmt.Errorf("read package.json in working directory: %w", err)
	}
	var pkg *struct{ Scripts map[string]string }
	if err := json.Unmarshal(data, &pkg); err != nil || pkg == nil {
		return nil, fmt.Errorf("%w: invalid package.json or scripts", core.ErrValidation)
	}
	if strings.TrimSpace(req.App.StartCmd) == "" && strings.TrimSpace(pkg.Scripts["start"]) == "" {
		return nil, fmt.Errorf("%w: define scripts.start in package.json or configure start_cmd", core.ErrValidation)
	}
	return pkg.Scripts, nil
}

func shell(command string) (string, []string) {
	if runtime.GOOS == "windows" {
		return "cmd.exe", []string{"/d", "/c", command}
	}
	return "sh", []string{"-c", command}
}

func run(ctx context.Context, req rt.BuildRequest, w io.Writer, custom string, args ...string) error {
	var bin string
	var argv []string
	if strings.TrimSpace(custom) != "" {
		bin, argv = shell(custom)
	} else {
		var err error
		bin, argv, err = npm(args...)
		if err != nil {
			return err
		}
		if w != nil {
			fmt.Fprintln(w, "[runtime:node] npm", strings.Join(args, " "))
		}
	}
	cmd := exec.CommandContext(ctx, bin, argv...)
	cmd.Dir = req.WorkDir
	cmd.Env = cmd.Environ()
	for k, v := range req.Env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	cmd.Stdout = w
	cmd.Stderr = w
	cmd.WaitDelay = 3 * time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("node runtime command failed: %w", err)
	}
	return nil
}

func (*Engine) InstallDependencies(ctx context.Context, req rt.BuildRequest, w io.Writer) error {
	if _, err := scripts(req); err != nil {
		return err
	}
	action := "ci"
	if !regular(filepath.Join(req.WorkDir, "package-lock.json")) && !regular(filepath.Join(req.WorkDir, "npm-shrinkwrap.json")) {
		action = "install"
		if w != nil && strings.TrimSpace(req.App.InstallCmd) == "" {
			fmt.Fprintln(w, "[runtime:node] no lockfile, dependency versions may vary")
		}
	}
	return run(ctx, req, w, req.App.InstallCmd, action, "--include=dev", "--no-audit", "--no-fund")
}

func (*Engine) Build(ctx context.Context, req rt.BuildRequest, w io.Writer) error {
	s, err := scripts(req)
	if err != nil {
		return err
	}
	if strings.TrimSpace(req.App.BuildCmd) == "" && strings.TrimSpace(s["build"]) == "" {
		if w != nil {
			fmt.Fprintln(w, "[runtime:node] no build script, skipping build")
		}
		return nil
	}
	if err := run(ctx, req, w, req.App.BuildCmd, "run", "build"); err != nil {
		return err
	}
	// A build can rewrite package.json. Check it before recreate stops the active release.
	_, err = scripts(req)
	return err
}

func (*Engine) ResolveLaunchSpec(req rt.BuildRequest) (core.LaunchSpec, error) {
	if _, err := scripts(req); err != nil {
		return core.LaunchSpec{}, err
	}
	env := make(map[string]string)
	maps.Copy(env, req.Env)
	env["PORT"] = strconv.Itoa(req.Port)
	spec := core.LaunchSpec{WorkDir: req.WorkDir, Env: env}
	if custom := strings.TrimSpace(req.App.StartCmd); custom != "" {
		spec.Command, spec.Args = shell(strings.NewReplacer("${PORT}", env["PORT"], "$PORT", env["PORT"]).Replace(custom))
		return spec, nil
	}
	var err error
	spec.Command, spec.Args, err = npm("start")
	return spec, err
}
