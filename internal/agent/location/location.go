//go:build (darwin && !cgo) || (!darwin && !linux && !windows)

package location

import "noduno/pkg/protocol"

func Get() protocol.LocationInfo {
	return protocol.LocationInfo{
		Available:        false,
		Source:           "unavailable",
		Provider:         "none",
		PermissionStatus: "unsupported",
		Error:            "Native location services are not available on this build/platform",
	}
}
