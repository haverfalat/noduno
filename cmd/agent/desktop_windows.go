//go:build windows

package main

import (
	"crypto/sha256"
	"flag"
	"fmt"
	"log"
	"os"
	"runtime"
	"syscall"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"noduno/internal/client"
	"noduno/internal/protocol"
)

// This marker only prevents a second UAC request. The token is always checked.
var desktopUAC = flag.Bool("desktop-uac", false, "desktop launch already requested Windows administrator approval")

func requestDesktopApproval() error {
	path, err := os.Executable()
	if err != nil {
		return err
	}
	exe, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	verb, _ := windows.UTF16PtrFromString("runas")
	args, _ := windows.UTF16PtrFromString("-desktop-uac")
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// ShellExecute may invoke COM shell extensions. S_FALSE is also success.
	err = windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE)
	if err != nil && err != syscall.Errno(windows.S_FALSE) {
		return fmt.Errorf("initialize Windows shell: %w", err)
	}
	defer windows.CoUninitialize()
	// Relaunch only this visible desktop app. Never forward a service flag.
	err = windows.ShellExecute(0, verb, exe, args, nil, windows.SW_SHOWNORMAL)
	if err == windows.ERROR_CANCELLED {
		return nil
	}
	if err != nil {
		return fmt.Errorf("request administrator approval: %w", err)
	}
	return nil
}

func desktopPrompt(text string, flags uint32) int32 {
	title, _ := windows.UTF16PtrFromString("Noduno · Administrator session")
	message, err := windows.UTF16PtrFromString(text)
	if err != nil {
		return 0
	}
	choice, _ := windows.MessageBox(0, message, title, flags)
	return choice
}

func desktopAccessError() error {
	if !interactiveWindowsSession() && globalSessionMgr.connectedSessionID() == 0 {
		return fmt.Errorf("No active interactive Windows user session helper connected (waiting for user sign-in)")
	}
	return nil
}

func runDesktop() {
	if err := shareDesktop(); err != nil {
		desktopPrompt(err.Error(), windows.MB_ICONERROR)
		log.Fatal(err)
	}
}

// Run in the desktop that launched us. No service, token impersonation or
// automatic restart after the local user closes the console.
func shareDesktop() error {
	if err := desktopAccessError(); err != nil {
		return err
	}
	if !windows.GetCurrentProcessToken().IsElevated() {
		if *desktopUAC {
			return fmt.Errorf("Windows did not grant administrator access. Desktop sharing has not started")
		}
		return requestDesktopApproval()
	}
	info, err := machineInfo()
	if err != nil {
		return err
	}
	info.Version = cfgVersion
	prompt := fmt.Sprintf("Allow authorized operators at %s to control this desktop and run commands as administrator (%s)?\n\nDepending on permissions, they can access files, camera, microphone, clipboard and location. Only approve a server you trust. Close the Noduno console to stop this session.", cfgServer, info.Username)
	const idYes = 6
	if desktopPrompt(prompt, windows.MB_YESNO|windows.MB_DEFBUTTON2|windows.MB_ICONWARNING) != idYes {
		return nil
	}
	name, _ := windows.UTF16PtrFromString(`Local\NodunoDesktop`)
	lock, err := windows.CreateMutex(nil, false, name)
	if lock != 0 {
		defer windows.CloseHandle(lock)
	}
	if err == windows.ERROR_ALREADY_EXISTS {
		return fmt.Errorf("Noduno is already sharing this desktop")
	}
	if err != nil {
		return err
	}
	// Keep a separate device identity from any installed service. Only a
	// random UID is retained locally. /deploy rotates the session credential.
	key, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\Noduno\Desktop`, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	identity := fmt.Sprintf("%x", sha256.Sum256([]byte(cfgServer+"\x00"+cfgToken)))
	info.UID, _, err = key.GetStringValue(identity)
	if err == registry.ErrNotExist {
		info.UID = protocol.NewID()
		err = key.SetStringValue(identity, info.UID)
	}
	if err != nil {
		return err
	}
	c := client.Client{Server: cfgServer, Token: cfgToken}
	var token string
	if err := c.Do("POST", "/deploy", info, &token); err != nil {
		return fmt.Errorf("desktop enrollment failed: %w", err)
	}
	if token == "" {
		return fmt.Errorf("desktop enrollment returned no credential")
	}
	c.Token = token
	if err := c.Do("POST", "/agent/machine", info, nil); err != nil {
		return err
	}
	log.Printf("Noduno administrator access enabled for %s on %s. Close this console or press Ctrl+C to stop.", info.Username, cfgServer)
	startPresence(c)
	report := inventory()
	report.Audio = audioState(true)
	reportLoop(c, report, false)
	return nil
}
