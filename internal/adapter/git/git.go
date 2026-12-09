package git

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

type CloneRequest struct {
	RepoURL   string
	Branch    string
	DestDir   string
	Token     string // Optional PAT for private GitHub repos; never persisted to URL or .git/config.
	LogWriter io.Writer
}

type CommitInfo struct {
	SHA     string
	Message string
}

// Client wraps the host git CLI without embedding credentials in URLs or disk configs.
type Client struct {
	gitBin string
}

func NewClient() *Client {
	return &Client{gitBin: "git"}
}

func (c *Client) Clone(ctx context.Context, req CloneRequest) (CommitInfo, error) {
	if req.RepoURL == "" {
		return CommitInfo{}, fmt.Errorf("repo URL is required")
	}
	if req.DestDir == "" {
		return CommitInfo{}, fmt.Errorf("destination directory is required")
	}
	if err := os.MkdirAll(filepath.Dir(req.DestDir), 0o750); err != nil {
		return CommitInfo{}, fmt.Errorf("create release parent dir: %w", err)
	}

	env := append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	if req.Token != "" {
		askPassPath, cleanup, err := writeEphemeralAskPass()
		if err != nil {
			return CommitInfo{}, fmt.Errorf("prepare ephemeral git askpass: %w", err)
		}
		defer cleanup()
		env = append(env,
			"GIT_ASKPASS="+askPassPath,
			"ORBIX_GIT_TOKEN="+req.Token,
		)
	}

	runClone := func(shallow bool) (string, error) {
		var args []string
		if req.Token != "" {
			// Bypass host credential managers (e.g. Windows GCM) so our ephemeral GIT_ASKPASS PAT is always used.
			args = append(args, "-c", "credential.helper=")
		}
		args = append(args, "clone", "--single-branch")
		if shallow {
			args = append(args, "--depth", "1")
		}
		if req.Branch != "" {
			args = append(args, "--branch", req.Branch)
		}
		args = append(args, "--", req.RepoURL, req.DestDir)

		cmd := exec.CommandContext(ctx, c.gitBin, args...)
		cmd.Env = env

		var stderrBuf bytes.Buffer
		if req.LogWriter != nil {
			cmd.Stdout = req.LogWriter
			cmd.Stderr = io.MultiWriter(req.LogWriter, &stderrBuf)
		} else {
			cmd.Stderr = &stderrBuf
		}
		err := cmd.Run()
		return strings.TrimSpace(stderrBuf.String()), err
	}

	stderr, err := runClone(true)
	if err != nil && strings.Contains(stderr, "dumb http transport does not support shallow") {
		_ = os.RemoveAll(req.DestDir)
		stderr, err = runClone(false)
	}
	if err != nil {
		return CommitInfo{}, fmt.Errorf("git clone failed: %w: %s", err, stderr)
	}

	sha, err := c.gitOutput(ctx, req.DestDir, "rev-parse", "HEAD")
	if err != nil {
		return CommitInfo{}, fmt.Errorf("resolve commit sha: %w", err)
	}
	msg, err := c.gitOutput(ctx, req.DestDir, "log", "-1", "--pretty=%s")
	if err != nil {
		msg = ""
	}
	return CommitInfo{
		SHA:     strings.TrimSpace(sha),
		Message: strings.TrimSpace(msg),
	}, nil
}

func (c *Client) gitOutput(ctx context.Context, dir string, args ...string) (string, error) {
	fullArgs := append([]string{"-C", dir}, args...)
	cmd := exec.CommandContext(ctx, c.gitBin, fullArgs...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

// writeEphemeralAskPass creates a temporary helper script that supplies the Git
// PAT via environment variable without ever writing the token to disk.
func writeEphemeralAskPass() (string, func(), error) {
	if runtime.GOOS == "windows" {
		f, err := os.CreateTemp("", "orbix-askpass-*.cmd")
		if err != nil {
			return "", nil, err
		}
		path := f.Name()
		script := "@echo off\r\necho %~1 | findstr /I \"Username\" >nul\r\nif %ERRORLEVEL%==0 (\r\n  echo x-access-token\r\n) else (\r\n  echo %ORBIX_GIT_TOKEN%\r\n)\r\n"
		if _, err := f.WriteString(script); err != nil {
			_ = f.Close()
			_ = os.Remove(path)
			return "", nil, err
		}
		if err := f.Close(); err != nil {
			_ = os.Remove(path)
			return "", nil, err
		}
		return path, func() { _ = os.Remove(path) }, nil
	}

	f, err := os.CreateTemp("", "orbix-askpass-*.sh")
	if err != nil {
		return "", nil, err
	}
	path := f.Name()
	script := "#!/bin/sh\ncase \"$1\" in\n  *Username*) echo \"x-access-token\" ;;\n  *) echo \"$ORBIX_GIT_TOKEN\" ;;\nesac\n"
	if _, err := f.WriteString(script); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return "", nil, err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return "", nil, err
	}
	if err := os.Chmod(path, 0o700); err != nil {
		_ = os.Remove(path)
		return "", nil, err
	}
	return path, func() { _ = os.Remove(path) }, nil
}
