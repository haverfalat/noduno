//go:build windows

package camera

import (
	"noduno/internal/agent/ipc"
	"sync"
	"sync/atomic"
	"time"
)

type CameraWindow struct {
	Index          int
	ReqW, ReqH     int
	quality        atomic.Int32
	lastPollNS     atomic.Int64
	mu             sync.Mutex
	latest         ipc.Response
	seq            uint64
	errMsg         string
	frameReady     chan struct{}
	stop, finished chan struct{}
	stopOnce       sync.Once
}

func (c *CameraWindow) Close() {
	if c != nil {
		c.stopOnce.Do(func() { close(c.stop) })
		<-c.finished
	}
}

func OpenCameraWindow(index, reqW, reqH, initialQuality int) *CameraWindow {
	if reqW <= 0 || reqH <= 0 {
		reqW, reqH = 1280, 720
	}
	if initialQuality <= 0 || initialQuality > 100 {
		initialQuality = 75
	}
	c := &CameraWindow{
		Index:      index,
		ReqW:       reqW,
		ReqH:       reqH,
		frameReady: make(chan struct{}, 1),
		stop:       make(chan struct{}),
		finished:   make(chan struct{}),
	}
	c.quality.Store(int32(initialQuality))
	c.lastPollNS.Store(time.Now().UnixNano())

	go func() {
		tick := time.NewTicker(500 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-c.stop:
				return
			case <-c.finished:
				return
			case <-tick.C:
				if time.Since(time.Unix(0, c.lastPollNS.Load())) > 3500*time.Millisecond {
					c.stopOnce.Do(func() { close(c.stop) })
					return
				}
			}
		}
	}()

	go func() {
		defer close(c.finished)
		publish := func(w, h int, jpg []byte) bool {
			c.mu.Lock()
			c.seq++
			c.latest = ipc.Response{JPEG: jpg, Width: w, Height: h, Hash: c.seq, OK: true}
			c.mu.Unlock()
			select {
			case c.frameReady <- struct{}{}:
			default:
			}
			select {
			case <-c.stop:
				return false
			default:
				return true
			}
		}

		err := streamCameraMF(index, reqW, reqH, func() int { return int(c.quality.Load()) }, c.stop, publish)
		if err == nil {
			return
		}

		aviErr := withAVICap(index, func(hwnd uintptr) error {
			tick := time.NewTicker(40 * time.Millisecond)
			defer tick.Stop()
			for {
				select {
				case <-c.stop:
					return nil
				case <-tick.C:
					jpg, w, h, gErr := grabAVICap(hwnd, int(c.quality.Load()))
					if gErr != nil {
						return gErr
					}
					if !publish(w, h, jpg) {
						return nil
					}
				}
			}
		})
		if aviErr != nil {
			c.mu.Lock()
			c.errMsg = err.Error()
			c.mu.Unlock()
			select {
			case c.frameReady <- struct{}{}:
			default:
			}
		}
	}()
	return c
}

func (c *CameraWindow) Frame(q int, lastSeq uint64) (ipc.Response, bool) {
	if q > 0 && q <= 100 {
		c.quality.Store(int32(q))
	}
	c.lastPollNS.Store(time.Now().UnixNano())

	deadline := time.NewTimer(4 * time.Second)
	defer deadline.Stop()
	for {
		c.mu.Lock()
		cur := c.latest
		errMsg := c.errMsg
		c.mu.Unlock()
		if cur.OK && len(cur.JPEG) > 0 {
			if lastSeq != 0 && cur.Hash == lastSeq {

				select {
				case <-c.frameReady:
					c.mu.Lock()
					cur = c.latest
					c.mu.Unlock()
					if cur.Hash != lastSeq && len(cur.JPEG) > 0 {
						return cur, true
					}
				case <-time.After(45 * time.Millisecond):
				case <-c.finished:
				}
				if cur.Hash == lastSeq {
					return ipc.Response{OK: true, Unchanged: true, Hash: cur.Hash}, true
				}
			}
			return cur, true
		}
		if errMsg != "" {
			return ipc.Response{Error: errMsg}, false
		}
		select {
		case <-c.frameReady:
		case <-c.finished:
			c.mu.Lock()
			e := c.errMsg
			c.mu.Unlock()
			if e == "" {
				e = "camera stream closed"
			}
			return ipc.Response{Error: e}, false
		case <-deadline.C:
			return ipc.Response{Error: "timed out waiting for Windows camera frame"}, false
		}
	}
}
