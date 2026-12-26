//go:build (!windows && !darwin) || (darwin && !cgo)

package activity

import "time"

func idleDuration() time.Duration {
	return 0
}
