//go:build darwin

package main

import (
	"fmt"
	"os/exec"
	"strings"

	"noduno/internal/protocol"
)

func safeURL(u string) bool {
	u = strings.TrimSpace(u)
	return strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://")
}

func showNativePopup(req protocol.PopupRequest) (protocol.PopupResult, error) {
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = "Noduno"
	}
	msg := req.Message
	if req.LinkText != "" && safeURL(req.LinkURL) {
		msg += "\n\n" + req.LinkText + ": " + req.LinkURL
	}
	buttons := make([]string, 0, 3)
	for _, b := range req.Buttons {
		b = strings.TrimSpace(b)
		if b != "" && len(buttons) < 3 {
			buttons = append(buttons, b)
		}
	}
	if len(buttons) == 0 {
		buttons = []string{"OK"}
	}
	if safeURL(req.LinkURL) && len(buttons) < 3 {
		lbl := strings.TrimSpace(req.LinkText)
		if lbl == "" {
			lbl = "Open Link"
		}
		buttons = append(buttons, lbl)
	}

	esc := func(s string) string {
		s = strings.ReplaceAll(s, `\`, `\\`)
		s = strings.ReplaceAll(s, `"`, `\"`)
		return `"` + s + `"`
	}
	btnParts := make([]string, len(buttons))
	for i, b := range buttons {
		btnParts[i] = esc(b)
	}
	script := fmt.Sprintf(`set r to display dialog %s with title %s buttons {%s} default button %s`,
		esc(msg), esc(title), strings.Join(btnParts, ", "), esc(buttons[0]))
	if req.InputPrompt {
		script += ` default answer ""`
	}
	switch req.Icon {
	case "warning":
		script += ` with icon caution`
	case "error":
		script += ` with icon stop`
	case "info", "question":
		script += ` with icon note`
	}
	if req.TimeoutSec > 0 {
		script += fmt.Sprintf(` giving up after %d`, req.TimeoutSec)
	}
	script += "\n" + `if gave up of r then return "TIMEOUT||"` + "\n"
	if req.InputPrompt {
		script += `return (button returned of r) & "||" & (text returned of r)`
	} else {
		script += `return (button returned of r) & "||"`
	}

	out, err := exec.Command("osascript", "-e", script).Output()
	if err != nil {
		return protocol.PopupResult{Clicked: "closed"}, nil
	}
	parts := strings.SplitN(strings.TrimSpace(string(out)), "||", 2)
	res := protocol.PopupResult{Clicked: parts[0]}
	if len(parts) == 2 {
		res.Input = parts[1]
	}
	if res.Clicked == "TIMEOUT" {
		res.Clicked = "timeout"
		return res, nil
	}
	linkLbl := strings.TrimSpace(req.LinkText)
	if linkLbl == "" {
		linkLbl = "Open Link"
	}
	if safeURL(req.LinkURL) && res.Clicked == linkLbl {
		cmd := exec.Command("open", req.LinkURL)
		if err := cmd.Start(); err != nil {
			return res, fmt.Errorf("open website: %w", err)
		}
		go func() { _ = cmd.Wait() }()
		res.OpenedLink = true
	} else if safeURL(req.ActionURL) && (res.Clicked == buttons[0] || strings.EqualFold(res.Clicked, "ok")) {
		cmd := exec.Command("open", req.ActionURL)
		if err := cmd.Start(); err != nil {
			return res, fmt.Errorf("open website: %w", err)
		}
		go func() { _ = cmd.Wait() }()
		res.OpenedLink = true
	}
	return res, nil
}
