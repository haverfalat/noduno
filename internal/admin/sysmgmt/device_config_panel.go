package sysmgmt

import (
	"fmt"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/admin/state"
	"noduno/internal/admin/ui"
	"noduno/pkg/protocol"
)

func (b *Handler) deviceProfilePanel(w state.DeviceContext) fyne.CanvasObject {
	summary := ui.MutedLabel("Loading profile status...")
	appsChk := widget.NewCheck("Applications Activity Log", nil)
	appsMin := widget.NewEntry()
	diskChk := widget.NewCheck("Disk Activity Log", nil)
	shotsChk := widget.NewCheck("Screenshots Log", nil)
	shotsFreq := widget.NewEntry()
	shotsIdle := widget.NewCheck("Discard screenshots when idle", nil)
	status := ui.MutedLabel("")

	load := func() {
		var st protocol.DeviceConfigState
		b.Request("GET", fmt.Sprintf("/devices/%d/config", w.Device.ID), nil, &st, func() {
			profLabel := "None (defaults)"
			if st.ProfileID > 0 {
				profLabel = fmt.Sprintf("%s (v%d / latest v%d)", st.ProfileName, st.ProfileVersion, st.LatestVersion)
				if st.ProfileDeleted {
					profLabel += " [deleted]"
				} else if st.UpToDate {
					profLabel += " [up to date]"
				} else {
					profLabel += " [outdated]"
				}
			}
			overrideNote := "No overrides"
			if st.Overrides != nil {
				overrideNote = "Device overrides active"
			}
			summary.SetText(fmt.Sprintf("Profile: %s | Sync: %s | %s | Install ID: %s", profLabel, st.SyncStatus, overrideNote, st.InstallID))
			appsChk.SetChecked(st.Effective.AppsLogEnabled)
			appsMin.SetText(strconv.Itoa(st.Effective.AppsMinUsageSec))
			diskChk.SetChecked(st.Effective.DiskLogEnabled)
			shotsChk.SetChecked(st.Effective.ScreenshotsEnabled)
			shotsFreq.SetText(strconv.Itoa(st.Effective.ScreenshotIntervalSec))
			shotsIdle.SetChecked(st.Effective.ScreenshotSkipIdle)
		})
	}

	saveOverride := ui.Primary("Save Device Override", theme.ConfirmIcon(), func() {
		appsOn := appsChk.Checked
		diskOn := diskChk.Checked
		shotsOn := shotsChk.Checked
		idleOn := shotsIdle.Checked
		minU, _ := strconv.Atoi(strings.TrimSpace(appsMin.Text))
		freq, _ := strconv.Atoi(strings.TrimSpace(shotsFreq.Text))
		req := protocol.DeviceConfigUpdate{
			Overrides: &protocol.AgentConfigOverride{
				AppsLogEnabled:        &appsOn,
				AppsMinUsageSec:       &minU,
				DiskLogEnabled:        &diskOn,
				ScreenshotsEnabled:    &shotsOn,
				ScreenshotIntervalSec: &freq,
				ScreenshotSkipIdle:    &idleOn,
			},
		}
		var out protocol.DeviceConfigState
		b.Request("PUT", fmt.Sprintf("/devices/%d/config", w.Device.ID), req, &out, func() {
			status.SetText("Device override saved (sync pending).")
			load()
		})
	})

	clearOverride := widget.NewButton("Clear Overrides", func() {
		dialog.ShowConfirm("Clear Overrides", "Revert this device to its assigned profile defaults?", func(ok bool) {
			if !ok {
				return
			}
			var out protocol.DeviceConfigState
			b.Request("PUT", fmt.Sprintf("/devices/%d/config", w.Device.ID), protocol.DeviceConfigUpdate{Overrides: nil}, &out, func() {
				status.SetText("Overrides cleared (sync pending).")
				load()
			})
		}, w)
	})

	form := widget.NewForm(
		widget.NewFormItem("Applications", appsChk),
		widget.NewFormItem("Min usage (s)", appsMin),
		widget.NewFormItem("Disk Activity", diskChk),
		widget.NewFormItem("Screenshots", shotsChk),
		widget.NewFormItem("Frequency (s)", shotsFreq),
		widget.NewFormItem("Idle filter", shotsIdle),
	)
	load()
	return ui.PanelCard("Profile & Activity Logging Overrides", "Disabling a feature stops new collection without deleting history.",
		container.NewVBox(summary, form, container.NewHBox(saveOverride, clearOverride, widget.NewButton("Reload", load)), status))
}
