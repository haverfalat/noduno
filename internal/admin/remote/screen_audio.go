package remote

import (
	"sync"

	"fyne.io/fyne/v2/widget"

	adminmedia "noduno/internal/admin/media"
	"noduno/pkg/client"
	"noduno/pkg/protocol"
)

func (s *screenSession) buildSysAudioCheck() *widget.Check {
	var mu sync.Mutex
	var stream *client.Stream
	var player *adminmedia.AudioPlayer
	on := false
	stop := func() {
		mu.Lock()
		on = false
		st, p := stream, player
		stream, player = nil, nil
		mu.Unlock()
		if st != nil {
			_ = st.Close()
		}
		if p != nil {
			p.Close()
		}
	}
	s.scope.Add(stop)

	var chk *widget.Check
	chk = widget.NewCheck("Audio", func(enabled bool) {
		if !enabled {
			stop()
			return
		}
		adminmedia.EnableAudioPlayback()
		mu.Lock()
		if on {
			mu.Unlock()
			return
		}
		on = true
		mu.Unlock()
		go func() {
			const rate, latency = 24000, 80
			st, err := s.b.API.OpenSession(s.d.ID, "audio")
			if err != nil {
				s.scope.Update(func() {
					s.status.SetText("System audio error: " + err.Error())
					chk.SetChecked(false)
				})
				stop()
				return
			}
			mu.Lock()
			if !on {
				mu.Unlock()
				_ = st.Close()
				return
			}
			stream = st
			player = adminmedia.NewAudioPlayer(rate)
			mu.Unlock()
			defer stop()

			_ = st.WriteJSON(protocol.AudioStreamFrame{
				Kind:       "start",
				Source:     protocol.AudioSourceOutput,
				Device:     "all",
				SampleRate: rate,
				LatencyMs:  latency,
				Binary:     true,
			})
			for !s.scope.Closed() {
				var f protocol.AudioStreamFrame
				af, isBin, err := st.ReadAudioOrJSON(&f)
				if err != nil {
					return
				}
				var pcm []byte
				if isBin {
					pcm = af.Data
				} else if f.Kind == "audio" {
					pcm = f.Data
				} else if f.Kind == "error" && f.Error != "" {
					msg := f.Error
					s.scope.Update(func() {
						s.status.SetText("System audio: " + msg)
						chk.SetChecked(false)
					})
					return
				}
				if len(pcm) > 0 {
					mu.Lock()
					p := player
					mu.Unlock()
					if p != nil {
						p.Write(pcm)
					}
				}
			}
		}()
	})
	return chk
}
