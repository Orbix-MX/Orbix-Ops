package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

const (
	DefaultGitHubAPIBaseURL = "https://api.github.com"
	maxChecksumsBodyBytes   = 1 << 20   // 1 MiB
	maxReleaseJSONBytes     = 4 << 20   // 4 MiB
	maxArchiveDownloadBytes = 512 << 20 // 512 MiB
)

type GitHubClient struct {
	baseURL    string
	httpClient *http.Client
	goos       string
	goarch     string
}

type ClientOption func(*GitHubClient)

func WithBaseURL(baseURL string) ClientOption {
	return func(c *GitHubClient) {
		if strings.TrimSpace(baseURL) != "" {
			c.baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
		}
	}
}

func WithHTTPClient(hc *http.Client) ClientOption {
	return func(c *GitHubClient) {
		if hc != nil {
			c.httpClient = hc
		}
	}
}

func WithPlatform(goos, goarch string) ClientOption {
	return func(c *GitHubClient) {
		if goos != "" {
			c.goos = goos
		}
		if goarch != "" {
			c.goarch = goarch
		}
	}
}

func NewGitHubClient(opts ...ClientOption) *GitHubClient {
	c := &GitHubClient{
		baseURL: DefaultGitHubAPIBaseURL,
		httpClient: &http.Client{
			Timeout: 10 * time.Minute,
		},
		goos:   runtime.GOOS,
		goarch: runtime.GOARCH,
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

type ghRelease struct {
	TagName     string    `json:"tag_name"`
	Name        string    `json:"name"`
	Body        string    `json:"body"`
	HTMLURL     string    `json:"html_url"`
	Draft       bool      `json:"draft"`
	Prerelease  bool      `json:"prerelease"`
	PublishedAt time.Time `json:"published_at"`
	Assets      []ghAsset `json:"assets"`
}

type ghAsset struct {
	ID                 int64  `json:"id"`
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	URL                string `json:"url"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

// FetchRelease resolves either the latest release for the given channel or a specific targetVersion.
func (c *GitHubClient) FetchRelease(ctx context.Context, repo string, channel core.UpdateChannel, targetVersion, token string) (core.ReleaseInfo, error) {
	if err := (core.UpdatePolicy{
		Repo:             repo,
		Mode:             core.UpdateModeManualNotify,
		Channel:          channel,
		CheckIntervalSec: core.DefaultUpdateCheckIntervalSec,
	}).Validate(); err != nil {
		return core.ReleaseInfo{}, err
	}

	var rel ghRelease
	var err error

	target := strings.TrimSpace(targetVersion)
	if target != "" {
		tag := target
		if !strings.HasPrefix(tag, "v") {
			tag = "v" + tag
		}
		rel, err = c.getSingleRelease(ctx, fmt.Sprintf("%s/repos/%s/releases/tags/%s", c.baseURL, repo, url.PathEscape(tag)), token)
		if err != nil {
			return core.ReleaseInfo{}, err
		}
	} else if channel == core.UpdateChannelPrerelease {
		rel, err = c.getLatestFromList(ctx, repo, true, token)
		if err != nil {
			return core.ReleaseInfo{}, err
		}
	} else {
		rel, err = c.getSingleRelease(ctx, fmt.Sprintf("%s/repos/%s/releases/latest", c.baseURL, repo), token)
		if err != nil {
			if errors.Is(err, errGitHubNotFound) {
				// GitHub returns 404 on /releases/latest both when a repo has no stable releases yet
				// and when the repo does not exist or is private. Probe /releases to disambiguate.
				rel, err = c.getLatestFromList(ctx, repo, false, token)
			}
			if err != nil {
				return core.ReleaseInfo{}, err
			}
		}
	}

	return c.toReleaseInfo(ctx, rel, token)
}

var errGitHubNotFound = errors.New("github endpoint returned 404")

func (c *GitHubClient) getSingleRelease(ctx context.Context, endpoint, token string) (ghRelease, error) {
	resp, err := c.doRequest(ctx, endpoint, "application/vnd.github+json", token)
	if err != nil {
		return ghRelease{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return ghRelease{}, fmt.Errorf("%w: no release found at %s", errGitHubNotFound, endpoint)
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return ghRelease{}, fmt.Errorf("github releases API returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var rel ghRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxReleaseJSONBytes)).Decode(&rel); err != nil {
		return ghRelease{}, fmt.Errorf("decode github release response: %w", err)
	}
	return rel, nil
}

func (c *GitHubClient) getLatestFromList(ctx context.Context, repo string, includePrerelease bool, token string) (ghRelease, error) {
	endpoint := fmt.Sprintf("%s/repos/%s/releases?per_page=15", c.baseURL, repo)
	resp, err := c.doRequest(ctx, endpoint, "application/vnd.github+json", token)
	if err != nil {
		return ghRelease{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return ghRelease{}, fmt.Errorf("github repository %q not found or private (if private, configure a token via 'orbix update config --token')", repo)
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return ghRelease{}, fmt.Errorf("github releases API returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var list []ghRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxReleaseJSONBytes)).Decode(&list); err != nil {
		return ghRelease{}, fmt.Errorf("decode github releases list: %w", err)
	}
	for _, r := range list {
		if r.Draft {
			continue
		}
		if !includePrerelease && r.Prerelease {
			continue
		}
		return r, nil
	}
	if includePrerelease {
		return ghRelease{}, fmt.Errorf("%w: repository %s has no published releases yet", core.ErrNoReleasesPublished, repo)
	}
	return ghRelease{}, fmt.Errorf("%w: repository %s has no published stable releases yet", core.ErrNoReleasesPublished, repo)
}

func (c *GitHubClient) toReleaseInfo(ctx context.Context, rel ghRelease, token string) (core.ReleaseInfo, error) {
	version := strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v")
	if _, err := core.ParseSemVer(version); err != nil {
		return core.ReleaseInfo{}, fmt.Errorf("release tag %q is not valid semver: %w", rel.TagName, err)
	}
	expectedAsset, err := core.ExpectedReleaseAssetName(version, c.goos, c.goarch)
	if err != nil {
		return core.ReleaseInfo{}, err
	}

	var archiveAsset, sumsAsset *ghAsset
	for i := range rel.Assets {
		a := &rel.Assets[i]
		switch a.Name {
		case expectedAsset:
			archiveAsset = a
		case core.SHA256SumsAssetName:
			sumsAsset = a
		}
	}
	if archiveAsset == nil {
		return core.ReleaseInfo{}, fmt.Errorf("release %s does not include asset %q for %s/%s", rel.TagName, expectedAsset, c.goos, c.goarch)
	}
	if sumsAsset == nil {
		return core.ReleaseInfo{}, fmt.Errorf("release %s does not include required %s asset", rel.TagName, core.SHA256SumsAssetName)
	}

	assetURL := selectAssetDownloadURL(*archiveAsset, token)
	sumsURL := selectAssetDownloadURL(*sumsAsset, token)

	expectedSHA, err := c.fetchExpectedChecksum(ctx, sumsURL, expectedAsset, token)
	if err != nil {
		return core.ReleaseInfo{}, err
	}

	name := strings.TrimSpace(rel.Name)
	if name == "" {
		name = rel.TagName
	}

	return core.ReleaseInfo{
		TagName:        rel.TagName,
		Version:        version,
		Name:           name,
		Body:           rel.Body,
		HTMLURL:        rel.HTMLURL,
		PublishedAt:    rel.PublishedAt,
		Prerelease:     rel.Prerelease,
		AssetName:      archiveAsset.Name,
		AssetURL:       assetURL,
		AssetSize:      archiveAsset.Size,
		ChecksumsURL:   sumsURL,
		ExpectedSHA256: expectedSHA,
	}, nil
}

func selectAssetDownloadURL(a ghAsset, token string) string {
	// For authenticated/private downloads, GitHub requires the API asset endpoint with Accept: application/octet-stream.
	if strings.TrimSpace(token) != "" && strings.TrimSpace(a.URL) != "" {
		return a.URL
	}
	if strings.TrimSpace(a.BrowserDownloadURL) != "" {
		return a.BrowserDownloadURL
	}
	return a.URL
}

func (c *GitHubClient) fetchExpectedChecksum(ctx context.Context, sumsURL, assetName, token string) (string, error) {
	accept := "text/plain"
	if strings.TrimSpace(token) != "" && strings.Contains(sumsURL, "/releases/assets/") {
		accept = "application/octet-stream"
	}
	resp, err := c.doRequest(ctx, sumsURL, accept, token)
	if err != nil {
		return "", fmt.Errorf("download %s: %w", core.SHA256SumsAssetName, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download %s failed with HTTP %d", core.SHA256SumsAssetName, resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxChecksumsBodyBytes))
	if err != nil {
		return "", fmt.Errorf("read %s: %w", core.SHA256SumsAssetName, err)
	}
	sums, err := core.ParseSHA256Sums(string(raw))
	if err != nil {
		return "", err
	}
	expected, ok := sums[assetName]
	if !ok {
		return "", fmt.Errorf("%s does not contain checksum for %q", core.SHA256SumsAssetName, assetName)
	}
	return expected, nil
}

// DownloadVerified downloads rel.AssetURL to a temporary file under destDir and verifies its SHA-256
// against rel.ExpectedSHA256 (re-fetched from SHA256SUMS.txt if empty).
func (c *GitHubClient) DownloadVerified(ctx context.Context, rel core.ReleaseInfo, destDir, token string) (string, string, error) {
	if strings.TrimSpace(rel.AssetURL) == "" || strings.TrimSpace(rel.AssetName) == "" {
		return "", "", errors.New("release info missing asset URL or name")
	}
	expected := strings.ToLower(strings.TrimSpace(rel.ExpectedSHA256))
	if expected == "" {
		if strings.TrimSpace(rel.ChecksumsURL) == "" {
			return "", "", fmt.Errorf("missing %s URL for release %s", core.SHA256SumsAssetName, rel.Version)
		}
		var err error
		expected, err = c.fetchExpectedChecksum(ctx, rel.ChecksumsURL, rel.AssetName, token)
		if err != nil {
			return "", "", err
		}
	}

	if err := os.MkdirAll(destDir, 0o750); err != nil {
		return "", "", fmt.Errorf("create update download dir: %w", err)
	}

	accept := "application/octet-stream"
	resp, err := c.doRequest(ctx, rel.AssetURL, accept, token)
	if err != nil {
		return "", "", fmt.Errorf("download release archive %s: %w", rel.AssetName, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("download release archive %s failed with HTTP %d", rel.AssetName, resp.StatusCode)
	}

	tmpFile, err := os.CreateTemp(destDir, "orbix-release-*.download")
	if err != nil {
		return "", "", fmt.Errorf("create temp archive file: %w", err)
	}
	tmpPath := tmpFile.Name()
	keepTmp := false
	defer func() {
		_ = tmpFile.Close()
		if !keepTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	hasher := sha256.New()
	limited := io.LimitReader(resp.Body, maxArchiveDownloadBytes+1)
	written, err := io.Copy(io.MultiWriter(tmpFile, hasher), limited)
	if err != nil {
		return "", "", fmt.Errorf("write downloaded archive: %w", err)
	}
	if written > maxArchiveDownloadBytes {
		return "", "", fmt.Errorf("release archive exceeds maximum allowed size (%d bytes)", maxArchiveDownloadBytes)
	}
	if err := tmpFile.Close(); err != nil {
		return "", "", fmt.Errorf("close downloaded archive: %w", err)
	}

	actual := hex.EncodeToString(hasher.Sum(nil))
	if !strings.EqualFold(actual, expected) {
		return "", "", fmt.Errorf("sha256 verification failed for %s: expected %s, got %s", rel.AssetName, expected, actual)
	}

	finalPath := filepath.Join(destDir, filepath.Base(rel.AssetName))
	_ = os.Remove(finalPath)
	if err := os.Rename(tmpPath, finalPath); err != nil {
		return "", "", fmt.Errorf("finalize downloaded archive: %w", err)
	}
	keepTmp = true
	return finalPath, actual, nil
}

// doRequest performs an HTTP GET without leaking Authorization headers across host redirects (e.g. GitHub -> S3).
func (c *GitHubClient) doRequest(ctx context.Context, rawURL, accept, token string) (*http.Response, error) {
	parsedBase, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("parse url %q: %w", rawURL, err)
	}
	apiHost := parsedBase.Host

	clientCopy := *c.httpClient
	clientCopy.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		if !strings.EqualFold(req.URL.Host, apiHost) {
			req.Header.Del("Authorization")
		}
		return nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("User-Agent", "orbix-deploy/"+core.Version)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	if tok := strings.TrimSpace(token); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	return clientCopy.Do(req)
}
