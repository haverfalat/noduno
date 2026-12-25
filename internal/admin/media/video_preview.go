package media

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"noduno/pkg/protocol"
	"sync"
	"time"

	"noduno/internal/admin/state"
	"noduno/pkg/client"
	"noduno/pkg/media/codec"
)

type VideoPreview struct {
	Scope                 *state.ViewScope
	Show                  func(image.Image, string)
	base                  *image.RGBA
	bufs                  [3]*image.RGBA
	bufIdx                int
	patchBuf              *image.RGBA
	seq                   uint64
	mu                    sync.Mutex
	pending               *image.RGBA
	last                  client.MediaFrame
	received, decoded     time.Time
	queued                bool
	reported              bool
	count, skipped, bytes int
	Since                 time.Time
	Reconnects            int
	Route                 string
}

func (v *VideoPreview) nextCanvas(w, h int) *image.RGBA {
	v.bufIdx = (v.bufIdx + 1) % len(v.bufs)
	dst := v.bufs[v.bufIdx]
	if dst == nil || dst == v.pending || dst == v.base || dst.Rect.Dx() != w || dst.Rect.Dy() != h {
		dst = image.NewRGBA(image.Rect(0, 0, w, h))
		v.bufs[v.bufIdx] = dst
	}
	return dst
}

func (v *VideoPreview) scratchPatch(w, h int) *image.RGBA {
	if v.patchBuf == nil || v.patchBuf.Rect.Dx() != w || v.patchBuf.Rect.Dy() != h {
		v.patchBuf = image.NewRGBA(image.Rect(0, 0, w, h))
	}
	return v.patchBuf
}

func (v *VideoPreview) decodeInto(data []byte, format string, dst *image.RGBA) error {
	if format != "png" {
		return codec.DecodeJPEGIntoRGBA(data, dst)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return err
	}
	if rgba, ok := img.(*image.RGBA); ok && rgba.Bounds() == dst.Bounds() && rgba.Stride == dst.Stride {
		copy(dst.Pix, rgba.Pix)
		return nil
	}
	draw.Draw(dst, dst.Bounds(), img, img.Bounds().Min, draw.Src)
	return nil
}

func (v *VideoPreview) decode(m client.MediaFrame) (*image.RGBA, error) {
	const side = protocol.TileSide
	var origins []byte
	cols := 0
	if m.Patch && m.X == protocol.TileMarker {
		if m.Y <= 0 || m.Y > 65535 || len(m.Data) <= 4*m.Y {
			return nil, fmt.Errorf("invalid tile count")
		}
		origins, m.Data = m.Data[:4*m.Y], m.Data[4*m.Y:]
		cols = min(m.Y, protocol.TileColumns)
	}
	r := bytes.NewReader(m.Data)
	config := jpeg.DecodeConfig
	if m.Format == "png" {
		config = png.DecodeConfig
	}
	c, err := config(r)
	if err != nil {
		return nil, err
	}
	if c.Width <= 0 || c.Height <= 0 || int64(c.Width)*int64(c.Height) > 64<<20 {
		return nil, fmt.Errorf("invalid image size")
	}
	if m.Patch {
		if v.base == nil || v.seq+1 != m.Seq || v.base.Bounds() != image.Rect(0, 0, m.Width, m.Height) || m.X < 0 || m.Y < 0 || (cols == 0 && (m.X+c.Width > m.Width || m.Y+c.Height > m.Height)) {
			return nil, fmt.Errorf("missing or invalid desktop reference")
		}
	}
	if cols > 0 {
		if c.Width != side*cols || c.Height != side*((m.Y+cols-1)/cols) {
			return nil, fmt.Errorf("incorrect tile geometry")
		}
		for i := 0; i < len(origins); i += 4 {
			x, y := int(binary.BigEndian.Uint16(origins[i:])), int(binary.BigEndian.Uint16(origins[i+2:]))
			if x >= m.Width || y >= m.Height || x%side != 0 || y%side != 0 {
				return nil, fmt.Errorf("invalid tile origin")
			}
		}
	}

	if !m.Patch {
		dst := v.nextCanvas(c.Width, c.Height)
		if err := v.decodeInto(m.Data, m.Format, dst); err != nil {
			return nil, err
		}
		v.base, v.seq = dst, m.Seq
		return dst, nil
	}

	patchImg := v.scratchPatch(c.Width, c.Height)
	if err := v.decodeInto(m.Data, m.Format, patchImg); err != nil {
		return nil, err
	}
	dst := v.base
	if v.pending != v.base {
		dst = v.nextCanvas(m.Width, m.Height)
		copy(dst.Pix, v.base.Pix)
	}
	if cols == 0 {
		blitRGBA(dst, m.X, m.Y, patchImg, 0, 0, c.Width, c.Height)
	} else {
		for i := 0; i < m.Y; i++ {
			x, y := int(binary.BigEndian.Uint16(origins[4*i:])), int(binary.BigEndian.Uint16(origins[4*i+2:]))
			w := min(side, m.Width-x)
			h := min(side, m.Height-y)
			blitRGBA(dst, x, y, patchImg, i%cols*side, i/cols*side, w, h)
		}
	}
	v.base, v.seq = dst, m.Seq
	return dst, nil
}

func blitRGBA(dst *image.RGBA, dx, dy int, src *image.RGBA, sx, sy, w, h int) {
	rowBytes := w * 4
	for y := 0; y < h; y++ {
		di := dst.PixOffset(dx, dy+y)
		si := src.PixOffset(sx, sy+y)
		copy(dst.Pix[di:di+rowBytes], src.Pix[si:si+rowBytes])
	}
}

func (v *VideoPreview) Submit(m client.MediaFrame) error {
	received := time.Now()
	v.mu.Lock()
	img, err := v.decode(m)
	if err != nil {
		v.mu.Unlock()
		return err
	}
	decoded := time.Now()
	v.bytes += len(m.Data)
	if v.queued {
		v.skipped++
	}
	v.pending = img
	v.last = m
	v.last.Data = nil
	v.received, v.decoded = received, decoded
	schedule := !v.queued
	v.queued = true
	v.mu.Unlock()
	if schedule {
		v.Scope.Update(v.Render)
	}
	return nil
}

func (v *VideoPreview) Render() {
	v.mu.Lock()
	img, m, received, decoded := v.pending, v.last, v.received, v.decoded
	v.pending = nil
	v.queued = false
	if img == nil {
		v.mu.Unlock()
		return
	}
	for i, buf := range v.bufs {
		if buf == img {
			v.bufs[i] = nil
			break
		}
	}
	v.mu.Unlock()
	start := time.Now()
	v.Show(img, "")
	now := time.Now()
	v.count++
	elapsed := now.Sub(v.Since).Seconds()
	if elapsed < .75 && v.reported {
		return
	}
	v.mu.Lock()
	n, skip, q := v.bytes, v.skipped, v.queued
	v.bytes = 0
	v.mu.Unlock()
	b := img.Bounds()
	rate := fmt.Sprintf("first image in %d ms", now.Sub(v.Since).Milliseconds())
	if v.reported {
		rate = fmt.Sprintf("%.1f FPS, %.2f Mb/s", float64(v.count)/elapsed, float64(n)*8/elapsed/1e6)
	}
	v.reported = true
	msg := fmt.Sprintf("%d×%d, %s, decode %.1f UI %.1f ms, skipped %d, queued %t, reconnects %d", b.Dx(), b.Dy(), rate, decoded.Sub(received).Seconds()*1e3, now.Sub(start).Seconds()*1e3, skip+int(m.Dropped), q, v.Reconnects)
	if v.Route != "" {
		msg = v.Route + ", " + msg
	}
	if m.Started > 0 {
		age := received.UnixMicro() - m.Started
		transit := age - int64(m.CaptureUS) - int64(m.EncodeUS)
		msg += fmt.Sprintf(", capture/encode %.1f/%.1f ms", float64(m.CaptureUS)/1e3, float64(m.EncodeUS)/1e3)
		if transit >= 0 {
			msg += fmt.Sprintf(", transit ~%d ms, age ~%d ms", transit/1000, (now.UnixMicro()-m.Started)/1000)
		}
	}
	v.Show(nil, msg)
	v.Since = now
	v.count = 0
}
