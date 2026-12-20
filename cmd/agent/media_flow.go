package main

import (
	"bytes"
	"image"
	"sync/atomic"
	"time"
)

const mediaFlowSlots = 8

// A full window skips capture instead of queuing work. Only the producer
// changes pacing. The control reader publishes cumulative decode ACKs.
type mediaFlow struct {
	ack               atomic.Uint64
	seq               uint64
	sizes             [mediaFlowSlots]int
	budget            int
	sentAt            [mediaFlowSlots]time.Time
	measured          uint64
	dropped           uint32
	next, sample      time.Time
	busy, sent, level int
	direct            bool
}

func (f *mediaFlow) ready(now time.Time, fps int, negotiated bool) bool {
	if f.sample.IsZero() {
		f.sample = now
	}
	if now.Sub(f.sample) >= time.Second {
		if f.busy > f.sent/3 && f.seq > 2 {
			f.level = min(4, f.level+1)
		} else if f.busy <= 1 && f.sent >= 6 {
			f.level = max(0, f.level-1)
		}
		f.sample = now
		f.busy = 0
		f.sent = 0
	}
	period := time.Second / time.Duration(fps)
	if now.Add(period * 2 / 5).Before(f.next) {
		f.dropped++
		return false
	}
	ack := f.ack.Load()
	maxInflight := uint64(3)
	maxBudget := 1 << 20
	if f.direct {
		maxInflight = mediaFlowSlots
		maxBudget = 16 << 20
	}
	if f.budget == 0 {
		if f.direct {
			f.budget = 8 << 20
		} else {
			f.budget = 96 << 10
		}
	}
	if ack > f.measured && ack <= f.seq {
		f.measured = ack
		if stamp := f.sentAt[ack%mediaFlowSlots]; !stamp.IsZero() {
			delay := now.Sub(stamp)
			highThresh := 250 * time.Millisecond
			lowThresh := 90 * time.Millisecond
			if f.direct {
				highThresh = 350 * time.Millisecond
				lowThresh = 180 * time.Millisecond
			}
			if delay > highThresh && f.sizes[ack%mediaFlowSlots] > 32<<10 {
				if f.direct {
					f.budget = max(256<<10, f.budget/2)
					f.level = min(4, max(f.level, 1))
				} else {
					f.budget = 48 << 10
					f.level = max(f.level, 2)
				}
			} else if delay < lowThresh {
				step := 64 << 10
				if f.direct {
					step = 256 << 10
				}
				f.budget = min(maxBudget, f.budget+step)
			}
		}
	}
	outstanding := 0
	for i := f.seq; i > ack && f.seq-i < maxInflight; i-- {
		outstanding += f.sizes[i%mediaFlowSlots]
	}
	if (negotiated || ack > 0) && ack <= f.seq && (f.seq-ack >= maxInflight || outstanding >= f.budget) {
		f.busy++
		f.dropped++
		return false
	}
	// Phase-locked pacing prevents ticker wakeup jitter from dropping every second frame (30 -> 15 FPS).
	effLevel := f.level
	if f.direct && effLevel == 1 {
		effLevel = 0
	}
	step := period * time.Duration(4+effLevel) / 4
	if f.next.IsZero() || now.Sub(f.next) > step {
		f.next = now.Add(step)
	} else {
		f.next = f.next.Add(step)
	}
	return true
}
func (f *mediaFlow) advance(size int) uint64 {
	f.seq++
	f.sent++
	f.sizes[f.seq%mediaFlowSlots] = size
	f.sentAt[f.seq%mediaFlowSlots] = time.Now()
	return f.seq
}

// Compare every byte, including narrow edits and cursor changes. Expand
// horizontal bounds to JPEG MCU boundaries to avoid chroma seams.
func changedArea(prev, cur *image.RGBA) image.Rectangle {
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
