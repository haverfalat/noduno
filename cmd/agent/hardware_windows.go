//go:build windows

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"noduno/internal/capabilities"

	"noduno/internal/protocol"
)

func interactiveWindowsSession() bool {
	var session uint32
	return windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &session) == nil && session != 0
}

func platformInfo(r *protocol.Report) {
	interactive := isSession0() || interactiveWindowsSession() || globalSessionMgr.connectedSessionID() != 0
	terminalErr := terminalSupport()
	r.Capabilities = slices.DeleteFunc(r.Capabilities, func(id string) bool {
		switch id {
		case capabilities.CapScreen, capabilities.CapMultiMonitor, capabilities.CapClipboard:
			return !interactive
		case capabilities.CapTerminal:
			return terminalErr != nil
		}
		return false
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// Use Get-CimInstance via PowerShell instead of in-process WMI/go-ole COM
	// to avoid Windows native heap corruption (0xc0000374) in Session 0 services.
	const ps = `[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; $OutputEncoding = [System.Text.Encoding]::UTF8; ` +
		`$cs = Get-CimInstance Win32_ComputerSystem | Select-Object -First 1 Manufacturer,Model; ` +
		`$vc = @(Get-CimInstance Win32_VideoController | Select-Object Name,CurrentHorizontalResolution,CurrentVerticalResolution); ` +
		`@{Manufacturer=$cs.Manufacturer; Model=$cs.Model; Cards=$vc} | ConvertTo-Json -Depth 3 -Compress`
	out, err := exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", ps).Output()
	if err != nil {
		return
	}
	var res struct {
		Manufacturer string
		Model        string
		Cards        []struct {
			Name                        string
			CurrentHorizontalResolution *uint32
			CurrentVerticalResolution   *uint32
		}
	}
	if json.Unmarshal(out, &res) != nil {
		return
	}
	r.Model = strings.TrimSpace(res.Manufacturer + " " + res.Model)
	for _, card := range res.Cards {
		if card.Name != "" {
			r.Graphics = append(r.Graphics, card.Name)
		}
		if card.CurrentHorizontalResolution != nil && card.CurrentVerticalResolution != nil {
			r.Displays = append(r.Displays, fmt.Sprintf("%d × %d", *card.CurrentHorizontalResolution, *card.CurrentVerticalResolution))
		}
	}
}

func portNames() map[string]string {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	names := map[string]string{}
	const ps = `[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; $OutputEncoding = [System.Text.Encoding]::UTF8; ` +
		`@(Get-CimInstance Win32_NetworkAdapter -Filter "NetConnectionID IS NOT NULL" | Select-Object NetConnectionID,Name) | ConvertTo-Json -Compress`
	out, err := exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", ps).Output()
	if err != nil {
		return names
	}
	var cards []struct{ NetConnectionID, Name string }
	if json.Unmarshal(out, &cards) == nil {
		for _, card := range cards {
			if card.NetConnectionID != "" {
				names[card.NetConnectionID] = card.Name
			}
		}
	}
	return names
}
