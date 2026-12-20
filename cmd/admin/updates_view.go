package main

import (
	"flag"
	"fmt"
	"net/url"
	"os"
	"runtime"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/protocol"
)

func (b *dashboard) releaseFor(osName, arch string) (protocol.ReleaseInfo, bool) {
	if b.releases == nil {
		return protocol.ReleaseInfo{}, false
	}
	r, ok := b.releases[osName+"/"+arch]
	return r, ok
}

func (b *dashboard) promptAdminSelfUpdate(man adminManifest, adminStatus *widget.Label) {
	dialog.ShowConfirm("Update Admin Console", fmt.Sprintf("Download and install Admin Console %s (current: %s)?", man.Version, adminVersion), func(ok bool) {
		if !ok {
			return
		}
		if adminStatus != nil {
			adminStatus.SetText("Downloading Admin Console " + man.Version + "…")
		}
		if b.status != nil {
			b.status.SetText("Downloading Admin Console " + man.Version + "…")
		}
		go func() {
			err := selfUpdateAdmin(b.api.Server, man.SHA256)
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
					if restart && relaunchAdmin() == nil {
						fyne.CurrentApp().Quit()
					}
				}, b.Window)
			})
		}()
	}, b.Window)
}

func (b *dashboard) checkAdminUpdateOnLogin() {
	if runtime.GOOS == "js" || browserServer() != "" || flag.Lookup("test.v") != nil {
		return
	}
	var man adminManifest
	if err := b.api.Do("GET", fmt.Sprintf("/admin/update/%s/%s", runtime.GOOS, runtime.GOARCH), nil, &man); err != nil {
		return
	}
	if man.Version == "" || man.SHA256 == "" || man.Version == adminVersion {
		return
	}
	fyne.Do(func() {
		b.promptAdminSelfUpdate(man, nil)
	})
}

func (b *dashboard) loadReleases(done func()) {
	var list []protocol.ReleaseInfo
	b.request("GET", "/releases", nil, &list, func() {
		m := make(map[string]protocol.ReleaseInfo, len(list))
		for _, r := range list {
			k := r.OS + "/" + r.Arch
			if r.Kind == "admin" {
				k = "admin/" + k
			}
			m[k] = r
		}
		b.releases = m
		b.updateDevices()
		if b.refreshUpdatesUI != nil {
			b.refreshUpdatesUI()
		}
		if done != nil {
			done()
		}
	})
}

func (b *dashboard) updatesPage() fyne.CanvasObject {
	relList := newRecordList([]string{"Kind", "OS", "Arch", "Version", "SHA-256", "Size", "Published (UTC)"}, "No OTA releases published yet")
	devList := newRecordList([]string{"Computer", "Platform", "Status", "Installed", "Latest Release", "Rollout State"}, "No devices enrolled")
	status := widget.NewLabel("Supervisors check for updates every 30 seconds and roll back automatically on failure.")

	render := func() {
		var rRows []record
		for _, r := range b.releases {
			kindLabel := "Agent"
			if r.Kind == "admin" {
				kindLabel = "Admin"
			}
			short := r.SHA256
			if len(short) > 12 {
				short = short[:12] + "…"
			}
			rRows = append(rRows, record{
				key: kindLabel + "/" + r.OS + "/" + r.Arch,
				cells: []cell{
					value(kindLabel),
					value(platform(r.OS)),
					value(r.Arch),
					value(r.Version),
					value(short),
					value(transferSize(r.Size)),
					value(r.Updated),
				},
			})
		}
		relList.set(rRows)

		var dRows []record
		outdated := 0
		for _, d := range b.data.Devices {
			dev := d
			rel, hasRel := b.releaseFor(dev.OS, dev.Arch)
			targetVer := "Unavailable"
			stateCell := value("No release")
			if hasRel {
				targetVer = rel.Version
				if dev.Version == rel.Version {
					stateCell = cell{text: "Up to date", importance: widget.SuccessImportance}
				} else if dev.Online {
					outdated++
					stateCell = cell{text: "Update pending (auto-updating)", importance: widget.WarningImportance}
				} else {
					outdated++
					stateCell = cell{text: "Outdated (offline)", importance: widget.DangerImportance}
				}
			}
			inst := dev.Version
			if inst == "" {
				inst = "unknown"
			}
			dRows = append(dRows, record{
				key: fmt.Sprint(dev.ID),
				cells: []cell{
					value(dev.Host),
					value(platform(dev.OS) + " / " + dev.Arch),
					connection(dev.Online),
					value(inst),
					value(targetVer),
					stateCell,
				},
				activate: func() { b.deviceDetails(dev) },
			})
		}
		devList.set(dRows)
		status.SetText(fmt.Sprintf("%d published release(s), %d device(s) pending update, Supervisors poll every 30s", len(rRows), outdated))
	}
	b.refreshUpdatesUI = render

	refreshBtn := widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), func() {
		b.loadReleases(nil)
		b.refresh()
	})

	adminStatus := widget.NewLabel(fmt.Sprintf("Admin Console %s (%s/%s)", adminVersion, runtime.GOOS, runtime.GOARCH))
	checkAdminBtn := primary("Check & Update Admin", theme.DownloadIcon(), func() {
		adminStatus.SetText("Checking Admin release…")
		var man adminManifest
		b.request("GET", fmt.Sprintf("/admin/update/%s/%s", runtime.GOOS, runtime.GOARCH), nil, &man, func() {
			if man.Version == "" || man.SHA256 == "" {
				adminStatus.SetText("No Admin release published yet for " + runtime.GOOS + "/" + runtime.GOARCH)
				return
			}
			if man.Version == adminVersion {
				adminStatus.SetText(fmt.Sprintf("Admin Console is up to date (%s)", adminVersion))
				return
			}
			b.promptAdminSelfUpdate(man, adminStatus)
		})
	})

	instPlatform := widget.NewSelect([]string{"win/amd64", "mac/arm64", "mac/amd64", "linux/amd64"}, nil)
	instPlatform.SetSelected("win/amd64")
	copyAdminInstBtn := widget.NewButtonWithIcon("Copy Admin Installer URL", theme.ContentCopyIcon(), func() {
		u := strings.TrimRight(b.api.Server, "/") + "/admin/installer/" + instPlatform.Selected
		fyne.CurrentApp().Clipboard().SetContent(u)
		adminStatus.SetText("Copied Admin installer URL: " + u)
	})
	var appInstallBtn *widget.Button
	if browserServer() == "" && !isAdminInstalled() {
		appInstallBtn = widget.NewButtonWithIcon("Install to Start Menu / Apps", theme.DownloadIcon(), func() {
			go func() {
				loc, err := installAdminApp()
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
		b.request("POST", "/releases/sync", map[string]string{}, &res, func() {
			adminStatus.SetText(fmt.Sprintf("Synced %s (%s): %d updated, %d unchanged", res.Repo, res.LastVersion, len(res.Updated), len(res.Skipped)))
			b.loadReleases(nil)
			b.refresh()
		})
	})

	adminCardRow := container.NewHBox(adminStatus, checkAdminBtn)
	if b.admin {
		adminCardRow.Add(syncGHBtn)
	}
	if appInstallBtn != nil {
		adminCardRow.Add(appInstallBtn)
	}
	adminCardRow.Add(layout.NewSpacer())
	adminCardRow.Add(instPlatform)
	adminCardRow.Add(copyAdminInstBtn)

	topBox := container.NewVBox(
		container.NewHBox(heading("Agent & Admin Updates & Rollout Status"), layout.NewSpacer(), refreshBtn),
		status,
		widget.NewCard("Admin Client Updates & Normal Installer", "", container.NewHScroll(adminCardRow)),
	)

	if b.admin {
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
		browse := widget.NewButton("Browse…", func() {
			dialog.ShowFileOpen(func(r fyne.URIReadCloser, err error) {
				if err == nil && r != nil {
					if browserServer() != "" {
						fileEntry.SetText(r.URI().String())
					} else {
						fileEntry.SetText(r.URI().Path())
					}
					_ = r.Close()
				}
			}, b.Window)
		})
		pubBtn := primary("Publish Release", theme.UploadIcon(), func() {
			ver := strings.TrimSpace(verEntry.Text)
			binPath := strings.TrimSpace(fileEntry.Text)
			if ver == "" || binPath == "" {
				dialog.ShowInformation("Publish Release", "Select a version and compiled binary first.", b.Window)
				return
			}
			status.SetText("Uploading " + kindSel.Selected + " release " + osSel.Selected + "/" + archSel.Selected + " " + ver + "…")
			go func() {
				var raw []byte
				var err error
				if browserServer() != "" {
					var uri fyne.URI
					uri, err = storage.ParseURI(binPath)
					if err == nil {
						raw, err = readBrowserFile(uri)
					}
				} else {
					raw, err = os.ReadFile(binPath)
				}
				if err == nil {
					endpoint := fmt.Sprintf("/releases/%s/%s?version=%s&kind=%s", osSel.Selected, archSel.Selected, url.QueryEscape(ver), url.QueryEscape(kindSel.Selected))
					err = b.api.PutBinary(endpoint, raw)
				}
				fyne.Do(func() {
					if err != nil {
						status.SetText("Publish failed: " + err.Error())
						if b.notifs != nil {
							b.notifs.Add("error", "Release publish failed", err.Error())
						}
						dialog.ShowError(err, b.Window)
						return
					}
					status.SetText("Published " + kindSel.Selected + " " + osSel.Selected + "/" + archSel.Selected + " @" + ver)
					if b.notifs != nil {
						b.notifs.Add("success", "Release published", kindSel.Selected+" "+osSel.Selected+"/"+archSel.Selected+" @ "+ver)
					}
					b.loadReleases(nil)
				})
			}()
		})
		pubRow := container.NewVBox(
			container.NewBorder(nil, nil, container.NewHBox(widget.NewLabel("Kind:"), kindSel, widget.NewLabel("OS:"), osSel, widget.NewLabel("Arch:"), archSel, widget.NewLabel("Version:")), nil, verEntry),
			container.NewBorder(nil, nil, nil, container.NewHBox(browse, pubBtn), fileEntry),
		)
		topBox.Add(widget.NewCard("Publish New OTA Release", "", pubRow))
	}

	split := container.NewVSplit(
		container.NewBorder(heading("Device Rollout Status"), nil, nil, nil, devList.Container),
		container.NewBorder(heading("Published Releases"), nil, nil, nil, relList.Container),
	)
	split.Offset = 0.62
	render()
	return container.NewPadded(container.NewBorder(topBox, nil, nil, nil, split))
}
