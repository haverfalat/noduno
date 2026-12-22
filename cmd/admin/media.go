package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"noduno/internal/protocol"
	"sync"
	"time"

	"noduno/internal/client"
)

// The reader reconstructs patches in order using ping-pong double-buffered RGBA canvases
// (eliminating per-frame multi-MB allocations and YCbCr->RGBA full-screen conversions).
// Only the latest complete image is published to Fyne, and published pixels are never modified
// while Fyne is uploading the previous slot.
type videoPreview struct {
	scope                 *viewScope
	show                  func(image.Image, string)
	base                  *image.RGBA
	bufs                  [3]*image.RGBA
	bufIdx                int
	patchBuf              *image.RGBA
	seq                   uint64
	mu                    sync.Mutex
	pending               image.Image
	last                  client.MediaFrame
	received, decoded     time.Time
	queued                bool
	reported              bool
	count, skipped, bytes int
	since                 time.Time
	reconnects            int
	route                 string
}

func (v *videoPreview) nextCanvas(w, h int) *image.RGBA {
	v.bufIdx = (v.bufIdx + 1) % len(v.bufs)
	dst := v.bufs[v.bufIdx]
	if dst == nil || dst.Rect.Dx() != w || dst.Rect.Dy() != h {
		dst = image.NewRGBA(image.Rect(0, 0, w, h))
		v.bufs[v.bufIdx] = dst
	}
	return dst
}

func (v *videoPreview) scratchPatch(w, h int) *image.RGBA {
	if v.patchBuf == nil || v.patchBuf.Rect.Dx() != w || v.patchBuf.Rect.Dy() != h {
		v.patchBuf = image.NewRGBA(image.Rect(0, 0, w, h))
	}
	return v.patchBuf
}

func (v *videoPreview) decodeInto(data []byte, format string, dst *image.RGBA) error {
	if format != "png" {
		return decodeJPEGIntoRGBA(data, dst)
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

func (v *videoPreview) decode(m client.MediaFrame) (image.Image, error) {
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
	if cols > 0 && (c.Width != side*cols || c.Height != side*((m.Y+cols-1)/cols)) {
		return nil, fmt.Errorf("incorrect tile geometry")
	}

	if !m.Patch {
		dst := v.nextCanvas(c.Width, c.Height)
		if err := v.decodeInto(m.Data, m.Format, dst); err != nil {
			return nil, err
		}
		v.base, v.seq = dst, m.Seq
		return dst, nil
	}

	// Patch: decode into reusable patch buffer, copy previous RGBA canvas into alternate slot,
	// and blit only the changed rectangle / tiles.
	patchImg := v.scratchPatch(c.Width, c.Height)
	if err := v.decodeInto(m.Data, m.Format, patchImg); err != nil {
		return nil, err
	}
	dst := v.nextCanvas(m.Width, m.Height)
	copy(dst.Pix, v.base.Pix)
	if cols == 0 {
		blitRGBA(dst, m.X, m.Y, patchImg, 0, 0, c.Width, c.Height)
	} else {
		for i := 0; i < m.Y; i++ {
			x, y := int(binary.BigEndian.Uint16(origins[4*i:])), int(binary.BigEndian.Uint16(origins[4*i+2:]))
			if x >= m.Width || y >= m.Height || x%side != 0 || y%side != 0 {
				return nil, fmt.Errorf("invalid tile origin")
			}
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

func (v *videoPreview) submit(m client.MediaFrame) error {
	received := time.Now()
	img, err := v.decode(m)
	if err != nil {
		return err
	}
	decoded := time.Now()
	v.mu.Lock()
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
		v.scope.update(v.render)
	}
	return nil
}

func (v *videoPreview) render() {
	v.mu.Lock()
	img, m, received, decoded := v.pending, v.last, v.received, v.decoded
	v.pending = nil
	v.queued = false
	v.mu.Unlock()
	start := time.Now()
	v.show(img, "")
	now := time.Now()
	v.count++
	elapsed := now.Sub(v.since).Seconds()
	if elapsed < .75 && v.reported {
		return
	}
	v.mu.Lock()
	n, skip, q := v.bytes, v.skipped, v.queued
	v.bytes = 0
	v.mu.Unlock()
	b := img.Bounds()
	rate := fmt.Sprintf("first image in %d ms", now.Sub(v.since).Milliseconds())
	if v.reported {
		rate = fmt.Sprintf("%.1f FPS, %.2f Mb/s", float64(v.count)/elapsed, float64(n)*8/elapsed/1e6)
	}
	v.reported = true
	msg := fmt.Sprintf("%d×%d, %s, decode %.1f UI %.1f ms, skipped %d, queued %t, reconnects %d", b.Dx(), b.Dy(), rate, decoded.Sub(received).Seconds()*1e3, now.Sub(start).Seconds()*1e3, skip+int(m.Dropped), q, v.reconnects)
	if v.route != "" {
		msg = v.route + ", " + msg
	}
	if m.Started > 0 {
		age := received.UnixMicro() - m.Started
		transit := age - int64(m.CaptureUS) - int64(m.EncodeUS)
		msg += fmt.Sprintf(", capture/encode %.1f/%.1f ms", float64(m.CaptureUS)/1e3, float64(m.EncodeUS)/1e3)
		if transit >= 0 {
			msg += fmt.Sprintf(", transit ~%d ms, age ~%d ms", transit/1000, (now.UnixMicro()-m.Started)/1000)
		}
	}
	v.show(nil, msg)
	v.since = now
	v.count = 0
}
