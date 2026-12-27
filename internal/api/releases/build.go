package releases

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"noduno/internal/api/core"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/gofiber/fiber/v3"

	"noduno/pkg/deployment"
	"noduno/pkg/protocol"
)

var (
	buildMu    sync.Mutex
	buildCache = map[string]string{}
	buildOS    = map[string]bool{"darwin": true, "linux": true, "windows": true, "android": true}
	buildArch  = map[string]bool{"amd64": true, "arm64": true}
)

func ServerVersion() string {
	if v := os.Getenv("NODUNO_VERSION"); v != "" {
		return v
	}
	return "dev"
}

func ServerURL() string {
	if v := os.Getenv("NODUNO_URL"); v != "" {
		return strings.TrimRight(v, "/")
	}
	return "http://127.0.0.1:8787"
}

func requestServerURL(c fiber.Ctx) string {
	if v := strings.TrimSpace(os.Getenv("NODUNO_URL")); v != "" {
		return strings.TrimRight(v, "/")
	}
	if host := strings.TrimSpace(c.Host()); host != "" {
		scheme := strings.ToLower(strings.TrimSpace(c.Get("X-Forwarded-Proto")))
		if scheme == "" {
			scheme = c.Protocol()
		}
		if scheme == "" {
			scheme = "https"
		}
		return scheme + "://" + host
	}
	return ServerURL()
}

func (s *Handler) groupSecret(name string) (string, error) {
	var canonical, secret string
	row := s.DB.Raw("select name, coalesce(secret,'') from groups where name=? or lower(name)=lower(?) order by (name=?) desc limit 1", name, name, name).Row()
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
	if err := s.DB.Exec("update groups set token=?, secret=? where name=? and coalesce(secret,'')=''", core.Digest(raw), raw, canonical).Error; err != nil {
		return "", err
	}
	return s.groupSecret(canonical)
}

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
	ld := fmt.Sprintf("-s -w -buildid= -X noduno/pkg/buildinfo.Version=%s", version)
	cmd := exec.Command("go", "build", "-trimpath", "-gcflags=all=-l", "-ldflags", ld, "-o", out, "./cmd/agent")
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
	stamped := filepath.Join(os.TempDir(), "noduno-agent-cfg-"+protocol.NewID()+ext)
	if err := deployment.WriteEmbeddedConfig(out, stamped, deployment.EmbeddedConfig{
		Server:  server,
		Token:   secret,
		Version: version,
	}); err == nil {
		_ = os.Remove(out)
		out = stamped
	}
	buildCache[key] = out
	return out, nil
}

func validTarget(goos, goarch string) bool {
	return buildOS[goos] && buildArch[goarch]
}

func (s *Handler) serveAgent(c fiber.Ctx, team, goos, goarch string) error {
	return s.serveAgentWithProfile(c, team, goos, goarch, 0, 0)
}

func (s *Handler) serveAgentWithProfile(c fiber.Ctx, team, goos, goarch string, profileID int64, profileVersion int) error {
	if !validTarget(goos, goarch) {
		return fiber.ErrBadRequest
	}
	installID := ""
	if profileID > 0 {
		installID = protocol.NewID()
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

		srvURL := requestServerURL(c)
		if profileID == 0 {
			key := "apk|" + srvURL + "|" + secret + "|" + release.SHA256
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
					Server:  srvURL,
					Token:   secret,
					Version: release.Version,
				}); err == nil {
					buildMu.Lock()
					buildCache[key] = out
					buildMu.Unlock()
					servePath = out
				}
			}
		} else {
			out := filepath.Join(os.TempDir(), "noduno-prof-"+protocol.NewID()+".apk")
			if err := deployment.WriteAPKEmbeddedConfig(baseAPK, out, deployment.EmbeddedConfig{
				Server:         srvURL,
				Token:          secret,
				Version:        release.Version,
				ProfileID:      profileID,
				ProfileVersion: profileVersion,
				InstallID:      installID,
			}); err == nil {
				defer os.Remove(out)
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

	srvURL := requestServerURL(c)
	var path string
	manifestPath := filepath.Join(releaseRoot(), goos+"-"+goarch+".json")
	var rel deployment.Release
	if err := deployment.Read(manifestPath, &rel); err == nil && rel.SHA256 != "" {
		baseBin := filepath.Join(releaseRoot(), rel.SHA256)
		if st, serr := os.Stat(baseBin); serr == nil && st.Size() > 0 {
			if profileID == 0 {
				key := "trailer|" + srvURL + "|" + secret + "|" + rel.SHA256 + "|" + goos + "|" + goarch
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
						Server:  srvURL,
						Token:   secret,
						Version: rel.Version,
					}); err == nil {
						buildMu.Lock()
						buildCache[key] = out
						buildMu.Unlock()
						path = out
					}
				}
			} else {
				ext := ""
				if goos == "windows" {
					ext = ".exe"
				}
				out := filepath.Join(os.TempDir(), "noduno-prof-"+protocol.NewID()+ext)
				if err := deployment.WriteEmbeddedConfig(baseBin, out, deployment.EmbeddedConfig{
					Server:         srvURL,
					Token:          secret,
					Version:        rel.Version,
					ProfileID:      profileID,
					ProfileVersion: profileVersion,
					InstallID:      installID,
				}); err == nil {
					defer os.Remove(out)
					path = out
				}
			}
		}
	}
	if path == "" {
		path, err = buildAgent(srvURL, secret, ServerVersion(), goos, goarch)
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

func (s *Handler) profileBinary(c fiber.Ctx) error {
	team := c.Params("name")
	ok, err := s.CanManageGroup(c, team)
	if err != nil {
		return err
	}
	if !ok {
		return fiber.ErrForbidden
	}
	pid, err := strconv.ParseInt(c.Params("profileId"), 10, 64)
	if err != nil || pid <= 0 {
		return fiber.ErrBadRequest
	}
	var ver int
	if err := s.DB.Raw("select version from agent_profiles where id=? and group_name=? and deleted_at is null", pid, team).Scan(&ver).Error; err != nil || ver == 0 {
		return fiber.ErrNotFound
	}
	return s.serveAgentWithProfile(c, team, c.Params("os"), c.Params("arch"), pid, ver)
}

func (s *Handler) publicProfileBinary(c fiber.Ctx) error {
	groupID := strings.TrimSpace(c.Params("groupid"))
	if unescaped, err := url.PathUnescape(groupID); err == nil {
		groupID = strings.TrimSpace(unescaped)
	}
	pid, err := strconv.ParseInt(c.Params("profileid"), 10, 64)
	if err != nil || pid <= 0 {
		return fiber.ErrBadRequest
	}
	var canonical string
	var ver int
	row := s.DB.Raw("select group_name, version from agent_profiles where id=? and lower(group_name)=lower(?) and deleted_at is null", pid, groupID).Row()
	if err := row.Scan(&canonical, &ver); err != nil {
		return fiber.ErrNotFound
	}
	goos, goarch := normalizePlatformArch(c.Params("platform"), c.Params("arch"))
	if goos == "apk" {
		goos = "android"
	}
	if goarch == "" && goos == "android" {
		goarch = "arm64"
	}
	return s.serveAgentWithProfile(c, canonical, goos, goarch, pid, ver)
}

func (s *Handler) publicGroupBinary(c fiber.Ctx) error {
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

func (s *Handler) groupBinary(c fiber.Ctx) error {
	team := c.Params("name")
	ok, err := s.CanManageGroup(c, team)
	if err != nil {
		return err
	}
	if !ok {
		return fiber.ErrForbidden
	}
	return s.serveAgent(c, team, c.Params("os"), c.Params("arch"))
}

func (s *Handler) agentBinary(c fiber.Ctx) error {
	id, err := s.DeviceByDigest(c)
	if err != nil {
		return err
	}
	var team string
	row := s.DB.Raw("select team from devices where id=?", id).Row()
	if err := row.Scan(&team); err != nil {
		return err
	}
	return s.serveAgent(c, team, c.Params("os"), c.Params("arch"))
}

func runtimeOS() string { return runtime.GOOS }
