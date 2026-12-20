//go:build windows

package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"

	pty "github.com/aymanbagabas/go-pty"
	"golang.org/x/sys/windows"
	"noduno/internal/protocol"
)

func terminalContext() *protocol.WindowsTerminalContext {
	c := &protocol.WindowsTerminalContext{}
	if u, err := user.Current(); err == nil {
		c.Account = u.Username
	}
	var id uint32
	if windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &id) == nil {
		c.SessionID = &id
	}
	return c
}

func terminalSupport() error {
	for _, name := range []string{"CreatePseudoConsole", "ResizePseudoConsole", "ClosePseudoConsole"} {
		if err := kernel32.NewProc(name).Find(); err != nil {
			return fmt.Errorf("Windows ConPTY unavailable: %w", err)
		}
	}
	_, err := powerShellPath()
	return err
}

func powerShellPath() (string, error) {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return "", err
	}
	return exec.LookPath(filepath.Join(dir, "WindowsPowerShell", "v1.0", "powershell.exe"))
}

func buildShellCommand(ctx context.Context, terminal pty.Pty, targetUser string, elevated bool) (*pty.Cmd, error) {
	cur, err := user.Current()
	if err != nil {
		return nil, err
	}
	if openErr := func() error {
		if elevated && !strings.EqualFold(cur.Username, "NT AUTHORITY\\SYSTEM") {
			return fmt.Errorf("Windows elevation requires SYSTEM service context")
		}
		if targetUser != "" && !strings.EqualFold(targetUser, "system") && !strings.EqualFold(targetUser, cur.Username) {
			return fmt.Errorf("Windows Session 0 terminals run as %s; choose Agent (2-Stage IPC) for interactive user shell", cur.Username)
		}
		return nil
	}(); openErr != nil {
		return nil, openErr
	}
	shell, err := powerShellPath()
	if err != nil {
		return nil, err
	}
	// go-pty resolves relative executable names against Cmd.Dir on Windows.
	cmd := terminal.CommandContext(ctx, shell, "-NoLogo", "-NoProfile")
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	if info, err := os.Stat(cur.HomeDir); err == nil && info.IsDir() {
		cmd.Dir = cur.HomeDir
	}
	return cmd, nil
}
