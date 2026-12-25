package sysmgmt

import (
	"flag"
	"fmt"
	"net/url"
	adminfiles "noduno/internal/admin/files"
	adminplatform "noduno/internal/admin/platform"
	"noduno/internal/admin/ui"
	"os"
	"runtime"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/pkg/protocol"
)

func (b *Handler) releaseFor(osName, arch string) (protocol.ReleaseInfo, bool) {
	if b.Releases() == nil {
		return protocol.ReleaseInfo{}, false
	}
	r, ok := b.Releases()[osName+"/"+arch]
	return r, ok
}

func (b *Handler) promptAdminSelfUpdate(man adminplatform.AdminManifest, adminStatus *widget.Label) {
	dialog.ShowConfirm("Update Admin Console", fmt.Sprintf("Download and install Admin Console %s (current: %s)?", man.Version, adminplatform.CurrentAdminVersion()), func(ok bool) {
		if !ok {
			return
		}
		if adminStatus != nil {
			adminStatus.SetText("Downloading Admin Console " + man.Version + "…")
		}
		if b.Status != nil {
			b.Status.SetText("Downloading Admin Console " + man.Version + "…")
		}
		go func() {
			err := adminplatform.SelfUpdateAdmin(b.API.Server, man.SHA256)
			fyne.Do(func() {
				if err != nil {
					if adminStatus != nil {
						adminStatus.SetText("Admin update failed: " + err.Error())
					}
					dialog.ShowError(err, b.Window)
					return
				}
				if adminStatus != nil {
					adminStatus.SetText("Updated to " + man.Version + " - restart to apply.")
				}
				dialog.ShowConfirm("Admin Updated", "Restart Noduno Admin now to launch version "+man.Version+"?", func(restart bool) {
					if restart && adminplatform.RelaunchAdmin() == nil {
						fyne.CurrentApp().Quit()
					}
				}, b.Window)
			})
		}()
	}, b.Window)
}

func (b *Handler) checkAdminUpdateOnLogin() {
	if runtime.GOOS == "js" || adminplatform.BrowserServer() != "" || flag.Lookup("test.v") != nil {
		return
	}
	var man adminplatform.AdminManifest
	if err := b.API.Do("GET", fmt.Sprintf("/admin/update/%s/%s", runtime.GOOS, runtime.GOARCH), nil, &man); err != nil {
		return
	}
	if man.Version == "" || man.SHA256 == "" || man.Version == adminplatform.CurrentAdminVersion() {
		return
	}
	fyne.Do(func() {
		b.PromptAdminSelfUpdate(man, nil)
	})
}

func (b *Handler) loadReleases(done func()) {
	var list []protocol.ReleaseInfo
	b.Request("GET", "/releases", nil, &list, func() {
		m := make(map[string]protocol.ReleaseInfo, len(list))
		for _, r := range list {
			k := r.OS + "/" + r.Arch
			if r.Kind == "admin" {
				k = "admin/" + k
			}
			m[k] = r
		}
		b.SetReleases(m)
		b.UpdateDevices()
		b.TriggerRefreshUpdatesUI()
		if done != nil {
			done()
		}
	})
}

func (b *Handler) updatesPage() fyne.CanvasObject {
	relList := ui.NewRecordList([]string{"Kind", "OS", "Arch", "Version", "SHA-256", "Size", "Published (UTC)"}, "No OTA releases published yet")
	devList := ui.NewRecordList([]string{"Computer", "Platform", "Status", "Installed", "Latest Release", "Rollout State"}, "No devices enrolled")
	status := widget.NewLabel("Supervisors check for updates every 30 seconds and roll back automatically on failure.")

	render := func() {
		var rRows []ui.Record
		for _, r := range b.Releases() {
			kindLabel := "Agent"
			if r.Kind == "admin" {
				kindLabel = "Admin"
			}
			short := r.SHA256
			if len(short) > 12 {
				short = short[:12] + "…"
			}
			rRows = append(rRows, ui.Record{
				Key: kindLabel + "/" + r.OS + "/" + r.Arch,
				Cells: []ui.Cell{
					ui.Value(kindLabel),
					ui.Value(platform(r.OS)),
					ui.Value(r.Arch),
					ui.Value(r.Version),
					ui.Value(short),
					ui.Value(adminfiles.TransferSize(r.Size)),
					ui.Value(r.Updated),
				},
			})
		}
		relList.Set(rRows)

		var dRows []ui.Record
		outdated := 0
		for _, d := range b.Data().Devices {
			dev := d
			rel, hasRel := b.ReleaseFor(dev.OS, dev.Arch)
			targetVer := "Unavailable"
			stateCell := ui.Value("No release")
			if hasRel {
				targetVer = rel.Version
				if dev.Version == rel.Version {
					stateCell = ui.Cell{Text: "Up to date", Importance: widget.SuccessImportance}
				} else if dev.Online {
					outdated++
					stateCell = ui.Cell{Text: "Update pending (auto-updating)", Importance: widget.WarningImportance}
				} else {
					outdated++
					stateCell = ui.Cell{Text: "Outdated (offline)", Importance: widget.DangerImportance}
				}
			}
			inst := dev.Version
			if inst == "" {
				inst = "unknown"
			}
			dRows = append(dRows, ui.Record{
				Key: fmt.Sprint(dev.ID),
				Cells: []ui.Cell{
					ui.Value(dev.Host),
					ui.Value(platform(dev.OS) + " / " + dev.Arch),
					ui.ConnectionCell(dev.Online),
					ui.Value(inst),
					ui.Value(targetVer),
					stateCell,
				},
				Activate: func() { b.OpenDeviceDetails(dev) },
			})
		}
		devList.Set(dRows)
		status.SetText(fmt.Sprintf("%d published release(s), %d device(s) pending update, Supervisors poll every 30s", len(rRows), outdated))
	}
	b.SetRefreshUpdatesUI(render)

	refreshBtn := widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), func() {
		b.LoadReleases(nil)
		b.Refresh()
	})

	adminStatus := widget.NewLabel(fmt.Sprintf("Admin Console %s (%s/%s)", adminplatform.CurrentAdminVersion(), runtime.GOOS, runtime.GOARCH))
	checkAdminBtn := ui.Primary("Check & Update Admin", theme.DownloadIcon(), func() {
		adminStatus.SetText("Checking Admin release…")
		var man adminplatform.AdminManifest
		b.Request("GET", fmt.Sprintf("/admin/update/%s/%s", runtime.GOOS, runtime.GOARCH), nil, &man, func() {
			if man.Version == "" || man.SHA256 == "" {
				adminStatus.SetText("No Admin release published yet for " + runtime.GOOS + "/" + runtime.GOARCH)
				return
			}
			if man.Version == adminplatform.CurrentAdminVersion() {
				adminStatus.SetText(fmt.Sprintf("Admin Console is up to date (%s)", adminplatform.CurrentAdminVersion()))
				return
			}
			b.PromptAdminSelfUpdate(man, adminStatus)
		})
	})

	instPlatform := widget.NewSelect([]string{"win/amd64", "mac/arm64", "mac/amd64", "linux/amd64"}, nil)
	instPlatform.SetSelected("win/amd64")
	copyAdminInstBtn := widget.NewButtonWithIcon("Copy Admin Installer URL", theme.ContentCopyIcon(), func() {
		u := strings.TrimRight(b.API.Server, "/") + "/admin/installer/" + instPlatform.Selected
		fyne.CurrentApp().Clipboard().SetContent(u)
		adminStatus.SetText("Copied Admin installer URL: " + u)
	})
	var appInstallBtn *widget.Button
	if adminplatform.BrowserServer() == "" && !adminplatform.IsAdminInstalled() {
		appInstallBtn = widget.NewButtonWithIcon("Install to Start Menu / Apps", theme.DownloadIcon(), func() {
			go func() {
				loc, err := adminplatform.InstallAdminApp()
				fyne.Do(func() {
					if err != nil {
						dialog.ShowError(err, b.Window)
						return
					}
					adminStatus.SetText("Installed to " + loc)
					appInstallBtn.Disable()
				})
			}()
		})
	}
	syncGHBtn := widget.NewButtonWithIcon("Sync from GitHub", theme.ViewRefreshIcon(), func() {
		adminStatus.SetText("Syncing latest GitHub Release…")
		var res struct {
			Repo        string   `json:"repo"`
			LastVersion string   `json:"last_version"`
			Updated     []string `json:"updated"`
			Skipped     []string `json:"skipped"`
		}
		b.Request("POST", "/releases/sync", map[string]string{}, &res, func() {
			adminStatus.SetText(fmt.Sprintf("Synced %s (%s): %d updated, %d unchanged", res.Repo, res.LastVersion, len(res.Updated), len(res.Skipped)))
			b.LoadReleases(nil)
			b.Refresh()
		})
	})

	openPublishDialog := func() {
		kindSel := widget.NewSelect([]string{"agent", "admin"}, nil)
		kindSel.SetSelected("agent")
		osSel := widget.NewSelect([]string{"darwin", "linux", "windows", "android"}, nil)
		osSel.SetSelected("darwin")
		archSel := widget.NewSelect([]string{"arm64", "amd64"}, nil)
		archSel.SetSelected("arm64")
		verEntry := widget.NewEntry()
		verEntry.SetText(time.Now().Format("2006.01.02.1504"))
		fileEntry := widget.NewEntry()
		fileEntry.SetPlaceHolder("Select compiled agent or admin binary")
		browse := widget.NewButton("Browse...", func() {
			dialog.ShowFileOpen(func(r fyne.URIReadCloser, err error) {
				if err == nil && r != nil {
					if adminplatform.BrowserServer() != "" {
						fileEntry.SetText(r.URI().String())
					} else {
						fileEntry.SetText(r.URI().Path())
					}
					_ = r.Close()
				}
			}, b.Window)
		})
		form := container.NewVBox(
			container.NewGridWithColumns(3, kindSel, osSel, archSel),
			widget.NewForm(widget.NewFormItem("Version", verEntry)),
			container.NewBorder(nil, nil, nil, browse, fileEntry),
		)
		dlg := dialog.NewCustomConfirm("Publish OTA Release", "Publish", "Cancel", form, func(ok bool) {
			if !ok {
				return
			}
			ver := strings.TrimSpace(verEntry.Text)
			binPath := strings.TrimSpace(fileEntry.Text)
			if ver == "" || binPath == "" {
				dialog.ShowInformation("Publish Release", "Select a version and compiled binary first.", b.Window)
				return
			}
			status.SetText("Uploading " + kindSel.Selected + " release " + osSel.Selected + "/" + archSel.Selected + " " + ver + "...")
			go func() {
				var raw []byte
				var err error
				if adminplatform.BrowserServer() != "" {
					var uri fyne.URI
					uri, err = storage.ParseURI(binPath)
					if err == nil {
						raw, err = adminplatform.ReadBrowserFile(uri)
					}
				} else {
					raw, err = os.ReadFile(binPath)
				}
				if err == nil {
					endpoint := fmt.Sprintf("/releases/%s/%s?version=%s&kind=%s", osSel.Selected, archSel.Selected, url.QueryEscape(ver), url.QueryEscape(kindSel.Selected))
					err = b.API.PutBinary(endpoint, raw)
				}
				fyne.Do(func() {
					if err != nil {
						status.SetText("Publish failed: " + err.Error())
						if b.Notifs != nil {
							b.Notifs.Add("error", "Release publish failed", err.Error())
						}
						dialog.ShowError(err, b.Window)
						return
					}
					status.SetText("Published " + kindSel.Selected + " " + osSel.Selected + "/" + archSel.Selected + " @" + ver)
					if b.Notifs != nil {
						b.Notifs.Add("success", "Release published", kindSel.Selected+" "+osSel.Selected+"/"+archSel.Selected+" @ "+ver)
					}
					b.LoadReleases(nil)
				})
			}()
		}, b.Window)
		ui.FitDialog(dlg, b.Window, 540, 260)
		dlg.Show()
	}

	leftTools := container.NewHBox(checkAdminBtn)
	if b.Admin {
		leftTools.Add(syncGHBtn)
		leftTools.Add(widget.NewButtonWithIcon("Publish Release", theme.UploadIcon(), openPublishDialog))
	}
	if appInstallBtn != nil {
		leftTools.Add(appInstallBtn)
	}
	rightTools := container.NewHBox(instPlatform, copyAdminInstBtn, refreshBtn)

	topBox := container.NewVBox(
		container.NewBorder(nil, nil, leftTools, rightTools, nil),
		container.NewBorder(nil, nil, adminStatus, status, nil),
		widget.NewSeparator(),
	)

	split := container.NewVSplit(
		container.NewBorder(ui.Heading("Device Rollout Status"), nil, nil, nil, devList.Container),
		container.NewBorder(ui.Heading("Published Releases"), nil, nil, nil, relList.Container),
	)
	split.Offset = 0.62
	render()
	return container.NewPadded(container.NewBorder(topBox, nil, nil, nil, split))
}
