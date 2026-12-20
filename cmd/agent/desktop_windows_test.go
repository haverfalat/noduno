//go:build windows

package main

import (
	"fmt"
	"os/user"
	"testing"
	"time"

	"golang.org/x/sys/windows"
	"noduno/internal/protocol"
)

// Exercise the actual terminal handler over loopback. No external enrollment.
func TestWindowsAdministratorTerminal(t *testing.T) {
	if !interactiveWindowsSession() || !windows.GetCurrentProcessToken().IsElevated() {
		t.Skip("requires Run as administrator on an interactive desktop")
	}
	var id uint32
	if err := windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &id); err != nil {
		t.Fatal(err)
	}
	account, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	conn := remoteConnection(t, nativeTerminal)
	conn.SetReadDeadline(time.Now().Add(30 * time.Second))
	script := fmt.Sprintf("$i=[Security.Principal.WindowsIdentity]::GetCurrent(); if ($i.User.Value -ne '%s') { exit 21 }; if (-not ([Security.Principal.WindowsPrincipal]::new($i)).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) { exit 22 }; if ((Get-Process -Id $PID).SessionId -ne %d) { exit 23 }; exit 17\r", account.Uid, id)
	for _, f := range []protocol.TerminalFrame{
		{Kind: "open", User: account.Username, Columns: 120, Rows: 30},
		{Kind: "input", Data: []byte(script)},
	} {
		if err := conn.WriteJSON(f); err != nil {
			t.Fatal(err)
		}
	}
	var started protocol.TerminalFrame
	if err := conn.ReadJSON(&started); err != nil {
		t.Fatal(err)
	}
	c := started.WindowsContext
	if started.Kind != "context" || c == nil || c.Account != account.Username || c.SessionID == nil || *c.SessionID != id {
		t.Fatal("missing or incorrect terminal execution context")
	}
	for {
		var f protocol.TerminalFrame
		if err := conn.ReadJSON(&f); err != nil {
			t.Fatal(err)
		}
		if f.Error != "" {
			t.Fatal(f.Error)
		}
		if f.Kind == "exit" {
			if f.Exit != 17 {
				t.Fatalf("PowerShell exit %d (21 account mismatch, 22 missing admin privileges, 23 session mismatch)", f.Exit)
			}
			return
		}
	}
}
