package flow

import (
	"bytes"
	"image"
	"sync/atomic"
	"time"
)

const mediaFlowSlots = 8

type Controller struct {
	Ack        atomic.Uint64
	Seq        uint64
	sizes      [mediaFlowSlots]int
	budget     int
	sentAt     [mediaFlowSlots]time.Time
	measured   uint64
	Dropped    uint32
	Next       time.Time
	sample     time.Time
	busy, sent int
	Level      int
	Direct     bool
}

func (f *Controller) Ready(now time.Time, fps int, negotiated bool) bool {
	if f.sample.IsZero() {
		f.sample = now
	}
	if now.Sub(f.sample) >= time.Second {
		if f.busy > f.sent/3 && f.Seq > 2 {
			f.Level = min(4, f.Level+1)
		} else if f.busy <= 1 && f.sent >= 6 {
			f.Level = max(0, f.Level-1)
		}
		f.sample = now
		f.busy = 0
		f.sent = 0
	}
	period := time.Second / time.Duration(fps)
	if now.Add(period * 2 / 5).Before(f.Next) {
		f.Dropped++
		return false
	}
	ack := f.Ack.Load()
	maxInflight := uint64(4)
	maxBudget := 2 << 20
	if f.Direct {
		maxInflight = mediaFlowSlots
		maxBudget = 16 << 20
	}
	if f.budget == 0 {
		if f.Direct {
			f.budget = 8 << 20
		} else {
			f.budget = 256 << 10
		}
	}
	if ack > f.measured && ack <= f.Seq {
		f.measured = ack
		if stamp := f.sentAt[ack%mediaFlowSlots]; !stamp.IsZero() {
			delay := now.Sub(stamp)
			highThresh := 250 * time.Millisecond
			lowThresh := 100 * time.Millisecond
			if f.Direct {
				highThresh = 350 * time.Millisecond
				lowThresh = 180 * time.Millisecond
			}
			if delay > highThresh && f.sizes[ack%mediaFlowSlots] > 32<<10 {
				if f.Direct {
					f.budget = max(256<<10, f.budget*3/4)
					f.Level = min(4, max(f.Level, 1))
				} else {
					f.budget = max(96<<10, f.budget*3/4)
					f.Level = min(4, max(f.Level, 1))
				}
			} else if delay < lowThresh {
				step := 96 << 10
				if f.Direct {
					step = 256 << 10
				}
				f.budget = min(maxBudget, f.budget+step)
			}
		}
	}
	outstanding := 0
	for i := f.Seq; i > ack && f.Seq-i < maxInflight; i-- {
		outstanding += f.sizes[i%mediaFlowSlots]
	}
	if (negotiated || ack > 0) && ack <= f.Seq && (f.Seq-ack >= maxInflight || outstanding >= f.budget) {
		f.busy++
		f.Dropped++
		return false
	}

	effLevel := f.Level
	if f.Direct && effLevel == 1 {
		effLevel = 0
	}
	step := period * time.Duration(4+effLevel) / 4
	if f.Next.IsZero() || now.Sub(f.Next) > step {
		f.Next = now.Add(step)
	} else {
		f.Next = f.Next.Add(step)
	}
	return true
}
func (f *Controller) Advance(size int) uint64 {
	f.Seq++
	f.sent++
	f.sizes[f.Seq%mediaFlowSlots] = size
	f.sentAt[f.Seq%mediaFlowSlots] = time.Now()
	return f.Seq
}

func ChangedArea(prev, cur *image.RGBA) image.Rectangle {
	if prev == cur {
		return image.Rectangle{}
	}
	r := cur.Bounds()
	if prev == nil || prev.Bounds() != r || prev.Stride != cur.Stride {
		return r
	}
	var dirty image.Rectangle
	for y := r.Min.Y; y < r.Max.Y; y++ {
		i := cur.PixOffset(r.Min.X, y)
		a, b := cur.Pix[i:i+r.Dx()*4], prev.Pix[i:i+r.Dx()*4]
		if bytes.Equal(a, b) {
			continue
		}
		lo, hi := 0, len(a)
		for lo+64 <= hi && bytes.Equal(a[lo:lo+64], b[lo:lo+64]) {
			lo += 64
		}
		for hi-64 >= lo && bytes.Equal(a[hi-64:hi], b[hi-64:hi]) {
			hi -= 64
		}
		dirty = dirty.Union(image.Rect(r.Min.X+lo/4, y, r.Min.X+hi/4, y+1))
	}
	if dirty.Empty() {
		return dirty
	}
	dirty.Min.Y &^= 15
	dirty.Max.Y = (dirty.Max.Y + 15) &^ 15
	dirty.Max.X = (dirty.Max.X + 15) &^ 15
	return dirty.Intersect(r)
}
