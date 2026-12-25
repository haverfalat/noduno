package admin

import (
	"flag"
	"fmt"
	"strconv"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"

	"noduno/pkg/client"
	"noduno/pkg/protocol"
)

func (b *dashboard) watchInventory() {
	var version uint64
	for {
		select {
		case <-b.done:
			return
		default:
		}
		var next uint64
		err := b.api.Do("GET", "/inventory/changes?since="+strconv.FormatUint(version, 10), nil, &next)
		if err != nil {
			if err == client.Unauthorized {
				fyne.Do(b.refresh)
				return
			}
			select {
			case <-b.done:
				return
			case <-time.After(time.Second):
			}
		} else {
			version = next
		}

		fyne.Do(b.refresh)
	}
}

func (b *dashboard) stop() {
	select {
	case <-b.done:
		return
	default:
		close(b.done)
	}

	if b.remoteH != nil {
		b.remoteH.StopAll()
	}
	if b.filesTab != nil {
		b.filesTab.close()
	}
	if b.termTab != nil {
		b.termTab.close()
	}
	for _, w := range b.details {
		w.Close()
	}
	go b.api.Do("POST", "/logout", nil, nil)
}

func (b *dashboard) signOut(expired bool) {
	b.stop()
	w := b.Window
	if browserServer() == "" {
		w = fyne.CurrentApp().NewWindow("Noduno")
		w.Resize(fyne.NewSize(410, 340))
		w.CenterOnScreen()
		login(w)
		w.Show()
		b.Close()
	} else {
		w.SetOnClosed(nil)
		login(w)
	}
	if expired {
		dialog.ShowInformation("Session expired", "Sign in again to continue.", w)
	}
}

func (b *dashboard) logUI(deviceID int64, action, detail string, meta map[string]any) {
	if b == nil || b.api.Token == "" || flag.Lookup("test.v") != nil {
		return
	}
	go func() {
		_ = b.api.Do("POST", "/audit/ui", map[string]any{
			"device_id": deviceID,
			"action":    action,
			"detail":    detail,
			"metadata":  meta,
		}, nil)
	}()
}

func (b *dashboard) request(method, path string, in, out any, success func()) {
	go func() {
		err := b.api.Do(method, path, in, out)
		fyne.Do(func() {
			select {
			case <-b.done:
				return
			default:
			}
			if path == "/inventory" {
				b.busy = false
				if b.pending {
					b.pending = false
					defer b.refresh()
				}
			}
			if err == client.Unauthorized {
				b.signOut(true)
				return
			}
			if err != nil {
				if b.notifs != nil {
					b.notifs.Add("error", method+" "+path+" failed", err.Error())
				}
				if path == "/inventory" {
					b.status.SetText("Refresh failed: " + err.Error())
				} else {
					dialog.ShowError(err, b)
				}
				return
			}
			success()
		})
	}()
}

func (b *dashboard) refresh() {
	select {
	case <-b.done:
		return
	default:
	}
	if b.busy {
		b.pending = true
		return
	}
	b.busy = true
	var data protocol.Inventory
	b.request("GET", "/inventory", nil, &data, func() {
		b.data = data
		b.updateGroups()
		b.updateDevices()
		if b.refreshUpdatesUI != nil {
			b.refreshUpdatesUI()
		}
		b.selectDevice(b.selectedDevice)
		if b.admin {
			b.updateAccounts()
			if b.refreshIAM != nil {
				b.refreshIAM()
			}
		}
		online := 0
		live := make(map[int64]bool)
		for _, d := range data.Devices {
			if d.Online {
				online++
			}
			live[d.ID] = true
			if w := b.details[d.ID]; w != nil {
				b.updateWindow(w, d)
			}
		}
		for id, w := range b.details {
			if !live[id] {
				w.Close()
			}
		}
		b.status.SetText(fmt.Sprintf("%d online / %d devices, Updated %s", online, len(data.Devices), time.Now().Format("15:04:05")))
	})
}
