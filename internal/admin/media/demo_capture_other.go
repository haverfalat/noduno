//go:build !darwin && !windows && !js

package media

import (
	"bytes"
	"fmt"
	"image/jpeg"

	"github.com/kbinani/screenshot"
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

func CaptureLocalSourceJPEG(sourceID string, quality int, _ int) ([]byte, error) {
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
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
