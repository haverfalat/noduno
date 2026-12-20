package main

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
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
	if len(audio.Outputs) == 0 && len(audio.Inputs) == 0 {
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
					status.SetText("Waiting for the device…")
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

	audio := w.device.ReportAudio()
	vu := widget.NewProgressBar()
	status := widget.NewLabel("Select a microphone or playback output")

	var mu sync.Mutex
	var activeStream *client.Stream
	var player *audioPlayer
	streaming := false
	listenAudio := false
	selectedSource := protocol.AudioSourceMicrophone
	selectedDevice := ""
	selectedPlayback := false
	sampleRate := 24000
	latencyMs := 80

	type audioSource struct {
		kind, id string
		playback bool
	}
	options := []string{}
	sources := map[string]audioSource{}
	defaultLabel := ""
	addSource := func(label, kind, id string, playback bool) string {
		if _, exists := sources[label]; exists {
			label += " (" + id + ")"
		}
		options = append(options, label)
		sources[label] = audioSource{kind, id, playback}
		return label
	}
	hasPlaybackSources := false
	for _, out := range audio.Outputs {
		if out.Loopback {
			hasPlaybackSources = true
			break
		}
	}
	if audio.GlobalPlayback || hasPlaybackSources {
		defaultLabel = addSource("All Playback Outputs (System Mix)", protocol.AudioSourceOutput, "all", true)
		addSource("Default Playback Output", protocol.AudioSourceOutput, "", true)
	}
	for _, out := range audio.Outputs {
		if out.Loopback {
			addSource("Playback: "+out.Name, protocol.AudioSourceOutput, out.ID, true)
		}
	}
	for _, in := range audio.Inputs {
		if !in.Available {
			continue
		}
		if name, monitor := strings.CutPrefix(in.Name, "[Output Loopback] "); monitor {
			if !hasPlaybackSources {
				addSource("Playback: "+name, protocol.AudioSourceMicrophone, in.ID, true)
			}
			continue
		}
		label := addSource("Microphone: "+in.Name, protocol.AudioSourceMicrophone, in.ID, false)
		if in.Default && defaultLabel == "" {
			defaultLabel = label
		}
	}
	inSelect := widget.NewSelect(options, func(val string) {
		selected := sources[val]
		selectedSource, selectedDevice, selectedPlayback = selected.kind, selected.id, selected.playback
	})
	if defaultLabel != "" {
		inSelect.SetSelected(defaultLabel)
	} else if len(options) > 0 {
		inSelect.SetSelected(options[0])
	}

	qualSelect := widget.NewSelect([]string{"Low (16 kHz)", "Medium (24 kHz)", "High (48 kHz)"}, func(val string) {
		switch {
		case strings.HasPrefix(val, "Low"):
			sampleRate = 16000
		case strings.HasPrefix(val, "High"):
			sampleRate = 48000
		default:
			sampleRate = 24000
		}
	})
	qualSelect.SetSelected("Medium (24 kHz)")

	latSelect := widget.NewSelect([]string{"Low (40 ms)", "Balanced (80 ms)", "Smooth (160 ms)"}, func(val string) {
		switch {
		case strings.HasPrefix(val, "Low"):
			latencyMs = 40
		case strings.HasPrefix(val, "Smooth"):
			latencyMs = 160
		default:
			latencyMs = 80
		}
	})
	latSelect.SetSelected("Balanced (80 ms)")

	listenCheck := widget.NewCheck("Play audio locally", func(v bool) {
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

	var toggleBtn *widget.Button
	stopStream := func() {
		inSelect.Enable()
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
		vu.SetValue(0)
	}
	scope.add(stopStream)

	startStream := func() {
		source, device := selectedSource, selectedDevice
		streamRate, streamLatency := sampleRate, latencyMs
		if selectedPlayback {
			listenCheck.SetChecked(true)
		}
		if listenCheck.Checked {
			enableAudioPlayback()
		}
		mu.Lock()
		streaming = true
		mu.Unlock()
		inSelect.Disable()
		qualSelect.Disable()
		latSelect.Disable()
		toggleBtn.SetText("Stop")
		toggleBtn.SetIcon(theme.MediaStopIcon())
		status.SetText("Connecting audio stream…")

		go func() {
			for !scope.closed() {
				mu.Lock()
				stillActive := streaming
				mu.Unlock()
				if !stillActive {
					return
				}
				stream, err := b.api.OpenSession(w.device.ID, "audio")
				if err != nil {
					scope.update(func() { status.SetText("Reconnecting audio… (" + err.Error() + ")") })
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

				// Bounded adaptive jitter buffer: smooths burst arrivals and drops stale
				// overflow packets instead of accumulating playback lag.
				jbCap := max(4, min(16, streamLatency/20+2))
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
					Source:     source,
					Device:     device,
					SampleRate: streamRate,
					LatencyMs:  streamLatency,
					Binary:     true,
				})
				routeBadge := stream.RouteLabel()
				scope.update(func() {
					status.SetText(fmt.Sprintf("%s, %d Hz, %d ms", routeBadge, streamRate, streamLatency))
				})

				var (
					lastArrival time.Time
					lastTS      int64
					jitterUS    float64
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
					if isBin {
						now := time.Now()
						rxBytes += int64(len(af.Data))
						if lastSeq > 0 && af.Seq > lastSeq+1 {
							droppedPkts += int64(af.Seq - lastSeq - 1)
						}
						lastSeq = af.Seq
						if !lastArrival.IsZero() && af.Timestamp > 0 && lastTS > 0 {
							arrivalDelta := now.Sub(lastArrival).Microseconds()
							sendDelta := af.Timestamp - lastTS
							diff := arrivalDelta - sendDelta
							if diff < 0 {
								diff = -diff
							}
							jitterUS += (float64(diff) - jitterUS) / 16.0
						}
						lastArrival = now
						lastTS = af.Timestamp

						if len(af.Data) > 0 {
							select {
							case jb <- af.Data:
							default:
								// Drop oldest buffered packet to keep latency bounded.
								select {
								case <-jb:
									droppedPkts++
								default:
								}
								select {
								case jb <- af.Data:
								default:
								}
							}
						}
						lvl := float64(af.Level)
						if now.Sub(lastVU) >= 40*time.Millisecond {
							lastVU = now
							scope.update(func() { vu.SetValue(min(1.0, lvl*2.5)) })
						}
						if elapsed := now.Sub(statSince).Seconds(); elapsed >= 0.75 {
							kbps := float64(rxBytes) * 8.0 / elapsed / 1000.0
							jMs := jitterUS / 1000.0
							drops := droppedPkts
							rxBytes = 0
							statSince = now
							scope.update(func() {
								status.SetText(fmt.Sprintf("%s, %d Hz, %.0f kb/s, jitter %.1f ms, dropped %d", routeBadge, af.SampleRate, kbps, jMs, drops))
							})
						}
						continue
					}
					switch f.Kind {
					case "audio":
						if len(f.Data) > 0 {
							select {
							case jb <- f.Data:
							default:
								select {
								case <-jb:
									droppedPkts++
								default:
								}
								select {
								case jb <- f.Data:
								default:
								}
							}
						}
						lvl := f.Level
						scope.update(func() { vu.SetValue(min(1.0, lvl*2.5)) })
					case "error":
						errMsg := f.Error
						scope.update(func() {
							stopStream()
							toggleBtn.SetText("Start audio")
							toggleBtn.SetIcon(theme.MediaPlayIcon())
							status.SetText("Audio error: " + errMsg)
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
				scope.update(func() { status.SetText("Audio disconnected. Reconnecting…") })
				select {
				case <-scope.done:
					return
				case <-time.After(2 * time.Second):
				}
			}
		}()
	}

	toggleBtn = primary("Start audio", theme.MediaPlayIcon(), func() {
		mu.Lock()
		active := streaming
		mu.Unlock()
		if active {
			stopStream()
			toggleBtn.SetText("Start audio")
			toggleBtn.SetIcon(theme.MediaPlayIcon())
			status.SetText("Stopped")
			return
		}
		startStream()
	})

	if len(options) == 0 {
		toggleBtn.Disable()
		status.SetText("No supported capture sources reported")
	}
	controls := container.NewVBox(
		container.NewHBox(inSelect, qualSelect, latSelect),
		container.NewHBox(listenCheck, layout.NewSpacer(), toggleBtn),
	)
	card := widget.NewCard("Listen to device audio", "", container.NewVBox(
		controls,
		container.NewBorder(nil, nil, widget.NewLabel("Audio level"), nil, vu),
		status,
	))
	w.audioPanel = card
	return card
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
			status.SetText("Waiting for the device…")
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
