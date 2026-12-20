package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"noduno/internal/protocol"
)

var vpnRoutesLock sync.Mutex

func supportsVPNRoutes() bool {
	return true
}

func vpnRoutes(req protocol.VPNRoutesFrame) (protocol.VPNRoutesFrame, error) {
	vpnRoutesLock.Lock()
	defer vpnRoutesLock.Unlock()
	current, err := readVPNRoutes()
	if err != nil {
		return protocol.VPNRoutesFrame{}, err
	}
	result := protocol.VPNRoutesFrame{Kind: "settings", Settings: &current, Revision: vpnRevision(current)}
	if req.Kind == "get" {
		return result, nil
	}
	if req.Kind != "set" || req.Settings == nil || req.Revision != result.Revision {
		return protocol.VPNRoutesFrame{}, errors.New("reload the current VPN settings before applying changes")
	}
	next, err := req.Settings.Validated()
	if err != nil {
		return protocol.VPNRoutesFrame{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "tailscale", "set",
		"--advertise-routes="+strings.Join(next.Subnets, ","),
		"--advertise-exit-node="+strconv.FormatBool(next.ExitNode))
	if err := cmd.Run(); err != nil {
		return protocol.VPNRoutesFrame{}, fmt.Errorf("Tailscale rejected the route update. Check agent privileges and device IP forwarding (%w)", err)
	}
	applied, err := readVPNRoutes()
	if err != nil {
		return protocol.VPNRoutesFrame{}, err
	}
	if applied.ExitNode != next.ExitNode || !slices.Equal(applied.Subnets, next.Subnets) {
		return protocol.VPNRoutesFrame{}, errors.New("Tailscale did not report the requested routes after applying the update")
	}
	return protocol.VPNRoutesFrame{Kind: "settings", Settings: &applied, Revision: vpnRevision(applied)}, nil
}

func readVPNRoutes() (protocol.VPNRouteSettings, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	status, err := exec.CommandContext(ctx, "tailscale", "status", "--json").Output()
	var state struct{ BackendState string }
	if err != nil || json.Unmarshal(status, &state) != nil || state.BackendState != "Running" {
		return protocol.VPNRouteSettings{}, errors.New("sign this device into Tailscale before managing VPN routes")
	}
	prefs, err := exec.CommandContext(ctx, "tailscale", "debug", "prefs").Output()
	var config struct{ AdvertiseRoutes json.RawMessage }
	if err != nil || json.Unmarshal(prefs, &config) != nil || len(config.AdvertiseRoutes) == 0 {
		return protocol.VPNRouteSettings{}, errors.New("could not read Tailscale route preferences")
	}
	var advertised []netip.Prefix
	if err := json.Unmarshal(config.AdvertiseRoutes, &advertised); err != nil {
		return protocol.VPNRouteSettings{}, errors.New("could not parse Tailscale route preferences")
	}
	var routes protocol.VPNRouteSettings
	for _, prefix := range advertised {
		if prefix.Bits() == 0 {
			routes.ExitNode = true
		} else {
			routes.Subnets = append(routes.Subnets, prefix.String())
		}
	}
	return routes.Validated()
}

func vpnRevision(settings protocol.VPNRouteSettings) string {
	data, _ := json.Marshal(settings)
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}
