package platform

import "noduno/pkg/buildinfo"

func CurrentAdminVersion() string { return buildinfo.Current() }

type AdminManifest struct {
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
	Path    string `json:"path"`
}
