package main

import (
	"fmt"
	"strings"
	"sync"

	"noduno/internal/protocol"
)

type mediaBackend interface {
	Pause() error
	Resume() error
	Seek(absSec, deltaSec float64) error
	SetVolume(vol int) error
	SetMuted(muted bool) error
	Stop() error
	Status() protocol.MediaPlayState
}

var (
	mediaMu      sync.Mutex
	mediaCurrent mediaBackend
	mediaLast    protocol.MediaPlayState
)

func handleMediaOp(op string, req *protocol.MediaPlayRequest) (protocol.MediaPlayState, error) {
	if req == nil {
		req = &protocol.MediaPlayRequest{}
	}
	switch op {
	case "media.status":
		mediaMu.Lock()
		b := mediaCurrent
		last := mediaLast
		mediaMu.Unlock()
		if b != nil {
			st := b.Status()
			mediaMu.Lock()
			mediaLast = st
			mediaMu.Unlock()
			return st, nil
		}
		return last, nil

	case "media.play":
		src := strings.TrimSpace(req.Source)
		if src == "" {
			return protocol.MediaPlayState{}, fmt.Errorf("media source path or URL is required")
		}
		if req.Kind == "" {
			req.Kind = "video"
		}
		if req.Mode == "" {
			req.Mode = "fullscreen_locked"
		}
		if req.Volume <= 0 || req.Volume > 100 {
			req.Volume = 80
		}
		// Stop any existing playback cleanly first.
		mediaMu.Lock()
		prev := mediaCurrent
		mediaCurrent = nil
		mediaMu.Unlock()
		if prev != nil {
			_ = prev.Stop()
		}

		b, err := startPlatformMediaPlayer(*req)
		if err != nil {
			return protocol.MediaPlayState{}, err
		}
		st := b.Status()
		mediaMu.Lock()
		mediaCurrent = b
		mediaLast = st
		mediaMu.Unlock()
		return st, nil

	case "media.pause":
		mediaMu.Lock()
		b := mediaCurrent
		mediaMu.Unlock()
		if b == nil {
			return protocol.MediaPlayState{}, fmt.Errorf("no active media playback")
		}
		if err := b.Pause(); err != nil {
			return protocol.MediaPlayState{}, err
		}
		st := b.Status()
		mediaMu.Lock()
		mediaLast = st
		mediaMu.Unlock()
		return st, nil

	case "media.resume":
		mediaMu.Lock()
		b := mediaCurrent
		mediaMu.Unlock()
		if b == nil {
			return protocol.MediaPlayState{}, fmt.Errorf("no active media playback")
		}
		if err := b.Resume(); err != nil {
			return protocol.MediaPlayState{}, err
		}
		st := b.Status()
		mediaMu.Lock()
		mediaLast = st
		mediaMu.Unlock()
		return st, nil

	case "media.seek":
		mediaMu.Lock()
		b := mediaCurrent
		mediaMu.Unlock()
		if b == nil {
			return protocol.MediaPlayState{}, fmt.Errorf("no active media playback")
		}
		if err := b.Seek(req.SeekSec, req.SeekDeltaSec); err != nil {
			return protocol.MediaPlayState{}, err
		}
		st := b.Status()
		mediaMu.Lock()
		mediaLast = st
		mediaMu.Unlock()
		return st, nil

	case "media.volume":
		mediaMu.Lock()
		b := mediaCurrent
		mediaMu.Unlock()
		if b == nil {
			return protocol.MediaPlayState{}, fmt.Errorf("no active media playback")
		}
		v := max(0, min(100, req.Volume))
		if err := b.SetVolume(v); err != nil {
			return protocol.MediaPlayState{}, err
		}
		st := b.Status()
		mediaMu.Lock()
		mediaLast = st
		mediaMu.Unlock()
		return st, nil

	case "media.mute":
		mediaMu.Lock()
		b := mediaCurrent
		mediaMu.Unlock()
		if b == nil {
			return protocol.MediaPlayState{}, fmt.Errorf("no active media playback")
		}
		if err := b.SetMuted(req.Muted); err != nil {
			return protocol.MediaPlayState{}, err
		}
		st := b.Status()
		mediaMu.Lock()
		mediaLast = st
		mediaMu.Unlock()
		return st, nil

	case "media.stop":
		mediaMu.Lock()
		b := mediaCurrent
		mediaCurrent = nil
		mediaLast = protocol.MediaPlayState{Active: false}
		mediaMu.Unlock()
		if b != nil {
			_ = b.Stop()
		}
		return protocol.MediaPlayState{Active: false}, nil

	default:
		return protocol.MediaPlayState{}, fmt.Errorf("unsupported media op: %s", op)
	}
}
