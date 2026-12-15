package updater

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

const backupSuffix = ".orbix-bak"

type InstallTarget struct {
	InstallDir    string
	ApplyMode     core.UpdateApplyMode
	CanSelfApply  bool
	IsService     bool
	WritableCheck string
}

type ApplyOptions struct {
	TargetDir      string // Optional override (defaults to current executable directory)
	OnlyBinaries   []string
	SkipValidation bool
	Restart        bool
}

type ApplyResult struct {
	ApplyMode       core.UpdateApplyMode
	InstalledDir    string
	ReplacedFiles   []string
	ManualCommand   string
	RestartRequired bool
	RestartIssued   bool
}

type Applier struct {
	targetDirOverride string
	forceProtected    bool
	skipValidation    bool
	restartFn         func() error
}

type ApplierOption func(*Applier)

func WithTargetDir(dir string) ApplierOption {
	return func(a *Applier) { a.targetDirOverride = dir }
}

func WithForceProtected(protected bool) ApplierOption {
	return func(a *Applier) { a.forceProtected = protected }
}

func WithSkipValidation(skip bool) ApplierOption {
	return func(a *Applier) { a.skipValidation = skip }
}

func WithRestartFunc(fn func() error) ApplierOption {
	return func(a *Applier) { a.restartFn = fn }
}

func NewApplier(opts ...ApplierOption) *Applier {
	a := &Applier{}
	for _, opt := range opts {
		opt(a)
	}
	return a
}

// ResolveInstallDir returns the directory containing the running executable (or override).
func (a *Applier) ResolveInstallDir() (string, error) {
	if strings.TrimSpace(a.targetDirOverride) != "" {
		return filepath.Abs(a.targetDirOverride)
	}
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("resolve executable path: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return filepath.Dir(exe), nil
}

// InspectTarget checks whether the binary directory is writable by the current process.
func (a *Applier) InspectTarget() InstallTarget {
	dir, err := a.ResolveInstallDir()
	if err != nil {
		return InstallTarget{
			ApplyMode:     core.UpdateApplyStagedManual,
			CanSelfApply:  false,
			IsService:     isManagedService(),
			WritableCheck: err.Error(),
		}
	}
	if a.forceProtected {
		return InstallTarget{
			InstallDir:    dir,
			ApplyMode:     core.UpdateApplyStagedManual,
			CanSelfApply:  false,
			IsService:     isManagedService(),
			WritableCheck: "protected install directory",
		}
	}
	if err := probeDirWritable(dir); err != nil {
		return InstallTarget{
			InstallDir:    dir,
			ApplyMode:     core.UpdateApplyStagedManual,
			CanSelfApply:  false,
			IsService:     isManagedService(),
			WritableCheck: err.Error(),
		}
	}
	return InstallTarget{
		InstallDir:   dir,
		ApplyMode:    core.UpdateApplyInPlace,
		CanSelfApply: true,
		IsService:    isManagedService(),
	}
}

// BuildManualCommand returns the safe elevated command to apply a staged update when self-apply is blocked.
func (a *Applier) BuildManualCommand(stagedDir string) string {
	if runtime.GOOS == "windows" {
		return fmt.Sprintf(`Copy-Item -Path "%s\*.exe" -Destination "%s" -Force`, stagedDir, a.safeTargetDir())
	}
	installScript := filepath.Join(stagedDir, "install.sh")
	return fmt.Sprintf("sudo bash %q %q", installScript, stagedDir)
}

func (a *Applier) safeTargetDir() string {
	dir, err := a.ResolveInstallDir()
	if err != nil {
		return "."
	}
	return dir
}

// CleanupOldBackups removes stale *.orbix-bak files left after a previous Windows in-place update.
func (a *Applier) CleanupOldBackups() {
	dir, err := a.ResolveInstallDir()
	if err != nil {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if strings.HasSuffix(entry.Name(), backupSuffix) {
			_ = os.Remove(filepath.Join(dir, entry.Name()))
		}
	}
}

// ApplyStaged validates staged binaries and replaces them transactionally with backup and rollback.
// If the install directory is read-only/protected, it returns ApplyMode=staged_manual with ManualCommand.
func (a *Applier) ApplyStaged(ctx context.Context, stagedDir string, opts ApplyOptions) (ApplyResult, error) {
	targetDir := strings.TrimSpace(opts.TargetDir)
	if targetDir == "" {
		var err error
		targetDir, err = a.ResolveInstallDir()
		if err != nil {
			return ApplyResult{}, err
		}
	}

	manifest, err := ReadStagedManifest(stagedDir)
	if err != nil {
		return ApplyResult{}, fmt.Errorf("read staged manifest in %s: %w", stagedDir, err)
	}

	canWrite := !a.forceProtected && probeDirWritable(targetDir) == nil
	if !canWrite {
		return ApplyResult{
			ApplyMode:       core.UpdateApplyStagedManual,
			InstalledDir:    targetDir,
			ManualCommand:   a.BuildManualCommand(stagedDir),
			RestartRequired: true,
		}, nil
	}

	candidates := selectBinariesToApply(manifest.Binaries, targetDir, opts.OnlyBinaries)
	if len(candidates) == 0 {
		return ApplyResult{}, fmt.Errorf("no matching binaries found in %s for %s", stagedDir, targetDir)
	}

	skipVal := a.skipValidation || opts.SkipValidation
	if !skipVal {
		for _, bin := range candidates {
			stagedPath := filepath.Join(stagedDir, bin)
			if err := validateStagedBinary(ctx, bin, stagedPath); err != nil {
				return ApplyResult{}, fmt.Errorf("staged binary validation failed for %s: %w", bin, err)
			}
		}
	}

	type swapRecord struct {
		targetPath string
		backupPath string
		hadOrig    bool
	}
	var swapped []swapRecord

	rollback := func() {
		for i := len(swapped) - 1; i >= 0; i-- {
			rec := swapped[i]
			_ = os.Remove(rec.targetPath)
			if rec.hadOrig {
				_ = os.Rename(rec.backupPath, rec.targetPath)
			}
		}
	}

	replaced := make([]string, 0, len(candidates))
	for _, bin := range candidates {
		stagedPath := filepath.Join(stagedDir, bin)
		targetPath := filepath.Join(targetDir, bin)
		tempNewPath := targetPath + ".orbix-new"
		backupPath := targetPath + backupSuffix

		_ = os.Remove(tempNewPath)
		if err := copyBinaryFile(stagedPath, tempNewPath, 0o755); err != nil {
			_ = os.Remove(tempNewPath)
			rollback()
			return ApplyResult{}, fmt.Errorf("stage copy for %s: %w", bin, err)
		}

		hadOrig := false
		if _, err := os.Stat(targetPath); err == nil {
			hadOrig = true
			_ = os.Remove(backupPath)
			if err := os.Rename(targetPath, backupPath); err != nil {
				_ = os.Remove(tempNewPath)
				rollback()
				return ApplyResult{}, fmt.Errorf("backup existing %s: %w", bin, err)
			}
		}

		if err := os.Rename(tempNewPath, targetPath); err != nil {
			_ = os.Remove(tempNewPath)
			if hadOrig {
				_ = os.Rename(backupPath, targetPath)
			}
			rollback()
			return ApplyResult{}, fmt.Errorf("activate new %s: %w", bin, err)
		}

		swapped = append(swapped, swapRecord{
			targetPath: targetPath,
			backupPath: backupPath,
			hadOrig:    hadOrig,
		})
		replaced = append(replaced, bin)
	}

	// Best-effort cleanup of backup files (on Windows a running exe's backup remains until next boot).
	for _, rec := range swapped {
		if rec.hadOrig {
			_ = os.Remove(rec.backupPath)
		}
	}

	res := ApplyResult{
		ApplyMode:       core.UpdateApplyInPlace,
		InstalledDir:    targetDir,
		ReplacedFiles:   replaced,
		RestartRequired: true,
	}

	if opts.Restart {
		restartFn := a.restartFn
		if restartFn == nil {
			restartFn = scheduleDaemonRestart
		}
		if restartFn != nil {
			if err := restartFn(); err == nil {
				res.RestartIssued = true
			}
		}
	}

	return res, nil
}

// ReplaceSingleBinary replaces one specific executable path (used by CLI standalone or Desktop self-sync).
func ReplaceSingleBinary(ctx context.Context, stagedDir, binName, targetExePath string, skipValidation bool) error {
	stagedPath := filepath.Join(stagedDir, binName)
	if _, err := os.Stat(stagedPath); err != nil {
		return fmt.Errorf("staged binary %s not found in %s: %w", binName, stagedDir, err)
	}
	if !skipValidation {
		if err := validateStagedBinary(ctx, binName, stagedPath); err != nil {
			return fmt.Errorf("staged binary validation failed for %s: %w", binName, err)
		}
	}
	targetDir := filepath.Dir(targetExePath)
	if err := probeDirWritable(targetDir); err != nil {
		return fmt.Errorf("target directory %s is not writable: %w", targetDir, err)
	}

	tempNew := targetExePath + ".orbix-new"
	backup := targetExePath + backupSuffix
	_ = os.Remove(tempNew)
	if err := copyBinaryFile(stagedPath, tempNew, 0o755); err != nil {
		_ = os.Remove(tempNew)
		return err
	}

	hadOrig := false
	if _, err := os.Stat(targetExePath); err == nil {
		hadOrig = true
		_ = os.Remove(backup)
		if err := os.Rename(targetExePath, backup); err != nil {
			_ = os.Remove(tempNew)
			return fmt.Errorf("backup %s: %w", targetExePath, err)
		}
	}

	if err := os.Rename(tempNew, targetExePath); err != nil {
		_ = os.Remove(tempNew)
		if hadOrig {
			_ = os.Rename(backup, targetExePath)
		}
		return fmt.Errorf("replace %s: %w", targetExePath, err)
	}
	if hadOrig {
		_ = os.Remove(backup)
	}
	return nil
}

func selectBinariesToApply(stagedBins []string, targetDir string, only []string) []string {
	if len(only) > 0 {
		allow := make(map[string]struct{}, len(only))
		for _, b := range only {
			allow[b] = struct{}{}
		}
		var out []string
		for _, b := range stagedBins {
			if _, ok := allow[b]; ok {
				out = append(out, b)
			}
		}
		return out
	}

	// Replace every binary that already exists in targetDir; always include orbixd if present in staged archive.
	var out []string
	for _, b := range stagedBins {
		if _, err := os.Stat(filepath.Join(targetDir, b)); err == nil {
			out = append(out, b)
			continue
		}
		if b == "orbixd" || b == "orbixd.exe" {
			out = append(out, b)
		}
	}
	return out
}

func validateStagedBinary(ctx context.Context, name, path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.IsDir() || info.Size() == 0 {
		return fmt.Errorf("invalid binary file %s", path)
	}

	// GUI binary orbix-desktop.exe cannot be executed headlessly; verify PE MZ header instead.
	if strings.EqualFold(name, "orbix-desktop.exe") {
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		var hdr [2]byte
		if _, err := io.ReadFull(f, hdr[:]); err != nil {
			return fmt.Errorf("read desktop binary header: %w", err)
		}
		if hdr[0] != 'M' || hdr[1] != 'Z' {
			return fmt.Errorf("orbix-desktop.exe does not have a valid Windows PE header")
		}
		return nil
	}

	// For CLI/daemon binaries, execute `version` with a short timeout to verify architecture & integrity.
	checkCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(checkCtx, path, "version")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("binary self-check (%s version) failed: %w (output: %s)", name, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func probeDirWritable(dir string) error {
	f, err := os.CreateTemp(dir, ".orbix-write-probe-*")
	if err != nil {
		return err
	}
	name := f.Name()
	_ = f.Close()
	return os.Remove(name)
}

func copyBinaryFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	syncErr := out.Sync()
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	if syncErr != nil {
		return syncErr
	}
	if closeErr != nil {
		return closeErr
	}
	_ = os.Chmod(dst, mode)
	return nil
}
