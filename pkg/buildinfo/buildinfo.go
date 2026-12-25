package buildinfo

import (
	"strings"

	"noduno"
)

var Version string

func Current() string {
	if v := strings.TrimSpace(Version); v != "" {
		return v
	}
	if v := noduno.EmbeddedVersion(); v != "" {
		return v
	}
	return "0.0.0-dev"
}
