package remote

import (
	"fmt"
	adminmedia "noduno/internal/admin/media"
	"noduno/internal/admin/ui"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/pkg/client"
	mediaaudio "noduno/pkg/media/audio"
	"noduno/pkg/protocol"
)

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

func (b *Handler) openBroadcastAudioDialog(parent fyne.Window, targets []protocol.Device) {
	if parent == nil {
		parent = b.Window
	}
	var online []protocol.Device
	for _, d := range targets {
		if d.Online && b.Available(d, "audio") {
			online = append(online, d)
		}
	}
	if len(online) == 0 {
		dialog.ShowInformation("Broadcast Audio", "No online audio-capable devices selected.", parent)
		return
	}

	localPicker, _, getSelectedLocal := newLocalAudioSourceSelect()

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
	startBtn := ui.Primary("Start Background Broadcast", theme.VolumeUpIcon(), func() {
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
			b.BgTasks.Remove(taskID)
		}
		b.BgTasks.Upsert(ui.BgTask{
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
					st, err := b.API.OpenSession(dev.ID, "audio")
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
				if b.Notifs != nil {
					fyne.Do(func() { b.Notifs.Add("error", "Broadcast Audio", "Failed to connect to any target device") })
				}
				return
			}
			liveLabel := fmt.Sprintf("Broadcast Audio (%d / %d devices)", len(opened), len(online))
			b.BgTasks.Upsert(ui.BgTask{
				ID:       taskID,
				Icon:     theme.VolumeUpIcon(),
				Label:    liveLabel,
				Progress: 0,
				OnStop:   stopTask,
			})

			var lastVU time.Time
			err := adminmedia.CaptureLocalMic(micID, rate, latency, sess.stopCh, func(pcm []byte) bool {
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
					lvl := mediaaudio.PCMRMS(pcm)
					b.BgTasks.Upsert(ui.BgTask{
						ID:       taskID,
						Icon:     theme.VolumeUpIcon(),
						Label:    liveLabel,
						Progress: min(1.0, lvl*2.5),
						OnStop:   stopTask,
					})
				}
				return true
			})
			if err != nil && b.Notifs != nil {
				msg := err.Error()
				fyne.Do(func() { b.Notifs.Add("error", "Broadcast Audio", "Mic error: "+msg) })
			}
		}()
	})

	body := container.NewVBox(
		widget.NewForm(
			widget.NewFormItem("Local Source", localPicker),
			widget.NewFormItem("Remote Output", targetSel),
		),
		status,
		startBtn,
	)
	dlg = dialog.NewCustom(fmt.Sprintf("Broadcast Audio (%d devices)", len(online)), "Cancel", body, parent)
	ui.FitDialog(dlg, parent, 520, 240)
	dlg.Show()
}
