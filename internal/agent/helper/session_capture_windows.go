//go:build windows

package helper

import (
	"bytes"
	"image"
	"time"

	"noduno/internal/agent/ipc"
	"noduno/internal/agent/screen"
	"noduno/pkg/media/codec"
)

type helperCapture struct {
	previous     *image.RGBA
	previousHash uint64
	tileScratch  *image.RGBA
	buf          bytes.Buffer
	pngEncoder   codec.PNGStreamEncoder
}

func (c *helperCapture) savePrevious(src *image.RGBA, h uint64) {
	if src == nil {
		c.previous, c.previousHash = nil, 0
		return
	}
	if c.previous == nil || c.previous.Bounds() != src.Bounds() || len(c.previous.Pix) != len(src.Pix) {
		c.previous = image.NewRGBA(src.Bounds())
	}
	copy(c.previous.Pix, src.Pix)
	c.previousHash = h
}

func (c *helperCapture) grab(req ipc.Request, resp *ipc.Response) {
	detach := ipc.AttachToInputDesktop()
	defer detach()
	sc := req.Scale
	if sc <= 0 {
		sc = 1.0
	}
	img, err := screen.CaptureDisplayDirect(req.Display, sc)
	if err != nil {
		resp.Error = err.Error()
	} else {
		h := screen.HashImage(img)
		if req.LastHash != 0 && h == req.LastHash {
			resp.Hash = h
			resp.Unchanged = true
			resp.OK = true
			return
		}
		resp.Width, resp.Height = img.Bounds().Dx(), img.Bounds().Dy()
		c.buf.Reset()
		rgba, _ := img.(*image.RGBA)
		encImg := img
		if req.AllowPatch && req.LastHash != 0 && req.LastHash == c.previousHash && rgba != nil && c.previous != nil {
			encImg, resp.Patch, resp.X, resp.Y = screen.DesktopRegionInto(c.previous, rgba, true, req.Tiles, &c.buf, &c.tileScratch)
			if encImg == nil {
				c.savePrevious(rgba, h)
				resp.Hash = h
				resp.Unchanged = true
				resp.OK = true
				return
			}
		}
		c.savePrevious(rgba, h)
		begin := time.Now()
		if req.Format == "png" {
			err = c.pngEncoder.Encode(&c.buf, encImg)
		} else {
			q := req.Quality
			if q <= 0 || q > 100 {
				q = 72
			}
			err = codec.EncodeJPEG(&c.buf, encImg, q)
		}
		if err != nil {
			resp.Error = err.Error()
		} else {
			resp.JPEG = c.buf.Bytes()
			resp.EncodeUS = uint32(time.Since(begin).Microseconds())
			resp.Hash = h
			resp.OK = true
		}
	}
}
