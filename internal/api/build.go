package api

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/gofiber/fiber/v3"

	"noduno/internal/deployment"
	"noduno/internal/protocol"
)

var (
	buildMu    sync.Mutex
	buildCache = map[string]string{}
	buildOS    = map[string]bool{"darwin": true, "linux": true, "windows": true, "android": true}
	buildArch  = map[string]bool{"amd64": true, "arm64": true}
)

// ServerVersion is the version stamped into generated agents and advertised
// to running agents. Set NODUNO_VERSION on release.
func ServerVersion() string {
	if v := os.Getenv("NODUNO_VERSION"); v != "" {
		return v
	}
	return "dev"
}

// ServerURL is the reachable address baked into generated installers.
func ServerURL() string {
	if v := os.Getenv("NODUNO_URL"); v != "" {
		return v
	}
	return "http://127.0.0.1:8787"
}

// groupSecret returns the long-lived installer secret for a group, creating it
// on first use. Matches exact name first, then case-insensitively so URLs like
// /ambrus/windows/amd64 work for group "Ambrus".
func (s server) groupSecret(name string) (string, error) {
	var canonical, secret string
	row := s.db.Raw("select name, coalesce(secret,'') from groups where name=? or lower(name)=lower(?) order by (name=?) desc limit 1", name, name, name).Row()
	if err := row.Scan(&canonical, &secret); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", fiber.ErrNotFound
		}
		return "", err
	}
	if secret != "" {
		return secret, nil
	}
	raw := protocol.NewID()
	if err := s.db.Exec("update groups set token=?, secret=? where name=? and coalesce(secret,'')=''", digest(raw), raw, canonical).Error; err != nil {
		return "", err
	}
	return s.groupSecret(canonical)
}

// buildAgent cross-compiles cmd/agent with the group's server/secret/version
// baked in. Builds are cached per process lifetime to avoid repeated compiles.
func buildAgent(server, secret, version, goos, goarch string) (string, error) {
	key := server + "|" + secret + "|" + version + "|" + goos + "|" + goarch
	buildMu.Lock()
	defer buildMu.Unlock()
	if p, ok := buildCache[key]; ok {
		return p, nil
	}

	ext := ""
	if goos == "windows" {
		ext = ".exe"
	}
	out := filepath.Join(os.TempDir(), "noduno-agent-"+protocol.NewID()+ext)
	ld := fmt.Sprintf("-X main.cfgServer=%s -X main.cfgToken=%s -X main.cfgVersion=%s", server, secret, version)
	cmd := exec.Command("go", "build", "-trimpath", "-ldflags", ld, "-o", out, "./cmd/agent")
	if cmd.Dir = os.Getenv("NODUNO_SOURCE"); cmd.Dir == "" {
		cmd.Dir = "."
	}
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+goos, "GOARCH="+goarch)
	if goos == "darwin" && strings.HasPrefix(runtimeOS(), "darwin") {
		cmd.Env = append(cmd.Env, "CGO_ENABLED=1")
	}
	if b, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("build failed: %w: %s", err, b)
	}
	buildCache[key] = out
	return out, nil
}

func validTarget(goos, goarch string) bool {
	return buildOS[goos] && buildArch[goarch]
}

func (s server) serveAgent(c fiber.Ctx, team, goos, goarch string) error {
	if !validTarget(goos, goarch) {
		return fiber.ErrBadRequest
	}
	if goos == "android" {
		secret, err := s.groupSecret(team)
		if err != nil {
			return err
		}
		path := filepath.Join(releaseRoot(), "android-"+goarch+".json")
		var release deployment.Release
		if err := deployment.Read(path, &release); err != nil {
			path = filepath.Join(releaseRoot(), "android-arm64.json")
			if err2 := deployment.Read(path, &release); err2 != nil {
				return fiber.NewError(fiber.StatusNotFound, "Android APK release has not been uploaded yet")
			}
		}
		baseAPK := filepath.Join(releaseRoot(), release.SHA256)
		servePath := baseAPK
		// Stamp server URL + group secret into the APK Signing Block (v2/v3) so
		// Android auto-enrolls into the group without re-signing or manual token entry.
		key := "apk|" + ServerURL() + "|" + secret + "|" + release.SHA256
		buildMu.Lock()
		cached := buildCache[key]
		buildMu.Unlock()
		if cached != "" {
			if _, err := os.Stat(cached); err == nil {
				servePath = cached
			}
		}
		if servePath == baseAPK {
			out := filepath.Join(os.TempDir(), "noduno-group-"+protocol.NewID()+".apk")
			if err := deployment.WriteAPKEmbeddedConfig(baseAPK, out, deployment.EmbeddedConfig{
				Server:  ServerURL(),
				Token:   secret,
				Version: release.Version,
			}); err == nil {
				buildMu.Lock()
				buildCache[key] = out
				buildMu.Unlock()
				servePath = out
			}
		}
		c.Set("Content-Type", "application/vnd.android.package-archive")
		c.Set("Content-Disposition", `attachment; filename="noduno-agent-android.apk"`)
		return c.SendFile(servePath)
	}
	secret, err := s.groupSecret(team)
	if err != nil {
		return err
	}
	// Prefer stamping the latest prebuilt release binary with an embedded group config trailer
	// so new installs always get the latest GitHub Release without requiring Go on the server.
	var path string
	manifestPath := filepath.Join(releaseRoot(), goos+"-"+goarch+".json")
	var rel deployment.Release
	if err := deployment.Read(manifestPath, &rel); err == nil && rel.SHA256 != "" {
		baseBin := filepath.Join(releaseRoot(), rel.SHA256)
		if st, serr := os.Stat(baseBin); serr == nil && st.Size() > 0 {
			key := "trailer|" + ServerURL() + "|" + secret + "|" + rel.SHA256 + "|" + goos + "|" + goarch
			buildMu.Lock()
			cached := buildCache[key]
			buildMu.Unlock()
			if cached != "" {
				if _, err := os.Stat(cached); err == nil {
					path = cached
				}
			}
			if path == "" {
				ext := ""
				if goos == "windows" {
					ext = ".exe"
				}
				out := filepath.Join(os.TempDir(), "noduno-group-"+protocol.NewID()+ext)
				if err := deployment.WriteEmbeddedConfig(baseBin, out, deployment.EmbeddedConfig{
					Server:  ServerURL(),
					Token:   secret,
					Version: rel.Version,
				}); err == nil {
					buildMu.Lock()
					buildCache[key] = out
					buildMu.Unlock()
					path = out
				}
			}
		}
	}
	if path == "" {
		path, err = buildAgent(ServerURL(), secret, ServerVersion(), goos, goarch)
		if err != nil {
			return fiber.NewError(fiber.StatusInternalServerError, err.Error())
		}
	}
	name := "noduno-agent-" + goos + "-" + goarch
	if goos == "windows" {
		name += ".exe"
	}
	c.Set("Content-Type", "application/octet-stream")
	c.Set("Content-Disposition", `attachment; filename="`+name+`"`)
	return c.SendFile(path)
}

// publicGroupBinary serves a self-enrolling installer for a group without requiring authentication.
// Supports platform aliases (mac/macos -> darwin, win -> windows, apk -> android) and arch aliases (x64/x86_64 -> amd64, aarch64 -> arm64).
func (s server) publicGroupBinary(c fiber.Ctx) error {
	groupID := strings.TrimSpace(c.Params("groupid"))
	if unescaped, err := url.PathUnescape(groupID); err == nil {
		groupID = strings.TrimSpace(unescaped)
	}
	goos := strings.ToLower(strings.TrimSpace(c.Params("platform")))
	switch goos {
	case "mac", "macos":
		goos = "darwin"
	case "win":
		goos = "windows"
	case "apk":
		goos = "android"
	}
	goarch := strings.ToLower(strings.TrimSpace(c.Params("arch")))
	switch goarch {
	case "x64", "x86_64":
		goarch = "amd64"
	case "aarch64":
		goarch = "arm64"
	case "":
		if goos == "android" {
			goarch = "arm64"
		}
	}
	return s.serveAgent(c, groupID, goos, goarch)
}

// groupBinary builds a self-enrolling installer for a group. Caller must be an
// operator on the group (or a server admin).
func (s server) groupBinary(c fiber.Ctx) error {
	team := c.Params("name")
	ok, err := s.canManageGroup(c, team)
	if err != nil {
		return err
	}
	if !ok {
		return fiber.ErrForbidden
	}
	return s.serveAgent(c, team, c.Params("os"), c.Params("arch"))
}

// agentBinary lets a trusted agent fetch a fresh build of itself for updates.
func (s server) agentBinary(c fiber.Ctx) error {
	id, err := s.deviceByDigest(c)
	if err != nil {
		return err
	}
	var team string
	row := s.db.Raw("select team from devices where id=?", id).Row()
	if err := row.Scan(&team); err != nil {
		return err
	}
	return s.serveAgent(c, team, c.Params("os"), c.Params("arch"))
}

func runtimeOS() string { return runtime.GOOS }
