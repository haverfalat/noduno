package agent

import (
	"log"
	"net"
	"os"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/mem"
	psnet "github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/process"
	"noduno/internal/agent/collector"
	"noduno/internal/agent/files"
	"noduno/internal/agent/screen"
	"noduno/pkg/client"
	"noduno/pkg/core/capabilities"
	"noduno/pkg/protocol"
)

var (
	lastNetTime time.Time
	lastNetRx   uint64
	lastNetTx   uint64
)

func safeProbe(name string, fn func()) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("probe %s recovered panic: %v", name, r)
		}
	}()
	fn()
}

func inventory() protocol.Report {
	r := protocol.Report{Capabilities: capabilities.AllIDs()}
	if h, err := host.Info(); err == nil {
		r.System = strings.TrimSpace(h.Platform + " " + h.PlatformVersion)
		r.Kernel = h.KernelVersion
		r.BootTime = h.BootTime
	}
	if cpus, err := cpu.Info(); err == nil && len(cpus) > 0 {
		r.Processor = cpus[0].ModelName
	}
	r.Cores, _ = cpu.Counts(false)
	safeProbe("detectVM", func() {
		vm := collector.DetectVM()
		r.VM = &protocol.VMInfo{
			Detected: vm.IsVM,
			Vendor:   vm.Vendor,
			Signals:  vm.Signals,
		}
	})
	safeProbe("platformInfo", func() { platformInfo(&r) })
	r.Headless = screen.IsHeadless()
	safeProbe("refreshUsage", func() { refreshUsage(&r) })
	return r
}

func refreshUsage(r *protocol.Report) {
	if m, err := mem.VirtualMemory(); err == nil {
		r.MemoryAvailable = m.Available
	}
	if swap, err := mem.SwapMemory(); err == nil {
		r.SwapTotal = swap.Total
		r.SwapUsed = swap.Used
	}
	if interfaces, err := net.Interfaces(); err == nil {
		r.Interfaces = []protocol.Adapter{}
		ports := portNames()
		for _, i := range interfaces {
			if i.Flags&net.FlagLoopback != 0 {
				continue
			}
			a := protocol.Adapter{Name: i.Name, Port: ports[i.Name], Hardware: i.HardwareAddr.String(), Flags: i.Flags.String(), MTU: i.MTU}
			addresses, _ := i.Addrs()
			for _, address := range addresses {
				a.Addresses = append(a.Addresses, address.String())
			}
			r.Interfaces = append(r.Interfaces, a)
		}
	}
	if parts, err := disk.Partitions(false); err == nil {
		r.Volumes = []protocol.Volume{}
		for _, p := range parts {
			mp := strings.TrimSpace(p.Mountpoint)
			if mp == "" || p.Fstype == "devfs" || p.Fstype == "autofs" {
				continue
			}
			v := protocol.Volume{Device: p.Device, Mount: mp, Format: p.Fstype, Label: files.VolumeLabel(mp)}
			if u, err := disk.Usage(mp); err == nil {
				v.Total = u.Total
				v.Used = u.Used
				v.Free = u.Free
			}
			r.Volumes = append(r.Volumes, v)
		}
	}
	r.Metrics = sampleMetrics(r.Volumes)
	r.UserSessions, r.SessionHelper = collectSessionReport()
	ls := getDeviceLockState()
	r.LockState = &ls
	r.DemoActive, r.DemoMode = getDemoLiveState()
	r.Headless = screen.IsHeadless()
}

func sampleMetrics(vols []protocol.Volume) *protocol.LiveMetrics {
	m := &protocol.LiveMetrics{BatteryPct: -1}
	if pcts, err := cpu.Percent(0, false); err == nil && len(pcts) > 0 {
		m.CPUPct = pcts[0]
	}
	if vm, err := mem.VirtualMemory(); err == nil {
		m.MemPct = vm.UsedPercent
	}
	var totalDisk, usedDisk uint64
	for _, v := range vols {
		totalDisk += v.Total
		usedDisk += v.Used
	}
	if totalDisk > 0 {
		m.DiskPct = float64(usedDisk) * 100.0 / float64(totalDisk)
	}
	if ioStats, err := psnet.IOCounters(false); err == nil && len(ioStats) > 0 {
		now := time.Now()
		rx, tx := ioStats[0].BytesRecv, ioStats[0].BytesSent
		if !lastNetTime.IsZero() {
			dt := now.Sub(lastNetTime).Seconds()
			if dt > 0.2 {
				if rx >= lastNetRx {
					m.NetRxBps = int64(float64(rx-lastNetRx) / dt)
				}
				if tx >= lastNetTx {
					m.NetTxBps = int64(float64(tx-lastNetTx) / dt)
				}
			}
		}
		lastNetTime, lastNetRx, lastNetTx = now, rx, tx
	}
	if up, err := host.Uptime(); err == nil {
		m.UptimeSec = up
	}
	if pids, err := process.Pids(); err == nil {
		m.ActiveProcs = len(pids)
	}
	if users, err := host.Users(); err == nil {
		m.ConnectedUsers = len(users)
	}
	hw := discoverHardware()
	if hw.Battery != nil {
		m.ACOnline = hw.Battery.ACOnline
		m.BatteryWatts = hw.Battery.BatteryWatts
	}
	if hw.Battery != nil && hw.Battery.Present {
		m.BatteryPct = hw.Battery.Percent
		m.BatteryCharging = hw.Battery.Charging
	}
	if len(hw.Sensors) > 0 {
		m.TempC = hw.Sensors[0].TempC
	}
	return m
}

func watchAudio(c client.Client, arm <-chan struct{}, ready chan<- bool) {
	for range arm {
		var pending bool
		err := c.Do("GET", "/audio/changes", nil, &pending)
		if err != nil {
			time.Sleep(time.Second)
		}
		ready <- pending
	}
}

func reportLoop(c client.Client, r protocol.Report, once bool) {
	enabled := r.Audio.Enabled
	arm := make(chan struct{}, 1)
	ready := make(chan bool)
	if enabled {
		go watchAudio(c, arm, ready)
		arm <- struct{}{}
	}
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	usage := make(chan protocol.Report, 1)
	go func() {
		updates := time.NewTicker(30 * time.Second)
		defer updates.Stop()
		for range updates.C {
			var snapshot protocol.Report
			refreshUsage(&snapshot)
			usage <- snapshot
		}
	}()
	var nextReport time.Time
	var lastRunningWrite time.Time
	var lastHealthWrite time.Time
	var lastSessionPoll time.Time
	var lastAudioPoll time.Time
	send := true
	for {
		if healthPath != "" && time.Since(lastRunningWrite) >= 10*time.Second {
			_ = os.WriteFile(healthPath+".running", []byte("alive"), 0600)
			lastRunningWrite = time.Now()
		}
		if send {
			var settings []protocol.AudioSetting
			err := c.Do("POST", "/report", r, &settings)
			if err == client.Unauthorized || (once && err != nil) {
				log.Fatal(err)
			}
			if err == nil && healthPath != "" && presenceHealthy.Load() && time.Since(lastHealthWrite) >= 10*time.Second {
				_ = os.WriteFile(healthPath, []byte("healthy"), 0600)
				lastHealthWrite = time.Now()
			}
			if once {
				log.Print("Reported")
				return
			}
			send = false
			nextReport = time.Now().Add(10 * time.Second)
			if err != nil {
				log.Print(err)
				nextReport = time.Now().Add(2 * time.Second)
			} else if enabled && len(settings) > 0 {
				message := ""
				for _, setting := range settings {
					if !setting.ValidFor(r.Audio) || !setAudio(setting) {
						message = "An output change failed. Check the device settings."
					}
				}
				r.Audio = audioState(enabled)
				lastAudioPoll = time.Now()
				if message != "" {
					r.Audio.Message = message
				}
				send = true
				continue
			}
		}
		select {
		case pending := <-ready:
			send = pending
			arm <- struct{}{}
		case snapshot := <-usage:
			r.MemoryAvailable = snapshot.MemoryAvailable
			r.SwapTotal, r.SwapUsed = snapshot.SwapTotal, snapshot.SwapUsed
			if snapshot.Interfaces != nil {
				r.Interfaces = snapshot.Interfaces
			}
			if snapshot.Volumes != nil {
				r.Volumes = snapshot.Volumes
			}
			if snapshot.Metrics != nil {
				r.Metrics = snapshot.Metrics
			}
			r.UserSessions = snapshot.UserSessions
			r.SessionHelper = snapshot.SessionHelper
			if r.SessionHelper != nil && r.SessionHelper.DesktopReady {
				for _, capID := range []string{capabilities.CapScreen, capabilities.CapMultiMonitor, capabilities.CapClipboard} {
					if !slices.Contains(r.Capabilities, capID) {
						r.Capabilities = append(r.Capabilities, capID)
					}
				}
			}
			send = true
		case now := <-tick.C:
			if now.Sub(lastSessionPoll) >= 10*time.Second {
				lastSessionPoll = now
				sessions, helper := collectSessionReport()
				if !reflect.DeepEqual(sessions, r.UserSessions) || !reflect.DeepEqual(helper, r.SessionHelper) {
					r.UserSessions = sessions
					r.SessionHelper = helper
					if helper != nil && helper.DesktopReady {
						for _, capID := range []string{capabilities.CapScreen, capabilities.CapMultiMonitor, capabilities.CapClipboard} {
							if !slices.Contains(r.Capabilities, capID) {
								r.Capabilities = append(r.Capabilities, capID)
							}
						}
					}
					send = true
				}
			}
			if enabled && now.Sub(lastAudioPoll) >= 10*time.Second {
				lastAudioPoll = now
				audio := audioState(enabled)
				if !reflect.DeepEqual(audio, r.Audio) {
					r.Audio = audio
					send = true
				}
			}
			if now.After(nextReport) {
				send = true
			}
		}
	}
}
