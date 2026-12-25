//go:build windows

package terminal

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
	"noduno/pkg/protocol"
)

var kernel32 = windows.NewLazySystemDLL("kernel32.dll")

func Context() *protocol.WindowsTerminalContext {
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

func Support() error {
	for _, name := range []string{"CreatePseudoConsole", "ResizePseudoConsole", "ClosePseudoConsole"} {
		if err := kernel32.NewProc(name).Find(); err != nil {
			return fmt.Errorf("Windows ConPTY unavailable: %w", err)
		}
	}
	_, err := PowerShellPath()
	return err
}

func PowerShellPath() (string, error) {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return "", err
	}
	return exec.LookPath(filepath.Join(dir, "WindowsPowerShell", "v1.0", "powershell.exe"))
}

func BuildShellCommand(ctx context.Context, terminal pty.Pty, targetUser string, elevated bool) (*pty.Cmd, error) {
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
	shell, err := PowerShellPath()
	if err != nil {
		return nil, err
	}

	cmd := terminal.CommandContext(ctx, shell, "-NoLogo", "-NoProfile")
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	if info, err := os.Stat(cur.HomeDir); err == nil && info.IsDir() {
		cmd.Dir = cur.HomeDir
	}
	return cmd, nil
}
