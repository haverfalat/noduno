package sysmgmt

import (
	"fmt"
	"noduno/internal/admin/state"
	"noduno/internal/admin/ui"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/pkg/protocol"
)

func (b *Handler) registryView(w state.DeviceContext) fyne.CanvasObject {
	isWin := w.Device.OS == "windows"
	pathEntry := widget.NewEntry()
	if isWin {
		pathEntry.SetPlaceHolder(`HKEY_LOCAL_MACHINE\SOFTWARE`)
	} else {
		pathEntry.SetPlaceHolder("sysctl (platform configuration)")
		pathEntry.SetText("sysctl")
	}
	status := widget.NewLabel("Ready")
	subList := ui.NewRecordList([]string{"Subkeys / Sections"}, "No subkeys")
	valList := ui.NewRecordList([]string{"Name", "Type", "Data"}, "No values")

	var load func(string)
	load = func(p string) {
		if !b.Available(w.Device, "sysmgmt") {
			status.SetText("Device offline or agent update required")
			return
		}
		status.SetText("Reading " + p + "â€¦")
		go func() {
			resp, err := b.SysMgmtCall(w.Device.ID, protocol.SysMgmtFrame{Op: "reg.list", Path: p})
			fyne.Do(func() {
				if err != nil {
					status.SetText("Error: " + err.Error())
					return
				}
				if resp.Registry == nil {
					return
				}
				pathEntry.SetText(resp.Registry.Path)
				var sRows []ui.Record
				for _, sk := range resp.Registry.Subkeys {
					next := sk
					if resp.Registry.Path != "" {
						sep := "/"
						if isWin {
							sep = `\`
						}
						next = resp.Registry.Path + sep + sk
					}
					target := next
					sRows = append(sRows, ui.Record{Key: target, Cells: []ui.Cell{ui.Value(sk)}, Activate: func() { load(target) }})
				}
				subList.Set(sRows)

				var vRows []ui.Record
				for _, v := range resp.Registry.Values {
					vRows = append(vRows, ui.Record{Key: v.Name, Cells: []ui.Cell{ui.Value(v.Name), ui.Value(v.Type), ui.Value(v.Data)}})
				}
				valList.Set(vRows)
				status.SetText(fmt.Sprintf("%d subkeys, %d values", len(sRows), len(vRows)))
			})
		}()
	}

	pathEntry.OnSubmitted = func(p string) { load(p) }
	setBtn := widget.NewButton("Set Value", func() {
		nameE, dataE := widget.NewEntry(), widget.NewEntry()
		typeSel := widget.NewSelect([]string{"REG_SZ", "REG_DWORD", "REG_QWORD", "REG_BINARY", "REG_MULTI_SZ"}, nil)
		typeSel.SetSelected("REG_SZ")
		dialog.ShowForm("Set Value", "Save", "Cancel", []*widget.FormItem{
			widget.NewFormItem("Name", nameE),
			widget.NewFormItem("Type", typeSel),
			widget.NewFormItem("Data", dataE),
		}, func(ok bool) {
			if !ok || nameE.Text == "" {
				return
			}
			go func() {
				_, err := b.SysMgmtCall(w.Device.ID, protocol.SysMgmtFrame{
					Op: "reg.set", Path: pathEntry.Text, Name: nameE.Text, ValueType: typeSel.Selected, ValueData: dataE.Text,
				})
				fyne.Do(func() {
					if err != nil {
						dialog.ShowError(err, w)
					} else {
						load(pathEntry.Text)
					}
				})
			}()
		}, w)
	})
	exportBtn := widget.NewButton("Export", func() {
		go func() {
			resp, err := b.SysMgmtCall(w.Device.ID, protocol.SysMgmtFrame{Op: "reg.export", Path: pathEntry.Text})
			fyne.Do(func() {
				if err != nil {
					dialog.ShowError(err, w)
					return
				}
				fyne.CurrentApp().Clipboard().SetContent(resp.ExportText)
				status.SetText("Exported section copied to clipboard")
			})
		}()
	})

	top := container.NewBorder(nil, nil, nil, container.NewHBox(widget.NewButton("Go", func() { load(pathEntry.Text) }), setBtn, exportBtn), pathEntry)
	split := container.NewHSplit(subList.Container, valList.Container)
	split.Offset = 0.28
	load(pathEntry.Text)
	return container.NewPadded(container.NewBorder(top, status, nil, nil, split))
}

func (b *Handler) hardwareView(w state.DeviceContext) fyne.CanvasObject {
	body := container.NewVBox(widget.NewLabel("Loading hardware inventoryâ€¦"))
	status := widget.NewLabel("Ready")

	var load func()
	load = func() {
		if !b.Available(w.Device, "sysmgmt") {
			status.SetText("Device offline or agent update required")
			return
		}
		status.SetText("Discovering hardwareâ€¦")
		go func() {
			resp, err := b.SysMgmtCall(w.Device.ID, protocol.SysMgmtFrame{Op: "hw.list"})
			fyne.Do(func() {
				if err != nil {
					status.SetText("Error: " + err.Error())
					return
				}
				hw := resp.Hardware
				if hw == nil {
					return
				}
				body.Objects = nil
				if hw.Battery != nil && hw.Battery.Present {
					state := "Discharging"
					if hw.Battery.Charging {
						state = "Charging"
					}
					body.Add(ui.Facts("Battery", "Charge", fmt.Sprintf("%d%% (%s)", hw.Battery.Percent, state), "Health", hw.Battery.Health))
				}
				if len(hw.Sensors) > 0 {
					var pairs []string
					for _, s := range hw.Sensors {
						pairs = append(pairs, s.Name, fmt.Sprintf("%.1f Â°C", s.TempC))
					}
					body.Add(ui.Facts("Temperature Sensors", pairs...))
				}
				var claims []protocol.PeripheralClaim
				_ = b.API.Do("GET", fmt.Sprintf("/devices/%d/peripherals/claims", w.Device.ID), nil, &claims)
				claimByID := map[string]protocol.PeripheralClaim{}
				for _, cl := range claims {
					claimByID[cl.PeripheralID] = cl
				}

				makeClaimControls := func(periphID, periphName, kind, mount string) fyne.CanvasObject {
					if cl, taken := claimByID[periphID]; taken {
						lbl := widget.NewLabel("Claimed by " + cl.ClaimedBy)
						lbl.Importance = widget.WarningImportance
						relBtn := widget.NewButton("Release", func() {
							b.Request("DELETE", fmt.Sprintf("/devices/%d/peripherals/claims/%d", w.Device.ID, cl.ID), nil, nil, load)
						})
						row := container.NewHBox(lbl)
						if mount != "" {
							row.Add(widget.NewButton("Open "+mount, func() {
								b.OpenFiles(w.Device)
							}))
						}
						row.Add(relBtn)
						return row
					}
					return widget.NewButton("Claim (Passthrough)", func() {
						b.Request("POST", fmt.Sprintf("/devices/%d/peripherals/claim", w.Device.ID), protocol.PeripheralClaim{
							PeripheralID:   periphID,
							PeripheralName: periphName,
							Kind:           kind,
							Direction:      "remote_to_local",
							MountPoint:     mount,
						}, nil, func() {
							status.SetText("Claimed " + periphName + " exclusively")
							load()
						})
					})
				}

				if len(hw.Optical) > 0 {
					optBox := container.NewVBox()
					for _, drv := range hw.Optical {
						id := drv.ID
						mp := drv.MountPoint
						if mp == "" {
							mp = drv.ID
						}
						optBox.Add(container.NewHBox(
							widget.NewLabel(fmt.Sprintf("%s [%s], Media: %s", drv.Name, mp, drv.MediaStatus)),
							layout.NewSpacer(),
							makeClaimControls("optical:"+drv.ID, drv.Name, "optical", mp),
							widget.NewButton("Eject", func() {
								go func() {
									_, _ = b.SysMgmtCall(w.Device.ID, protocol.SysMgmtFrame{Op: "hw.eject", DriveID: id})
									fyne.Do(load)
								}()
							}),
							widget.NewButton("Close tray", func() {
								go func() {
									_, _ = b.SysMgmtCall(w.Device.ID, protocol.SysMgmtFrame{Op: "hw.close_tray", DriveID: id})
									fyne.Do(load)
								}()
							}),
						))
					}
					body.Add(widget.NewCard("Optical Drives", "", optBox))
				} else {
					body.Add(widget.NewCard("Optical Drives", "", widget.NewLabel("No optical drives detected.")))
				}
				usbBox := container.NewVBox()
				if len(hw.USB) == 0 {
					usbBox.Add(widget.NewLabel("No USB peripherals reported."))
				} else {
					for _, u := range hw.USB {
						label := u.Name
						if u.MountPoint != "" {
							label += " [" + u.MountPoint + "]"
						}
						if u.SizeBytes > 0 {
							label += " (" + size(u.SizeBytes) + ")"
						}
						if u.DeviceType != "" && u.DeviceType != "other" {
							label += " [" + strings.ToUpper(u.DeviceType) + "]"
						}
						if u.Vendor != "" {
							label += ", " + u.Vendor
						}
						kind := u.DeviceType
						if kind == "" {
							kind = "storage"
						}
						usbBox.Add(container.NewBorder(nil, nil, nil, makeClaimControls(u.ID, u.Name, kind, u.MountPoint), widget.NewLabel(label)))
					}
				}
				body.Add(widget.NewCard(fmt.Sprintf("USB Peripherals & Exclusive Passthrough (%d)", len(hw.USB)), "Exclusive claims prevent multiple admins from colliding on the same drive or peripheral.", usbBox))
				body.Refresh()
				status.SetText("Updated " + time.Now().Format("15:04:05"))
			})
		}()
	}

	top := container.NewHBox(ui.Heading("Hardware & Peripherals"), layout.NewSpacer(), widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), load))
	load()
	return container.NewPadded(container.NewBorder(top, status, nil, nil, container.NewVScroll(body)))
}
