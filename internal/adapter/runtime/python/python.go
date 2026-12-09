package python

import (
	"context"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	rt "github.com/orbix-deploy/orbix-deploy/internal/adapter/runtime"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

// Engine implements the Python runtime backed by uv with isolated per-release virtualenvs.
type Engine struct {
	binDir string
}

func NewEngine(binDir string) *Engine {
	return &Engine{binDir: binDir}
}

func (e *Engine) Type() core.RuntimeType {
	return core.RuntimePython
}

func (e *Engine) Detect(workDir string) bool {
	for _, marker := range []string{"pyproject.toml", "requirements.txt", "main.py", "app.py"} {
		if fileExists(filepath.Join(workDir, marker)) {
			return true
		}
	}
	return false
}

func (e *Engine) ValidateHost(ctx context.Context) error {
	uvPath, err := e.resolveUV()
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, uvPath, "--version")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("uv check failed: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (e *Engine) InstallDependencies(ctx context.Context, req rt.BuildRequest, logWriter io.Writer) error {
	uvPath, err := e.resolveUV()
	if err != nil {
		return err
	}

	venvDir := filepath.Join(req.WorkDir, ".venv")
	env := buildEnvSlice(req.Env, map[string]string{
		"UV_PROJECT_ENVIRONMENT": venvDir,
		"VIRTUAL_ENV":            venvDir,
		"PYTHONUNBUFFERED":       "1",
	}, filepath.Dir(uvPath))

	if strings.TrimSpace(req.App.InstallCmd) != "" {
		return runShellCommand(ctx, req.App.InstallCmd, req.WorkDir, env, logWriter)
	}

	hasPyProject := fileExists(filepath.Join(req.WorkDir, "pyproject.toml"))
	hasLock := fileExists(filepath.Join(req.WorkDir, "uv.lock"))
	hasReqs := fileExists(filepath.Join(req.WorkDir, "requirements.txt"))

	switch {
	case hasPyProject:
		args := []string{"sync", "--no-dev"}
		if hasLock {
			args = append(args, "--frozen")
		}
		if req.App.RuntimeVersion != "" {
			args = append(args, "--python", req.App.RuntimeVersion)
		}
		return runDirectCommand(ctx, uvPath, args, req.WorkDir, env, logWriter)

	case hasReqs:
		venvArgs := []string{"venv", venvDir}
		if req.App.RuntimeVersion != "" {
			venvArgs = append(venvArgs, "--python", req.App.RuntimeVersion)
		}
		if err := runDirectCommand(ctx, uvPath, venvArgs, req.WorkDir, env, logWriter); err != nil {
			return err
		}
		venvPython := venvPythonPath(venvDir)
		pipArgs := []string{"pip", "install", "--python", venvPython, "-r", "requirements.txt"}
		return runDirectCommand(ctx, uvPath, pipArgs, req.WorkDir, env, logWriter)

	default:
		// Plain Python script with no dependency manifest: create isolated venv anyway.
		venvArgs := []string{"venv", venvDir}
		if req.App.RuntimeVersion != "" {
			venvArgs = append(venvArgs, "--python", req.App.RuntimeVersion)
		}
		return runDirectCommand(ctx, uvPath, venvArgs, req.WorkDir, env, logWriter)
	}
}

func (e *Engine) Build(ctx context.Context, req rt.BuildRequest, logWriter io.Writer) error {
	if strings.TrimSpace(req.App.BuildCmd) == "" {
		return nil
	}
	venvDir := filepath.Join(req.WorkDir, ".venv")
	env := buildEnvSlice(req.Env, map[string]string{
		"VIRTUAL_ENV":      venvDir,
		"PYTHONUNBUFFERED": "1",
	}, venvBinDir(venvDir))
	return runShellCommand(ctx, req.App.BuildCmd, req.WorkDir, env, logWriter)
}

func (e *Engine) ResolveLaunchSpec(req rt.BuildRequest) (core.LaunchSpec, error) {
	venvDir := filepath.Join(req.WorkDir, ".venv")
	venvBin := venvBinDir(venvDir)
	venvPy := venvPythonPath(venvDir)

	env := make(map[string]string, len(req.Env)+5)
	maps.Copy(env, req.Env)
	env["PORT"] = strconv.Itoa(req.Port)
	env["VIRTUAL_ENV"] = venvDir
	env["UV_PROJECT_ENVIRONMENT"] = venvDir
	env["PYTHONUNBUFFERED"] = "1"
	env["PATH"] = prependPath(venvBin, os.Getenv("PATH"))

	startCmd := strings.TrimSpace(req.App.StartCmd)
	if startCmd != "" {
		expanded := expandPortVars(startCmd, req.Port)
		if hasShellMeta(expanded) {
			if runtime.GOOS == "windows" {
				return core.LaunchSpec{
					Command: "cmd.exe",
					Args:    []string{"/C", expanded},
					WorkDir: req.WorkDir,
					Env:     env,
				}, nil
			}
			return core.LaunchSpec{
				Command: "sh",
				Args:    []string{"-c", expanded},
				WorkDir: req.WorkDir,
				Env:     env,
			}, nil
		}
		parts, err := splitCommandArgs(expanded)
		if err != nil || len(parts) == 0 {
			return core.LaunchSpec{}, fmt.Errorf("parse start_cmd %q: %w", startCmd, err)
		}
		cmdPath := resolveCommandInVenv(parts[0], venvBin, venvPy)
		return core.LaunchSpec{
			Command: cmdPath,
			Args:    parts[1:],
			WorkDir: req.WorkDir,
			Env:     env,
		}, nil
	}

	// Default launch detection: uvicorn main:app if uvicorn installed + main.py present.
	uvicornBin := filepath.Join(venvBin, exeName("uvicorn"))
	if fileExists(uvicornBin) && fileExists(filepath.Join(req.WorkDir, "main.py")) {
		return core.LaunchSpec{
			Command: venvPy,
			Args:    []string{"-m", "uvicorn", "main:app", "--host", "127.0.0.1", "--port", strconv.Itoa(req.Port)},
			WorkDir: req.WorkDir,
			Env:     env,
		}, nil
	}
	if fileExists(filepath.Join(req.WorkDir, "main.py")) {
		return core.LaunchSpec{
			Command: venvPy,
			Args:    []string{"main.py"},
			WorkDir: req.WorkDir,
			Env:     env,
		}, nil
	}
	if fileExists(filepath.Join(req.WorkDir, "app.py")) {
		return core.LaunchSpec{
			Command: venvPy,
			Args:    []string{"app.py"},
			WorkDir: req.WorkDir,
			Env:     env,
		}, nil
	}

	return core.LaunchSpec{}, fmt.Errorf("%w: could not infer python start command (set start_cmd or provide main.py)", core.ErrValidation)
}

func (e *Engine) resolveUV() (string, error) {
	if e.binDir != "" {
		managed := filepath.Join(e.binDir, exeName("uv"))
		if fileExists(managed) {
			return managed, nil
		}
	}
	p, err := exec.LookPath("uv")
	if err != nil {
		return "", fmt.Errorf("uv binary not found in managed bin dir or PATH: %w", err)
	}
	return p, nil
}

func venvBinDir(venvDir string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(venvDir, "Scripts")
	}
	return filepath.Join(venvDir, "bin")
}

func venvPythonPath(venvDir string) string {
	return filepath.Join(venvBinDir(venvDir), exeName("python"))
}

func exeName(base string) string {
	if runtime.GOOS == "windows" {
		return base + ".exe"
	}
	return base
}

func resolveCommandInVenv(cmdName, venvBin, venvPy string) string {
	switch strings.ToLower(cmdName) {
	case "python", "python3":
		if fileExists(venvPy) {
			return venvPy
		}
	}
	candidate := filepath.Join(venvBin, exeName(cmdName))
	if fileExists(candidate) {
		return candidate
	}
	return cmdName
}

func expandPortVars(s string, port int) string {
	p := strconv.Itoa(port)
	s = strings.ReplaceAll(s, "${PORT}", p)
	s = strings.ReplaceAll(s, "$PORT", p)
	return s
}

func hasShellMeta(s string) bool {
	return strings.ContainsAny(s, "|&;<>")
}

func splitCommandArgs(input string) ([]string, error) {
	var args []string
	var cur strings.Builder
	inQuote := rune(0)
	for _, r := range input {
		switch {
		case inQuote != 0:
			if r == inQuote {
				inQuote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '"' || r == '\'':
			inQuote = r
		case r == ' ' || r == '\t':
			if cur.Len() > 0 {
				args = append(args, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	if inQuote != 0 {
		return nil, fmt.Errorf("unterminated quote")
	}
	if cur.Len() > 0 {
		args = append(args, cur.String())
	}
	return args, nil
}

func runDirectCommand(ctx context.Context, binary string, args []string, workDir string, env []string, logWriter io.Writer) error {
	if logWriter != nil {
		fmt.Fprintf(logWriter, "[runtime:python] $ %s %s\n", binary, strings.Join(args, " "))
	}
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Dir = workDir
	cmd.Env = env
	if logWriter != nil {
		cmd.Stdout = logWriter
		cmd.Stderr = logWriter
	}
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("command %s %s failed: %w", filepath.Base(binary), strings.Join(args, " "), err)
	}
	return nil
}

func runShellCommand(ctx context.Context, command, workDir string, env []string, logWriter io.Writer) error {
	if logWriter != nil {
		fmt.Fprintf(logWriter, "[runtime:python] $ %s\n", command)
	}
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(ctx, "cmd.exe", "/C", command)
	} else {
		cmd = exec.CommandContext(ctx, "sh", "-c", command)
	}
	cmd.Dir = workDir
	cmd.Env = env
	if logWriter != nil {
		cmd.Stdout = logWriter
		cmd.Stderr = logWriter
	}
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("shell command failed: %w", err)
	}
	return nil
}

func buildEnvSlice(appEnv, extra map[string]string, prependBin string) []string {
	merged := make(map[string]string)
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok {
			merged[k] = v
		}
	}
	for k, v := range appEnv {
		merged[k] = v
	}
	for k, v := range extra {
		merged[k] = v
	}
	if prependBin != "" {
		merged["PATH"] = prependPath(prependBin, merged["PATH"])
	}
	out := make([]string, 0, len(merged))
	for k, v := range merged {
		out = append(out, k+"="+v)
	}
	return out
}

func prependPath(dir, existing string) string {
	if dir == "" {
		return existing
	}
	if existing == "" {
		return dir
	}
	return dir + string(os.PathListSeparator) + existing
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
