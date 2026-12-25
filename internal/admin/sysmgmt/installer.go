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
)

func (b *Handler) installer(group string) {
	target := widget.NewSelect([]string{"darwin/arm64", "darwin/amd64", "windows/amd64", "windows/arm64", "linux/amd64", "linux/arm64", "android/arm64"}, nil)
	urlEntry := widget.NewEntry()
	updateURL := func(plat string) {
		urlEntry.SetText(strings.TrimRight(b.API.Server, "/") + "/" + url.PathEscape(group) + "/" + plat)
	}
	target.OnChanged = updateURL
	target.SetSelected("darwin/arm64")
	updateURL("darwin/arm64")
	copyBtn := widget.NewButtonWithIcon("Copy", theme.ContentCopyIcon(), func() {
		b.Window.Clipboard().SetContent(urlEntry.Text)
	})
	urlRow := container.NewBorder(nil, nil, nil, copyBtn, urlEntry)
	dialog.ShowForm("Group installer, "+group, "Download", "Cancel", []*widget.FormItem{
		widget.NewFormItem("Platform", target),
		widget.NewFormItem("Direct URL", urlRow),
	}, func(ok bool) {
		if !ok {
			return
		}
		platform := target.Selected
		save := dialog.NewFileSave(func(file fyne.URIWriteCloser, err error) {
			if err != nil {
				dialog.ShowError(err, b)
				return
			}
			if file == nil {
				return
			}
			go func() {
				err := b.API.Download("/groups/"+group+"/agent/"+platform, file)
				closeErr := file.Close()
				if err == nil {
					err = closeErr
				}
				fyne.Do(func() {
					if err != nil {
						dialog.ShowError(err, b)
					} else {
						message := fmt.Sprintf("Run this installer with administrator privileges on computers assigned to %s.", group)
						if platform == "windows/amd64" || platform == "windows/arm64" {
							message = "Double-click the download on the Windows desktop you want to share. Approve the Windows administrator prompt if shown, then confirm sharing in Noduno. Keep the console open. In Devices, choose the online entry marked Windows Desktop. Closing the console stops sharing."
						} else if platform == "android/arm64" {
							message = fmt.Sprintf("Install noduno-agent-android.apk on your Android or Android TV device, open Noduno Agent, enter the group enrollment token for %s, and grant all requested permissions.", group)
						}
						dialog.ShowInformation("Installer saved", message, b)
					}
				})
			}()
		}, b)
		filename := "noduno-installer"
		if target.Selected == "windows/amd64" || target.Selected == "windows/arm64" {
			filename += ".exe"
		} else if target.Selected == "android/arm64" {
			filename = "noduno-agent-android.apk"
		}
		save.SetFileName(filename)
		ui.FitDialog(save, b, 960, 680)
		save.Show()
	}, b)
}
