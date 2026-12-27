//go:build (!windows && !darwin && !linux) || (darwin && !cgo)

package activity

import "time"

func idleDuration() time.Duration {
	return 0
}
