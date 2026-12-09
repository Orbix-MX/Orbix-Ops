package golang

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

// Engine implements the Go runtime using the host Go toolchain, emitting compiled
// per-release binaries and OS-agnostic LaunchSpecs (see ADR-0004).
type Engine struct{}

func NewEngine() *Engine {
	return &Engine{}
}

func (e *Engine) Type() core.RuntimeType {
	return core.RuntimeGo
}

func (e *Engine) Detect(workDir string) bool {
	return fileExists(filepath.Join(workDir, "go.mod"))
}

func (e *Engine) ValidateHost(ctx context.Context) error {
	goBin, err := exec.LookPath("go")
	if err != nil {
		return fmt.Errorf("go toolchain not found in PATH: %w", err)
	}
	cmd := exec.CommandContext(ctx, goBin, "version")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("go toolchain check failed: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (e *Engine) InstallDependencies(ctx context.Context, req rt.BuildRequest, logWriter io.Writer) error {
	env := buildEnvSlice(req.Env)
	if strings.TrimSpace(req.App.InstallCmd) != "" {
		return runShellCommand(ctx, req.App.InstallCmd, req.WorkDir, env, logWriter)
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		return fmt.Errorf("go binary not found: %w", err)
	}
	if logWriter != nil {
		if reqVer := parseGoModVersion(filepath.Join(req.WorkDir, "go.mod")); reqVer != "" {
			fmt.Fprintf(logWriter, "[runtime:go] detected go.mod requiring go %s\n", reqVer)
		}
	}
	return runDirectCommand(ctx, goBin, []string{"mod", "download"}, req.WorkDir, env, logWriter)
}

func (e *Engine) Build(ctx context.Context, req rt.BuildRequest, logWriter io.Writer) error {
	env := buildEnvSlice(req.Env)
	binPath := compiledBinaryPath(req.WorkDir)
	if err := os.MkdirAll(filepath.Dir(binPath), 0o750); err != nil {
		return fmt.Errorf("create go binary output dir: %w", err)
	}

	if strings.TrimSpace(req.App.BuildCmd) != "" {
		return runShellCommand(ctx, req.App.BuildCmd, req.WorkDir, env, logWriter)
	}

	goBin, err := exec.LookPath("go")
	if err != nil {
		return fmt.Errorf("go binary not found: %w", err)
	}

	entrypoint, err := resolveEntrypoint(req.WorkDir)
	if err != nil {
		return err
	}

	args := []string{"build", "-trimpath", "-o", binPath, entrypoint}
	return runDirectCommand(ctx, goBin, args, req.WorkDir, env, logWriter)
}

func (e *Engine) ResolveLaunchSpec(req rt.BuildRequest) (core.LaunchSpec, error) {
	env := make(map[string]string, len(req.Env)+1)
	maps.Copy(env, req.Env)
	env["PORT"] = strconv.Itoa(req.Port)

	startCmd := strings.TrimSpace(req.App.StartCmd)
	if startCmd != "" {
		expanded := expandPortVars(startCmd, req.Port)
		if strings.ContainsAny(expanded, "|&;<>") {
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
		cmdPath := parts[0]
		if !filepath.IsAbs(cmdPath) {
			local := filepath.Join(req.WorkDir, cmdPath)
			if fileExists(local) {
				cmdPath = local
			} else if runtime.GOOS == "windows" && fileExists(local+".exe") {
				cmdPath = local + ".exe"
			}
		}
		return core.LaunchSpec{
			Command: cmdPath,
			Args:    parts[1:],
			WorkDir: req.WorkDir,
			Env:     env,
		}, nil
	}

	binPath := compiledBinaryPath(req.WorkDir)
	if !fileExists(binPath) {
		return core.LaunchSpec{}, fmt.Errorf("%w: compiled Go binary not found at %s (configure build_cmd/start_cmd if using custom output)", core.ErrValidation, binPath)
	}
	return core.LaunchSpec{
		Command: binPath,
		Args:    nil,
		WorkDir: req.WorkDir,
		Env:     env,
	}, nil
}

func compiledBinaryPath(workDir string) string {
	name := "app"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(workDir, ".orbix-bin", name)
}

func resolveEntrypoint(workDir string) (string, error) {
	// 1. Check root directory for .go files (e.g. main.go).
	if matches, err := filepath.Glob(filepath.Join(workDir, "*.go")); err == nil && len(matches) > 0 {
		return ".", nil
	}
	// 2. Check ./cmd/<single-subdir> convention.
	cmdDir := filepath.Join(workDir, "cmd")
	entries, err := os.ReadDir(cmdDir)
	if err == nil {
		var dirs []string
		for _, entry := range entries {
			if entry.IsDir() {
				dirs = append(dirs, entry.Name())
			}
		}
		if len(dirs) == 1 {
			return "./cmd/" + dirs[0], nil
		}
		if len(dirs) > 1 {
			return "", fmt.Errorf("%w: multiple entrypoints under cmd/ (%s); specify build_cmd or working_dir", core.ErrValidation, strings.Join(dirs, ", "))
		}
	}
	return ".", nil
}

func parseGoModVersion(goModPath string) string {
	raw, err := os.ReadFile(goModPath)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "go ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "go "))
		}
	}
	return ""
}

func runDirectCommand(ctx context.Context, binary string, args []string, workDir string, env []string, logWriter io.Writer) error {
	if logWriter != nil {
		fmt.Fprintf(logWriter, "[runtime:go] $ %s %s\n", filepath.Base(binary), strings.Join(args, " "))
	}
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Dir = workDir
	cmd.Env = env
	if logWriter != nil {
		cmd.Stdout = logWriter
		cmd.Stderr = logWriter
	}
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("go command %v failed: %w", args, err)
	}
	return nil
}

func runShellCommand(ctx context.Context, command, workDir string, env []string, logWriter io.Writer) error {
	if logWriter != nil {
		fmt.Fprintf(logWriter, "[runtime:go] $ %s\n", command)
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

func buildEnvSlice(appEnv map[string]string) []string {
	merged := make(map[string]string)
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok {
			merged[k] = v
		}
	}
	for k, v := range appEnv {
		merged[k] = v
	}
	out := make([]string, 0, len(merged))
	for k, v := range merged {
		out = append(out, k+"="+v)
	}
	return out
}

func expandPortVars(s string, port int) string {
	p := strconv.Itoa(port)
	s = strings.ReplaceAll(s, "${PORT}", p)
	s = strings.ReplaceAll(s, "$PORT", p)
	return s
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

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
