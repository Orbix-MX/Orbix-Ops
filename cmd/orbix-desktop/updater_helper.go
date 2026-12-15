package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Build-time metadata overridden via -ldflags in build-release.ps1.
var (
	Version   = "0.1.0-dev"
	Commit    = "local"
	BuildDate = "unknown"
)

const desktopBackupSuffix = ".orbix-bak"

type DesktopBuildInfo struct {
	Version   string `json:"version"`
	Commit    string `json:"commit"`
	BuildDate string `json:"build_date"`
	OS        string `json:"os"`
	Arch      string `json:"arch"`
}

func currentDesktopBuildInfo() DesktopBuildInfo {
	return DesktopBuildInfo{
		Version:   Version,
		Commit:    Commit,
		BuildDate: BuildDate,
		OS:        runtime.GOOS,
		Arch:      runtime.GOARCH,
	}
}

func cleanupDesktopBackups() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	_ = os.Remove(exe + desktopBackupSuffix)
}

// syncDesktopBinaryFromStage ensures orbix-desktop.exe is updated even when it lives
// in a different folder than orbixd.exe. The staged directory is already SHA-256 verified by orbixd.
func syncDesktopBinaryFromStage(stagedDir, daemonInstallDir string) (bool, error) {
	if runtime.GOOS != "windows" || strings.TrimSpace(stagedDir) == "" {
		return false, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return false, err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	if daemonInstallDir != "" && strings.EqualFold(filepath.Clean(filepath.Dir(exe)), filepath.Clean(daemonInstallDir)) {
		return false, nil
	}

	stagedDesktop := filepath.Join(stagedDir, "orbix-desktop.exe")
	info, err := os.Stat(stagedDesktop)
	if err != nil || info.IsDir() || info.Size() == 0 {
		return false, nil
	}
	if err := verifyPEHeader(stagedDesktop); err != nil {
		return false, err
	}

	tempNew := exe + ".orbix-new"
	backup := exe + desktopBackupSuffix
	_ = os.Remove(tempNew)

	if err := copyFileSync(stagedDesktop, tempNew); err != nil {
		_ = os.Remove(tempNew)
		return false, err
	}

	_ = os.Remove(backup)
	if err := os.Rename(exe, backup); err != nil {
		_ = os.Remove(tempNew)
		return false, fmt.Errorf("backup running desktop executable: %w", err)
	}
	if err := os.Rename(tempNew, exe); err != nil {
		_ = os.Remove(tempNew)
		_ = os.Rename(backup, exe)
		return false, fmt.Errorf("replace desktop executable: %w", err)
	}
	return true, nil
}

func verifyPEHeader(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var hdr [2]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil {
		return err
	}
	if hdr[0] != 'M' || hdr[1] != 'Z' {
		return fmt.Errorf("invalid Windows PE header in %s", path)
	}
	return nil
}

func copyFileSync(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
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
	return closeErr
}
