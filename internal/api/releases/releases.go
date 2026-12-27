package releases

import (
	"crypto/sha256"
	"encoding/hex"
	"noduno/internal/api/core"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"noduno/pkg/deployment"
	"noduno/pkg/protocol"
)

func releaseRoot() string {
	if path := os.Getenv("NODUNO_RELEASES"); path != "" {
		return path
	}
	return ".local/releases"
}
func (s *Handler) releasePath(c fiber.Ctx) (string, error) {
	if _, err := s.DeviceByDigest(c); err != nil {
		return "", err
	}
	if !validTarget(c.Params("os"), c.Params("arch")) {
		return "", fiber.ErrBadRequest
	}
	return filepath.Join(releaseRoot(), c.Params("os")+"-"+c.Params("arch")), nil
}
func (s *Handler) updateManifest(c fiber.Ctx) error {
	path, err := s.releasePath(c)
	if err != nil {
		return err
	}
	var release deployment.Release
	if err := deployment.Read(path+".json", &release); os.IsNotExist(err) {
		return c.JSON(deployment.Release{})
	} else if err != nil {
		return err
	}
	release.Path = "/agent/release/" + c.Params("os") + "/" + c.Params("arch")
	return c.JSON(release)
}
func (s *Handler) releaseBinary(c fiber.Ctx) error {
	path, err := s.releasePath(c)
	if err != nil {
		return err
	}
	var release deployment.Release
	if err := deployment.Read(path+".json", &release); err != nil {
		return fiber.ErrNotFound
	}
	hash := c.Query("sha256", release.SHA256)
	if len(hash) != 64 {
		return fiber.ErrBadRequest
	}
	if _, err := hex.DecodeString(hash); err != nil {
		return fiber.ErrBadRequest
	}
	return c.SendFile(filepath.Join(releaseRoot(), hash))
}
func (s *Handler) publishRelease(c fiber.Ctx) error {
	if !validTarget(c.Params("os"), c.Params("arch")) {
		return fiber.ErrBadRequest
	}
	version := c.Query("version")
	if !core.ValidName.MatchString(version) || len(c.BodyRaw()) == 0 {
		return fiber.ErrBadRequest
	}
	kind := strings.ToLower(strings.TrimSpace(c.Query("kind", "agent")))
	if kind != "agent" && kind != "admin" {
		return fiber.ErrBadRequest
	}
	data := c.BodyRaw()
	if _, err := storeReleaseBinary(kind, c.Params("os"), c.Params("arch"), version, data); err != nil {
		return err
	}
	s.RecordAudit(core.Current(c).Username, 0, "release.publish "+kind+"/"+c.Params("os")+"/"+c.Params("arch")+"@"+version, "", "ok", "")
	s.Changes.Notify()
	return nil
}

func storeReleaseBinary(kind, osName, arch, version string, data []byte) (string, error) {
	root := releaseRoot()
	if err := os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])

	path := filepath.Join(root, hash)
	if _, err := os.Stat(path); os.IsNotExist(err) {
		f, err := os.CreateTemp(root, "upload-")
		if err != nil {
			return "", err
		}
		defer os.Remove(f.Name())
		_, err = f.Write(data)
		if err == nil {
			err = f.Sync()
		}
		f.Close()
		if err != nil {
			return "", err
		}
		if err := os.Rename(f.Name(), path); err != nil {
			return "", err
		}
	}
	manifestName := osName + "-" + arch + ".json"
	if kind == "admin" {
		manifestName = "admin-" + manifestName
	}
	if err := deployment.Write(filepath.Join(root, manifestName), deployment.Release{Version: version, SHA256: hash}); err != nil {
		return "", err
	}
	pruneUnreferencedReleases(root)
	return hash, nil
}

// pruneUnreferencedReleases removes SHA-256 release blobs no longer referenced
// by any manifest in root (keeping blobs modified within the last 10 minutes so
// in-flight downloads of a just-replaced release can finish cleanly).
func pruneUnreferencedReleases(root string) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	keep := map[string]bool{}
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".json") {
			continue
		}
		var rel deployment.Release
		if err := deployment.Read(filepath.Join(root, ent.Name()), &rel); err == nil && rel.SHA256 != "" {
			keep[strings.ToLower(rel.SHA256)] = true
		}
	}
	cutoff := time.Now().Add(-10 * time.Minute)
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		name := ent.Name()
		if len(name) != 64 {
			continue
		}
		if _, err := hex.DecodeString(name); err != nil {
			continue
		}
		if keep[strings.ToLower(name)] {
			continue
		}
		if info, err := ent.Info(); err == nil && info.ModTime().After(cutoff) {
			continue
		}
		_ = os.Remove(filepath.Join(root, name))
	}
}

func normalizePlatformArch(rawOS, rawArch string) (string, string) {
	goos := strings.ToLower(strings.TrimSpace(rawOS))
	switch goos {
	case "mac", "macos":
		goos = "darwin"
	case "win":
		goos = "windows"
	}
	goarch := strings.ToLower(strings.TrimSpace(rawArch))
	switch goarch {
	case "x64", "x86_64":
		goarch = "amd64"
	case "aarch64":
		goarch = "arm64"
	}
	return goos, goarch
}

func (s *Handler) adminUpdateManifest(c fiber.Ctx) error {
	goos, goarch := normalizePlatformArch(c.Params("os"), c.Params("arch"))
	if !validTarget(goos, goarch) {
		return fiber.ErrBadRequest
	}
	path := filepath.Join(releaseRoot(), "admin-"+goos+"-"+goarch+".json")
	var release deployment.Release
	if err := deployment.Read(path, &release); os.IsNotExist(err) {
		return c.JSON(deployment.Release{})
	} else if err != nil {
		return err
	}
	release.Path = "/admin/release/" + goos + "/" + goarch
	return c.JSON(release)
}

func (s *Handler) adminReleaseBinary(c fiber.Ctx) error {
	goos, goarch := normalizePlatformArch(c.Params("os"), c.Params("arch"))
	if !validTarget(goos, goarch) {
		return fiber.ErrBadRequest
	}
	path := filepath.Join(releaseRoot(), "admin-"+goos+"-"+goarch+".json")
	var release deployment.Release
	if err := deployment.Read(path, &release); err != nil {
		return fiber.ErrNotFound
	}
	hash := c.Query("sha256", release.SHA256)
	if len(hash) != 64 {
		return fiber.ErrBadRequest
	}
	if _, err := hex.DecodeString(hash); err != nil {
		return fiber.ErrBadRequest
	}
	baseBin := filepath.Join(releaseRoot(), hash)
	servePath := baseBin
	if strings.HasPrefix(c.Path(), "/admin/installer/") {
		srvURL := requestServerURL(c)
		if srvURL != "" {
			key := "admin-trailer|" + srvURL + "|" + hash + "|" + goos + "|" + goarch
			buildMu.Lock()
			cached := buildCache[key]
			buildMu.Unlock()
			if cached != "" {
				if _, err := os.Stat(cached); err == nil {
					servePath = cached
				}
			}
			if servePath == baseBin {
				ext := ""
				if goos == "windows" {
					ext = ".exe"
				}
				out := filepath.Join(os.TempDir(), "noduno-admin-inst-"+protocol.NewID()+ext)
				if err := deployment.WriteEmbeddedConfig(baseBin, out, deployment.EmbeddedConfig{
					Server:  srvURL,
					Version: release.Version,
				}); err == nil {
					buildMu.Lock()
					buildCache[key] = out
					buildMu.Unlock()
					servePath = out
				}
			}
		}
	}
	filename := "noduno-admin-" + goos + "-" + goarch
	if goos == "windows" {
		filename += ".exe"
	}
	c.Set("Content-Type", "application/octet-stream")
	c.Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	return c.SendFile(servePath)
}

func (s *Handler) listReleases(c fiber.Ctx) error {
	root := releaseRoot()
	entries, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		return c.JSON([]protocol.ReleaseInfo{})
	}
	if err != nil {
		return err
	}
	out := []protocol.ReleaseInfo{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		base := strings.TrimSuffix(e.Name(), ".json")
		kind := "agent"
		if strings.HasPrefix(base, "admin-") {
			kind = "admin"
			base = strings.TrimPrefix(base, "admin-")
		}
		parts := strings.SplitN(base, "-", 2)
		if len(parts) != 2 {
			continue
		}
		var rel deployment.Release
		if err := deployment.Read(filepath.Join(root, e.Name()), &rel); err != nil {
			continue
		}
		info := protocol.ReleaseInfo{
			Kind:    kind,
			OS:      parts[0],
			Arch:    parts[1],
			Version: rel.Version,
			SHA256:  rel.SHA256,
		}
		if fi, err := e.Info(); err == nil {
			info.Updated = fi.ModTime().UTC().Format("2006-01-02 15:04:05")
		}
		if binInfo, err := os.Stat(filepath.Join(root, rel.SHA256)); err == nil {
			info.Size = binInfo.Size()
		}
		out = append(out, info)
	}
	return c.JSON(out)
}
