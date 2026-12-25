package openurl

import (
	"fmt"
	"strings"

	"github.com/skratchdot/open-golang/open"
)

func OpenPath(path string) error {
	p := strings.TrimSpace(path)
	if p == "" {
		return fmt.Errorf("empty path")
	}
	return open.Start(p)
}
