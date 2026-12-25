//go:build !darwin && !windows && !js

package media

import (
	"bytes"
	"fmt"
	"image"
	"sync"

	"github.com/kbinani/screenshot"
	xdraw "golang.org/x/image/draw"
	"noduno/pkg/media/codec"
)

var (
	demoOtherMu     sync.Mutex
	demoOtherScaled *image.RGBA
	demoOtherBuf    bytes.Buffer
)

func HasLocalScreenCapturePermission() bool     { return true }
func RequestLocalScreenCapturePermission() bool { return true }
func OpenLocalScreenRecordingSettings()         {}
func ResetLocalScreenRecordingPermission()      {}

func ListLocalCastSources() []CastSource {
	n := screenshot.NumActiveDisplays()
	if n <= 0 {
		return []CastSource{{ID: "display:0", Label: "Primary Display"}}
	}
	out := make([]CastSource, 0, n)
	for i := 0; i < n; i++ {
		b := screenshot.GetDisplayBounds(i)
		out = append(out, CastSource{
			ID:    fmt.Sprintf("display:%d", i),
			Label: fmt.Sprintf("Display %d (%dx%d)", i+1, b.Dx(), b.Dy()),
		})
	}
	return out
}

func CaptureLocalSourceJPEG(sourceID string, quality int, maxWidth int) ([]byte, error) {
	idx := 0
	_, _ = fmt.Sscanf(sourceID, "display:%d", &idx)
	n := screenshot.NumActiveDisplays()
	if n <= 0 {
		return nil, fmt.Errorf("no active display available")
	}
	if idx < 0 || idx >= n {
		idx = 0
	}
	img, err := screenshot.CaptureDisplay(idx)
	if err != nil {
		return nil, err
	}
	if quality <= 0 || quality > 100 {
		quality = 75
	}

	demoOtherMu.Lock()
	defer demoOtherMu.Unlock()

	var target image.Image = img
	b := img.Bounds()
	if maxWidth > 0 && b.Dx() > maxWidth {
		dw := maxWidth
		dh := max(1, (b.Dy()*maxWidth)/b.Dx())
		if demoOtherScaled == nil || demoOtherScaled.Rect.Dx() != dw || demoOtherScaled.Rect.Dy() != dh {
			demoOtherScaled = image.NewRGBA(image.Rect(0, 0, dw, dh))
		}
		xdraw.NearestNeighbor.Scale(demoOtherScaled, demoOtherScaled.Bounds(), img, b, xdraw.Src, nil)
		target = demoOtherScaled
	}

	demoOtherBuf.Reset()
	if err := codec.EncodeJPEG(&demoOtherBuf, target, quality); err != nil {
		return nil, err
	}
	return append([]byte(nil), demoOtherBuf.Bytes()...), nil
}
