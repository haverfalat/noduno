package main

import (
	"encoding/binary"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/client"
	"noduno/internal/protocol"
)

func (b *dashboard) audioPage(w *computerWindow) fyne.CanvasObject {
	audio := w.device.ReportAudio()
	body := container.NewVBox()
	if audio.Message != "" {
		body.Add(widget.NewLabel(audio.Message))
	}
	if len(audio.Outputs) == 0 && len(audio.Inputs) == 0 && !b.available(w.device, "audio") {
		if audio.Message == "" {
			body.Add(widget.NewLabel("No audio devices reported."))
		}
		return body
	}
	switch {
	case !w.device.Online:
		body.Add(widget.NewLabel("Offline. Showing last reported audio devices."))
	case !w.manage:
		body.Add(widget.NewLabel("Only operators and administrators can change audio."))
	case !audio.Enabled:
		body.Add(widget.NewLabel("This agent reported read-only audio."))
	}
	editable := w.device.Online && w.manage && audio.Enabled
	if b.available(w.device, "audio") {
		body.Add(b.audioStreamPanel(w))
	}
	if len(audio.Outputs) > 0 {
		body.Add(heading("Output devices"))
		for _, o := range audio.Outputs {
			body.Add(b.outputPanel(w, o, editable))
		}
	}
	if len(audio.Inputs) > 0 {
		body.Add(heading("Input devices (Microphones)"))
		for _, in := range audio.Inputs {
			body.Add(b.inputPanel(w, in, editable))
		}
	}
	return body
}

func (b *dashboard) inputPanel(w *computerWindow, in protocol.InputDevice, editable bool) fyne.CanvasObject {
	top := container.NewHBox(heading(in.Name), layout.NewSpacer())
	avail := "Available"
	if !in.Available {
		avail = "Unavailable"
	}
	info := widget.NewLabel(fmt.Sprintf("%s, %d Hz, %d ch", avail, in.SampleRate, in.Channels))
	status := widget.NewLabel("")
	status.Hide()
	if in.Default {
		active := heading("Default input")
		active.Importance = widget.SuccessImportance
		top.Add(active)
	} else if editable {
		id := w.device.ID
		top.Add(widget.NewButton("Set as default", func() {
			b.request("POST", fmt.Sprintf("/devices/%d/audio", id), protocol.AudioSetting{Input: in.ID, Default: true}, nil, func() {
				if b.details[id] == w {
					status.SetText("Waiting for the device...")
					status.Show()
					time.AfterFunc(3*time.Second, func() { fyne.Do(b.refresh) })
				}
			})
		}))
	}
	return widget.NewCard("", "", container.NewVBox(top, info, status))
}

func (b *dashboard) audioStreamPanel(w *computerWindow) fyne.CanvasObject {
	if w.audioPanel != nil {
		return w.audioPanel
	}
	scope := newScope()
	w.audioScope = scope
	rig := b.newAudioControlRig(w.device, scope, nil, false)
	w.audioPanel = rig.ui
	return rig.ui
}

type audioSourceOption struct {
	label  string
	source string
	device string
}

type audioListenChannel struct {
	ui           fyne.CanvasObject
	setAutoRec   func(bool)
	isRecording  func() bool
	isStreaming  func() bool
	startIfReady func()
	stop         func()
}

type audioControlRig struct {
	ui       fyne.CanvasObject
	mic      *audioListenChannel
	output   *audioListenChannel
	stopTalk func()
}

func (r *audioControlRig) setAutoRecord(on bool) {
	if r == nil {
		return
	}
	if r.mic != nil {
		r.mic.setAutoRec(on)
	}
	if r.output != nil {
		r.output.setAutoRec(on)
	}
}

func (r *audioControlRig) activeRecorders() int {
	if r == nil {
		return 0
	}
	n := 0
	if r.mic != nil && r.mic.isRecording() {
		n++
	}
	if r.output != nil && r.output.isRecording() {
		n++
	}
	return n
}

func (b *dashboard) newAudioControlRig(d protocol.Device, scope *viewScope, onStatus func(string), compact bool) *audioControlRig {
	audio := d.ReportAudio()

	// Build separate option lists for Remote Microphone and Remote System Output.
	var micOpts []audioSourceOption
	micDefault := 0
	var outOpts []audioSourceOption
	outDefault := 0

	hasPlaybackSources := false
	for _, out := range audio.Outputs {
		if out.Loopback {
			hasPlaybackSources = true
			break
		}
	}
	if audio.GlobalPlayback || hasPlaybackSources {
		outOpts = append(outOpts,
			audioSourceOption{label: "All Playback Outputs (System Mix)", source: protocol.AudioSourceOutput, device: "all"},
			audioSourceOption{label: "Default Playback Output", source: protocol.AudioSourceOutput, device: ""},
		)
	}
	for _, out := range audio.Outputs {
		if out.Loopback {
			outOpts = append(outOpts, audioSourceOption{
				label:  out.Name,
				source: protocol.AudioSourceOutput,
				device: out.ID,
			})
		}
	}
	for _, in := range audio.Inputs {
		if !in.Available {
			continue
		}
		if name, monitor := strings.CutPrefix(in.Name, "[Output Loopback] "); monitor {
			if !hasPlaybackSources {
				outOpts = append(outOpts, audioSourceOption{
					label:  name,
					source: protocol.AudioSourceMicrophone,
					device: in.ID,
				})
			}
			continue
		}
		if in.Default {
			micDefault = len(micOpts)
		}
		micOpts = append(micOpts, audioSourceOption{
			label:  in.Name,
			source: protocol.AudioSourceMicrophone,
			device: in.ID,
		})
	}
	if len(micOpts) == 0 && b.available(d, "audio") {
		micOpts = append(micOpts, audioSourceOption{
			label:  "Default Microphone",
			source: protocol.AudioSourceMicrophone,
			device: "",
		})
	}

	saveStatus := widget.NewLabel("Recordings folder: " + recordingsDirDisplay(d.Host))
	saveStatus.Wrapping = fyne.TextTruncate
	notifySave := func(msg string) {
		scope.update(func() { saveStatus.SetText(msg) })
		if onStatus != nil {
			onStatus(msg)
		}
	}

	micChan := b.newAudioListenChannel(d, scope, "Remote Mic", "mic", micOpts, micDefault, notifySave, compact)
	outChan := b.newAudioListenChannel(d, scope, "System Audio", "output", outOpts, outDefault, notifySave, compact)
	talkUI, stopTalk := b.newAudioTalkbackPanel(d, scope, audio.Outputs, compact)

	var body fyne.CanvasObject
	if compact {
		body = container.NewGridWithColumns(3, micChan.ui, outChan.ui, talkUI)
	} else {
		openBtn := widget.NewButtonWithIcon("Recordings", theme.FolderOpenIcon(), func() {
			openRecordingsFolder(recordingsDirDisplay(d.Host))
		})
		headerBar := container.NewBorder(nil, nil, nil, openBtn, saveStatus)
		parallelRow := container.NewGridWithColumns(2, micChan.ui, outChan.ui)
		body = container.NewVBox(
			headerBar,
			parallelRow,
			talkUI,
		)
	}

	return &audioControlRig{
		ui:       body,
		mic:      micChan,
		output:   outChan,
		stopTalk: stopTalk,
	}
}

func (b *dashboard) newAudioListenChannel(
	d protocol.Device,
	scope *viewScope,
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

	var mu sync.Mutex
	var activeStream *client.Stream
	var player *audioPlayer
	var wavRec *wavRecorder
	var autoRecord atomic.Bool
	streaming := false
	listenAudio := true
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
		mu.Lock()
		selected = byLabel[val]
		mu.Unlock()
	})
	if len(labels) > 0 {
		if defaultIdx < 0 || defaultIdx >= len(labels) {
			defaultIdx = 0
		}
		srcSelect.SetSelected(labels[defaultIdx])
	}

	qualSelect := widget.NewSelect([]string{"16 kHz", "24 kHz", "48 kHz"}, func(val string) {
		mu.Lock()
		switch {
		case strings.HasPrefix(val, "16"):
			sampleRate = 16000
		case strings.HasPrefix(val, "48"):
			sampleRate = 48000
		default:
			sampleRate = 24000
		}
		mu.Unlock()
	})
	qualSelect.SetSelected("24 kHz")

	latSelect := widget.NewSelect([]string{"40 ms", "80 ms", "160 ms"}, func(val string) {
		mu.Lock()
		switch {
		case strings.HasPrefix(val, "40"):
			latencyMs = 40
		case strings.HasPrefix(val, "160"):
			latencyMs = 160
		default:
			latencyMs = 80
		}
		mu.Unlock()
	})
	latSelect.SetSelected("80 ms")

	listenCheck := widget.NewCheck("Play locally", func(v bool) {
		if v {
			enableAudioPlayback()
		}
		mu.Lock()
		listenAudio = v
		if !v && player != nil {
			player.Close()
			player = nil
		} else if v && streaming && player == nil {
			player = newAudioPlayer(sampleRate)
		}
		mu.Unlock()
	})
	listenCheck.SetChecked(true)

	var toggleBtn *widget.Button
	var recBtn *widget.Button

	recLabelOff, recLabelOn := "Record WAV", "Stop Rec"
	if compact {
		recLabelOff, recLabelOn = "Rec", "Stop"
	}

	stopRecording := func() {
		mu.Lock()
		r := wavRec
		wavRec = nil
		mu.Unlock()
		if r != nil {
			path, _ := r.Close()
			if onSave != nil && path != "" {
				onSave("Saved " + filepath.Base(path))
			}
		}
		scope.update(func() {
			if recBtn != nil {
				recBtn.SetText(recLabelOff)
				recBtn.SetIcon(theme.MediaRecordIcon())
				recBtn.Importance = widget.MediumImportance
			}
		})
	}

	startRecording := func(rate int) {
		mu.Lock()
		if wavRec != nil {
			mu.Unlock()
			return
		}
		if rate <= 0 {
			rate = sampleRate
		}
		r, err := newWAVRecorder(d.Host, recKind, rate, 1)
		if err != nil {
			mu.Unlock()
			if onSave != nil {
				onSave("WAV error: " + err.Error())
			}
			return
		}
		wavRec = r
		path := r.Path()
		mu.Unlock()
		if onSave != nil {
			onSave("REC " + filepath.Base(path))
		}
		scope.update(func() {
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
		mu.Lock()
		st := activeStream
		p := player
		player = nil
		streaming = false
		mu.Unlock()
		if st != nil {
			_ = st.Close()
		}
		if p != nil {
			p.Close()
		}
		stopRecording()
		vu.SetValue(0)
	}
	scope.add(stopStream)

	startStream := func() {
		mu.Lock()
		if streaming || len(labels) == 0 {
			mu.Unlock()
			return
		}
		opt := selected
		streamRate, streamLatency := sampleRate, latencyMs
		streaming = true
		mu.Unlock()

		if listenCheck.Checked {
			enableAudioPlayback()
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

		go func() {
			for !scope.closed() {
				mu.Lock()
				stillActive := streaming
				mu.Unlock()
				if !stillActive {
					return
				}
				stream, err := b.api.OpenSession(d.ID, "audio")
				if err != nil {
					scope.update(func() { status.SetText("Reconnecting... (" + err.Error() + ")") })
					select {
					case <-scope.done:
						return
					case <-time.After(2 * time.Second):
						continue
					}
				}
				releasePriority := client.InteractiveStream()
				mu.Lock()
				if !streaming {
					mu.Unlock()
					releasePriority()
					stream.Close()
					return
				}
				activeStream = stream
				if listenAudio {
					player = newAudioPlayer(streamRate)
				}
				mu.Unlock()

				jbCap := max(16, min(48, streamLatency/8+12))
				jb := make(chan []byte, jbCap)
				jbDone := make(chan struct{})
				go func() {
					defer close(jbDone)
					for pcm := range jb {
						mu.Lock()
						p := player
						mu.Unlock()
						if p != nil && len(pcm) > 0 {
							p.Write(pcm)
						}
					}
				}()

				_ = stream.WriteJSON(protocol.AudioStreamFrame{
					Kind:       "start",
					Source:     opt.source,
					Device:     opt.device,
					SampleRate: streamRate,
					LatencyMs:  streamLatency,
					Binary:     true,
				})
				routeBadge := stream.RouteLabel()
				scope.update(func() {
					status.SetText(fmt.Sprintf("%s, %d Hz, %d ms", routeBadge, streamRate, streamLatency))
				})

				var (
					rxBytes     int64
					droppedPkts int64
					lastSeq     uint32
					statSince   = time.Now()
					lastVU      time.Time
				)

				for !scope.closed() {
					var f protocol.AudioStreamFrame
					af, isBin, err := stream.ReadAudioOrJSON(&f)
					if err != nil {
						break
					}
					var pcm []byte
					var lvl float64
					var curRate int
					if isBin {
						pcm = af.Data
						lvl = float64(af.Level)
						curRate = af.SampleRate
						rxBytes += int64(len(pcm))
						if lastSeq > 0 && af.Seq > lastSeq+1 {
							droppedPkts += int64(af.Seq - lastSeq - 1)
						}
						lastSeq = af.Seq
					} else {
						switch f.Kind {
						case "audio":
							pcm = f.Data
							lvl = f.Level
							curRate = f.SampleRate
							rxBytes += int64(len(pcm))
						case "error":
							errMsg := f.Error
							scope.update(func() {
								stopStream()
								toggleBtn.SetText("Listen")
								toggleBtn.SetIcon(theme.MediaPlayIcon())
								status.SetText("Error: " + errMsg)
							})
							continue
						default:
							continue
						}
					}
					if len(pcm) > 0 {
						mu.Lock()
						r := wavRec
						mu.Unlock()
						if r != nil {
							_ = r.WritePCM(pcm)
						}
						select {
						case jb <- pcm:
						default:
							select {
							case <-jb:
								droppedPkts++
							default:
							}
							select {
							case jb <- pcm:
							default:
							}
						}
					}
					now := time.Now()
					if now.Sub(lastVU) >= 40*time.Millisecond {
						lastVU = now
						v := min(1.0, lvl*2.5)
						scope.update(func() { vu.SetValue(v) })
					}
					if elapsed := now.Sub(statSince).Seconds(); elapsed >= 0.85 {
						kbps := float64(rxBytes) * 8.0 / elapsed / 1000.0
						drops := droppedPkts
						rxBytes = 0
						statSince = now
						if curRate <= 0 {
							curRate = streamRate
						}
						scope.update(func() {
							status.SetText(fmt.Sprintf("%s, %d Hz, %.0f kb/s, drop %d", routeBadge, curRate, kbps, drops))
						})
					}
				}
				close(jb)
				<-jbDone
				releasePriority()
				stream.Close()
				mu.Lock()
				if activeStream == stream {
					activeStream = nil
				}
				if player != nil {
					player.Close()
					player = nil
				}
				stillActive = streaming
				mu.Unlock()
				if !stillActive || scope.closed() {
					return
				}
				scope.update(func() { status.SetText("Disconnected. Reconnecting...") })
				select {
				case <-scope.done:
					return
				case <-time.After(2 * time.Second):
				}
			}
		}()
	}

	toggleBtn = primary("Listen", theme.MediaPlayIcon(), func() {
		mu.Lock()
		active := streaming
		mu.Unlock()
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
		mu.Lock()
		recording := wavRec != nil
		active := streaming
		rate := sampleRate
		mu.Unlock()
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
			container.NewBorder(nil, nil, heading(title), container.NewHBox(recBtn, toggleBtn), nil),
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
			mu.Lock()
			active := streaming
			rate := sampleRate
			mu.Unlock()
			if on && active {
				startRecording(rate)
			} else if !on {
				stopRecording()
			}
		},
		isRecording: func() bool {
			mu.Lock()
			defer mu.Unlock()
			return wavRec != nil
		},
		isStreaming: func() bool {
			mu.Lock()
			defer mu.Unlock()
			return streaming
		},
		startIfReady: func() {
			if len(labels) > 0 {
				startStream()
			}
		},
		stop: stopStream,
	}
}

// newLocalAudioSourceSelect builds a shared grouped selector separating local
// microphones (Inputs) from local system audio loopback devices (Outputs).
func newLocalAudioSourceSelect() (*widget.Select, func() string) {
	devs := listLocalMics()
	var inputs, outputs []localMicDevice
	for _, m := range devs {
		if m.Kind == "output" {
			outputs = append(outputs, m)
		} else {
			inputs = append(inputs, m)
		}
	}

	const hdrIn = "── Audio Inputs (Mic) ──"
	const hdrOut = "── Audio Outputs (System Audio) ──"
	labels := []string{hdrIn, "Default Microphone"}
	ids := map[string]string{"Default Microphone": "default"}
	defLabel := "Default Microphone"

	for _, m := range inputs {
		lbl := m.Name
		if _, exists := ids[lbl]; exists {
			lbl += " (" + m.ID + ")"
		}
		labels = append(labels, lbl)
		ids[lbl] = m.ID
		if m.Default {
			defLabel = lbl
		}
	}

	if len(outputs) > 0 {
		labels = append(labels, hdrOut, "Default System Audio")
		ids["Default System Audio"] = "out:default"
		for _, m := range outputs {
			lbl := "Output: " + m.Name
			if _, exists := ids[lbl]; exists {
				lbl += " (" + strings.TrimPrefix(m.ID, "out:") + ")"
			}
			labels = append(labels, lbl)
			ids[lbl] = m.ID
		}
	}

	lastValid := defLabel
	var sel *widget.Select
	sel = widget.NewSelect(labels, func(val string) {
		if val == hdrIn || val == hdrOut {
			sel.SetSelected(lastValid)
			return
		}
		if _, ok := ids[val]; ok {
			lastValid = val
		}
	})
	sel.SetSelected(defLabel)
	return sel, func() string {
		if id, ok := ids[lastValid]; ok {
			return id
		}
		return "default"
	}
}

func (b *dashboard) newAudioTalkbackPanel(d protocol.Device, scope *viewScope, remoteOutputs []protocol.Output, compact bool) (fyne.CanvasObject, func()) {
	localSelect, getSelectedLocal := newLocalAudioSourceSelect()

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
			scope.update(func() {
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
	scope.add(stopTalk)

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
			stream, err := b.api.OpenSession(d.ID, "audio")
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

			// Listen for agent-side error messages in background.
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

			scope.update(func() {
				status.SetText("Live (" + targetSelect.Selected + ")")
			})

			var lastVU time.Time
			err = captureLocalMic(micID, rate, latency, done, func(pcm []byte) bool {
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
					lvl := adminPCMRMS(pcm)
					scope.update(func() { vu.SetValue(min(1.0, lvl*2.5)) })
				}
				return true
			})
			if err != nil {
				finalStatus = "Mic error: " + err.Error()
			}
		}()
	}

	talkBtn = primary("Talk to Device", theme.VolumeUpIcon(), func() {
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
		card = widget.NewCard("", "", container.NewVBox(
			container.NewBorder(nil, nil, heading("Talkback"), talkBtn, nil),
			container.NewGridWithColumns(2, localSelect, targetSelect),
			vu,
			status,
		))
	} else {
		card = widget.NewCard("Talk to Device", "", container.NewVBox(
			container.NewGridWithColumns(2,
				container.NewBorder(nil, nil, widget.NewLabel("Source"), nil, localSelect),
				container.NewBorder(nil, nil, widget.NewLabel("Target Output"), nil, targetSelect),
			),
			container.NewBorder(nil, nil, widget.NewLabel("Mic Level"), talkBtn, vu),
			status,
		))
	}
	return card, stopTalk
}

func adminPCMRMS(pcm []byte) float64 {
	n := len(pcm) / 2
	if n == 0 {
		return 0
	}
	var sum float64
	for i := 0; i+1 < len(pcm); i += 2 {
		s := float64(int16(binary.LittleEndian.Uint16(pcm[i:i+2]))) / 32768.0
		sum += s * s
	}
	rms := math.Sqrt(sum / float64(n))
	if rms > 1 {
		return 1
	}
	return rms
}

type audioBroadcastSession struct {
	mu      sync.Mutex
	stopCh  chan struct{}
	streams []*client.Stream
	active  bool
	count   int
}

func (s *audioBroadcastSession) stop() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if !s.active {
		s.mu.Unlock()
		return
	}
	s.active = false
	ch := s.stopCh
	s.stopCh = nil
	sts := s.streams
	s.streams = nil
	s.mu.Unlock()
	if ch != nil {
		close(ch)
	}
	for _, st := range sts {
		_ = st.WriteJSON(protocol.AudioStreamFrame{Kind: "talk_stop"})
		_ = st.Close()
	}
}

func (b *dashboard) openBroadcastAudioDialog(parent fyne.Window, targets []protocol.Device) {
	if parent == nil {
		parent = b.Window
	}
	var online []protocol.Device
	for _, d := range targets {
		if d.Online && b.available(d, "audio") {
			online = append(online, d)
		}
	}
	if len(online) == 0 {
		dialog.ShowInformation("Broadcast Audio", "No online audio-capable devices selected.", parent)
		return
	}

	localSel, getSelectedLocal := newLocalAudioSourceSelect()

	targetOut := "default"
	targetSel := widget.NewSelect([]string{"Default Remote Output", "All Remote Outputs"}, func(v string) {
		if strings.HasPrefix(v, "All") {
			targetOut = "all"
		} else {
			targetOut = "default"
		}
	})
	targetSel.SetSelected("Default Remote Output")

	status := widget.NewLabel(fmt.Sprintf("Broadcasts live in the background to %d online device(s) while you use Noduno.", len(online)))
	status.Wrapping = fyne.TextWrapWord

	const taskID = "broadcast:audio"
	var dlg dialog.Dialog
	startBtn := primary("Start Background Broadcast", theme.VolumeUpIcon(), func() {
		if b.activeBroadcast != nil {
			b.activeBroadcast.stop()
			b.activeBroadcast = nil
		}
		sess := &audioBroadcastSession{
			stopCh: make(chan struct{}),
			active: true,
			count:  len(online),
		}
		b.activeBroadcast = sess
		micID := getSelectedLocal()
		outTarget := targetOut
		stopTask := func() {
			if b.activeBroadcast == sess {
				b.activeBroadcast = nil
			}
			sess.stop()
			b.bgTasks.Remove(taskID)
		}
		b.bgTasks.Upsert(bgTask{
			ID:       taskID,
			Icon:     theme.VolumeUpIcon(),
			Label:    fmt.Sprintf("Connecting Audio Broadcast (%d devices)...", len(online)),
			Progress: 0,
			OnStop:   stopTask,
		})
		if dlg != nil {
			dlg.Hide()
		}

		go func() {
			defer stopTask()
			const rate = 24000
			const latency = 60

			var opened []*client.Stream
			var openMu sync.Mutex
			var wg sync.WaitGroup
			for _, dev := range online {
				wg.Add(1)
				go func(dev protocol.Device) {
					defer wg.Done()
					st, err := b.api.OpenSession(dev.ID, "audio")
					if err != nil {
						return
					}
					if err := st.WriteJSON(protocol.AudioStreamFrame{
						Kind:       "talk_start",
						Device:     outTarget,
						SampleRate: rate,
						Channels:   1,
					}); err != nil {
						_ = st.Close()
						return
					}
					openMu.Lock()
					opened = append(opened, st)
					openMu.Unlock()
				}(dev)
			}
			wg.Wait()

			sess.mu.Lock()
			if !sess.active {
				sess.mu.Unlock()
				for _, st := range opened {
					_ = st.Close()
				}
				return
			}
			sess.streams = opened
			sess.mu.Unlock()

			if len(opened) == 0 {
				if b.notifs != nil {
					fyne.Do(func() { b.notifs.Add("error", "Broadcast Audio", "Failed to connect to any target device") })
				}
				return
			}
			liveLabel := fmt.Sprintf("Broadcast Audio (%d / %d devices)", len(opened), len(online))
			b.bgTasks.Upsert(bgTask{
				ID:       taskID,
				Icon:     theme.VolumeUpIcon(),
				Label:    liveLabel,
				Progress: 0,
				OnStop:   stopTask,
			})

			var lastVU time.Time
			err := captureLocalMic(micID, rate, latency, sess.stopCh, func(pcm []byte) bool {
				select {
				case <-sess.stopCh:
					return false
				default:
				}
				frame := protocol.AudioStreamFrame{
					Kind:       "talk_data",
					SampleRate: rate,
					Channels:   1,
					Data:       append([]byte(nil), pcm...),
				}
				sess.mu.Lock()
				cur := append([]*client.Stream(nil), sess.streams...)
				sess.mu.Unlock()
				for _, st := range cur {
					_ = st.WriteJSON(frame)
				}
				now := time.Now()
				if now.Sub(lastVU) >= 60*time.Millisecond {
					lastVU = now
					lvl := adminPCMRMS(pcm)
					b.bgTasks.Upsert(bgTask{
						ID:       taskID,
						Icon:     theme.VolumeUpIcon(),
						Label:    liveLabel,
						Progress: min(1.0, lvl*2.5),
						OnStop:   stopTask,
					})
				}
				return true
			})
			if err != nil && b.notifs != nil {
				msg := err.Error()
				fyne.Do(func() { b.notifs.Add("error", "Broadcast Audio", "Mic error: "+msg) })
			}
		}()
	})

	body := container.NewVBox(
		widget.NewForm(
			widget.NewFormItem("Local Source", localSel),
			widget.NewFormItem("Remote Output", targetSel),
		),
		status,
		startBtn,
	)
	dlg = dialog.NewCustom(fmt.Sprintf("Broadcast Audio (%d devices)", len(online)), "Cancel", body, parent)
	fitDialog(dlg, parent, 520, 240)
	dlg.Show()
}

func (b *dashboard) outputPanel(w *computerWindow, o protocol.Output, editable bool) fyne.CanvasObject {
	top := container.NewHBox(heading(o.Name), layout.NewSpacer())
	status := widget.NewLabel("")
	slider := widget.NewSlider(0, 100)
	slider.Step = 1
	percent := widget.NewLabel("")
	slider.OnChanged = func(v float64) { percent.SetText(fmt.Sprintf("%.0f%%", v)) }
	if o.Volume != nil {
		slider.SetValue(float64(*o.Volume))
		percent.SetText(fmt.Sprintf("%d%%", *o.Volume))
	}
	volume := container.NewBorder(nil, nil, percent, nil, slider)
	if !editable || !o.Adjustable {
		slider.Disable()
	}
	if o.Volume == nil || !o.Adjustable {
		volume = container.NewHBox(widget.NewLabel("Fixed volume"), percent)
	}
	var refreshTimer, timeout *time.Timer
	send := func(s protocol.AudioSetting) {
		id := w.device.ID
		if s.Volume != nil {
			if *s.Volume == *o.Volume {
				return
			}
		}
		b.request("POST", fmt.Sprintf("/devices/%d/audio", id), s, nil, func() {
			if b.details[id] != w {
				return
			}
			if refreshTimer != nil {
				refreshTimer.Stop()
				timeout.Stop()
			}
			status.SetText("Waiting for the device...")
			status.Show()
			refreshTimer = time.AfterFunc(3*time.Second, func() { fyne.Do(b.refresh) })
			timeout = time.AfterFunc(11*time.Second, func() {
				fyne.Do(func() {
					if b.details[id] == w {
						status.SetText("Change unconfirmed. Showing the last reported settings.")
						b.refresh()
					}
				})
			})
		})
	}
	if o.Default {
		active := heading("Default output")
		active.Importance = widget.SuccessImportance
		top.Add(active)
	} else if editable {
		top.Add(widget.NewButton("Set as default", func() { send(protocol.AudioSetting{Output: o.ID, Default: true}) }))
	}
	if editable && o.Volume != nil && o.Adjustable {
		slider.OnChangeEnded = func(v float64) { level := int(v); send(protocol.AudioSetting{Output: o.ID, Volume: &level}) }
	}
	status.Hide()
	feedback := container.NewVBox(top, volume, status)
	return widget.NewCard("", "", feedback)
}
