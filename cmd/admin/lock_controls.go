package main

import (
	"fmt"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/protocol"
)

func windowForObject(obj fyne.CanvasObject, fallback fyne.Window) fyne.Window {
	if obj != nil {
		if c := fyne.CurrentApp().Driver().CanvasForObject(obj); c != nil {
			for _, w := range fyne.CurrentApp().Driver().AllWindows() {
				if w.Canvas() == c {
					return w
				}
			}
		}
	}
	return fallback
}

func formatLockSummary(st *protocol.DeviceLockState) string {
	if st == nil {
		return "No active restrictions"
	}
	var active []string
	if st.InternetDisabled {
		active = append(active, "Internet Blocked")
	}
	if st.ScreenLocked {
		active = append(active, "Screen Locked")
	}
	if st.InputLocked {
		active = append(active, "Input Locked")
	}
	if st.MonitorOff {
		active = append(active, "Monitor Off")
	}
	if len(active) == 0 {
		return "Unlocked (all restrictions cleared)"
	}
	return strings.Join(active, " + ")
}

func (b *dashboard) openLockDialog(parent fyne.Window, d protocol.Device) {
	if parent == nil {
		parent = b.Window
	}
	statusLbl := widget.NewLabel("Checking current restriction state…")
	statusLbl.Wrapping = fyne.TextWrapWord

	chkNet := widget.NewCheck("Disable Internet (keeps Noduno API & remote control connected)", nil)
	chkScreen := widget.NewCheck("Lock Screen Overlay (fullscreen lock icon + message, blocks Task Manager)", nil)
	chkInput := widget.NewCheck("Lock Keyboard & Mouse Input (remote Admin control still works)", nil)
	chkMonitor := widget.NewCheck("Disable Monitor (blackout + locked until Admin re-enables)", nil)

	msgEntry := widget.NewEntry()
	msgEntry.SetPlaceHolder("Optional message shown on lock screen…")

	applyState := func(st protocol.DeviceLockState, dlg dialog.Dialog) {
		statusLbl.SetText("Applying restrictions…")
		go func() {
			resp, err := b.sysMgmtCall(d.ID, protocol.SysMgmtFrame{
				Op:   "lock.apply",
				Lock: &st,
			})
			fyne.Do(func() {
				if err != nil {
					statusLbl.SetText("Error: " + err.Error())
					dialog.ShowError(err, parent)
					return
				}
				summary := formatLockSummary(resp.Lock)
				statusLbl.SetText("Active: " + summary)
				if b.status != nil {
					b.status.SetText(fmt.Sprintf("%s: %s", d.Host, summary))
				}
				if resp.Lock != nil {
					chkNet.SetChecked(resp.Lock.InternetDisabled)
					chkScreen.SetChecked(resp.Lock.ScreenLocked)
					chkInput.SetChecked(resp.Lock.InputLocked)
					chkMonitor.SetChecked(resp.Lock.MonitorOff)
					msgEntry.SetText(resp.Lock.LockMessage)
				}
				_ = dlg
			})
		}()
	}

	var dlg dialog.Dialog

	btnExam := widget.NewButton("Preset: Focus Lock (Net + Screen + Input)", func() {
		chkNet.SetChecked(true)
		chkScreen.SetChecked(true)
		chkInput.SetChecked(true)
		chkMonitor.SetChecked(false)
	})
	btnBlackout := widget.NewButton("Preset: Blackout (All)", func() {
		chkNet.SetChecked(true)
		chkScreen.SetChecked(true)
		chkInput.SetChecked(true)
		chkMonitor.SetChecked(true)
	})
	btnApply := widget.NewButtonWithIcon("Apply Combination", theme.ConfirmIcon(), func() {
		applyState(protocol.DeviceLockState{
			InternetDisabled: chkNet.Checked,
			ScreenLocked:     chkScreen.Checked,
			InputLocked:      chkInput.Checked,
			MonitorOff:       chkMonitor.Checked,
			LockMessage:      strings.TrimSpace(msgEntry.Text),
		}, dlg)
	})
	btnApply.Importance = widget.HighImportance

	btnUnlock := widget.NewButtonWithIcon("Unlock All", theme.MediaPlayIcon(), func() {
		chkNet.SetChecked(false)
		chkScreen.SetChecked(false)
		chkInput.SetChecked(false)
		chkMonitor.SetChecked(false)
		applyState(protocol.DeviceLockState{}, dlg)
	})

	content := container.NewVBox(
		widget.NewLabelWithStyle(d.Host, fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		statusLbl,
		widget.NewSeparator(),
		chkNet,
		chkScreen,
		chkInput,
		chkMonitor,
		widget.NewForm(widget.NewFormItem("Lock Message", msgEntry)),
		container.NewHBox(btnExam, btnBlackout),
		widget.NewSeparator(),
		container.NewHBox(btnUnlock, layout.NewSpacer(), btnApply),
	)

	dlg = dialog.NewCustom("Device Restrictions", "Close", container.NewPadded(content), parent)
	fitDialog(dlg, parent, 560, 400)
	dlg.Show()

	// Fetch current lock state asynchronously.
	go func() {
		resp, err := b.sysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "lock.status"})
		fyne.Do(func() {
			if err != nil {
				statusLbl.SetText("Unable to query current lock state: " + err.Error())
				return
			}
			if resp.Lock != nil {
				chkNet.SetChecked(resp.Lock.InternetDisabled)
				chkScreen.SetChecked(resp.Lock.ScreenLocked)
				chkInput.SetChecked(resp.Lock.InputLocked)
				chkMonitor.SetChecked(resp.Lock.MonitorOff)
				msgEntry.SetText(resp.Lock.LockMessage)
			}
			statusLbl.SetText("Current: " + formatLockSummary(resp.Lock))
		})
	}()
}

// openBatchLockDialog opens a unified batch/group/device restrictions dialog that
// targets selected devices, a chosen device group, specific checked devices, or all online devices.
func (b *dashboard) openBatchLockDialog(parent fyne.Window, initial []protocol.Device) {
	if parent == nil {
		parent = b.Window
	}
	var restrictAct *bulkAction
	for _, a := range bulkRegistry() {
		if a.ID == "device.restrict" {
			cp := a
			restrictAct = &cp
			break
		}
	}
	if restrictAct == nil {
		dialog.ShowError(fmt.Errorf("device.restrict action not registered"), parent)
		return
	}

	pickerUI, resolveTargets := b.buildTargetPicker(initial, false)

	chkNet := widget.NewCheck("Disable Internet (keeps Noduno API & remote control connected)", nil)
	chkScreen := widget.NewCheck("Lock Screen Overlay (fullscreen lock icon + message, blocks Task Manager)", nil)
	chkInput := widget.NewCheck("Lock Keyboard & Mouse Input (remote Admin control still works)", nil)
	chkMonitor := widget.NewCheck("Disable Monitor (blackout + locked until Admin re-enables)", nil)

	msgEntry := widget.NewEntry()
	msgEntry.SetPlaceHolder("Optional message shown on lock screen…")

	var dlg dialog.Dialog
	runBatch := func(netLock, scrLock, inLock, monOff bool) {
		targets := resolveTargets()
		if len(targets) == 0 {
			dialog.ShowInformation("No Targets", "Select at least one target device or group.", parent)
			return
		}
		params := map[string]string{
			"internet_disabled": strconv.FormatBool(netLock),
			"screen_locked":     strconv.FormatBool(scrLock),
			"input_locked":      strconv.FormatBool(inLock),
			"monitor_off":       strconv.FormatBool(monOff),
			"lock_message":      strings.TrimSpace(msgEntry.Text),
		}
		if dlg != nil {
			dlg.Hide()
		}
		job := b.bulk.Start(b, *restrictAct, targets, params)
		b.openBulkJobMonitor(job)
	}

	btnExam := widget.NewButton("Preset: Focus Lock (Net + Screen + Input)", func() {
		chkNet.SetChecked(true)
		chkScreen.SetChecked(true)
		chkInput.SetChecked(true)
		chkMonitor.SetChecked(false)
	})
	btnBlackout := widget.NewButton("Preset: Blackout (All)", func() {
		chkNet.SetChecked(true)
		chkScreen.SetChecked(true)
		chkInput.SetChecked(true)
		chkMonitor.SetChecked(true)
	})
	btnUnlock := widget.NewButtonWithIcon("Unlock All Targets", theme.MediaPlayIcon(), func() {
		runBatch(false, false, false, false)
	})
	btnApply := widget.NewButtonWithIcon("Apply to Targets", theme.ConfirmIcon(), func() {
		runBatch(chkNet.Checked, chkScreen.Checked, chkInput.Checked, chkMonitor.Checked)
	})
	btnApply.Importance = widget.HighImportance

	content := container.NewVBox(
		pickerUI,
		widget.NewSeparator(),
		chkNet,
		chkScreen,
		chkInput,
		chkMonitor,
		widget.NewForm(widget.NewFormItem("Lock Message", msgEntry)),
		container.NewHBox(btnExam, btnBlackout),
		widget.NewSeparator(),
		container.NewHBox(btnUnlock, layout.NewSpacer(), btnApply),
	)

	dlg = dialog.NewCustom("Device Restrictions", "Close", container.NewPadded(content), parent)
	fitDialog(dlg, parent, 620, 620)
	dlg.Show()
}
