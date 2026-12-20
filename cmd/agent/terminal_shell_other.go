//go:build !windows

package main

import (
	"context"
	pty "github.com/aymanbagabas/go-pty"
	"noduno/internal/protocol"
	"os"
	"os/user"
	"strings"
)

func buildShellCommand(ctx context.Context, terminal pty.Pty, targetUser string, elevated bool) (*pty.Cmd, error) {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/sh"
	}

	cur, _ := user.Current()
	curName := ""
	if cur != nil {
		curName = cur.Username
	}
	targetUser = strings.TrimSpace(targetUser)

	var cmd *pty.Cmd
	switch {
	case elevated && os.Geteuid() != 0:
		if targetUser != "" && targetUser != "root" {
			cmd = terminal.CommandContext(ctx, "sudo", "-n", "-u", targetUser, "-s")
		} else {
			cmd = terminal.CommandContext(ctx, "sudo", "-n", "-s")
		}
	case targetUser != "" && targetUser != curName:
		if os.Geteuid() == 0 {
			cmd = terminal.CommandContext(ctx, "su", "-", targetUser)
		} else {
			cmd = terminal.CommandContext(ctx, "sudo", "-n", "-u", targetUser, "-i")
		}
	default:
		cmd = terminal.CommandContext(ctx, shell)
	}
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	if cur != nil && (targetUser == "" || targetUser == curName) {
		cmd.Dir = cur.HomeDir
	}
	return cmd, nil
}

func terminalContext() *protocol.WindowsTerminalContext { return nil }

func terminalSupport() error { return nil }
