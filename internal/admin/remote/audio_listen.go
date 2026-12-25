package remote

import (
	"path/filepath"
	"strings"
	"sync/atomic"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	adminmedia "noduno/internal/admin/media"
	"noduno/internal/admin/state"
	"noduno/internal/admin/ui"
	"noduno/pkg/protocol"
)

func (b *Handler) newAudioListenChannel(
	d protocol.Device,
	scope *state.ViewScope,
	title string,
	recKind string,
	opts []audioSourceOption,
	defaultIdx int,
	onSave func(string),
	compact bool,
) *audioListenChannel {
	vu := widget.NewProgressBar()
	status := widget.NewLabel("Idle")
	status.Wrapping = fyne.TextTruncate

	listen := &audioListenState{listenAudio: true}
	var autoRecord atomic.Bool
	selected := audioSourceOption{}
	sampleRate := 24000
	latencyMs := 80

	labels := make([]string, 0, len(opts))
	byLabel := map[string]audioSourceOption{}
	for _, o := range opts {
		lbl := o.label
		if _, exists := byLabel[lbl]; exists {
			lbl += " (" + o.device + ")"
		}
		labels = append(labels, lbl)
		byLabel[lbl] = o
	}

	srcSelect := widget.NewSelect(labels, func(val string) {
		listen.mu.Lock()
		selected = byLabel[val]
		listen.mu.Unlock()
	})
	if len(labels) > 0 {
		if defaultIdx < 0 || defaultIdx >= len(labels) {
			defaultIdx = 0
		}
		srcSelect.SetSelected(labels[defaultIdx])
	}

	qualSelect := widget.NewSelect([]string{"16 kHz", "24 kHz", "48 kHz"}, func(val string) {
		listen.mu.Lock()
		switch {
		case strings.HasPrefix(val, "16"):
			sampleRate = 16000
		case strings.HasPrefix(val, "48"):
			sampleRate = 48000
		default:
			sampleRate = 24000
		}
		listen.mu.Unlock()
	})
	qualSelect.SetSelected("24 kHz")

	latSelect := widget.NewSelect([]string{"40 ms", "80 ms", "160 ms"}, func(val string) {
		listen.mu.Lock()
		switch {
		case strings.HasPrefix(val, "40"):
			latencyMs = 40
		case strings.HasPrefix(val, "160"):
			latencyMs = 160
		default:
			latencyMs = 80
		}
		listen.mu.Unlock()
	})
	latSelect.SetSelected("80 ms")

	listenCheck := widget.NewCheck("Play locally", func(v bool) {
		if v {
			adminmedia.EnableAudioPlayback()
		}
		listen.mu.Lock()
		listen.listenAudio = v
		if !v && listen.player != nil {
			listen.player.Close()
			listen.player = nil
		} else if v && listen.activeStream != nil && listen.player == nil {
			listen.player = adminmedia.NewAudioPlayer(sampleRate)
		}
		listen.mu.Unlock()
	})
	listenCheck.SetChecked(true)

	var toggleBtn *widget.Button
	var recBtn *widget.Button

	recLabelOff, recLabelOn := "Record WAV", "Stop Rec"
	if compact {
		recLabelOff, recLabelOn = "Rec", "Stop"
	}

	stopRecording := func() {
		listen.mu.Lock()
		r := listen.wavRec
		listen.wavRec = nil
		listen.mu.Unlock()
		if r != nil {
			path, _ := r.Close()
			if onSave != nil && path != "" {
				onSave("Saved " + filepath.Base(path))
			}
		}
		scope.Update(func() {
			if recBtn != nil {
				recBtn.SetText(recLabelOff)
				recBtn.SetIcon(theme.MediaRecordIcon())
				recBtn.Importance = widget.MediumImportance
			}
		})
	}

	startRecording := func(rate int) {
		listen.mu.Lock()
		if listen.wavRec != nil {
			listen.mu.Unlock()
			return
		}
		if rate <= 0 {
			rate = sampleRate
		}
		r, err := adminmedia.NewWAVRecorder(d.Host, recKind, rate, 1)
		if err != nil {
			listen.mu.Unlock()
			if onSave != nil {
				onSave("WAV error: " + err.Error())
			}
			return
		}
		listen.wavRec = r
		path := r.Path()
		listen.mu.Unlock()
		if onSave != nil {
			onSave("REC " + filepath.Base(path))
		}
		scope.Update(func() {
			if recBtn != nil {
				recBtn.SetText(recLabelOn)
				recBtn.SetIcon(theme.MediaStopIcon())
				recBtn.Importance = widget.DangerImportance
			}
		})
	}

	stopStream := func() {
		srcSelect.Enable()
		qualSelect.Enable()
		latSelect.Enable()
		listen.mu.Lock()
		st := listen.activeStream
		p := listen.player
		listen.activeStream = nil
		listen.player = nil
		if listen.run != nil {
			close(listen.run)
			listen.run = nil
		}
		listen.mu.Unlock()
		if st != nil {
			_ = st.Close()
		}
		if p != nil {
			p.Close()
		}
		stopRecording()
		vu.SetValue(0)
	}
	scope.Add(stopStream)

	startStream := func() {
		listen.mu.Lock()
		if listen.run != nil || len(labels) == 0 {
			listen.mu.Unlock()
			return
		}
		opt := selected
		streamRate, streamLatency := sampleRate, latencyMs
		run := make(chan struct{})
		listen.run = run
		listen.mu.Unlock()

		if listenCheck.Checked {
			adminmedia.EnableAudioPlayback()
		}
		srcSelect.Disable()
		qualSelect.Disable()
		latSelect.Disable()
		toggleBtn.SetText("Stop")
		toggleBtn.SetIcon(theme.MediaStopIcon())
		status.SetText("Connecting...")

		if autoRecord.Load() {
			startRecording(streamRate)
		}

		go b.runAudioListen(listen, scope, run, d.ID, opt, streamRate, streamLatency, status, vu, func(errMsg string) {
			stopStream()
			toggleBtn.SetText("Listen")
			toggleBtn.SetIcon(theme.MediaPlayIcon())
			status.SetText("Error: " + errMsg)
		})
	}

	toggleBtn = ui.Primary("Listen", theme.MediaPlayIcon(), func() {
		listen.mu.Lock()
		active := listen.run != nil
		listen.mu.Unlock()
		if active {
			stopStream()
			toggleBtn.SetText("Listen")
			toggleBtn.SetIcon(theme.MediaPlayIcon())
			status.SetText("Stopped")
			return
		}
		startStream()
	})

	recBtn = widget.NewButtonWithIcon("Record WAV", theme.MediaRecordIcon(), func() {
		listen.mu.Lock()
		recording := listen.wavRec != nil
		active := listen.run != nil
		rate := sampleRate
		listen.mu.Unlock()
		if recording {
			stopRecording()
			return
		}
		if !active {
			startStream()
		}
		startRecording(rate)
	})

	if len(labels) == 0 {
		toggleBtn.Disable()
		recBtn.Disable()
		status.SetText("Unavailable")
	}

	var card fyne.CanvasObject
	if compact {
		recBtn.SetText("Rec")
		card = widget.NewCard("", "", container.NewVBox(
			container.NewBorder(nil, nil, ui.Heading(title), container.NewHBox(recBtn, toggleBtn), nil),
			srcSelect,
			container.NewBorder(nil, nil, listenCheck, nil, vu),
			status,
		))
	} else {
		card = widget.NewCard(title, "", container.NewVBox(
			container.NewBorder(nil, nil, nil, container.NewHBox(qualSelect, latSelect), srcSelect),
			container.NewHBox(listenCheck, layout.NewSpacer(), recBtn, toggleBtn),
			container.NewBorder(nil, nil, widget.NewLabel("Level"), nil, vu),
			status,
		))
	}

	return &audioListenChannel{
		ui: card,
		setAutoRec: func(on bool) {
			autoRecord.Store(on)
			listen.mu.Lock()
			active := listen.run != nil
			rate := sampleRate
			listen.mu.Unlock()
			if on && active {
				startRecording(rate)
			} else if !on {
				stopRecording()
			}
		},
		isRecording: func() bool {
			listen.mu.Lock()
			defer listen.mu.Unlock()
			return listen.wavRec != nil
		},
		isStreaming: func() bool {
			listen.mu.Lock()
			defer listen.mu.Unlock()
			return listen.run != nil
		},
		startIfReady: func() {
			if len(labels) > 0 {
				startStream()
			}
		},
		stop: stopStream,
	}
}
