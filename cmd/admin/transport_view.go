package main

import (
	"fmt"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/transport"
)

func (b *dashboard) transportPage() fyne.CanvasObject {
	list := newRecordList([]string{"Metric", "Admin Console (Local)", "API Server (Remote)"}, "Loading transport diagnostics…")
	status := widget.NewLabel("NDP2 binary framing + Zstandard compression + X25519/ChaCha20-Poly1305 AEAD & TLS 1.3")

	scheme := "HTTP / LAN"
	if strings.HasPrefix(strings.ToLower(b.api.Server), "https://") {
		scheme = "HTTPS (TLS 1.3)"
	}

	reload := func() {
		local := transport.Global.Snapshot()
		var remote transport.Stats
		b.request("GET", "/transport/stats", nil, &remote, func() {
			rows := []record{
				{key: "relay", cells: []cell{value("Binary relay time (incl. I/O)"), value("Unavailable"), value(fmt.Sprintf("%.2f ms avg, %d chunks", remote.RelayMs, remote.RelayChunks))}},
				{key: "direct", cells: []cell{value("Data Plane (Direct / Relay)"), value(fmt.Sprintf("%d direct (%d upgrades, %d fallbacks), %d relay", local.DirectSessions, local.DirectUpgrades, local.DirectFallbacks, local.RelaySessions)), value(fmt.Sprintf("%d relay active", remote.ActiveSessions))}},
				{key: "direct_rtt", cells: []cell{value("Last Direct LAN/P2P RTT"), value(fmt.Sprintf("%.2f ms", local.LastDirectRTTMs)), value("Unavailable")}},
				{key: "proto", cells: []cell{value("Protocol"), value(fmt.Sprintf("NDP v%d (%s)", local.ProtocolVersion, scheme)), value(fmt.Sprintf("NDP v%d", remote.ProtocolVersion))}},
				{key: "cipher", cells: []cell{value("Encryption Suite"), value(local.CipherSuite), value(remote.CipherSuite)}},
				{key: "comp", cells: []cell{value("Compression"), value(fmt.Sprintf("%s (%.1f%% saved)", local.CompressionAlgo, local.CompressionPct)), value(fmt.Sprintf("%s (%.1f%% saved)", remote.CompressionAlgo, remote.CompressionPct))}},
				{key: "rtt", cells: []cell{value("Round-Trip Latency"), value(fmt.Sprintf("%.2f ms (avg %.2f ms)", local.LastRTTMs, local.AvgRTTMs)), value(fmt.Sprintf("%.2f ms (avg %.2f ms)", remote.LastRTTMs, remote.AvgRTTMs))}},
				{key: "sessions", cells: []cell{value("Active / Total Sessions"), value(fmt.Sprintf("%d active / %d total", local.ActiveSessions, local.TotalSessions)), value(fmt.Sprintf("%d active / %d total", remote.ActiveSessions, remote.TotalSessions))}},
				{key: "tx", cells: []cell{value("Bytes Transmitted"), value(size(uint64(max(0, local.BytesTX)))), value(size(uint64(max(0, remote.BytesTX))))}},
				{key: "rx", cells: []cell{value("Bytes Received"), value(size(uint64(max(0, local.BytesRX)))), value(size(uint64(max(0, remote.BytesRX))))}},
				{key: "frames", cells: []cell{value("Frames (TX / RX)"), value(fmt.Sprintf("%d / %d", local.FramesTX, local.FramesRX)), value(fmt.Sprintf("%d / %d", remote.FramesTX, remote.FramesRX))}},
				{key: "reconn", cells: []cell{value("Reconnects"), value(fmt.Sprint(local.Reconnects)), value(fmt.Sprint(remote.Reconnects))}},
				{key: "errs", cells: []cell{value("Frame / Transport Errors"), value(fmt.Sprint(local.FrameErrors)), value(fmt.Sprint(remote.FrameErrors))}},
				{key: "mem", cells: []cell{value("Heap Allocation"), value(fmt.Sprintf("%.1f MB", local.MemAllocMB)), value(fmt.Sprintf("%.1f MB", remote.MemAllocMB))}},
				{key: "go", cells: []cell{value("Goroutines / CPUs"), value(fmt.Sprintf("%d / %d CPUs", local.Goroutines, local.NumCPU)), value(fmt.Sprintf("%d / %d CPUs", remote.Goroutines, remote.NumCPU))}},
				{key: "up", cells: []cell{value("Process Uptime"), value(fmt.Sprintf("%ds", local.UptimeSec)), value(fmt.Sprintf("%ds", remote.UptimeSec))}},
			}
			list.set(rows)
			status.SetText(fmt.Sprintf("Server: %s, Updated %s", b.api.Server, time.Now().Format("15:04:05")))
		})
	}

	bar := container.NewHBox(
		heading("Transport & Protocol Diagnostics"),
		layout.NewSpacer(),
		widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), reload),
	)
	reload()
	return container.NewPadded(container.NewBorder(bar, status, nil, nil, list.Container))
}
