package sysmgmt

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/admin/ui"
	"noduno/pkg/core/configuration"
	"noduno/pkg/protocol"
)

func (b *Handler) OpenProfileEditorForGroup(group string, onSaved func()) {
	b.openProfileEditor(nil, group, onSaved)
}

func (b *Handler) openProfileEditor(existing *protocol.AgentProfile, defaultGroup string, onSaved func()) {
	var groups []string
	for _, g := range b.Data().Groups {
		groups = append(groups, g.Name)
	}
	if defaultGroup != "" {
		found := false
		for _, g := range groups {
			if g == defaultGroup {
				found = true
				break
			}
		}
		if !found {
			groups = append([]string{defaultGroup}, groups...)
		}
	}
	if existing == nil && len(groups) == 0 {
		dialog.ShowInformation("No groups", "Create a group before adding an agent profile.", b.Window)
		return
	}
	groupSel := widget.NewSelect(groups, nil)
	if existing != nil {
		groupSel.SetSelected(existing.GroupName)
		groupSel.Disable()
	} else if defaultGroup != "" {
		groupSel.SetSelected(defaultGroup)
	} else if len(groups) > 0 {
		groupSel.SetSelected(groups[0])
	}
	cfg := configuration.DefaultAgentConfig()
	if existing != nil {
		cfg = existing.Settings
	}
	nameEntry := widget.NewEntry()
	nameEntry.SetPlaceHolder("Standard, Full Logging, Lightweight...")
	descEntry := widget.NewEntry()
	descEntry.SetPlaceHolder("Optional description")
	noteEntry := widget.NewEntry()
	noteEntry.SetPlaceHolder("Revision note (optional)")
	hbEntry := widget.NewEntry()
	hbEntry.SetText(strconv.Itoa(cfg.HeartbeatSec))
	monEntry := widget.NewEntry()
	monEntry.SetText(strconv.Itoa(cfg.MonitorSec))
	appsChk := widget.NewCheck("Enable Applications Activity Log", nil)
	appsChk.SetChecked(cfg.AppsLogEnabled)
	appsMinEntry := widget.NewEntry()
	appsMinEntry.SetText(strconv.Itoa(cfg.AppsMinUsageSec))
	diskChk := widget.NewCheck("Enable Disk Activity Log", nil)
	diskChk.SetChecked(cfg.DiskLogEnabled)
	diskPathsEntry := widget.NewEntry()
	diskPathsEntry.SetPlaceHolder("Optional watch paths (comma-separated)")
	diskPathsEntry.SetText(strings.Join(cfg.DiskWatchPaths, ", "))
	shotsChk := widget.NewCheck("Enable Screenshots Log", nil)
	shotsChk.SetChecked(cfg.ScreenshotsEnabled)
	shotsFreqEntry := widget.NewEntry()
	shotsFreqEntry.SetText(strconv.Itoa(cfg.ScreenshotIntervalSec))
	shotsIdleChk := widget.NewCheck("Discard screenshots when user is idle", nil)
	shotsIdleChk.SetChecked(cfg.ScreenshotSkipIdle)

	if existing != nil {
		nameEntry.SetText(existing.Name)
		descEntry.SetText(existing.Description)
	}

	title := "New Agent Profile"
	if existing != nil {
		title = fmt.Sprintf("Edit Profile %s (v%d)", existing.Name, existing.Version)
	}
	form := []*widget.FormItem{
		widget.NewFormItem("Group", groupSel),
		widget.NewFormItem("Name", nameEntry),
		widget.NewFormItem("Description", descEntry),
		widget.NewFormItem("Heartbeat (s)", hbEntry),
		widget.NewFormItem("Monitoring (s)", monEntry),
		widget.NewFormItem("Applications", appsChk),
		widget.NewFormItem("Min usage (s)", appsMinEntry),
		widget.NewFormItem("Disk Activity", diskChk),
		widget.NewFormItem("Watch paths", diskPathsEntry),
		widget.NewFormItem("Screenshots", shotsChk),
		widget.NewFormItem("Frequency (s)", shotsFreqEntry),
		widget.NewFormItem("Idle filter", shotsIdleChk),
	}
	if existing != nil {
		form = append(form, widget.NewFormItem("Revision note", noteEntry))
	}
	dlg := dialog.NewForm(title, "Save", "Cancel", form, func(ok bool) {
		if !ok {
			return
		}
		hb, _ := strconv.Atoi(hbEntry.Text)
		mon, _ := strconv.Atoi(monEntry.Text)
		minU, _ := strconv.Atoi(appsMinEntry.Text)
		freq, _ := strconv.Atoi(shotsFreqEntry.Text)
		var watchPaths []string
		for _, part := range strings.Split(diskPathsEntry.Text, ",") {
			if p := strings.TrimSpace(part); p != "" {
				watchPaths = append(watchPaths, p)
			}
		}
		req := protocol.AgentProfileRequest{
			Name:        strings.TrimSpace(nameEntry.Text),
			Description: strings.TrimSpace(descEntry.Text),
			Note:        strings.TrimSpace(noteEntry.Text),
			Settings: protocol.AgentConfig{
				HeartbeatSec:          hb,
				MonitorSec:            mon,
				AllowScreen:           true,
				AllowCamera:           true,
				AllowAudio:            true,
				AppsLogEnabled:        appsChk.Checked,
				AppsMinUsageSec:       minU,
				DiskLogEnabled:        diskChk.Checked,
				DiskWatchPaths:        watchPaths,
				ScreenshotsEnabled:    shotsChk.Checked,
				ScreenshotIntervalSec: freq,
				ScreenshotSkipIdle:    shotsIdleChk.Checked,
			},
		}
		var out protocol.AgentProfileDetail
		done := func() {
			if onSaved != nil {
				onSaved()
			}
		}
		if existing == nil {
			b.Request("POST", "/groups/"+url.PathEscape(groupSel.Selected)+"/profiles", req, &out, done)
		} else {
			b.Request("PUT", fmt.Sprintf("/profiles/%d", existing.ID), req, &out, done)
		}
	}, b.Window)
	ui.FitDialog(dlg, b.Window, 580, 640)
	dlg.Show()
}

func (b *Handler) ProfilesPage() fyne.CanvasObject {
	list := ui.NewRecordList([]string{"Group", "Name", "Version", "Apps", "Disk", "Shots", "Devices", "Updated"}, "No agent profiles created yet. Click New Profile to configure activity logging and generate installers.")
	var items []protocol.AgentProfile
	var selected *protocol.AgentProfile

	load := func() {
		var rows []protocol.AgentProfile
		b.Request("GET", "/profiles", nil, &rows, func() {
			items = rows
			var recs []ui.Record
			for _, p := range rows {
				flag := func(on bool) ui.Cell {
					if on {
						return ui.Cell{Text: "On", Importance: widget.SuccessImportance}
					}
					return ui.Value("Off")
				}
				recs = append(recs, ui.Record{
					Key: fmt.Sprint(p.ID),
					Cells: []ui.Cell{
						ui.Value(p.GroupName),
						ui.Value(p.Name),
						ui.Value(fmt.Sprintf("v%d", p.Version)),
						flag(p.Settings.AppsLogEnabled),
						flag(p.Settings.DiskLogEnabled),
						flag(p.Settings.ScreenshotsEnabled),
						ui.Value(fmt.Sprint(p.DeviceCount)),
						ui.Value(p.UpdatedAt),
					},
				})
			}
			list.Set(recs)
		})
	}

	openEditor := func(existing *protocol.AgentProfile) {
		b.openProfileEditor(existing, "", load)
	}

	openDetails := func(p protocol.AgentProfile) {
		var detail protocol.AgentProfileDetail
		b.Request("GET", fmt.Sprintf("/profiles/%d", p.ID), nil, &detail, func() {
			revList := ui.NewRecordList([]string{"Version", "Apps", "Disk", "Shots", "Note", "By", "At"}, "No revisions")
			var rRows []ui.Record
			for _, rv := range detail.Revisions {
				rRows = append(rRows, ui.Record{
					Key: fmt.Sprint(rv.Version),
					Cells: []ui.Cell{
						ui.Value(fmt.Sprintf("v%d", rv.Version)),
						ui.Value(fmt.Sprint(rv.Settings.AppsLogEnabled)),
						ui.Value(fmt.Sprint(rv.Settings.DiskLogEnabled)),
						ui.Value(fmt.Sprint(rv.Settings.ScreenshotsEnabled)),
						ui.Value(rv.Note),
						ui.Value(rv.CreatedBy),
						ui.Value(rv.CreatedAt),
					},
				})
			}
			revList.Set(rRows)

			devList := ui.NewRecordList([]string{"Device", "Platform", "Profile Ver", "Status", "Sync", "Last Seen"}, "No devices installed from this profile")
			var dRows []ui.Record
			for _, d := range detail.Devices {
				st := "Outdated"
				imp := widget.WarningImportance
				if d.UpToDate {
					st = "Up to date"
					imp = widget.SuccessImportance
				}
				dRows = append(dRows, ui.Record{
					Key: fmt.Sprint(d.ID),
					Cells: []ui.Cell{
						ui.Value(d.Host),
						ui.Value(platform(d.OS) + " " + d.Arch),
						ui.Value(fmt.Sprintf("v%d", d.ProfileVersion)),
						{Text: st, Importance: imp},
						ui.Value(d.SyncStatus),
						ui.Value(d.LastSeen),
					},
				})
			}
			devList.Set(dRows)

			applyBtn := ui.Primary("Apply Latest to Existing Devices", theme.ConfirmIcon(), func() {
				dialog.ShowConfirm("Apply Profile", fmt.Sprintf("Update all devices using %s to v%d?", detail.Profile.Name, detail.Profile.Version), func(ok bool) {
					if !ok {
						return
					}
					b.Request("POST", fmt.Sprintf("/profiles/%d/apply", detail.Profile.ID), protocol.ApplyProfileRequest{OnlyOutdated: true}, nil, load)
				}, b.Window)
			})
			instBtn := widget.NewButtonWithIcon("Download Installer", theme.DownloadIcon(), func() {
				b.profileInstaller(detail.Profile)
			})

			body := container.NewBorder(
				container.NewVBox(
					widget.NewLabelWithStyle(fmt.Sprintf("%s / %s (v%d)", detail.Profile.GroupName, detail.Profile.Name, detail.Profile.Version), fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
					ui.MutedLabel(detail.Profile.Description),
					container.NewHBox(applyBtn, instBtn),
				),
				nil, nil, nil,
				container.NewVSplit(
					ui.PanelCard("Revisions", "", revList.Container),
					ui.PanelCard(fmt.Sprintf("Associated Devices (%d)", len(detail.Devices)), "", devList.Container),
				),
			)
			dlg := dialog.NewCustom("Profile Details", "Close", body, b.Window)
			ui.FitDialog(dlg, b.Window, 820, 600)
			dlg.Show()
		})
	}

	list.Changed = func(key string) {
		selected = nil
		for i := range items {
			if fmt.Sprint(items[i].ID) == key {
				selected = &items[i]
				break
			}
		}
	}

	newBtn := ui.Primary("New Profile", theme.ContentAddIcon(), func() { openEditor(nil) })
	editBtn := widget.NewButtonWithIcon("Edit", theme.DocumentCreateIcon(), func() {
		if selected != nil {
			openEditor(selected)
		}
	})
	detailsBtn := widget.NewButtonWithIcon("Details", theme.InfoIcon(), func() {
		if selected != nil {
			openDetails(*selected)
		}
	})
	applyBtn := widget.NewButtonWithIcon("Apply to Devices", theme.ConfirmIcon(), func() {
		if selected == nil {
			return
		}
		p := *selected
		dialog.ShowConfirm("Apply Profile", fmt.Sprintf("Roll out %s v%d to outdated devices?", p.Name, p.Version), func(ok bool) {
			if !ok {
				return
			}
			b.Request("POST", fmt.Sprintf("/profiles/%d/apply", p.ID), protocol.ApplyProfileRequest{OnlyOutdated: true}, nil, load)
		}, b.Window)
	})
	instBtn := widget.NewButtonWithIcon("Installer", theme.DownloadIcon(), func() {
		if selected != nil {
			b.profileInstaller(*selected)
		}
	})
	delBtn := widget.NewButtonWithIcon("Delete", theme.DeleteIcon(), func() {
		if selected == nil {
			return
		}
		p := *selected
		dialog.ShowConfirm("Delete Profile", fmt.Sprintf("Delete %s? Existing devices and historical logs are preserved.", p.Name), func(ok bool) {
			if !ok {
				return
			}
			b.Request("DELETE", fmt.Sprintf("/profiles/%d", p.ID), nil, nil, load)
		}, b.Window)
	})
	delBtn.Importance = widget.DangerImportance

	toolbar := container.NewHBox(
		newBtn, editBtn, detailsBtn, applyBtn, instBtn, delBtn,
		layout.NewSpacer(),
		widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), load),
	)
	load()
	return container.NewPadded(container.NewBorder(container.NewVBox(toolbar, widget.NewSeparator()), nil, nil, nil, list.Container))
}

func (b *Handler) profileInstaller(p protocol.AgentProfile) {
	target := widget.NewSelect([]string{"windows/amd64", "windows/arm64", "darwin/arm64", "darwin/amd64", "linux/amd64", "linux/arm64", "android/arm64"}, nil)
	urlEntry := widget.NewEntry()
	copyStatus := ui.MutedLabel("")
	updateURL := func(plat string) {
		urlEntry.SetText(fmt.Sprintf("%s/%s/p/%d/%s", strings.TrimRight(b.API.Server, "/"), url.PathEscape(p.GroupName), p.ID, plat))
		copyStatus.SetText("")
	}
	target.OnChanged = updateURL
	target.SetSelected("windows/amd64")
	updateURL("windows/amd64")
	copyBtn := widget.NewButtonWithIcon("Copy Link", theme.ContentCopyIcon(), func() {
		b.Window.Clipboard().SetContent(urlEntry.Text)
		copyStatus.SetText("Copied download URL to clipboard.")
	})
	urlBox := container.NewVBox(
		container.NewBorder(nil, nil, nil, copyBtn, urlEntry),
		copyStatus,
	)
	dlg := dialog.NewForm(fmt.Sprintf("Installer: %s (v%d)", p.Name, p.Version), "Download", "Cancel", []*widget.FormItem{
		widget.NewFormItem("Platform", target),
		widget.NewFormItem("Direct URL", urlBox),
	}, func(ok bool) {
		if !ok {
			return
		}
		plat := target.Selected
		save := dialog.NewFileSave(func(file fyne.URIWriteCloser, err error) {
			if err != nil || file == nil {
				return
			}
			go func() {
				err := b.API.Download(fmt.Sprintf("/groups/%s/profiles/%d/agent/%s", url.PathEscape(p.GroupName), p.ID, plat), file)
				closeErr := file.Close()
				if err == nil {
					err = closeErr
				}
				fyne.Do(func() {
					if err != nil {
						dialog.ShowError(err, b.Window)
					} else {
						dialog.ShowInformation("Installer saved", fmt.Sprintf("Saved installer stamped with profile %s v%d.", p.Name, p.Version), b.Window)
					}
				})
			}()
		}, b.Window)
		filename := "noduno-agent-" + strings.ReplaceAll(p.Name, " ", "-")
		if strings.HasPrefix(plat, "windows/") {
			filename += ".exe"
		} else if strings.HasPrefix(plat, "android/") {
			filename += ".apk"
		}
		save.SetFileName(filename)
		ui.FitDialog(save, b.Window, 960, 680)
		save.Show()
	}, b.Window)
	ui.FitDialog(dlg, b.Window, 700, 300)
	dlg.Show()
}
