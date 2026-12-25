//go:build !linux

package netctl

import (
	"noduno/pkg/protocol"
)

func vpnRoutes(_ protocol.VPNRoutesFrame) (protocol.VPNRoutesFrame, error) {
	return protocol.VPNRoutesFrame{
		Kind:     "settings",
		Settings: &protocol.VPNRouteSettings{},
		Revision: "native",
	}, nil
}
