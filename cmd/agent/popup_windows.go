//go:build windows

package main

import (
	"encoding/json"
	"os/exec"
	"strings"
	"time"

	"noduno/internal/protocol"
)

func safeURL(u string) bool {
	u = strings.TrimSpace(u)
	return strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://")
}

func showNativePopup(req protocol.PopupRequest) (protocol.PopupResult, error) {
	if isSession0() {
		resp, err := sessionHelperCall(ipcRequest{Op: "popup", Popup: &req}, 3*time.Minute)
		if err != nil {
			return protocol.PopupResult{}, err
		}
		if resp.PopupRes != nil {
			return *resp.PopupRes, nil
		}
		return protocol.PopupResult{}, nil
	}
	return showNativePopupDirect(req)
}

func openWinURLDirect(rawURL string) error {
	u, err := protocol.WebsiteURL(rawURL)
	if err != nil {
		return err
	}
	// explorer.exe delegates to the logged-in user's shell in Session 1+,
	// so it opens the user's default browser even when invoked from a SYSTEM session helper.
	if err := exec.Command("explorer.exe", u.String()).Start(); err == nil {
		return nil
	}
	return exec.Command("rundll32", "url.dll,FileProtocolHandler", u.String()).Start()
}

func showNativePopupDirect(req protocol.PopupRequest) (protocol.PopupResult, error) {
	if req.AutoOpen {
		rawURL := strings.TrimSpace(req.LinkURL)
		if rawURL == "" {
			rawURL = strings.TrimSpace(req.ActionURL)
		}
		if err := openWinURLDirect(rawURL); err != nil {
			return protocol.PopupResult{}, err
		}
		return protocol.PopupResult{Clicked: "Open", OpenedLink: true}, nil
	}
	if req.Title == "" {
		req.Title = "Noduno"
	}
	if len(req.Buttons) == 0 {
		req.Buttons = []string{"OK"}
	}
	payload, _ := json.Marshal(req)
	ps := `
Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
$cfg = $env:NODUNO_POPUP_JSON | ConvertFrom-Json
$form = New-Object System.Windows.Forms.Form
$form.Text = $cfg.title
$form.StartPosition = 'CenterScreen'
$form.TopMost = $true
$form.FormBorderStyle = 'FixedDialog'
$form.MaximizeBox = $false
$form.Width = 440
$y = 16
$lbl = New-Object System.Windows.Forms.Label
$lbl.Text = $cfg.message
$lbl.Left = 18; $lbl.Top = $y; $lbl.Width = 390; $lbl.AutoSize = $true; $lbl.MaximumSize = New-Object System.Drawing.Size(390, 0)
$form.Controls.Add($lbl)
$y = $lbl.Bottom + 14
$script:opened = $false
if ($cfg.link_url -and ($cfg.link_url.StartsWith('http://') -or $cfg.link_url.StartsWith('https://'))) {
  $link = New-Object System.Windows.Forms.LinkLabel
  $link.Text = if ($cfg.link_text) { $cfg.link_text } else { $cfg.link_url }
  $link.Left = 18; $link.Top = $y; $link.AutoSize = $true
  $link.Add_LinkClicked({ try { Start-Process 'explorer.exe' -ArgumentList $cfg.link_url -ErrorAction Stop; $script:opened = $true } catch { try { Start-Process $cfg.link_url -ErrorAction Stop; $script:opened = $true } catch {} } })
  $form.Controls.Add($link)
  $y += 28
}
$tb = $null
if ($cfg.input_prompt) {
  $tb = New-Object System.Windows.Forms.TextBox
  $tb.Left = 18; $tb.Top = $y; $tb.Width = 390
  $form.Controls.Add($tb)
  $y += 34
}
$script:clicked = 'closed'
$bx = 18
foreach ($b in $cfg.buttons) {
  $btn = New-Object System.Windows.Forms.Button
  $btn.Text = $b
  $btn.Left = $bx; $btn.Top = $y; $btn.Width = 96; $btn.Height = 28
  $btn.Add_Click({ param($s,$e) $script:clicked = $s.Text; $form.Close() })
  $form.Controls.Add($btn)
  $bx += 104
}
$form.Height = $y + 80
if ($cfg.timeout_sec -gt 0) {
  $t = New-Object System.Windows.Forms.Timer
  $t.Interval = $cfg.timeout_sec * 1000
  $t.Add_Tick({ $script:clicked = 'timeout'; $t.Stop(); $form.Close() })
  $t.Start()
}
[void]$form.ShowDialog()
if ($cfg.action_url -and ($cfg.action_url.StartsWith('http://') -or $cfg.action_url.StartsWith('https://')) -and ($script:clicked -eq $cfg.buttons[0] -or $script:clicked -ieq 'ok')) {
  try { Start-Process 'explorer.exe' -ArgumentList $cfg.action_url -ErrorAction Stop; $script:opened = $true } catch { try { Start-Process $cfg.action_url -ErrorAction Stop; $script:opened = $true } catch {} }
}
$inp = if ($tb -ne $null) { $tb.Text } else { '' }
@{ clicked = $script:clicked; input = $inp; opened_link = $script:opened } | ConvertTo-Json -Compress
`
	cmd := exec.Command("powershell", "-NoProfile", "-STA", "-Command", ps)
	cmd.Env = append(cmd.Environ(), "NODUNO_POPUP_JSON="+string(payload))
	out, err := cmd.Output()
	if err != nil {
		return protocol.PopupResult{Clicked: "closed"}, err
	}
	var res protocol.PopupResult
	if json.Unmarshal(out, &res) != nil {
		res.Clicked = "closed"
	}
	return res, nil
}
