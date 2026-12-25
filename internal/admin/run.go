package admin

import (
	"encoding/base64"
	"flag"
	"fmt"
	"os"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/admin/ui"
	"noduno/pkg/client"
	"noduno/pkg/deployment"
	"noduno/pkg/protocol"
)

func Run() {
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

	enableHighDPI()
	a := app.NewWithID("io.noduno.admin")
	a.SetIcon(appIcon)
	setNativeDockIcon()
	d, m := loadAppearance(a)
	applyAppearance(a, d, m)
	w := a.NewWindow("Noduno")
	if browserServer() == "" {
		w.Resize(fyne.NewSize(460, 440))
		w.CenterOnScreen()
	}
	startup(w)
	w.ShowAndRun()
}

func heading(text string) *widget.Label { return ui.Heading(text) }

type maxWidthLayout struct{ maxW float32 }

func (l maxWidthLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	ui.MaxWidthLayout{MaxW: l.maxW}.Layout(objects, size)
}

func (l maxWidthLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	return ui.MaxWidthLayout{MaxW: l.maxW}.MinSize(objects)
}

func login(w fyne.Window) {
	prefs := fyne.CurrentApp().Preferences()
	user, password, server := widget.NewEntry(), widget.NewPasswordEntry(), widget.NewEntry()
	user.SetPlaceHolder("admin")
	password.SetPlaceHolder("Password")
	server.SetPlaceHolder("https://noduno.example.com")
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
		defaultServer := ""
		if exe, err := os.Executable(); err == nil {
			if emb, ok := deployment.ReadEmbeddedConfig(exe); ok && emb.Server != "" {
				defaultServer = emb.Server
			}
		}
		server.SetText(prefs.StringWithFallback("server", defaultServer))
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

	logoImg := canvas.NewImageFromResource(appIcon)
	logoImg.FillMode = canvas.ImageFillContain
	logoImg.SetMinSize(fyne.NewSize(24, 24))
	brandRow := container.NewHBox(
		container.NewCenter(logoImg),
		widget.NewLabelWithStyle("Sign in to Noduno", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
	)

	panel := container.NewVBox(
		brandRow,
		widget.NewSeparator(),
		widget.NewLabelWithStyle("Username", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		user,
		widget.NewLabelWithStyle("Password", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		password,
	)
	if origin == "" {
		panel.Add(widget.NewLabelWithStyle("Server", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}))
		panel.Add(server)
	}
	panel.Add(rememberCheck)
	panel.Add(container.New(layout.NewCustomPaddedLayout(6, 0, 0, 0), submit))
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
	padded := container.New(layout.NewCustomPaddedLayout(24, 24, 24, 24), panel)
	centered := container.New(maxWidthLayout{maxW: 380}, padded)
	if origin != "" {
		w.SetContent(container.NewVScroll(centered))
	} else {
		w.SetContent(centered)
	}
	if user.Text == "" {
		w.Canvas().Focus(user)
	} else {
		w.Canvas().Focus(password)
	}
}
