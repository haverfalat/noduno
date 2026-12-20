//go:build !linux

package main

import (
	"noduno/internal/protocol"
)

func vpnRoutes(_ protocol.VPNRoutesFrame) (protocol.VPNRoutesFrame, error) {
	return protocol.VPNRoutesFrame{
		Kind:     "settings",
		Settings: &protocol.VPNRouteSettings{},
		Revision: "native",
	}, nil
}
