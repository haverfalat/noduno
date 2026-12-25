package screen

import (
	"bytes"
	"encoding/binary"
	"image"
	"noduno/internal/agent/flow"

	"noduno/pkg/protocol"
)

func DesktopRegion(prev, cur *image.RGBA, allow, tiles bool, buf *bytes.Buffer) (image.Image, bool, int, int) {
	return DesktopRegionInto(prev, cur, allow, tiles, buf, nil)
}

func DesktopRegionInto(prev, cur *image.RGBA, allow, tiles bool, buf *bytes.Buffer, scratch **image.RGBA) (image.Image, bool, int, int) {
	area := flow.ChangedArea(prev, cur)
	if area.Empty() {
		return nil, false, 0, 0
	}
	b := cur.Bounds()
	if allow && tiles && area.Dx()*area.Dy() > 128*128 {
		if img, n := packTiles(prev, cur, area, buf, scratch); n > 0 {
			return img, true, protocol.TileMarker, n
		}
	}
	if allow && area.Dx()*area.Dy() < b.Dx()*b.Dy()*3/4 {
		return cur.SubImage(area), true, area.Min.X, area.Min.Y
	}
	return cur, false, 0, 0
}

func packTiles(prev, cur *image.RGBA, area image.Rectangle, buf *bytes.Buffer, scratch **image.RGBA) (image.Image, int) {
	const side = protocol.TileSide
	if prev == nil || prev.Bounds() != cur.Bounds() {
		return nil, 0
	}
	maxTiles := min(65535, area.Dx()*area.Dy()/2/(side*side))
	if maxTiles <= 0 {
		return nil, 0
	}
	changed := make([]image.Rectangle, 0, min(64, maxTiles))
	for y := area.Min.Y / side * side; y < area.Max.Y; y += side {
		for x := area.Min.X / side * side; x < area.Max.X; x += side {
			r := image.Rect(x, y, x+side, y+side).Intersect(cur.Bounds())
			rowBytes := r.Dx() * 4
			for row := r.Min.Y; row < r.Max.Y; row++ {
				i := cur.PixOffset(x, row)
				if !bytes.Equal(cur.Pix[i:i+rowBytes], prev.Pix[i:i+rowBytes]) {
					changed = append(changed, r)
					if len(changed) > maxTiles {
						return nil, 0
					}
					break
				}
			}
		}
	}
	if len(changed) == 0 {
		return nil, 0
	}
	cols := min(protocol.TileColumns, len(changed))
	w, h := cols*side, side*((len(changed)+cols-1)/cols)
	dst := reuseTileCanvas(scratch, w, h)
	for i, r := range changed {
		var origin [4]byte
		binary.BigEndian.PutUint16(origin[:], uint16(r.Min.X))
		binary.BigEndian.PutUint16(origin[2:], uint16(r.Min.Y))
		buf.Write(origin[:])
		blitTileRGBA(dst, i%cols*side, i/cols*side, cur, r)
	}
	return dst, len(changed)
}

func reuseTileCanvas(scratch **image.RGBA, w, h int) *image.RGBA {
	need := w * h * 4
	if scratch != nil && *scratch != nil && cap((*scratch).Pix) >= need {
		dst := *scratch
		dst.Pix = dst.Pix[:need]
		clear(dst.Pix)
		dst.Stride = w * 4
		dst.Rect = image.Rect(0, 0, w, h)
		return dst
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	if scratch != nil {
		*scratch = dst
	}
	return dst
}

func blitTileRGBA(dst *image.RGBA, dx, dy int, src *image.RGBA, r image.Rectangle) {
	rowBytes := r.Dx() * 4
	h := r.Dy()
	for y := 0; y < h; y++ {
		si := src.PixOffset(r.Min.X, r.Min.Y+y)
		di := dst.PixOffset(dx, dy+y)
		copy(dst.Pix[di:di+rowBytes], src.Pix[si:si+rowBytes])
	}
}
