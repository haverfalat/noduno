package admin

import (
	"bytes"
	"image/jpeg"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"

	"noduno/pkg/protocol"
)

func (b *dashboard) startGridPoller() {
	if b.grid == nil {
		return
	}
	g := b.grid
	g.pollerOnce.Do(func() {
		go func() {
			defer g.closeStreams()
			for {
				select {
				case <-b.done:
					return
				default:
				}
				ms := g.intervalMs.Load()
				onDevicesTab := b.tabs == nil || b.tabs.SelectedIndex() == 0
				if !g.active.Load() || ms <= 0 || !onDevicesTab {
					select {
					case <-b.done:
						return
					case <-g.wakeCh:
					case <-time.After(600 * time.Millisecond):
					}
					continue
				}

				g.mu.Lock()
				ids := append([]int64(nil), g.order...)
				g.mu.Unlock()

				var targets []protocol.Device
				for _, id := range ids {
					g.mu.Lock()
					c := g.cards[id]
					g.mu.Unlock()
					if c != nil && c.dev.Online && b.available(c.dev, "screen") {
						targets = append(targets, c.dev)
					}
				}
				if len(targets) > 0 {
					b.pollGridSnapshots(targets)
				}

				select {
				case <-b.done:
					return
				case <-g.wakeCh:
				case <-time.After(time.Duration(ms) * time.Millisecond):
				}
			}
		}()
	})
}

func (b *dashboard) pollGridSnapshots(targets []protocol.Device) {
	g := b.grid
	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	snapW := int(g.snapWidth.Load())
	if snapW <= 0 {
		snapW = 640
	}

	for _, dev := range targets {
		if !g.active.Load() {
			break
		}
		d := dev
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()

			g.mu.Lock()
			st := g.streams[d.ID]
			g.mu.Unlock()

			setPreviewErr := func(msg string) {
				fyne.Do(func() {
					g.mu.Lock()
					c := g.cards[d.ID]
					g.mu.Unlock()
					if c == nil || c.img.Image != nil {
						return
					}
					c.previewErr = msg
					b.updateGridCardMeta(c, c.dev)
				})
			}
			if st == nil {
				var err error
				st, err = b.api.OpenSession(d.ID, "sysmgmt")
				if err != nil {
					setPreviewErr("Can't show preview")
					return
				}
				g.mu.Lock()
				g.streams[d.ID] = st
				g.mu.Unlock()
			}

			req := protocol.SysMgmtFrame{
				ID:              protocol.NewID(),
				Op:              "screen.snapshot",
				SnapshotWidth:   snapW,
				SnapshotQuality: 78,
			}
			_ = st.SetWriteDeadline(time.Now().Add(4 * time.Second))
			err := st.WriteJSON(req)
			var resp protocol.SysMgmtFrame
			if err == nil {
				_ = st.SetReadDeadline(time.Now().Add(6 * time.Second))
				err = st.ReadJSON(&resp)
			}
			if err != nil {
				_ = st.Close()
				g.mu.Lock()
				if g.streams[d.ID] == st {
					delete(g.streams, d.ID)
				}
				g.mu.Unlock()
				setPreviewErr("Can't show preview")
				return
			}
			if !resp.OK || len(resp.DemoFrame) == 0 {
				msg := "Can't show preview"
				if strings.Contains(strings.ToLower(resp.Error), "permission") {
					msg = "Can't show preview (no permission)"
				}
				setPreviewErr(msg)
				return
			}
			decoded, err := jpeg.Decode(bytes.NewReader(resp.DemoFrame))
			if err != nil {
				setPreviewErr("Can't show preview")
				return
			}
			now := time.Now()
			fyne.Do(func() {
				g.mu.Lock()
				c := g.cards[d.ID]
				g.mu.Unlock()
				if c == nil {
					return
				}
				c.previewErr = ""
				c.img.Image = decoded
				c.img.Refresh()
				c.hintLbl.Hide()
				c.lastAt = now
				b.updateGridCardMeta(c, c.dev)
			})
		}()
	}
	wg.Wait()
}
