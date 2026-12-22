package api

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v3"
	"noduno/internal/deployment"
)

type ghReleasePayload struct {
	TagName string `json:"tag_name"`
	Assets  []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

type ghManifest struct {
	Version string `json:"version"`
	Assets  []struct {
		Name   string `json:"name"`
		Kind   string `json:"kind"`
		OS     string `json:"os"`
		Arch   string `json:"arch"`
		SHA256 string `json:"sha256"`
		Size   int64  `json:"size"`
	} `json:"assets"`
}

type GitHubSyncStatus struct {
	Repo        string   `json:"repo"`
	AutoSync    bool     `json:"auto_sync"`
	Interval    string   `json:"interval"`
	LastChecked string   `json:"last_checked,omitempty"`
	LastVersion string   `json:"last_version,omitempty"`
	Updated     []string `json:"updated,omitempty"`
	Skipped     []string `json:"skipped,omitempty"`
	LastError   string   `json:"last_error,omitempty"`
	APIRestart  bool     `json:"api_restart,omitempty"`
}

var ghSyncState struct {
	mu     sync.Mutex
	status GitHubSyncStatus
}

const defaultGitHubRepo = "haverfalat/noduno"

func configuredGitHubRepo() string {
	if r := strings.TrimSpace(os.Getenv("NODUNO_GITHUB_REPO")); r != "" {
		return r
	}
	return defaultGitHubRepo
}

func (s server) startGitHubSync() {
	repo := configuredGitHubRepo()
	if repo == "" || strings.EqualFold(os.Getenv("NODUNO_AUTO_SYNC"), "false") {
		return
	}
	interval := 15 * time.Minute
	if raw := strings.TrimSpace(os.Getenv("NODUNO_SYNC_INTERVAL")); raw != "" {
		if d, err := time.ParseDuration(raw); err == nil && d >= time.Minute {
			interval = d
		}
	}
	ghSyncState.mu.Lock()
	ghSyncState.status.Repo = repo
	ghSyncState.status.AutoSync = true
	ghSyncState.status.Interval = interval.String()
	ghSyncState.mu.Unlock()

	go func() {
		// Initial check 10s after boot, then on interval.
		time.Sleep(10 * time.Second)
		_, _ = s.runGitHubSync(repo, "system")
		tick := time.NewTicker(interval)
		defer tick.Stop()
		for range tick.C {
			_, _ = s.runGitHubSync(repo, "system")
		}
	}()
}

func (s server) githubSyncStatus(c fiber.Ctx) error {
	ghSyncState.mu.Lock()
	st := ghSyncState.status
	ghSyncState.mu.Unlock()
	if st.Repo == "" {
		st.Repo = configuredGitHubRepo()
	}
	return c.JSON(st)
}

func (s server) triggerGitHubSync(c fiber.Ctx) error {
	var body struct {
		Repo string `json:"repo"`
	}
	_ = json.Unmarshal(c.BodyRaw(), &body)
	repo := strings.TrimSpace(body.Repo)
	if repo == "" {
		repo = configuredGitHubRepo()
	}
	if repo == "" {
		return fiber.NewError(fiber.StatusBadRequest, "NODUNO_GITHUB_REPO is not configured (e.g. owner/noduno)")
	}
	res, err := s.runGitHubSync(repo, current(c).Username)
	if err != nil {
		return fiber.NewError(fiber.StatusBadGateway, err.Error())
	}
	return c.JSON(res)
}

func (s server) runGitHubSync(repo, actor string) (GitHubSyncStatus, error) {
	ghSyncState.mu.Lock()
	ghSyncState.status.Repo = repo
	ghSyncState.mu.Unlock()

	client := &http.Client{Timeout: 2 * time.Minute}
	req, err := http.NewRequest("GET", "https://api.github.com/repos/"+repo+"/releases/latest", nil)
	if err != nil {
		return GitHubSyncStatus{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "noduno-api-ota-sync")
	if tok := strings.TrimSpace(os.Getenv("NODUNO_GITHUB_TOKEN")); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := client.Do(req)
	if err != nil {
		s.saveSyncResult("", nil, nil, err.Error(), false)
		return GitHubSyncStatus{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		e := fmt.Errorf("github releases API HTTP %d", resp.StatusCode)
		s.saveSyncResult("", nil, nil, e.Error(), false)
		return GitHubSyncStatus{}, e
	}
	var rel ghReleasePayload
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		s.saveSyncResult("", nil, nil, err.Error(), false)
		return GitHubSyncStatus{}, err
	}

	assetURLs := map[string]string{}
	for _, a := range rel.Assets {
		assetURLs[a.Name] = a.BrowserDownloadURL
	}
	manifestURL := assetURLs["noduno-manifest.json"]
	if manifestURL == "" {
		e := fmt.Errorf("release %s does not include noduno-manifest.json", rel.TagName)
		s.saveSyncResult(rel.TagName, nil, nil, e.Error(), false)
		return GitHubSyncStatus{}, e
	}

	mBytes, err := downloadBytes(client, manifestURL)
	if err != nil {
		s.saveSyncResult(rel.TagName, nil, nil, err.Error(), false)
		return GitHubSyncStatus{}, err
	}
	var man ghManifest
	if err := json.Unmarshal(mBytes, &man); err != nil {
		s.saveSyncResult(rel.TagName, nil, nil, err.Error(), false)
		return GitHubSyncStatus{}, err
	}
	ver := man.Version
	if ver == "" {
		ver = strings.TrimPrefix(rel.TagName, "v")
	}

	root := releaseRoot()
	var updated, skipped []string
	apiRestart := false

	for _, a := range man.Assets {
		dlURL := assetURLs[a.Name]
		if dlURL == "" {
			continue
		}
		switch a.Kind {
		case "agent", "admin":
			if !validTarget(a.OS, a.Arch) {
				continue
			}
			mName := a.OS + "-" + a.Arch + ".json"
			if a.Kind == "admin" {
				mName = "admin-" + mName
			}
			var cur deployment.Release
			if err := deployment.Read(filepath.Join(root, mName), &cur); err == nil {
				if strings.EqualFold(cur.SHA256, a.SHA256) || (cur.Version != "" && compareSemver(ver, cur.Version) < 0) {
					skipped = append(skipped, a.Kind+"/"+a.OS+"/"+a.Arch)
					continue
				}
			}
			data, err := downloadVerified(client, dlURL, a.SHA256)
			if err != nil {
				continue
			}
			if _, err := storeReleaseBinary(a.Kind, a.OS, a.Arch, ver, data); err == nil {
				updated = append(updated, a.Kind+"/"+a.OS+"/"+a.Arch)
			}
		case "web":
			webDir := strings.TrimSpace(os.Getenv("NODUNO_WEB_DIR"))
			if webDir == "" {
				continue
			}
			marker := filepath.Join(webDir, ".gh_sha256")
			if cur, err := os.ReadFile(marker); err == nil && strings.TrimSpace(string(cur)) == a.SHA256 {
				skipped = append(skipped, "web")
				continue
			}
			data, err := downloadVerified(client, dlURL, a.SHA256)
			if err != nil {
				continue
			}
			if err := extractTarGz(data, webDir); err == nil {
				_ = os.WriteFile(marker, []byte(a.SHA256), 0644)
				updated = append(updated, "web")
			}
		case "api":
			if !strings.EqualFold(os.Getenv("NODUNO_SELF_UPDATE_API"), "true") {
				continue
			}
			if a.OS != runtime.GOOS || a.Arch != runtime.GOARCH {
				continue
			}
			exe, err := os.Executable()
			if err != nil {
				continue
			}
			if curData, err := os.ReadFile(exe); err == nil {
				sum := sha256.Sum256(curData)
				if strings.EqualFold(hex.EncodeToString(sum[:]), a.SHA256) {
					skipped = append(skipped, "api")
					continue
				}
			}
			data, err := downloadVerified(client, dlURL, a.SHA256)
			if err != nil {
				continue
			}
			tmp := exe + ".gh-new"
			if os.WriteFile(tmp, data, 0755) == nil && os.Rename(tmp, exe) == nil {
				updated = append(updated, "api")
				apiRestart = true
			}
		}
	}

	if len(updated) > 0 {
		s.changes.notify()
		s.recordEvent(auditInput{
			Username: actor,
			Action:   "release.github.sync",
			Result:   "ok",
			Category: "system",
			Severity: "INFO",
			Metadata: map[string]any{"repo": repo, "version": ver, "updated": updated},
		})
	}
	st := s.saveSyncResult(ver, updated, skipped, "", apiRestart)
	if apiRestart {
		go func() {
			time.Sleep(1500 * time.Millisecond)
			os.Exit(0)
		}()
	}
	return st, nil
}

func (s server) saveSyncResult(ver string, updated, skipped []string, errMsg string, apiRestart bool) GitHubSyncStatus {
	ghSyncState.mu.Lock()
	defer ghSyncState.mu.Unlock()
	ghSyncState.status.LastChecked = time.Now().UTC().Format("2006-01-02 15:04:05")
	if ver != "" {
		ghSyncState.status.LastVersion = ver
	}
	ghSyncState.status.Updated = updated
	ghSyncState.status.Skipped = skipped
	ghSyncState.status.LastError = errMsg
	ghSyncState.status.APIRestart = apiRestart
	return ghSyncState.status
}

func downloadBytes(c *http.Client, rawURL string) ([]byte, error) {
	resp, err := c.Get(rawURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("download HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

func downloadVerified(c *http.Client, rawURL, expectedSHA string) ([]byte, error) {
	data, err := downloadBytes(c, rawURL)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	got := hex.EncodeToString(sum[:])
	if expectedSHA != "" && !strings.EqualFold(got, expectedSHA) {
		return nil, fmt.Errorf("sha256 mismatch: got %s want %s", got, expectedSHA)
	}
	return data, nil
}

func extractTarGz(data []byte, destDir string) error {
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	if err := os.MkdirAll(destDir, 0755); err != nil {
		return err
	}
	cleanDest := filepath.Clean(destDir) + string(os.PathSeparator)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		target := filepath.Join(destDir, filepath.Clean(hdr.Name))
		if !strings.HasPrefix(target, cleanDest) {
			continue
		}
		if hdr.Typeflag == tar.TypeDir {
			_ = os.MkdirAll(target, 0755)
			continue
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		_ = os.MkdirAll(filepath.Dir(target), 0755)
		tmp := target + ".tmp"
		f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
		if err != nil {
			return err
		}
		_, cerr := io.Copy(f, tr)
		f.Close()
		if cerr != nil {
			_ = os.Remove(tmp)
			return cerr
		}
		if err := os.Rename(tmp, target); err != nil {
			return err
		}
	}
	return nil
}

// compareSemver compares two dot-separated version strings (ignoring leading "v").
// Returns -1 if a < b, 0 if equal, +1 if a > b.
func compareSemver(a, b string) int {
	parse := func(v string) []int {
		v = strings.TrimPrefix(strings.TrimSpace(v), "v")
		if idx := strings.IndexAny(v, "-+"); idx >= 0 {
			v = v[:idx]
		}
		parts := strings.Split(v, ".")
		nums := make([]int, 0, len(parts))
		for _, p := range parts {
			var n int
			for _, ch := range p {
				if ch >= '0' && ch <= '9' {
					n = n*10 + int(ch-'0')
				} else {
					break
				}
			}
			nums = append(nums, n)
		}
		return nums
	}
	pa, pb := parse(a), parse(b)
	maxLen := len(pa)
	if len(pb) > maxLen {
		maxLen = len(pb)
	}
	for i := 0; i < maxLen; i++ {
		va, vb := 0, 0
		if i < len(pa) {
			va = pa[i]
		}
		if i < len(pb) {
			vb = pb[i]
		}
		if va < vb {
			return -1
		}
		if va > vb {
			return 1
		}
	}
	return 0
}
