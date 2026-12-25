package noduno

import (
	_ "embed"
	"strings"
)

//go:embed VERSION
var rawVersion string

func EmbeddedVersion() string {
	return strings.TrimSpace(rawVersion)
}
