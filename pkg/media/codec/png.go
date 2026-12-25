package codec

import (
	"image"
	"image/png"
	"io"
)

type PNGStreamEncoder struct {
	buffer pngStreamBuffer
}

func (p *PNGStreamEncoder) Encode(w io.Writer, img image.Image) error {
	enc := png.Encoder{CompressionLevel: png.BestSpeed, BufferPool: &p.buffer}
	return enc.Encode(w, img)
}

type pngStreamBuffer struct{ saved *png.EncoderBuffer }

func (p *pngStreamBuffer) Get() *png.EncoderBuffer    { return p.saved }
func (p *pngStreamBuffer) Put(buf *png.EncoderBuffer) { p.saved = buf }
