package mediaplayer

import (
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"noduno/internal/agent/lock"
	"noduno/internal/agent/mediastage"
	"noduno/pkg/protocol"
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
	staged       *mediastage.File
	mediaCurrent mediaBackend
	controller   string
	expiry       *time.Timer
	savedLock    *protocol.DeviceLockState
)

func restoreMediaLock() {
	if savedLock == nil {
		return
	}
	prev := *savedLock
	savedLock = nil
	_, _ = lock.Apply(prev)
}

func clearPlayer() error {
	if expiry != nil {
		expiry.Stop()
		expiry = nil
	}
	if mediaCurrent == nil {
		restoreMediaLock()
		return nil
	}
	prev := mediaCurrent
	mediaCurrent = nil
	controller = ""
	err := prev.Stop()
	restoreMediaLock()
	staged.Close()
	staged = nil
	return err
}

func validateSource(src string) error {
	if strings.TrimSpace(src) == "" {
		return fmt.Errorf("media source is required")
	}
	if strings.Contains(src, "://") {
		u, err := url.Parse(src)
		if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
			return fmt.Errorf("expected a direct HTTP or HTTPS media link")
		}
		return nil
	}
	f, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("media file missing or unreadable")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return fmt.Errorf("expected a nonempty media file")
	}
	return nil
}

func Handle(op string, req *protocol.MediaPlayRequest) (protocol.MediaPlayState, error) {
	mediaMu.Lock()
	defer mediaMu.Unlock()
	var empty protocol.MediaPlayState
	if req == nil {
		req = &protocol.MediaPlayRequest{}
	}
	if op == "media.play" || op == "media.prepare" {
		config := *req
		config.Prepare = op == "media.prepare"
		if config.Prepare && config.Controller == "" {
			return empty, fmt.Errorf("missing playback ID")
		}
		if config.Prepare && mediaCurrent != nil && controller != config.Controller && mediaCurrent.Status().Active {
			return empty, fmt.Errorf("another player is active")
		}
		if !config.MediaUpload {
			if err := validateSource(config.Source); err != nil {
				return empty, err
			}
		} else if !config.Prepare {
			return empty, fmt.Errorf("upload requires player preparation")
		}
		if config.Kind == "" {
			config.Kind = "video"
		}
		if config.Mode == "" {
			config.Mode = "fullscreen_locked"
		}
		config.Volume = max(0, min(100, config.Volume))
		if err := clearPlayer(); err != nil {
			return empty, err
		}
		if config.MediaUpload {
			f, err := mediastage.Reserve(config.Source)
			if err != nil {
				return empty, err
			}
			staged = f
			config.Source = f.Path
		}
		b, err := startPlatformMediaPlayer(config)
		if err != nil {
			staged.Close()
			staged = nil
			return empty, err
		}
		mediaCurrent, controller = b, config.Controller
		if config.Mode == "fullscreen_locked" && config.Kind != "audio" {
			prev := lock.GetState()
			if !prev.InputLocked {
				savedLock = &prev
				next := prev
				next.InputLocked = true
				_, _ = lock.Apply(next)
			}
		}
		if config.Prepare {
			expiry = time.AfterFunc(90*time.Second, func() {
				mediaMu.Lock()
				defer mediaMu.Unlock()
				if mediaCurrent == b && expiry != nil {
					_ = clearPlayer()
				}
			})
		}
		return b.Status(), nil
	}
	b := mediaCurrent
	if b == nil {
		if op == "media.stop" || op == "media.status" {
			return empty, nil
		}
		return empty, fmt.Errorf("no active player")
	}
	if req.Controller != "" && req.Controller != controller {
		return empty, fmt.Errorf("player changed")
	}
	var err error
	switch op {
	case "media.status":
		if expiry != nil {
			expiry.Reset(90 * time.Second)
		}
		return b.Status(), nil
	case "media.stop":
		return empty, clearPlayer()
	case "media.pause":
		err = b.Pause()
	case "media.resume":
		if expiry != nil && !b.Status().Ready {
			return empty, fmt.Errorf("player not ready")
		}
		err = b.Resume()
		if err == nil && expiry != nil {
			expiry.Stop()
			expiry = nil
		}
	case "media.volume":
		err = b.SetVolume(max(0, min(100, req.Volume)))
	case "media.mute":
		err = b.SetMuted(req.Muted)
	case "media.seek":
		err = b.Seek(req.SeekSec, req.SeekDeltaSec)
	default:
		return empty, fmt.Errorf("unsupported media operation")
	}
	if err != nil {
		return empty, err
	}
	return b.Status(), nil
}
