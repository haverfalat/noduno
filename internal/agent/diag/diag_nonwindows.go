//go:build !windows

package diag

import "noduno/pkg/protocol"

func checkWindowsSecurity() protocol.SecurityStatus     { return protocol.SecurityStatus{} }
func listWindowsInstalledApps() []protocol.InstalledApp { return nil }
func listWindowsStartupItems() []protocol.StartupItem   { return nil }
