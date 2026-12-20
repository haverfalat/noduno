package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/draw"

	"noduno/internal/protocol"
)

// Distant edits can span a nearly full-screen bounding box. Pack only
// changed tiles into one image so they share a codec header and one ACK.
func desktopRegion(prev, cur *image.RGBA, allow, tiles bool, buf *bytes.Buffer) (image.Image, bool, int, int) {
	area := changedArea(prev, cur)
	if area.Empty() {
		return nil, false, 0, 0
	}
	b := cur.Bounds()
	if allow && tiles && area.Dx()*area.Dy() > 128*128 {
		if img, n := packTiles(prev, cur, area, buf); n > 0 {
			return img, true, protocol.TileMarker, n
		}
	}
	if allow && area.Dx()*area.Dy() < b.Dx()*b.Dy()*3/4 {
		return cur.SubImage(area), true, area.Min.X, area.Min.Y
	}
	return cur, false, 0, 0
}

func packTiles(prev, cur *image.RGBA, area image.Rectangle, buf *bytes.Buffer) (image.Image, int) {
	const side = protocol.TileSide
	if prev == nil || prev.Bounds() != cur.Bounds() {
		return nil, 0
	}
	maxTiles := min(65535, area.Dx()*area.Dy()/2/(side*side))
	var changed []image.Rectangle
	for y := area.Min.Y / side * side; y < area.Max.Y; y += side {
		for x := area.Min.X / side * side; x < area.Max.X; x += side {
			r := image.Rect(x, y, x+side, y+side).Intersect(cur.Bounds())
			for row := r.Min.Y; row < r.Max.Y; row++ {
				i := cur.PixOffset(x, row)
				if !bytes.Equal(cur.Pix[i:i+r.Dx()*4], prev.Pix[i:i+r.Dx()*4]) {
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
	dst := image.NewRGBA(image.Rect(0, 0, cols*side, side*((len(changed)+cols-1)/cols)))
	for i, r := range changed {
		var origin [4]byte
		binary.BigEndian.PutUint16(origin[:], uint16(r.Min.X))
		binary.BigEndian.PutUint16(origin[2:], uint16(r.Min.Y))
		buf.Write(origin[:])
		pos := image.Pt(i%cols*side, i/cols*side)
		draw.Draw(dst, image.Rectangle{Min: pos, Max: pos.Add(r.Size())}, cur, r.Min, draw.Src)
	}
	return dst, len(changed)
}
