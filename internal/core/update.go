package core

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ErrNoReleasesPublished indicates the GitHub repository is reachable but has no published releases yet.
var ErrNoReleasesPublished = errors.New("no published releases available")

const (
	DefaultUpdateRepo             = "Orbix-MX/Orbix-Ops"
	DefaultUpdateCheckIntervalSec = 21600 // 6 hours
	MinUpdateCheckIntervalSec     = 300   // 5 minutes
	MaxUpdateCheckIntervalSec     = 604800 // 7 days
	SHA256SumsAssetName           = "SHA256SUMS.txt"
)

type UpdateMode string

const (
	UpdateModeManualNotify UpdateMode = "manual"
	UpdateModeAuto         UpdateMode = "auto"
	UpdateModeDisabled     UpdateMode = "disabled"
)

type UpdateChannel string

const (
	UpdateChannelStable     UpdateChannel = "stable"
	UpdateChannelPrerelease UpdateChannel = "prerelease"
)

type UpdateState string

const (
	UpdateStateIdle            UpdateState = "idle"
	UpdateStateChecking        UpdateState = "checking"
	UpdateStateUpToDate        UpdateState = "up_to_date"
	UpdateStateAvailable       UpdateState = "available"
	UpdateStateDownloading     UpdateState = "downloading"
	UpdateStateVerifying       UpdateState = "verifying"
	UpdateStateStaged          UpdateState = "staged"
	UpdateStateApplying        UpdateState = "applying"
	UpdateStateRestartRequired UpdateState = "restart_required"
	UpdateStateError           UpdateState = "error"
)

type UpdateApplyMode string

const (
	UpdateApplyInPlace      UpdateApplyMode = "in_place"
	UpdateApplyStagedManual UpdateApplyMode = "staged_manual"
)

var (
	updateRepoPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	sha256HexPattern  = regexp.MustCompile(`^[a-fA-F0-9]{64}$`)
)

// UpdatePolicy stores non-secret self-update configuration.
type UpdatePolicy struct {
	Repo             string        `json:"repo"`
	Mode             UpdateMode    `json:"mode"`
	Channel          UpdateChannel `json:"channel"`
	CheckIntervalSec int           `json:"check_interval_sec"`
}

func DefaultUpdatePolicy() UpdatePolicy {
	return UpdatePolicy{
		Repo:             DefaultUpdateRepo,
		Mode:             UpdateModeManualNotify,
		Channel:          UpdateChannelStable,
		CheckIntervalSec: DefaultUpdateCheckIntervalSec,
	}
}

func (p *UpdatePolicy) ApplyDefaults() {
	p.Repo = strings.TrimSpace(p.Repo)
	if p.Repo == "" {
		p.Repo = DefaultUpdateRepo
	}
	if p.Mode == "" {
		p.Mode = UpdateModeManualNotify
	}
	if p.Channel == "" {
		p.Channel = UpdateChannelStable
	}
	if p.CheckIntervalSec == 0 {
		p.CheckIntervalSec = DefaultUpdateCheckIntervalSec
	}
}

func (p UpdatePolicy) Validate() error {
	if !updateRepoPattern.MatchString(p.Repo) || strings.Contains(p.Repo, "..") {
		return NewValidationError("repo", "must be in 'owner/repo' format without URL scheme or path traversal")
	}
	switch p.Mode {
	case UpdateModeManualNotify, UpdateModeAuto, UpdateModeDisabled:
	default:
		return NewValidationError("mode", "must be one of: manual, auto, disabled")
	}
	switch p.Channel {
	case UpdateChannelStable, UpdateChannelPrerelease:
	default:
		return NewValidationError("channel", "must be one of: stable, prerelease")
	}
	if p.CheckIntervalSec < MinUpdateCheckIntervalSec || p.CheckIntervalSec > MaxUpdateCheckIntervalSec {
		return NewValidationError("check_interval_sec", fmt.Sprintf("must be between %d and %d seconds", MinUpdateCheckIntervalSec, MaxUpdateCheckIntervalSec))
	}
	return nil
}

// ReleaseInfo describes a resolved GitHub Release and the matching archive for this OS/Arch.
type ReleaseInfo struct {
	TagName        string    `json:"tag_name"`
	Version        string    `json:"version"`
	Name           string    `json:"name"`
	Body           string    `json:"body,omitempty"`
	HTMLURL        string    `json:"html_url,omitempty"`
	PublishedAt    time.Time `json:"published_at"`
	Prerelease     bool      `json:"prerelease"`
	AssetName      string    `json:"asset_name"`
	AssetURL       string    `json:"asset_url"`
	AssetSize      int64     `json:"asset_size"`
	ChecksumsURL   string    `json:"checksums_url"`
	ExpectedSHA256 string    `json:"expected_sha256,omitempty"`
}

// UpdateStatus is the domain view of the self-updater state.
type UpdateStatus struct {
	CurrentVersion  string          `json:"current_version"`
	Commit          string          `json:"commit"`
	OS              string          `json:"os"`
	Arch            string          `json:"arch"`
	InstallDir      string          `json:"install_dir,omitempty"`
	Policy          UpdatePolicy    `json:"policy"`
	TokenConfigured bool            `json:"token_configured"`
	State           UpdateState     `json:"state"`
	UpdateAvailable bool            `json:"update_available"`
	Latest          *ReleaseInfo    `json:"latest,omitempty"`
	StagedVersion   string          `json:"staged_version,omitempty"`
	StagedDir       string          `json:"staged_dir,omitempty"`
	StagedSHA256    string          `json:"staged_sha256,omitempty"`
	StagedBinaries  []string        `json:"staged_binaries,omitempty"`
	ApplyMode       UpdateApplyMode `json:"apply_mode"`
	CanSelfApply    bool            `json:"can_self_apply"`
	ManualCommand   string          `json:"manual_command,omitempty"`
	RestartRequired bool            `json:"restart_required"`
	LastCheckedAt   *time.Time      `json:"last_checked_at,omitempty"`
	LastAppliedAt   *time.Time      `json:"last_applied_at,omitempty"`
	LastError       string          `json:"last_error,omitempty"`
}

// ExpectedReleaseAssetName returns the exact archive filename produced by .github/workflows/release.yml.
func ExpectedReleaseAssetName(version, goos, goarch string) (string, error) {
	v := strings.TrimPrefix(strings.TrimSpace(version), "v")
	if v == "" {
		return "", NewValidationError("version", "version is required")
	}
	switch goos {
	case "windows":
		if goarch != "amd64" && goarch != "arm64" {
			return "", fmt.Errorf("unsupported windows architecture %q", goarch)
		}
		return fmt.Sprintf("orbix-deploy-%s-windows-%s.zip", v, goarch), nil
	case "linux":
		if goarch != "amd64" && goarch != "arm64" {
			return "", fmt.Errorf("unsupported linux architecture %q", goarch)
		}
		return fmt.Sprintf("orbix-deploy-%s-linux-%s.tar.gz", v, goarch), nil
	default:
		return "", fmt.Errorf("unsupported platform %s/%s", goos, goarch)
	}
}

// ParseSHA256Sums parses GNU sha256sum output ("<64hex>  <filename>" or "<64hex> *<filename>").
func ParseSHA256Sums(content string) (map[string]string, error) {
	sums := make(map[string]string)
	lines := strings.Split(content, "\n")
	for idx, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return nil, fmt.Errorf("invalid SHA256SUMS line %d", idx+1)
		}
		hash := strings.ToLower(fields[0])
		if !sha256HexPattern.MatchString(hash) {
			return nil, fmt.Errorf("invalid sha256 digest on line %d", idx+1)
		}
		name := strings.TrimPrefix(fields[1], "*")
		name = path.Base(strings.ReplaceAll(name, "\\", "/"))
		if name == "" || name == "." || name == "/" {
			return nil, fmt.Errorf("invalid filename on SHA256SUMS line %d", idx+1)
		}
		sums[name] = hash
	}
	if len(sums) == 0 {
		return nil, fmt.Errorf("SHA256SUMS.txt contains no valid entries")
	}
	return sums, nil
}

// SemVer represents a Semantic Version 2.0.0 identifier.
type SemVer struct {
	Major      int
	Minor      int
	Patch      int
	Prerelease string
	Build      string
}

// ParseSemVer parses a version string such as "v1.2.3", "1.2.3", or "0.1.0-dev".
func ParseSemVer(raw string) (SemVer, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "v")
	if s == "" {
		return SemVer{}, fmt.Errorf("empty version")
	}

	var build string
	if i := strings.IndexByte(s, '+'); i >= 0 {
		build = s[i+1:]
		s = s[:i]
	}

	var pre string
	if i := strings.IndexByte(s, '-'); i >= 0 {
		pre = s[i+1:]
		s = s[:i]
	}

	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return SemVer{}, fmt.Errorf("invalid semver %q: expected MAJOR.MINOR.PATCH", raw)
	}
	major, err := parseNonNegInt(parts[0])
	if err != nil {
		return SemVer{}, fmt.Errorf("invalid semver major %q: %w", raw, err)
	}
	minor, err := parseNonNegInt(parts[1])
	if err != nil {
		return SemVer{}, fmt.Errorf("invalid semver minor %q: %w", raw, err)
	}
	patch, err := parseNonNegInt(parts[2])
	if err != nil {
		return SemVer{}, fmt.Errorf("invalid semver patch %q: %w", raw, err)
	}

	return SemVer{
		Major:      major,
		Minor:      minor,
		Patch:      patch,
		Prerelease: pre,
		Build:      build,
	}, nil
}

func parseNonNegInt(s string) (int, error) {
	if s == "" {
		return 0, fmt.Errorf("empty numeric component")
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("must be a non-negative integer")
	}
	return n, nil
}

// CompareSemVer compares two SemVer strings according to SemVer 2.0.0 precedence.
// Returns -1 if a < b, 0 if a == b, +1 if a > b.
func CompareSemVer(a, b string) (int, error) {
	va, err := ParseSemVer(a)
	if err != nil {
		return 0, err
	}
	vb, err := ParseSemVer(b)
	if err != nil {
		return 0, err
	}
	if va.Major != vb.Major {
		return cmpInt(va.Major, vb.Major), nil
	}
	if va.Minor != vb.Minor {
		return cmpInt(va.Minor, vb.Minor), nil
	}
	if va.Patch != vb.Patch {
		return cmpInt(va.Patch, vb.Patch), nil
	}
	// Release without prerelease has higher precedence than prerelease.
	if va.Prerelease == "" && vb.Prerelease == "" {
		return 0, nil
	}
	if va.Prerelease == "" {
		return 1, nil
	}
	if vb.Prerelease == "" {
		return -1, nil
	}
	return comparePrerelease(va.Prerelease, vb.Prerelease), nil
}

// IsNewerVersion reports whether candidate is strictly newer than current.
func IsNewerVersion(current, candidate string) (bool, error) {
	cmp, err := CompareSemVer(candidate, current)
	if err != nil {
		return false, err
	}
	return cmp > 0, nil
}

func comparePrerelease(a, b string) int {
	pa := strings.Split(a, ".")
	pb := strings.Split(b, ".")
	n := len(pa)
	if len(pb) < n {
		n = len(pb)
	}
	for i := 0; i < n; i++ {
		if pa[i] == pb[i] {
			continue
		}
		na, erra := parseNonNegInt(pa[i])
		nb, errb := parseNonNegInt(pb[i])
		switch {
		case erra == nil && errb == nil:
			return cmpInt(na, nb)
		case erra == nil:
			// Numeric identifiers have lower precedence than non-numeric.
			return -1
		case errb == nil:
			return 1
		default:
			if pa[i] < pb[i] {
				return -1
			}
			return 1
		}
	}
	return cmpInt(len(pa), len(pb))
}

func cmpInt(a, b int) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}
