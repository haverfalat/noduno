package sysmgmt

import (
	"fmt"
	"noduno/internal/admin/ui"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/pkg/transport"
)

func (b *Handler) transportPage() fyne.CanvasObject {
	list := ui.NewRecordList([]string{"Metric", "Admin Console (Local)", "API Server (Remote)"}, "Loading transport diagnostics…")
	status := widget.NewLabel("NDP2 binary framing + Zstandard compression + X25519/ChaCha20-Poly1305 AEAD & TLS 1.3")

	scheme := "HTTP / LAN"
	if strings.HasPrefix(strings.ToLower(b.API.Server), "https://") {
		scheme = "HTTPS (TLS 1.3)"
	}

	reload := func() {
		local := transport.Global.Snapshot()
		var remote transport.Stats
		b.Request("GET", "/transport/stats", nil, &remote, func() {
			rows := []ui.Record{
				{Key: "relay", Cells: []ui.Cell{ui.Value("Binary relay time (incl. I/O)"), ui.Value("Unavailable"), ui.Value(fmt.Sprintf("%.2f ms avg, %d chunks", remote.RelayMs, remote.RelayChunks))}},
				{Key: "direct", Cells: []ui.Cell{ui.Value("Data Plane (Direct / Relay)"), ui.Value(fmt.Sprintf("%d direct (%d upgrades, %d fallbacks), %d relay", local.DirectSessions, local.DirectUpgrades, local.DirectFallbacks, local.RelaySessions)), ui.Value(fmt.Sprintf("%d relay active", remote.ActiveSessions))}},
				{Key: "direct_rtt", Cells: []ui.Cell{ui.Value("Last Direct LAN/P2P RTT"), ui.Value(fmt.Sprintf("%.2f ms", local.LastDirectRTTMs)), ui.Value("Unavailable")}},
				{Key: "proto", Cells: []ui.Cell{ui.Value("Protocol"), ui.Value(fmt.Sprintf("NDP v%d (%s)", local.ProtocolVersion, scheme)), ui.Value(fmt.Sprintf("NDP v%d", remote.ProtocolVersion))}},
				{Key: "cipher", Cells: []ui.Cell{ui.Value("Encryption Suite"), ui.Value(local.CipherSuite), ui.Value(remote.CipherSuite)}},
				{Key: "comp", Cells: []ui.Cell{ui.Value("Compression"), ui.Value(fmt.Sprintf("%s (%.1f%% saved)", local.CompressionAlgo, local.CompressionPct)), ui.Value(fmt.Sprintf("%s (%.1f%% saved)", remote.CompressionAlgo, remote.CompressionPct))}},
				{Key: "rtt", Cells: []ui.Cell{ui.Value("Round-Trip Latency"), ui.Value(fmt.Sprintf("%.2f ms (avg %.2f ms)", local.LastRTTMs, local.AvgRTTMs)), ui.Value(fmt.Sprintf("%.2f ms (avg %.2f ms)", remote.LastRTTMs, remote.AvgRTTMs))}},
				{Key: "sessions", Cells: []ui.Cell{ui.Value("Active / Total Sessions"), ui.Value(fmt.Sprintf("%d active / %d total", local.ActiveSessions, local.TotalSessions)), ui.Value(fmt.Sprintf("%d active / %d total", remote.ActiveSessions, remote.TotalSessions))}},
				{Key: "tx", Cells: []ui.Cell{ui.Value("Bytes Transmitted"), ui.Value(size(uint64(max(0, local.BytesTX)))), ui.Value(size(uint64(max(0, remote.BytesTX))))}},
				{Key: "rx", Cells: []ui.Cell{ui.Value("Bytes Received"), ui.Value(size(uint64(max(0, local.BytesRX)))), ui.Value(size(uint64(max(0, remote.BytesRX))))}},
				{Key: "frames", Cells: []ui.Cell{ui.Value("Frames (TX / RX)"), ui.Value(fmt.Sprintf("%d / %d", local.FramesTX, local.FramesRX)), ui.Value(fmt.Sprintf("%d / %d", remote.FramesTX, remote.FramesRX))}},
				{Key: "reconn", Cells: []ui.Cell{ui.Value("Reconnects"), ui.Value(fmt.Sprint(local.Reconnects)), ui.Value(fmt.Sprint(remote.Reconnects))}},
				{Key: "errs", Cells: []ui.Cell{ui.Value("Frame / Transport Errors"), ui.Value(fmt.Sprint(local.FrameErrors)), ui.Value(fmt.Sprint(remote.FrameErrors))}},
				{Key: "mem", Cells: []ui.Cell{ui.Value("Heap Allocation"), ui.Value(fmt.Sprintf("%.1f MB", local.MemAllocMB)), ui.Value(fmt.Sprintf("%.1f MB", remote.MemAllocMB))}},
				{Key: "go", Cells: []ui.Cell{ui.Value("Goroutines / CPUs"), ui.Value(fmt.Sprintf("%d / %d CPUs", local.Goroutines, local.NumCPU)), ui.Value(fmt.Sprintf("%d / %d CPUs", remote.Goroutines, remote.NumCPU))}},
				{Key: "up", Cells: []ui.Cell{ui.Value("Process Uptime"), ui.Value(fmt.Sprintf("%ds", local.UptimeSec)), ui.Value(fmt.Sprintf("%ds", remote.UptimeSec))}},
			}
			list.Set(rows)
			status.SetText(fmt.Sprintf("Server: %s, Updated %s", b.API.Server, time.Now().Format("15:04:05")))
		})
	}

	bar := container.NewHBox(
		ui.Heading("Transport & Protocol Diagnostics"),
		layout.NewSpacer(),
		widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), reload),
	)
	reload()
	return container.NewPadded(container.NewBorder(bar, status, nil, nil, list.Container))
}
