package git_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/git"
)

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}

func TestGitCloneOverLoopbackHTTP(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tmp := t.TempDir()

	// Create a real local repository with a commit, then clone as bare repo with dumb HTTP info.
	srcDir := filepath.Join(tmp, "src")
	if err := os.MkdirAll(srcDir, 0o750); err != nil {
		t.Fatal(err)
	}
	runGit(t, srcDir, "init", "-b", "main")
	runGit(t, srcDir, "config", "user.email", "test@orbix.local")
	runGit(t, srcDir, "config", "user.name", "Orbix Test")
	if err := os.WriteFile(filepath.Join(srcDir, "main.py"), []byte("print('hello')\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, srcDir, "add", ".")
	runGit(t, srcDir, "commit", "-m", "initial agent commit")

	bareDir := filepath.Join(tmp, "repo.git")
	runGit(t, tmp, "clone", "--bare", srcDir, bareDir)
	runGit(t, bareDir, "update-server-info")

	ts := httptest.NewServer(http.FileServer(http.Dir(tmp)))
	defer ts.Close()

	destDir := filepath.Join(tmp, "release-1")
	client := git.NewClient()
	info, err := client.Clone(ctx, git.CloneRequest{
		RepoURL: ts.URL + "/repo.git",
		Branch:  "main",
		DestDir: destDir,
	})
	if err != nil {
		t.Fatalf("clone failed: %v", err)
	}
	if len(info.SHA) != 40 {
		t.Fatalf("expected 40-char commit SHA, got %q", info.SHA)
	}
	if info.Message != "initial agent commit" {
		t.Fatalf("expected commit message 'initial agent commit', got %q", info.Message)
	}

	// Verify file checked out and .git/config contains no embedded credentials.
	if _, err := os.Stat(filepath.Join(destDir, "main.py")); err != nil {
		t.Fatalf("expected main.py in cloned dir: %v", err)
	}
	cfgBytes, err := os.ReadFile(filepath.Join(destDir, ".git", "config"))
	if err != nil {
		t.Fatalf("read git config: %v", err)
	}
	if strings.Contains(string(cfgBytes), "x-access-token") {
		t.Fatal("git config must not contain embedded credentials")
	}
}
