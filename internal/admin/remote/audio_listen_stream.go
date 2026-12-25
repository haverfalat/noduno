package remote

import (
	"fmt"
	"sync"
	"time"

	"fyne.io/fyne/v2/widget"

	adminmedia "noduno/internal/admin/media"
	"noduno/internal/admin/state"
	"noduno/pkg/client"
	"noduno/pkg/protocol"
)

type audioListenState struct {
	mu           sync.Mutex
	activeStream *client.Stream
	player       *adminmedia.AudioPlayer
	wavRec       *adminmedia.WAVRecorder
	run          chan struct{}
	listenAudio  bool
}

func (b *Handler) runAudioListen(listen *audioListenState, scope *state.ViewScope, run <-chan struct{}, deviceID int64, opt audioSourceOption, streamRate, streamLatency int, status *widget.Label, vu *widget.ProgressBar, onStreamError func(string)) {
	update := func(fn func()) {
		scope.Update(func() {
			select {
			case <-run:
			default:
				fn()
			}
		})
	}
	for !scope.Closed() {
		select {
		case <-run:
			return
		default:
		}
		stream, err := b.API.OpenSession(deviceID, "audio")
		if err != nil {
			update(func() { status.SetText("Reconnecting... (" + err.Error() + ")") })
			select {
			case <-scope.Done:
				return
			case <-run:
				return
			case <-time.After(2 * time.Second):
				continue
			}
		}
		releasePriority := client.InteractiveStream()
		listen.mu.Lock()
		if listen.run != run {
			listen.mu.Unlock()
			releasePriority()
			stream.Close()
			return
		}
		listen.activeStream = stream
		if listen.listenAudio && listen.player == nil {
			listen.player = adminmedia.NewAudioPlayer(streamRate)
		}
		listen.mu.Unlock()

		jbCap := max(16, min(48, streamLatency/8+12))
		jb := make(chan []byte, jbCap)
		jbDone := make(chan struct{})
		go func() {
			defer close(jbDone)
			for pcm := range jb {
				listen.mu.Lock()
				if listen.activeStream != stream {
					listen.mu.Unlock()
					return
				}
				p := listen.player
				listen.mu.Unlock()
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
		update(func() {
			status.SetText(fmt.Sprintf("%s, %d Hz, %d ms", routeBadge, streamRate, streamLatency))
		})

		var (
			rxBytes     int64
			droppedPkts int64
			lastSeq     uint32
			statSince   = time.Now()
			lastVU      time.Time
		)

		for !scope.Closed() {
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
					update(func() {
						onStreamError(errMsg)
					})
					continue
				default:
					continue
				}
			}
			if len(pcm) > 0 {
				listen.mu.Lock()
				if listen.activeStream != stream {
					listen.mu.Unlock()
					break
				}
				r := listen.wavRec
				listen.mu.Unlock()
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
				update(func() { vu.SetValue(v) })
			}
			if elapsed := now.Sub(statSince).Seconds(); elapsed >= 0.85 {
				kbps := float64(rxBytes) * 8.0 / elapsed / 1000.0
				drops := droppedPkts
				rxBytes = 0
				statSince = now
				if curRate <= 0 {
					curRate = streamRate
				}
				update(func() {
					status.SetText(fmt.Sprintf("%s, %d Hz, %.0f kb/s, drop %d", routeBadge, curRate, kbps, drops))
				})
			}
		}
		close(jb)
		<-jbDone
		releasePriority()
		stream.Close()
		listen.mu.Lock()
		if listen.activeStream == stream {
			listen.activeStream = nil
			if listen.player != nil {
				listen.player.Close()
				listen.player = nil
			}
		}
		listen.mu.Unlock()
		update(func() { status.SetText("Disconnected. Reconnecting...") })
		select {
		case <-scope.Done:
			return
		case <-run:
			return
		case <-time.After(2 * time.Second):
		}
	}
}
