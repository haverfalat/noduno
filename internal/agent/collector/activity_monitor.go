package collector

import (
	"fmt"
	"time"

	"noduno/internal/agent/diag"
	"noduno/pkg/client"
	"noduno/pkg/core/events"
	"noduno/pkg/protocol"
)

func StartActivityMonitor(c client.Client) {
	go func() {

		time.Sleep(4 * time.Second)

		prevUSB := snapshotUSB()
		prevVols := snapshotVolumes()
		prevOptical := snapshotOptical()
		prevSessions := snapshotUserSessions()
		prevApps := snapshotUserApps()
		prevWinApp, prevWinTitle := GetActiveWindowTitle()
		prevWindows := SnapshotOpenWindows()
		prevNet := snapshotNetworkAddrs()
		prevDisplays := snapshotDisplayNames()
		lastTick := time.Now()

		tick := time.NewTicker(15 * time.Second)
		defer tick.Stop()

		for range tick.C {
			now := time.Now()
			var batch []protocol.AgentEvent

			if gap := now.Sub(lastTick); gap > 25*time.Second {
				batch = append(batch, protocol.AgentEvent{
					Action:   "device.power.resume",
					Category: events.CatDeviceActivity,
					Severity: events.SevInfo,
					Detail:   fmt.Sprintf("System resumed after %s sleep/offline gap", gap.Round(time.Second)),
					Metadata: map[string]any{"gap_seconds": int64(gap.Seconds())},
				})
			}
			lastTick = now

			curUSB := snapshotUSB()
			for id, name := range curUSB {
				if _, existed := prevUSB[id]; !existed {
					batch = append(batch, protocol.AgentEvent{
						Action:   "device.usb.connected",
						Category: events.CatDeviceActivity,
						Severity: events.SevInfo,
						Detail:   name,
						Metadata: map[string]any{"device_id": id, "name": name},
					})
				}
			}
			for id, name := range prevUSB {
				if _, exists := curUSB[id]; !exists {
					batch = append(batch, protocol.AgentEvent{
						Action:   "device.usb.disconnected",
						Category: events.CatDeviceActivity,
						Severity: events.SevInfo,
						Detail:   name,
						Metadata: map[string]any{"device_id": id, "name": name},
					})
				}
			}
			prevUSB = curUSB

			curVols := snapshotVolumes()
			for mount, label := range curVols {
				if _, existed := prevVols[mount]; !existed {
					batch = append(batch, protocol.AgentEvent{
						Action:   "device.volume.mounted",
						Category: events.CatDeviceActivity,
						Severity: events.SevInfo,
						Detail:   label,
						Metadata: map[string]any{"mount": mount, "volume": label},
					})
				}
			}
			for mount, label := range prevVols {
				if _, exists := curVols[mount]; !exists {
					batch = append(batch, protocol.AgentEvent{
						Action:   "device.volume.unmounted",
						Category: events.CatDeviceActivity,
						Severity: events.SevInfo,
						Detail:   label,
						Metadata: map[string]any{"mount": mount, "volume": label},
					})
				}
			}
			prevVols = curVols

			curOptical := snapshotOptical()
			for id, status := range curOptical {
				if old, existed := prevOptical[id]; existed && old != status {
					act := "device.optical.ejected"
					if status == "loaded" {
						act = "device.optical.loaded"
					}
					batch = append(batch, protocol.AgentEvent{
						Action:   act,
						Category: events.CatDeviceActivity,
						Severity: events.SevInfo,
						Detail:   id,
						Metadata: map[string]any{"drive": id, "status": status},
					})
				}
			}
			prevOptical = curOptical

			curSessions := snapshotUserSessions()
			for key, label := range curSessions {
				if _, existed := prevSessions[key]; !existed {
					batch = append(batch, protocol.AgentEvent{
						Action:   "device.session.login",
						Category: events.CatDeviceActivity,
						Severity: events.SevInfo,
						Detail:   label,
						Metadata: map[string]any{"session": key, "user": label},
					})
				}
			}
			for key, label := range prevSessions {
				if _, exists := curSessions[key]; !exists {
					batch = append(batch, protocol.AgentEvent{
						Action:   "device.session.logout",
						Category: events.CatDeviceActivity,
						Severity: events.SevInfo,
						Detail:   label,
						Metadata: map[string]any{"session": key, "user": label},
					})
				}
			}
			prevSessions = curSessions

			curApps := snapshotUserApps()
			appEvents := 0
			for name, info := range curApps {
				if _, existed := prevApps[name]; !existed && appEvents < 10 {
					appEvents++
					batch = append(batch, protocol.AgentEvent{
						Action:   "device.app.launched",
						Category: events.CatDeviceActivity,
						Severity: events.SevInfo,
						Detail:   name,
						Metadata: map[string]any{"app": name, "pid": info.pid, "user": info.user},
					})
				}
			}
			for name, info := range prevApps {
				if _, exists := curApps[name]; !exists && appEvents < 10 {
					appEvents++
					batch = append(batch, protocol.AgentEvent{
						Action:   "device.app.closed",
						Category: events.CatDeviceActivity,
						Severity: events.SevInfo,
						Detail:   name,
						Metadata: map[string]any{"app": name, "pid": info.pid, "user": info.user},
					})
				}
			}
			prevApps = curApps

			curWinApp, curWinTitle := GetActiveWindowTitle()
			if (curWinTitle != "" || curWinApp != "") && (curWinApp != prevWinApp || curWinTitle != prevWinTitle) {
				detail := curWinTitle
				if curWinApp != "" && curWinTitle != "" {
					detail = curWinApp + ": " + curWinTitle
				} else if curWinApp != "" {
					detail = curWinApp
				}
				batch = append(batch, protocol.AgentEvent{
					Action:   "device.window.focus",
					Category: events.CatDeviceActivity,
					Severity: events.SevInfo,
					Detail:   detail,
					Metadata: map[string]any{"app": curWinApp, "title": curWinTitle},
				})
			}
			prevWinApp, prevWinTitle = curWinApp, curWinTitle

			curWindows := SnapshotOpenWindows()
			winEvents := 0
			for k, label := range curWindows {
				if _, existed := prevWindows[k]; !existed && winEvents < 8 {
					winEvents++
					batch = append(batch, protocol.AgentEvent{
						Action:   "device.window.opened",
						Category: events.CatDeviceActivity,
						Severity: events.SevInfo,
						Detail:   label,
						Metadata: map[string]any{"window": label},
					})
				}
			}
			for k, label := range prevWindows {
				if _, exists := curWindows[k]; !exists && winEvents < 8 {
					winEvents++
					batch = append(batch, protocol.AgentEvent{
						Action:   "device.window.closed",
						Category: events.CatDeviceActivity,
						Severity: events.SevInfo,
						Detail:   label,
						Metadata: map[string]any{"window": label},
					})
				}
			}
			if curWindows != nil {
				prevWindows = curWindows
			}

			curNet := snapshotNetworkAddrs()
			for k, addrs := range curNet {
				if prevAddrs, ok := prevNet[k]; !ok || prevAddrs != addrs {
					batch = append(batch, protocol.AgentEvent{
						Action:   "device.network.change",
						Category: events.CatDeviceActivity,
						Severity: events.SevInfo,
						Detail:   k + ": " + addrs,
						Metadata: map[string]any{"interface": k, "addresses": addrs},
					})
				}
			}
			for k, prevAddrs := range prevNet {
				if _, ok := curNet[k]; !ok {
					batch = append(batch, protocol.AgentEvent{
						Action:   "device.network.down",
						Category: events.CatDeviceActivity,
						Severity: events.SevWarn,
						Detail:   k + " disconnected (" + prevAddrs + ")",
						Metadata: map[string]any{"interface": k, "previous": prevAddrs},
					})
				}
			}
			prevNet = curNet

			curDisplays := snapshotDisplayNames()
			for id, name := range curDisplays {
				if _, ok := prevDisplays[id]; !ok {
					batch = append(batch, protocol.AgentEvent{
						Action:   "device.display.connected",
						Category: events.CatDeviceActivity,
						Severity: events.SevInfo,
						Detail:   name,
						Metadata: map[string]any{"display": name},
					})
				}
			}
			for id, name := range prevDisplays {
				if _, ok := curDisplays[id]; !ok {
					batch = append(batch, protocol.AgentEvent{
						Action:   "device.display.disconnected",
						Category: events.CatDeviceActivity,
						Severity: events.SevInfo,
						Detail:   name,
						Metadata: map[string]any{"display": name},
					})
				}
			}
			prevDisplays = curDisplays

			diag.PublishOrSpoolEvents(c, batch)
		}
	}()
}
