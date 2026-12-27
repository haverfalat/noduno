package activity

import (
	"fmt"
	"strings"

	"github.com/shirou/gopsutil/v4/disk"
	"noduno/internal/agent/audio"
	"noduno/internal/agent/camera"
	"noduno/internal/agent/screen"
	"noduno/internal/agent/sysmgmt"
	"noduno/pkg/core/events"
	"noduno/pkg/protocol"
)

type acSnap struct {
	known   bool
	online  bool
	percent int
}

type hardwareMonitor struct {
	lastUSB        map[string]protocol.USBDevice
	lastOptical    map[string]string
	lastAC         acSnap
	lastBattTier   string
	lastDisplays   map[string]protocol.Display
	lastVolumes    map[string]disk.PartitionStat
	lastDiskAlerts map[string]string
	lastAudioOut   map[string]string
	lastAudioIn    map[string]string
	lastDefOut     string
	lastDefIn      string
	lastCameras    map[string]string
}

func newHardwareMonitor() *hardwareMonitor {
	hw := sysmgmt.DiscoverHardware()
	m := &hardwareMonitor{
		lastUSB:        usbMap(hw.USB),
		lastOptical:    opticalMap(hw.Optical),
		lastAC:         acFromBattery(hw.Battery),
		lastDisplays:   snapshotDisplays(),
		lastVolumes:    snapshotVolumes(),
		lastDiskAlerts: map[string]string{},
		lastAudioOut:   map[string]string{},
		lastAudioIn:    map[string]string{},
		lastCameras:    snapshotCameras(),
	}
	m.lastAudioOut, m.lastDefOut, m.lastAudioIn, m.lastDefIn = snapshotAudioDevices()
	return m
}

func (m *hardwareMonitor) tickFast(emit eventEmitFn) {
	hw := sysmgmt.DiscoverHardware()

	curUSB := usbMap(hw.USB)
	for id, dev := range curUSB {
		if _, existed := m.lastUSB[id]; !existed {
			emit("hardware.usb.connected", usbLabel(dev), events.SevInfo, map[string]any{
				"id": dev.ID, "name": dev.Name, "vendor": dev.Vendor, "product": dev.Product,
			})
		}
	}
	for id, dev := range m.lastUSB {
		if _, exists := curUSB[id]; !exists {
			emit("hardware.usb.disconnected", usbLabel(dev), events.SevInfo, map[string]any{
				"id": dev.ID, "name": dev.Name, "vendor": dev.Vendor, "product": dev.Product,
			})
		}
	}
	m.lastUSB = curUSB

	curOpt := opticalMap(hw.Optical)
	for id, st := range curOpt {
		if prev, ok := m.lastOptical[id]; ok && prev != st {
			act := "hardware.optical.ejected"
			if st == "loaded" {
				act = "hardware.optical.loaded"
			}
			emit(act, id, events.SevInfo, map[string]any{"drive": id, "status": st})
		}
	}
	m.lastOptical = curOpt

	curAC := acFromBattery(hw.Battery)
	if m.lastAC.known && curAC.known && curAC.online != m.lastAC.online {
		if curAC.online {
			emit("hardware.power.ac_connected", fmt.Sprintf("battery %d%%", curAC.percent), events.SevInfo, map[string]any{"battery_pct": curAC.percent})
		} else {
			emit("hardware.power.ac_disconnected", fmt.Sprintf("battery %d%%", curAC.percent), events.SevInfo, map[string]any{"battery_pct": curAC.percent})
		}
	}
	if curAC.known {
		tier := ""
		switch {
		case !curAC.online && curAC.percent <= 10:
			tier = "critical"
		case !curAC.online && curAC.percent <= 20:
			tier = "low"
		case curAC.online && curAC.percent >= 100:
			tier = "full"
		}
		if tier != "" && tier != m.lastBattTier {
			sev := events.SevInfo
			if tier == "low" || tier == "critical" {
				sev = events.SevWarn
			}
			emit("hardware.battery."+tier, fmt.Sprintf("%d%%", curAC.percent), sev, map[string]any{
				"battery_pct": curAC.percent, "ac_online": curAC.online,
			})
		}
		m.lastBattTier = tier
	}
	m.lastAC = curAC

	curDisp := snapshotDisplays()
	for k, d := range curDisp {
		if _, ok := m.lastDisplays[k]; !ok {
			emit("hardware.display.connected", fmt.Sprintf("%s (%dx%d)", d.Name, d.Width, d.Height), events.SevInfo, map[string]any{
				"name": d.Name, "width": d.Width, "height": d.Height,
			})
		}
	}
	for k, d := range m.lastDisplays {
		if _, ok := curDisp[k]; !ok {
			emit("hardware.display.disconnected", d.Name, events.SevInfo, map[string]any{"name": d.Name})
		}
	}
	m.lastDisplays = curDisp

	curVols := snapshotVolumes()
	for mp, v := range curVols {
		if _, ok := m.lastVolumes[mp]; !ok {
			emit("hardware.volume.mounted", mp, events.SevInfo, map[string]any{"mount": mp, "device": v.Device, "fs": v.Fstype})
		}
	}
	for mp, v := range m.lastVolumes {
		if _, ok := curVols[mp]; !ok {
			emit("hardware.volume.unmounted", mp, events.SevInfo, map[string]any{"mount": mp, "device": v.Device})
			delete(m.lastDiskAlerts, mp)
		}
	}
	m.lastVolumes = curVols
}

func (m *hardwareMonitor) tickSlow(emit eventEmitFn) {
	// Disk space thresholds
	for mp := range m.lastVolumes {
		u, err := disk.Usage(mp)
		if err != nil || u.Total == 0 {
			continue
		}
		tier := ""
		if u.UsedPercent >= 95 {
			tier = "critical"
		} else if u.UsedPercent >= 90 {
			tier = "low"
		}
		if tier != "" && m.lastDiskAlerts[mp] != tier {
			emit("hardware.disk.space_"+tier, fmt.Sprintf("%s (%.1f%% used)", mp, u.UsedPercent), events.SevWarn, map[string]any{
				"mount": mp, "used_pct": u.UsedPercent, "free_gb": float64(u.Free) / (1 << 30),
			})
		}
		m.lastDiskAlerts[mp] = tier
	}

	// Audio output/input devices & default switch
	outs, defOut, ins, defIn := snapshotAudioDevices()
	for id, name := range outs {
		if _, ok := m.lastAudioOut[id]; !ok {
			emit("hardware.audio.output_added", name, events.SevInfo, map[string]any{"id": id, "name": name})
		}
	}
	for id, name := range m.lastAudioOut {
		if _, ok := outs[id]; !ok {
			emit("hardware.audio.output_removed", name, events.SevInfo, map[string]any{"id": id, "name": name})
		}
	}
	if defOut != "" && m.lastDefOut != "" && defOut != m.lastDefOut {
		emit("hardware.audio.default_output_changed", defOut, events.SevInfo, map[string]any{"old": m.lastDefOut, "new": defOut})
	}
	for id, name := range ins {
		if _, ok := m.lastAudioIn[id]; !ok {
			emit("hardware.audio.input_added", name, events.SevInfo, map[string]any{"id": id, "name": name})
		}
	}
	for id, name := range m.lastAudioIn {
		if _, ok := ins[id]; !ok {
			emit("hardware.audio.input_removed", name, events.SevInfo, map[string]any{"id": id, "name": name})
		}
	}
	if defIn != "" && m.lastDefIn != "" && defIn != m.lastDefIn {
		emit("hardware.audio.default_input_changed", defIn, events.SevInfo, map[string]any{"old": m.lastDefIn, "new": defIn})
	}
	m.lastAudioOut, m.lastDefOut, m.lastAudioIn, m.lastDefIn = outs, defOut, ins, defIn

	// Cameras
	cams := snapshotCameras()
	for id, name := range cams {
		if _, ok := m.lastCameras[id]; !ok {
			emit("hardware.camera.connected", name, events.SevInfo, map[string]any{"id": id, "name": name})
		}
	}
	for id, name := range m.lastCameras {
		if _, ok := cams[id]; !ok {
			emit("hardware.camera.disconnected", name, events.SevInfo, map[string]any{"id": id, "name": name})
		}
	}
	m.lastCameras = cams
}

func usbMap(list []protocol.USBDevice) map[string]protocol.USBDevice {
	out := map[string]protocol.USBDevice{}
	for _, d := range list {
		k := d.ID
		if k == "" {
			k = d.Name + "|" + d.Vendor + "|" + d.Product
		}
		if k != "" {
			out[k] = d
		}
	}
	return out
}

func opticalMap(list []protocol.OpticalDrive) map[string]string {
	out := map[string]string{}
	for _, d := range list {
		out[d.ID] = d.MediaStatus
	}
	return out
}

func usbLabel(d protocol.USBDevice) string {
	if d.Name != "" {
		return d.Name
	}
	s := strings.TrimSpace(d.Vendor + " " + d.Product)
	if s != "" {
		return s
	}
	return d.ID
}

func acFromBattery(b *protocol.BatteryInfo) acSnap {
	if b == nil {
		return acSnap{}
	}
	if b.ACOnline != nil {
		return acSnap{known: true, online: *b.ACOnline, percent: b.Percent}
	}
	if b.Present {
		return acSnap{known: true, online: b.Charging, percent: b.Percent}
	}
	return acSnap{}
}

func snapshotDisplays() map[string]protocol.Display {
	out := map[string]protocol.Display{}
	if screen.IsHeadless() {
		return out
	}
	for _, d := range screen.ListDisplays() {
		k := d.Name
		if k == "" {
			k = fmt.Sprintf("display-%d", d.ID)
		}
		out[k] = d
	}
	return out
}

func snapshotVolumes() map[string]disk.PartitionStat {
	out := map[string]disk.PartitionStat{}
	parts, err := disk.Partitions(false)
	if err != nil {
		return out
	}
	for _, p := range parts {
		if p.Mountpoint != "" {
			out[p.Mountpoint] = p
		}
	}
	return out
}

func snapshotAudioDevices() (outs map[string]string, defOut string, ins map[string]string, defIn string) {
	outs, ins = map[string]string{}, map[string]string{}
	st := audio.State(false)
	for _, o := range st.Outputs {
		outs[o.ID] = o.Name
		if o.Default {
			defOut = o.Name
		}
	}
	for _, i := range st.Inputs {
		ins[i.ID] = i.Name
		if i.Default {
			defIn = i.Name
		}
	}
	return
}

func snapshotCameras() map[string]string {
	out := map[string]string{}
	for _, c := range camera.List() {
		out[c.ID] = c.Name
	}
	return out
}
