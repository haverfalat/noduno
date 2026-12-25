package remote

import (
	"fmt"
	"hash/maphash"
	"sync"
	"sync/atomic"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"

	adminmedia "noduno/internal/admin/media"
	"noduno/pkg/client"
	"noduno/pkg/protocol"
)

func (b *Handler) castToTargets(sess *screenCastSession, targets []protocol.Device, mode, srcID string, fps int, ch <-chan struct{}, statusLbl *widget.Label, syncButtons func()) {
	var opened []*castTarget
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, dev := range targets {
		d := dev
		wg.Add(1)
		go func() {
			defer wg.Done()
			st, err := b.API.OpenSession(d.ID, "sysmgmt")
			if err != nil {
				return
			}
			if err := st.WriteJSON(protocol.SysMgmtFrame{
				ID:   protocol.NewID(),
				Op:   "demo.start",
				Demo: &protocol.DemoConfig{Mode: mode, Title: "Remote"},
			}); err != nil {
				st.Close()
				return
			}
			var resp protocol.SysMgmtFrame
			_ = st.SetReadDeadline(time.Now().Add(8 * time.Second))
			if err := st.ReadJSON(&resp); err != nil || (!resp.OK && resp.Error != "") {
				st.Close()
				return
			}
			_ = st.SetReadDeadline(time.Time{})
			mu.Lock()
			opened = append(opened, &castTarget{deviceID: d.ID, stream: st})
			mu.Unlock()
		}()
	}
	wg.Wait()

	if len(opened) == 0 {
		sess.active.Store(false)
		fyne.Do(func() {
			statusLbl.SetText("Failed to open Remote screen viewer on any target device.")
			syncButtons()
		})
		return
	}
	releasePriority := client.InteractiveStream()
	defer releasePriority()

	sess.mu.Lock()
	sess.targets = opened
	sess.status = fmt.Sprintf("Casting %s (%d FPS) to %d device(s) in background", mode, fps, len(opened))
	sess.mu.Unlock()
	sess.notifyBar()
	fyne.Do(func() {
		syncButtons()
		if b.Status != nil {
			b.Status.SetText(fmt.Sprintf("Casting Screen (%s, %d FPS) to %d device(s)", mode, fps, len(opened)))
		}
	})

	ticker := time.NewTicker(time.Second / time.Duration(fps))
	defer ticker.Stop()

	var frameCount atomic.Int64
	consecFail := 0
	var lastHash uint64
	var lastLen int
	var lastSent time.Time
	hashSeed := maphash.MakeSeed()
	for {
		select {
		case <-ch:
			return
		case <-ticker.C:
			if sess.paused.Load() {
				continue
			}
			curQual := int(sess.qual.Load())
			if curQual <= 0 {
				curQual = 82
			}
			curMaxW := int(sess.maxWidth.Load())
			sess.mu.Lock()
			curSrc := sess.sourceID
			sess.mu.Unlock()
			if curSrc == "" {
				curSrc = srcID
			}
			jpegBytes, err := adminmedia.CaptureLocalSourceJPEG(curSrc, curQual, curMaxW)
			if err != nil || len(jpegBytes) == 0 {
				consecFail++
				if consecFail >= 3 {
					errMsg := "Screen capture failed"
					if err != nil {
						errMsg = err.Error()
					}
					sess.stop()
					fyne.Do(func() {
						if b.Status != nil {
							b.Status.SetText(errMsg)
						}
					})
					return
				}
				continue
			}
			consecFail = 0
			now := time.Now()
			h := maphash.Bytes(hashSeed, jpegBytes)
			if len(jpegBytes) == lastLen && h == lastHash && now.Sub(lastSent) < 2*time.Second {
				continue
			}
			lastHash = h
			lastLen = len(jpegBytes)
			lastSent = now
			n := frameCount.Add(1)

			mf := client.MediaFrame{
				Format: "jpeg",
				Width:  1920,
				Height: 1080,
				Seq:    uint64(n),
				Data:   jpegBytes,
			}
			for _, tgt := range opened {
				t := tgt
				if !t.busy.CompareAndSwap(false, true) {
					continue
				}
				go func() {
					defer t.busy.Store(false)
					t.sendMu.Lock()
					defer t.sendMu.Unlock()
					_ = t.stream.SetWriteDeadline(time.Now().Add(800 * time.Millisecond))
					_ = t.stream.WriteMediaFrame(mf)
				}()
			}
			if n%int64(fps) == 0 {
				msg := fmt.Sprintf("Casting %s (%d FPS, %d KB/frame) to %d device(s)", mode, fps, len(jpegBytes)/1024, len(opened))
				sess.mu.Lock()
				sess.status = msg
				cb := sess.onStatus
				sess.mu.Unlock()
				if cb != nil {
					fyne.Do(func() { cb(msg) })
				}
			}
		}
	}
}
