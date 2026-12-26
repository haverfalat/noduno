package sysmgmt

import (
	"fmt"
	"net/url"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/admin/ui"
	"noduno/pkg/protocol"
)

const defaultProfileChoice = "Default (no profile)"

func (b *Handler) installer(group string) {
	target := widget.NewSelect([]string{"windows/amd64", "windows/arm64", "darwin/arm64", "darwin/amd64", "linux/amd64", "linux/arm64", "android/arm64"}, nil)
	urlEntry := widget.NewEntry()
	copyStatus := ui.MutedLabel("")
	profileHint := ui.MutedLabel("Loading profiles for " + group + "...")
	profileHint.Wrapping = fyne.TextWrapWord

	var profList []protocol.AgentProfile
	profByLabel := map[string]protocol.AgentProfile{}
	profileSel := widget.NewSelect([]string{defaultProfileChoice}, nil)

	updateURL := func() {
		plat := target.Selected
		if plat == "" {
			return
		}
		base := strings.TrimRight(b.API.Server, "/")
		if p, ok := profByLabel[profileSel.Selected]; ok {
			urlEntry.SetText(fmt.Sprintf("%s/%s/p/%d/%s", base, url.PathEscape(group), p.ID, plat))
			profileHint.SetText(fmt.Sprintf("Profile %s (v%d): Apps=%v, Disk=%v, Screenshots=%v",
				p.Name, p.Version, p.Settings.AppsLogEnabled, p.Settings.DiskLogEnabled, p.Settings.ScreenshotsEnabled))
		} else {
			urlEntry.SetText(fmt.Sprintf("%s/%s/%s", base, url.PathEscape(group), plat))
			if len(profList) == 0 {
				profileHint.SetText("No Agent Profiles exist for this group yet. Click New Profile to preconfigure Applications, Disk Activity, and Screenshots logging, or continue with default settings.")
			} else {
				profileHint.SetText("Uses baseline defaults (activity logging disabled until overridden on the device).")
			}
		}
		copyStatus.SetText("")
	}

	loadProfiles := func(selectNewest bool) {
		var rows []protocol.AgentProfile
		b.Request("GET", "/groups/"+url.PathEscape(group)+"/profiles", nil, &rows, func() {
			profList = rows
			profByLabel = map[string]protocol.AgentProfile{}
			opts := make([]string, 0, len(rows)+1)
			for _, p := range rows {
				lbl := fmt.Sprintf("%s (v%d)", p.Name, p.Version)
				profByLabel[lbl] = p
				opts = append(opts, lbl)
			}
			opts = append(opts, defaultProfileChoice)
			profileSel.SetOptions(opts)
			if len(rows) > 0 {
				if selectNewest {
					last := rows[len(rows)-1]
					profileSel.SetSelected(fmt.Sprintf("%s (v%d)", last.Name, last.Version))
				} else {
					profileSel.SetSelected(opts[0])
				}
			} else {
				profileSel.SetSelected(defaultProfileChoice)
			}
			updateURL()
		})
	}

	profileSel.OnChanged = func(string) { updateURL() }
	target.OnChanged = func(string) { updateURL() }
	target.SetSelected("windows/amd64")
	profileSel.SetSelected(defaultProfileChoice)
	updateURL()

	newProfBtn := widget.NewButtonWithIcon("New Profile…", theme.ContentAddIcon(), func() {
		b.OpenProfileEditorForGroup(group, func() { loadProfiles(true) })
	})
	copyBtn := widget.NewButtonWithIcon("Copy Link", theme.ContentCopyIcon(), func() {
		b.Window.Clipboard().SetContent(urlEntry.Text)
		copyStatus.SetText("Copied download URL to clipboard.")
	})

	profileRow := container.NewVBox(
		container.NewBorder(nil, nil, nil, newProfBtn, profileSel),
		profileHint,
	)
	urlRow := container.NewVBox(
		container.NewBorder(nil, nil, nil, copyBtn, urlEntry),
		copyStatus,
	)

	dlg := dialog.NewForm("Agent Installer, "+group, "Download", "Cancel", []*widget.FormItem{
		widget.NewFormItem("Agent Profile", profileRow),
		widget.NewFormItem("Platform", target),
		widget.NewFormItem("Direct URL", urlRow),
	}, func(ok bool) {
		if !ok {
			return
		}
		plat := target.Selected
		selProf, hasProf := profByLabel[profileSel.Selected]
		dlPath := fmt.Sprintf("/groups/%s/agent/%s", url.PathEscape(group), plat)
		filename := "noduno-installer"
		if hasProf {
			dlPath = fmt.Sprintf("/groups/%s/profiles/%d/agent/%s", url.PathEscape(group), selProf.ID, plat)
			filename = "noduno-agent-" + strings.ReplaceAll(selProf.Name, " ", "-")
		}
		if strings.HasPrefix(plat, "windows/") {
			filename += ".exe"
		} else if strings.HasPrefix(plat, "android/") {
			filename += ".apk"
		}
		save := dialog.NewFileSave(func(file fyne.URIWriteCloser, err error) {
			if err != nil {
				dialog.ShowError(err, b)
				return
			}
			if file == nil {
				return
			}
			go func() {
				err := b.API.Download(dlPath, file)
				closeErr := file.Close()
				if err == nil {
					err = closeErr
				}
				fyne.Do(func() {
					if err != nil {
						dialog.ShowError(err, b)
					} else {
						message := fmt.Sprintf("Run this installer with administrator privileges on computers assigned to %s.", group)
						if hasProf {
							message = fmt.Sprintf("Saved installer stamped with profile %s (v%d) for group %s. Run it with administrator privileges on the target computer.", selProf.Name, selProf.Version, group)
						}
						dialog.ShowInformation("Installer saved", message, b)
					}
				})
			}()
		}, b)
		save.SetFileName(filename)
		ui.FitDialog(save, b, 960, 680)
		save.Show()
	}, b)
	ui.FitDialog(dlg, b, 720, 380)
	dlg.Show()
	loadProfiles(false)
}
