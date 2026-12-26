package screen

import (
	"os"
	"strings"
	"sync/atomic"
)

var forceHeadless atomic.Bool

func SetForceHeadless(v bool) {
	forceHeadless.Store(v)
}

func IsHeadless() bool {
	if forceHeadless.Load() {
		return true
	}
	env := strings.ToLower(strings.TrimSpace(os.Getenv("NODUNO_HEADLESS")))
	if env == "1" || env == "true" || env == "yes" {
		return true
	}
	return platformIsHeadless()
}
