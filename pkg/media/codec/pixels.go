package codec

import "encoding/binary"

func SwapRBAlpha255(dst []byte, dstStride int, src []byte, srcOff, srcStride, w, h int) {
	rowBytes := w * 4
	for y := 0; y < h; y++ {
		sRow := src[srcOff+y*srcStride : srcOff+y*srcStride+rowBytes]
		dRow := dst[y*dstStride : y*dstStride+rowBytes]
		i := 0
		for ; i+8 <= rowBytes; i += 8 {
			v := binary.LittleEndian.Uint64(sRow[i:])
			rb := ((v & 0x000000FF000000FF) << 16) | ((v & 0x00FF000000FF0000) >> 16)
			binary.LittleEndian.PutUint64(dRow[i:], (v&0xFF00FF00FF00FF00)|rb|0xFF000000FF000000)
		}
		for ; i+4 <= rowBytes; i += 4 {
			dRow[i] = sRow[i+2]
			dRow[i+1] = sRow[i+1]
			dRow[i+2] = sRow[i]
			dRow[i+3] = 255
		}
	}
}
