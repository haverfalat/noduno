package remote

import (
	adminmedia "noduno/internal/admin/media"
	"noduno/internal/admin/state"
	"noduno/internal/admin/ui"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/pkg/client"
	mediaaudio "noduno/pkg/media/audio"
	"noduno/pkg/protocol"
)

func newLocalAudioSourceSelect() (fyne.CanvasObject, *widget.Select, func() string) {
	devs := adminmedia.ListLocalMics()
	var inputs, outputs []adminmedia.LocalMicDevice
	for _, m := range devs {
		if m.Kind == "output" {
			outputs = append(outputs, m)
		} else {
			inputs = append(inputs, m)
		}
	}

	const hdrIn = "Inputs"
	const hdrOut = "Outputs"
	var inLabels, outLabels []string
	inIDs := map[string]string{"Default Microphone": "default"}
	outIDs := map[string]string{"Default System Audio": "out:default"}
	defIn := "Default Microphone"
	inLabels = append(inLabels, defIn)

	for _, m := range inputs {
		lbl := m.Name
		if _, exists := inIDs[lbl]; exists {
			lbl += " (" + m.ID + ")"
		}
		inLabels = append(inLabels, lbl)
		inIDs[lbl] = m.ID
		if m.Default {
			defIn = lbl
		}
	}

	defOut := "Default System Audio"
	outLabels = append(outLabels, defOut)
	for _, m := range outputs {
		lbl := m.Name
		if _, exists := outIDs[lbl]; exists {
			lbl += " (" + strings.TrimPrefix(m.ID, "out:") + ")"
		}
		outLabels = append(outLabels, lbl)
		outIDs[lbl] = m.ID
	}

	mode := hdrIn
	selectedID := inIDs[defIn]
	sel := widget.NewSelect(inLabels, nil)
	sel.OnChanged = func(val string) {
		if mode == hdrOut {
			if id, ok := outIDs[val]; ok {
				selectedID = id
			}
		} else {
			if id, ok := inIDs[val]; ok {
				selectedID = id
			}
		}
	}
	sel.SetSelected(defIn)

	var btnIn, btnOut *widget.Button
	setMode := func(next string) {
		mode = next
		if mode == hdrOut {
			sel.Options = outLabels
			sel.SetSelected(defOut)
			btnOut.Importance = widget.HighImportance
			btnIn.Importance = widget.LowImportance
		} else {
			sel.Options = inLabels
			sel.SetSelected(defIn)
			btnIn.Importance = widget.HighImportance
			btnOut.Importance = widget.LowImportance
		}
		sel.Refresh()
		btnIn.Refresh()
		btnOut.Refresh()
	}
	btnIn = widget.NewButton("Mic", func() { setMode(hdrIn) })
	btnOut = widget.NewButton("System", func() { setMode(hdrOut) })
	btnIn.Importance = widget.HighImportance
	btnOut.Importance = widget.LowImportance
	if len(outputs) == 0 {
		btnOut.Disable()
	}
	picker := container.NewBorder(nil, nil, container.NewHBox(btnIn, btnOut), nil, sel)
	return picker, sel, func() string {
		if selectedID != "" {
			return selectedID
		}
		return "default"
	}
}

func (b *Handler) newAudioTalkbackPanel(d protocol.Device, scope *state.ViewScope, remoteOutputs []protocol.Output, compact bool) (fyne.CanvasObject, func()) {
	localPicker, localSelect, getSelectedLocal := newLocalAudioSourceSelect()

	targetLabels := []string{"Default Remote Output", "All Remote Outputs"}
	targetIDs := map[string]string{
		"Default Remote Output": "default",
		"All Remote Outputs":    "all",
	}
	for _, o := range remoteOutputs {
		lbl := o.Name
		if _, exists := targetIDs[lbl]; exists {
			lbl += " (" + o.ID + ")"
		}
		targetLabels = append(targetLabels, lbl)
		targetIDs[lbl] = o.ID
	}

	selectedTarget := "default"

	targetSelect := widget.NewSelect(targetLabels, func(val string) {
		selectedTarget = targetIDs[val]
	})
	targetSelect.SetSelected("Default Remote Output")

	vu := widget.NewProgressBar()
	status := widget.NewLabel("Idle")
	status.Wrapping = fyne.TextTruncate

	var mu sync.Mutex
	var stopCap chan struct{}
	var activeStream *client.Stream
	talking := false

	talkLabelOff, talkLabelOn := "Talk to Device", "Stop Talking"
	if compact {
		talkLabelOff, talkLabelOn = "Talk", "Stop"
	}

	var talkBtn *widget.Button
	stopTalkWith := func(finalStatus string) {
		mu.Lock()
		wasTalking := talking
		talking = false
		ch := stopCap
		stopCap = nil
		st := activeStream
		activeStream = nil
		mu.Unlock()
		if ch != nil {
			close(ch)
		}
		if st != nil {
			_ = st.WriteJSON(protocol.AudioStreamFrame{Kind: "talk_stop"})
			_ = st.Close()
		}
		if wasTalking {
			scope.Update(func() {
				localSelect.Enable()
				targetSelect.Enable()
				vu.SetValue(0)
				if talkBtn != nil {
					talkBtn.SetText(talkLabelOff)
					talkBtn.SetIcon(theme.VolumeUpIcon())
					talkBtn.Importance = widget.HighImportance
				}
				if finalStatus != "" {
					status.SetText(finalStatus)
				}
			})
		}
	}
	stopTalk := func() { stopTalkWith("Stopped") }
	scope.Add(stopTalk)

	startTalk := func() {
		mu.Lock()
		if talking {
			mu.Unlock()
			return
		}
		talking = true
		done := make(chan struct{})
		stopCap = done
		micID := getSelectedLocal()
		targetID := selectedTarget
		mu.Unlock()

		localSelect.Disable()
		targetSelect.Disable()
		talkBtn.SetText(talkLabelOn)
		talkBtn.SetIcon(theme.MediaStopIcon())
		talkBtn.Importance = widget.DangerImportance
		status.SetText("Connecting...")

		go func() {
			finalStatus := "Stopped"
			defer func() { stopTalkWith(finalStatus) }()
			const rate = 24000
			const latency = 60
			stream, err := b.API.OpenSession(d.ID, "audio")
			if err != nil {
				finalStatus = "Talkback failed: " + err.Error()
				return
			}
			releasePriority := client.InteractiveStream()
			defer releasePriority()

			mu.Lock()
			if !talking {
				mu.Unlock()
				_ = stream.Close()
				return
			}
			activeStream = stream
			mu.Unlock()

			if err := stream.WriteJSON(protocol.AudioStreamFrame{
				Kind:       "talk_start",
				Device:     targetID,
				SampleRate: rate,
				Channels:   1,
			}); err != nil {
				finalStatus = "Handshake failed: " + err.Error()
				return
			}

			go func() {
				for {
					var f protocol.AudioStreamFrame
					if err := stream.ReadJSON(&f); err != nil {
						return
					}
					if f.Kind == "error" && f.Error != "" {
						stopTalkWith("Remote playback error: " + f.Error)
						return
					}
				}
			}()

			scope.Update(func() {
				status.SetText("Live (" + targetSelect.Selected + ")")
			})

			var lastVU time.Time
			err = adminmedia.CaptureLocalMic(micID, rate, latency, done, func(pcm []byte) bool {
				select {
				case <-done:
					return false
				default:
				}
				if err := stream.WriteJSON(protocol.AudioStreamFrame{
					Kind:       "talk_data",
					SampleRate: rate,
					Channels:   1,
					Data:       append([]byte(nil), pcm...),
				}); err != nil {
					return false
				}
				now := time.Now()
				if now.Sub(lastVU) >= 40*time.Millisecond {
					lastVU = now
					lvl := mediaaudio.PCMRMS(pcm)
					scope.Update(func() { vu.SetValue(min(1.0, lvl*2.5)) })
				}
				return true
			})
			if err != nil {
				finalStatus = "Mic error: " + err.Error()
			}
		}()
	}

	talkBtn = ui.Primary("Talk to Device", theme.VolumeUpIcon(), func() {
		mu.Lock()
		active := talking
		mu.Unlock()
		if active {
			stopTalk()
			return
		}
		startTalk()
	})
	if !d.Online {
		talkBtn.Disable()
		status.SetText("Device offline")
	}

	var card fyne.CanvasObject
	if compact {
		talkBtn.SetText("Talk")
		card = ui.PanelCard("", "", container.NewVBox(
			container.NewBorder(nil, nil, ui.Heading("Talkback"), talkBtn, nil),
			localPicker,
			targetSelect,
			vu,
			status,
		))
	} else {
		card = ui.PanelCard("Talk to Device", "", container.NewVBox(
			container.NewBorder(nil, nil, widget.NewLabel("Source"), nil, localPicker),
			container.NewBorder(nil, nil, widget.NewLabel("Target Output"), nil, targetSelect),
			container.NewBorder(nil, nil, widget.NewLabel("Mic Level"), talkBtn, vu),
			status,
		))
	}
	return card, stopTalk
}
