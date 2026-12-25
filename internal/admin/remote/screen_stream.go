package remote

import (
	"image"
	"time"

	"fyne.io/fyne/v2"

	adminmedia "noduno/internal/admin/media"
	"noduno/pkg/client"
	"noduno/pkg/protocol"
	"noduno/pkg/transport"
)

func (s *screenSession) streamLoop() {
	reconnects := 0
	for !s.scope.Closed() {
		stream, err := s.b.API.OpenSession(s.d.ID, "screen")
		if err != nil {
			s.scope.Update(func() { s.status.SetText("Reconnecting… (" + err.Error() + ")") })
			select {
			case <-s.scope.Done:
				return
			case <-time.After(2 * time.Second):
				continue
			}
		}
		s.mu.Lock()
		s.stream = stream
		s.mu.Unlock()
		releasePriority := client.InteractiveStream()
		unregister := s.scope.Add(func() { stream.Close() })
		routeLabel := stream.RouteLabel()
		isDirect := stream.IsDirect()
		s.pendingAckSeq.Store(0)
		s.scope.Update(func() {
			if isDirect && !s.userFPS && s.fpsVal < 60 {
				s.inPreset = true
				s.fpsVal = 60
				s.fpsSelect.SetSelected("60 FPS")
				s.inPreset = false
			}
			s.status.SetText("Connected, " + routeLabel + ", " + s.d.Host)
			s.sendConfig()
		})

		unavailable := false
		v := &adminmedia.VideoPreview{Scope: s.scope, Since: time.Now(), Reconnects: reconnects, Route: routeLabel, Show: func(im image.Image, msg string) {
			if im != nil {
				s.mu.Lock()
				s.latestImg = im
				s.mu.Unlock()
				if s.autoRecord.Load() && !s.rec.Active() {
					s.startRec()
				}
				if s.rec.Active() {
					s.rec.WriteImage(im)
				}
				s.rc.SetImage(im)
				s.resizeView()
			} else {
				s.status.SetText(msg)
			}
		}}
		for !s.scope.Closed() {
			var f protocol.ScreenFrame
			mf, isMedia, err := stream.ReadMediaOrJSON(&f)
			if err != nil {
				break
			}
			if !isMedia && f.Kind == "frame" {
				mf = client.MediaFrame{Format: f.Format, Width: f.Width, Height: f.Height, Seq: f.Seq, Data: f.Data}
				isMedia = true
			}
			if isMedia {
				if err := v.Submit(mf); err != nil {
					s.send(protocol.ScreenFrame{Kind: "keyframe"})
					continue
				}
				s.queueAck(stream, mf.Seq)
				continue
			}
			switch f.Kind {
			case "displays":
				s.scope.Update(func() {
					s.displays = f.Displays
					if len(s.displays) > 1 {
						s.layoutSelect.Show()
					} else {
						s.layoutSelect.Hide()
						s.layoutVal = "single"
						s.dispSelect.Enable()
					}
					s.dispID = f.Display
					opts := make([]string, 0, len(s.displays))
					cur := ""
					for idx, disp := range s.displays {
						label := formatDisplayLabel(idx, disp)
						opts = append(opts, label)
						if disp.ID == s.dispID {
							cur = label
						}
					}
					s.dispSelect.Options = opts
					if cur != "" {
						s.dispSelect.SetSelected(cur)
					} else if len(opts) > 0 {
						s.dispSelect.SetSelected(opts[0])
					}
				})
			case "clipboard":
				s.scope.Update(func() {
					if s.syncClip && f.Clipboard != "" && f.Clipboard != s.lastClip {
						s.lastClip = f.Clipboard
						fyne.CurrentApp().Clipboard().SetContent(f.Clipboard)
					}
				})
			case "error":
				s.scope.Update(func() { s.status.SetText("Screen error: " + f.Error) })
				unavailable = f.Unavailable
			}
			if unavailable {
				break
			}
		}
		releasePriority()
		unregister()
		stream.Close()
		s.mu.Lock()
		if s.stream == stream {
			s.stream = nil
		}
		s.mu.Unlock()
		if unavailable {
			return
		}
		if !s.scope.Closed() {
			transport.Global.RecordReconnect()
			reconnects++
			s.scope.Update(func() { s.status.SetText("Disconnected. Reconnecting…") })
			select {
			case <-s.scope.Done:
				return
			case <-time.After(2 * time.Second):
			}
		}
	}
}
