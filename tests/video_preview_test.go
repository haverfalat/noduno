package tests

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"testing"
	"time"

	fynetest "fyne.io/fyne/v2/test"

	"noduno/internal/admin/media"
	"noduno/internal/admin/state"
	"noduno/pkg/client"
	"noduno/pkg/protocol"
)

func TestVideoPreviewKeepsRenderedFramesStable(t *testing.T) {
	app := fynetest.NewApp()
	t.Cleanup(app.Quit)
	scope := state.NewScope()
	scope.Close()

	var shown image.Image
	preview := &media.VideoPreview{
		Scope: scope,
		Since: time.Now(),
		Show: func(img image.Image, _ string) {
			if img != nil {
				shown = img
			}
		},
	}
	submit := func(frame client.MediaFrame) {
		t.Helper()
		if err := preview.Submit(frame); err != nil {
			t.Fatal(err)
		}
		preview.Render()
	}
	encode := func(width, height int, value uint8) []byte {
		t.Helper()
		img := image.NewGray(image.Rect(0, 0, width, height))
		for i := range img.Pix {
			img.Pix[i] = value
		}
		var data bytes.Buffer
		if err := png.Encode(&data, img); err != nil {
			t.Fatal(err)
		}
		return data.Bytes()
	}

	side := protocol.TileSide
	submit(client.MediaFrame{Format: "png", Width: 2 * side, Height: side, Seq: 1, Data: encode(2*side, side, 20)})
	first := shown
	for seq := uint64(2); seq <= 7; seq++ {
		data := make([]byte, 4)
		binary.BigEndian.PutUint16(data, uint16(side))
		data = append(data, encode(side, side, uint8(seq*20))...)
		frame := client.MediaFrame{
			Format: "png", Width: 2 * side, Height: side, Seq: seq,
			Patch: true, X: protocol.TileMarker, Y: 1, Data: data,
		}
		if seq <= 4 {
			submit(frame)
		} else if err := preview.Submit(frame); err != nil {
			t.Fatal(err)
		}
	}
	preview.Render()

	gray := func(img image.Image, x int) uint8 {
		return color.GrayModel.Convert(img.At(x, 0)).(color.Gray).Y
	}
	if got := gray(first, side); got != 20 {
		t.Fatalf("previously rendered frame changed to %d", got)
	}
	if left, right := gray(shown, 0), gray(shown, side); left != 20 || right != 140 {
		t.Fatalf("patch produced pixels %d, %d, want 20, 140", left, right)
	}
}
