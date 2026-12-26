package deployment

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func InstanceID(server string) string {
	norm := strings.ToLower(strings.TrimRight(strings.TrimSpace(server), "/"))
	if norm == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(norm))
	return hex.EncodeToString(sum[:4])
}

func ServerHostLabel(server string) string {
	if u, err := url.Parse(strings.TrimSpace(server)); err == nil && u.Host != "" {
		return u.Host
	}
	return strings.TrimSpace(server)
}

func InstanceRoot(instanceID string, userMode bool) string {
	base := Root()
	if userMode {
		base = UserRoot()
	}
	if strings.TrimSpace(instanceID) == "" {
		return base
	}
	return filepath.Join(base, "instances", strings.TrimSpace(instanceID))
}

func ResolveInstance(server string, userMode bool) (instanceID, root string) {
	base := Root()
	if userMode {
		base = UserRoot()
	}
	norm := strings.ToLower(strings.TrimRight(strings.TrimSpace(server), "/"))
	if norm == "" {
		return "", base
	}
	var legacy Config
	if err := Read(filepath.Join(base, "config.json"), &legacy); err == nil {
		if strings.ToLower(strings.TrimRight(strings.TrimSpace(legacy.Server), "/")) == norm {
			return "", base
		}
	}
	id := InstanceID(server)
	return id, filepath.Join(base, "instances", id)
}

type Config struct {
	Server         string `json:"server"`
	Token          string `json:"token"`
	UID            string `json:"uid"`
	Bootstrap      string `json:"bootstrap"`
	ProfileID      int64  `json:"profile_id,omitempty"`
	ProfileVersion int    `json:"profile_version,omitempty"`
	InstallID      string `json:"install_id,omitempty"`
}
type State struct{ Active, Previous, Pending, Rejected string }

func Root() string {
	switch runtime.GOOS {
	case "windows":
		return filepath.Join(os.Getenv("ProgramData"), "Noduno")
	case "darwin":
		return "/Library/Application Support/Noduno"
	default:
		return "/var/lib/noduno"
	}
}
func Read(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}
func Write(path string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".state-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		dir, err := os.Open(filepath.Dir(path))
		if err != nil {
			return err
		}
		defer dir.Close()
		return dir.Sync()
	}
	return nil
}
