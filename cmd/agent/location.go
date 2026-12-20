//go:build (darwin && !cgo) || (!darwin && !linux && !windows)

package main

import "noduno/internal/protocol"

func getDeviceLocation() protocol.LocationInfo {
	return protocol.LocationInfo{
		Available:        false,
		Source:           "unavailable",
		Provider:         "none",
		PermissionStatus: "unsupported",
		Error:            "Native location services are not available on this build/platform",
	}
}
