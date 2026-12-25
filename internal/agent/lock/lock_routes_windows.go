//go:build windows

package lock

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const winRouteBackupPath = `C:\ProgramData\Noduno\routes_backup.json`

type savedWinRoute struct {
	NextHop        string `json:"NextHop"`
	InterfaceIndex int    `json:"InterfaceIndex"`
}

func lockWindowsRoutes(allowedAPI []net.IP) error {
	_ = os.MkdirAll(filepath.Dir(winRouteBackupPath), 0755)
	var routes []savedWinRoute
	if raw, err := os.ReadFile(winRouteBackupPath); err == nil {
		_ = json.Unmarshal(raw, &routes)
	}
	if len(routes) == 0 {
		ps := `Get-NetRoute -DestinationPrefix '0.0.0.0/0' -ErrorAction SilentlyContinue | Select-Object NextHop,InterfaceIndex | ConvertTo-Json -Compress`
		out, err := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", ps).Output()
		if err != nil {
			return err
		}
		trimmed := strings.TrimSpace(string(out))
		if trimmed == "" {
			return fmt.Errorf("no default IPv4 route found")
		}
		if strings.HasPrefix(trimmed, "[") {
			_ = json.Unmarshal([]byte(trimmed), &routes)
		} else {
			var single savedWinRoute
			if json.Unmarshal([]byte(trimmed), &single) == nil && single.NextHop != "" {
				routes = []savedWinRoute{single}
			}
		}
		if len(routes) > 0 {
			if b, err := json.Marshal(routes); err == nil {
				_ = os.WriteFile(winRouteBackupPath, b, 0600)
			}
		}
	}
	if len(routes) == 0 {
		return fmt.Errorf("no default route captured")
	}
	gw := routes[0]
	for _, ip := range allowedAPI {
		if ip4 := ip.To4(); ip4 != nil {
			_ = exec.Command("route", "add", ip4.String(), "mask", "255.255.255.255", gw.NextHop, "if", fmt.Sprintf("%d", gw.InterfaceIndex)).Run()
		}
	}
	_ = exec.Command("route", "delete", "0.0.0.0").Run()
	return nil
}

func restoreWindowsRoutes(allowedAPI []net.IP) {
	raw, err := os.ReadFile(winRouteBackupPath)
	if err != nil {
		return
	}
	var routes []savedWinRoute
	if json.Unmarshal(raw, &routes) != nil {
		return
	}
	for _, r := range routes {
		if r.NextHop != "" && r.InterfaceIndex > 0 {
			_ = exec.Command("route", "add", "0.0.0.0", "mask", "0.0.0.0", r.NextHop, "if", fmt.Sprintf("%d", r.InterfaceIndex)).Run()
		}
	}
	for _, ip := range allowedAPI {
		if ip4 := ip.To4(); ip4 != nil {
			_ = exec.Command("route", "delete", ip4.String()).Run()
		}
	}
	_ = os.Remove(winRouteBackupPath)
}
