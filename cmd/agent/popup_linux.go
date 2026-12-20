//go:build linux

package main

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"

	"noduno/internal/protocol"
)

func safeURL(u string) bool {
	u = strings.TrimSpace(u)
	return strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://")
}

func showNativePopup(req protocol.PopupRequest) (protocol.PopupResult, error) {
	title := req.Title
	if title == "" {
		title = "Noduno"
	}
	text := req.Message
	if req.LinkText != "" && safeURL(req.LinkURL) {
		text += "\n\n" + req.LinkText + ": " + req.LinkURL
	}
	args := []string{"--title=" + title, "--text=" + text}
	if req.InputPrompt {
		args = append([]string{"--entry"}, args...)
	} else {
		switch req.Icon {
		case "warning":
			args = append([]string{"--warning"}, args...)
		case "error":
			args = append([]string{"--error"}, args...)
		case "question":
			args = append([]string{"--question"}, args...)
		default:
			args = append([]string{"--info"}, args...)
		}
	}
	if len(req.Buttons) > 0 {
		args = append(args, "--ok-label="+req.Buttons[0])
	}
	if len(req.Buttons) > 1 {
		for _, extra := range req.Buttons[1:] {
			args = append(args, "--extra-button="+extra)
		}
	}
	if req.TimeoutSec > 0 {
		args = append(args, "--timeout="+strconv.Itoa(req.TimeoutSec))
	}
	out, err := exec.Command("zenity", args...).Output()
	res := protocol.PopupResult{}
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() == 5 {
			res.Clicked = "timeout"
			return res, nil
		}
		res.Clicked = "closed"
		return res, nil
	}
	txt := strings.TrimSpace(string(out))
	if req.InputPrompt {
		res.Input = txt
		res.Clicked = "OK"
		if len(req.Buttons) > 0 {
			res.Clicked = req.Buttons[0]
		}
	} else if txt != "" {
		res.Clicked = txt
	} else if len(req.Buttons) > 0 {
		res.Clicked = req.Buttons[0]
	} else {
		res.Clicked = "OK"
	}
	if safeURL(req.ActionURL) && (len(req.Buttons) == 0 || res.Clicked == req.Buttons[0]) {
		cmd := exec.Command("xdg-open", req.ActionURL)
		if err := cmd.Start(); err != nil {
			return res, fmt.Errorf("open website: %w", err)
		}
		go func() { _ = cmd.Wait() }()
		res.OpenedLink = true
	} else if safeURL(req.LinkURL) && res.Clicked == req.LinkText {
		cmd := exec.Command("xdg-open", req.LinkURL)
		if err := cmd.Start(); err != nil {
			return res, fmt.Errorf("open website: %w", err)
		}
		go func() { _ = cmd.Wait() }()
		res.OpenedLink = true
	}
	return res, nil
}
