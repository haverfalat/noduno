package protocol

import (
	"fmt"
	"net/netip"
	"slices"
)

const VPNRoutesSession = "vpn_routes"

type VPNRouteSettings struct {
	ExitNode bool     `json:"exit_node"`
	Subnets  []string `json:"subnets,omitempty"`
}

type VPNRoutesFrame struct {
	Kind       string            `json:"kind"` // "get", "set", "settings", "connect", "ready", "probe", "error"
	Settings   *VPNRouteSettings `json:"settings,omitempty"`
	Revision   string            `json:"revision,omitempty"`
	TargetIP   string            `json:"target_ip,omitempty"`
	TargetPort uint16            `json:"target_port,omitempty"`
	LatencyMs  int64             `json:"latency_ms,omitempty"`
	Error      string            `json:"error,omitempty"`
}

// VPNRouteRule represents a persistent per-device CIDR subnet route (e.g. 10.0.0.0/16)
// that can be activated for the local Admin machine, full device groups, and/or specific devices.
type VPNRouteRule struct {
	ID                 int64    `json:"id"`
	DeviceID           int64    `json:"device_id"`
	Name               string   `json:"name"`
	CIDR               string   `json:"cidr"`
	Active             bool     `json:"active"`
	ActivatedForAdmin  bool     `json:"activated_for_admin"`
	ActivatedByGroups  []string `json:"activated_by_groups"`
	ActivatedByDevices []int64  `json:"activated_by_devices"`
	CreatedBy          string   `json:"created_by,omitempty"`
	UpdatedAt          string   `json:"updated_at,omitempty"`
}

func ValidateCIDR(raw string) (string, error) {
	prefix, err := netip.ParsePrefix(raw)
	if err != nil || prefix.Bits() == 0 || prefix.Addr().Is4In6() || prefix != prefix.Masked() {
		return "", fmt.Errorf("enter a valid network CIDR with host bits cleared (e.g. 10.0.0.0/16): %q", raw)
	}
	return prefix.String(), nil
}

func (s VPNRouteSettings) Validated() (VPNRouteSettings, error) {
	if len(s.Subnets) > 64 {
		return VPNRouteSettings{}, fmt.Errorf("enter at most 64 subnet routes")
	}
	clean := VPNRouteSettings{ExitNode: s.ExitNode}
	for _, raw := range s.Subnets {
		cidr, err := ValidateCIDR(raw)
		if err != nil {
			return VPNRouteSettings{}, err
		}
		clean.Subnets = append(clean.Subnets, cidr)
	}
	slices.Sort(clean.Subnets)
	clean.Subnets = slices.Compact(clean.Subnets)
	return clean, nil
}
