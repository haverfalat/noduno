//go:build !js

package platform

import (
	"strings"

	"github.com/skratchdot/open-golang/open"
)

func OpenRecordingsFolder(dir string) {
	OpenLocalPath(dir)
}

func OpenLocalPath(path string) {
	p := strings.TrimSpace(path)
	if p == "" {
		return
	}
	_ = open.Start(p)
}
