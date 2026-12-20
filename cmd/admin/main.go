package main

import (
	"encoding/base64"
	"flag"
	"fmt"
	"os"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/client"
	"noduno/internal/protocol"
)

func main() {
	doInstall := flag.Bool("install", false, "Install Noduno Admin to Start Menu / Applications")
	doUninstall := flag.Bool("uninstall", false, "Remove Noduno Admin shortcuts and installed binary")
	flag.Parse()

	if *doUninstall {
		if err := uninstallAdminApp(); err != nil {
			fmt.Fprintf(os.Stderr, "uninstall failed: %v\n", err)
			os.Exit(1)
		}
		return
	}
	if *doInstall {
		if _, err := installAdminApp(); err != nil {
			fmt.Fprintf(os.Stderr, "install failed: %v\n", err)
			os.Exit(1)
		}
		_ = launchInstalledAdmin()
		return
	}

	a := app.NewWithID("io.noduno.admin")
	a.SetIcon(appIcon)
	setNativeDockIcon()
	d, m := loadAppearance(a)
	applyAppearance(a, d, m)
	w := a.NewWindow("Noduno")
	if browserServer() == "" {
		w.Resize(fyne.NewSize(410, 340))
		w.CenterOnScreen()
	}
	startup(w)
	w.ShowAndRun()
}

func heading(text string) *widget.Label {
	return widget.NewLabelWithStyle(text, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
}

type maxWidthLayout struct{ maxW float32 }

func (l maxWidthLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	if len(objects) == 0 {
		return
	}
	w := size.Width
	if l.maxW > 0 && w > l.maxW {
		w = l.maxW
	}
	minH := objects[0].MinSize().Height
	h := minH
	if size.Height < h {
		h = size.Height
	}
	x := (size.Width - w) / 2
	y := (size.Height - h) / 2
	if y < 0 {
		y = 0
	}
	objects[0].Move(fyne.NewPos(x, y))
	objects[0].Resize(fyne.NewSize(w, minH))
}

func (l maxWidthLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	if len(objects) == 0 {
		return fyne.Size{}
	}
	return fyne.NewSize(0, objects[0].MinSize().Height)
}

func login(w fyne.Window) {
	prefs := fyne.CurrentApp().Preferences()
	user, password, server := widget.NewEntry(), widget.NewPasswordEntry(), widget.NewEntry()
	user.SetText(prefs.String("username"))
	rememberCheck := widget.NewCheck("Remember password", func(on bool) {
		if !on {
			prefs.SetBool("remember_password", false)
			prefs.SetString("saved_password", "")
		}
	})
	if prefs.BoolWithFallback("remember_password", false) {
		rememberCheck.SetChecked(true)
		if enc := prefs.String("saved_password"); enc != "" {
			if raw, err := base64.StdEncoding.DecodeString(enc); err == nil {
				password.SetText(string(raw))
			}
		}
	}
	origin := browserServer()
	server.SetText(origin)
	if origin == "" {
		server.SetText(prefs.StringWithFallback("server", "https://nd-b.0xf.hu"))
	}
	submit := widget.NewButton("Sign in", nil)
	submit.Importance = widget.HighImportance
	submit.OnTapped = func() {
		if submit.Disabled() {
			return
		}
		c := client.Client{Server: origin}
		if origin == "" {
			c.Server = strings.TrimSpace(server.Text)
		}
		in := protocol.Login{Username: strings.TrimSpace(user.Text), Password: password.Text}
		if in.Username == "" || in.Password == "" || c.Server == "" {
			dialog.ShowInformation("Sign in", "Enter your username, password and server.", w)
			return
		}
		submit.Disable()
		submit.SetText("Signing in…")
		password.SetText("")
		go func() {
			var session protocol.Session
			err := c.Do("POST", "/login", in, &session)
			fyne.Do(func() {
				if err != nil {
					submit.Enable()
					submit.SetText("Sign in")
					if err == client.Unauthorized {
						dialog.ShowInformation("Sign in", "Check your username and password.", w)
					} else {
						dialog.ShowError(err, w)
					}
					return
				}
				prefs.SetString("username", in.Username)
				if rememberCheck.Checked {
					prefs.SetBool("remember_password", true)
					prefs.SetString("saved_password", base64.StdEncoding.EncodeToString([]byte(in.Password)))
				} else {
					prefs.SetBool("remember_password", false)
					prefs.SetString("saved_password", "")
				}
				if origin == "" {
					prefs.SetString("server", c.Server)
				}
				c.Token = session.Token
				openDashboard(w, c, session.Admin)
			})
		}()
	}
	user.OnSubmitted = func(string) { w.Canvas().Focus(password) }
	password.OnSubmitted = func(string) { submit.OnTapped() }
	server.OnSubmitted = password.OnSubmitted
	panel := container.NewVBox(heading("Username"), user, heading("Password"), password)
	if origin == "" {
		panel.Add(heading("Server"))
		panel.Add(server)
	}
	panel.Add(rememberCheck)
	panel.Add(container.NewPadded(submit))
	if origin == "" && !isAdminInstalled() {
		var instBtn *widget.Button
		instBtn = widget.NewButton("Install to Start Menu / Applications", func() {
			instBtn.Disable()
			instBtn.SetText("Installing…")
			go func() {
				loc, err := installAdminApp()
				fyne.Do(func() {
					if err != nil {
						instBtn.Enable()
						instBtn.SetText("Install to Start Menu / Applications")
						dialog.ShowError(err, w)
						return
					}
					if launchInstalledAdmin() == nil {
						fyne.CurrentApp().Quit()
						return
					}
					instBtn.SetText("Installed (" + loc + ")")
				})
			}()
		})
		instBtn.Importance = widget.LowImportance
		panel.Add(instBtn)
	}
	if origin != "" {
		panel.Objects = append([]fyne.CanvasObject{heading("Noduno Admin")}, panel.Objects...)
		padded := container.New(layout.NewCustomPaddedLayout(16, 16, 16, 16), panel)
		w.SetContent(container.NewVScroll(container.New(maxWidthLayout{maxW: 380}, padded)))
	} else {
		w.SetContent(container.New(layout.NewCustomPaddedLayout(18, 18, 24, 24), panel))
	}
	if user.Text == "" {
		w.Canvas().Focus(user)
	} else {
		w.Canvas().Focus(password)
	}
}
