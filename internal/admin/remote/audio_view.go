package remote

import (
	"fmt"
	adminmedia "noduno/internal/admin/media"
	adminplatform "noduno/internal/admin/platform"
	"noduno/internal/admin/state"
	"noduno/internal/admin/ui"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/pkg/protocol"
)

func (b *Handler) audioPage(w state.DeviceContext) fyne.CanvasObject {
	audio := w.Device.ReportAudio()
	body := container.NewVBox()
	if audio.Message != "" {
		body.Add(widget.NewLabel(audio.Message))
	}
	if len(audio.Outputs) == 0 && len(audio.Inputs) == 0 && !b.Available(w.Device, "audio") {
		if audio.Message == "" {
			body.Add(widget.NewLabel("No audio devices reported."))
		}
		return body
	}
	switch {
	case !w.Device.Online:
		body.Add(widget.NewLabel("Offline. Showing last reported audio devices."))
	case !w.Manage:
		body.Add(widget.NewLabel("Only operators and administrators can change audio."))
	case !audio.Enabled:
		body.Add(widget.NewLabel("This agent reported read-only audio."))
	}
	editable := w.Device.Online && w.Manage && audio.Enabled
	if b.Available(w.Device, "audio") {
		body.Add(b.audioStreamPanel(w))
	}
	if len(audio.Outputs) > 0 || len(audio.Inputs) > 0 {
		outCol := container.NewVBox()
		if len(audio.Outputs) > 0 {
			outCol.Add(ui.Heading("Output devices"))
			for _, o := range audio.Outputs {
				outCol.Add(b.outputPanel(w, o, editable))
			}
		}
		inCol := container.NewVBox()
		if len(audio.Inputs) > 0 {
			inCol.Add(ui.Heading("Input devices (Microphones)"))
			for _, in := range audio.Inputs {
				inCol.Add(b.inputPanel(w, in, editable))
			}
		}
		if len(audio.Outputs) > 0 && len(audio.Inputs) > 0 {
			body.Add(container.NewGridWithColumns(2, outCol, inCol))
		} else if len(audio.Outputs) > 0 {
			body.Add(outCol)
		} else {
			body.Add(inCol)
		}
	}
	return body
}

func (b *Handler) inputPanel(w state.DeviceContext, in protocol.InputDevice, editable bool) fyne.CanvasObject {
	nameLbl := ui.Heading(in.Name)
	nameLbl.Wrapping = fyne.TextWrapWord
	var right fyne.CanvasObject
	avail := "Available"
	if !in.Available {
		avail = "Unavailable"
	}
	info := ui.MutedLabel(fmt.Sprintf("%s, %d Hz, %d ch", avail, in.SampleRate, in.Channels))
	status := widget.NewLabel("")
	status.Hide()
	if in.Default {
		active := widget.NewLabel("Default")
		active.Importance = widget.SuccessImportance
		right = active
	} else if editable {
		id := w.Device.ID
		right = widget.NewButton("Set default", func() {
			b.Request("POST", fmt.Sprintf("/devices/%d/audio", id), protocol.AudioSetting{Input: in.ID, Default: true}, nil, func() {
				if b.DeviceWindow(id) == w.Window {
					status.SetText("Waiting for the device...")
					status.Show()
					time.AfterFunc(3*time.Second, func() { fyne.Do(b.Refresh) })
				}
			})
		})
	}
	top := container.NewBorder(nil, nil, nil, right, nameLbl)
	return ui.PanelCard("", "", container.NewVBox(top, info, status))
}

func (b *Handler) audioStreamPanel(w state.DeviceContext) fyne.CanvasObject {
	if p := w.AudioPanel(); p != nil {
		return p
	}
	scope := state.NewScope()
	w.SetAudioScope(scope)
	rig := b.newAudioControlRig(w.Device, scope, nil, false)
	w.SetAudioPanel(rig.ui)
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

func (b *Handler) newAudioControlRig(d protocol.Device, scope *state.ViewScope, onStatus func(string), compact bool) *audioControlRig {
	audio := d.ReportAudio()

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
	if len(micOpts) == 0 && b.Available(d, "audio") {
		micOpts = append(micOpts, audioSourceOption{
			label:  "Default Microphone",
			source: protocol.AudioSourceMicrophone,
			device: "",
		})
	}

	saveStatus := widget.NewLabel("Recordings folder: " + adminmedia.RecordingsDirDisplay(d.Host))
	saveStatus.Wrapping = fyne.TextTruncate
	notifySave := func(msg string) {
		scope.Update(func() { saveStatus.SetText(msg) })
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
			adminplatform.OpenRecordingsFolder(adminmedia.RecordingsDirDisplay(d.Host))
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

func (b *Handler) outputPanel(w state.DeviceContext, o protocol.Output, editable bool) fyne.CanvasObject {
	nameLbl := ui.Heading(o.Name)
	nameLbl.Wrapping = fyne.TextWrapWord
	var right fyne.CanvasObject
	status := widget.NewLabel("")
	slider := widget.NewSlider(0, 100)
	slider.Step = 1
	percent := widget.NewLabel("")
	slider.OnChanged = func(v float64) { percent.SetText(fmt.Sprintf("%.0f%%", v)) }
	if o.Volume != nil {
		slider.SetValue(float64(*o.Volume))
		percent.SetText(fmt.Sprintf("%d%%", *o.Volume))
	}
	var refreshTimer, timeout *time.Timer
	send := func(s protocol.AudioSetting) {
		id := w.Device.ID
		if s.Volume != nil && o.Volume != nil && *s.Volume == *o.Volume && s.Muted == nil {
			return
		}
		b.Request("POST", fmt.Sprintf("/devices/%d/audio", id), s, nil, func() {
			if b.DeviceWindow(id) != w.Window {
				return
			}
			if refreshTimer != nil {
				refreshTimer.Stop()
				timeout.Stop()
			}
			status.SetText("Waiting for the device...")
			status.Show()
			refreshTimer = time.AfterFunc(3*time.Second, func() { fyne.Do(b.Refresh) })
			timeout = time.AfterFunc(11*time.Second, func() {
				fyne.Do(func() {
					if b.DeviceWindow(id) == w.Window {
						status.SetText("Change unconfirmed. Showing the last reported settings.")
						b.Refresh()
					}
				})
			})
		})
	}
	muteLabel := "Mute"
	muteIcon := theme.VolumeUpIcon()
	if o.Muted {
		muteLabel = "Unmute"
		muteIcon = theme.VolumeMuteIcon()
	}
	muteBtn := widget.NewButtonWithIcon(muteLabel, muteIcon, func() {
		next := !o.Muted
		send(protocol.AudioSetting{Output: o.ID, Muted: &next})
	})
	if o.Muted {
		muteBtn.Importance = widget.DangerImportance
	}
	if !editable || !o.Mutable {
		muteBtn.Disable()
	}
	volume := container.NewBorder(nil, nil, percent, muteBtn, slider)
	if !editable || !o.Adjustable {
		slider.Disable()
	}
	if o.Volume == nil || !o.Adjustable {
		volume = container.NewBorder(nil, nil, widget.NewLabel("Fixed volume"), muteBtn, percent)
	}
	if o.Default {
		active := widget.NewLabel("Default")
		active.Importance = widget.SuccessImportance
		right = active
	} else if editable {
		right = widget.NewButton("Set default", func() { send(protocol.AudioSetting{Output: o.ID, Default: true}) })
	}
	if editable && o.Volume != nil && o.Adjustable {
		slider.OnChangeEnded = func(v float64) { level := int(v); send(protocol.AudioSetting{Output: o.ID, Volume: &level}) }
	}
	status.Hide()
	top := container.NewBorder(nil, nil, nil, right, nameLbl)
	feedback := container.NewVBox(top, volume, status)
	return ui.PanelCard("", "", feedback)
}
