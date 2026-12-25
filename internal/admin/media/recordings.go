package media

import (
	"image"
	"path/filepath"
	"sync"

	"noduno/pkg/media/recording"
)

type WAVRecorder = recording.WAVRecorder
type MJPEGRecorder = recording.VideoRecorder

func SanitizeRecordingName(s string) string { return recording.SanitizeName(s) }
func RecordingsRoot() (string, error)       { return recording.RootDir() }
func RecordingsDirFor(host string) (string, error) {
	return recording.DirFor(host)
}
func SaveSnapshotImage(host, kind string, img image.Image) (string, error) {
	return recording.SaveSnapshot(host, kind, img)
}
func NewWAVRecorder(host, kind string, sampleRate, channels int) (*WAVRecorder, error) {
	return recording.NewWAV(host, kind, sampleRate, channels)
}
func NewMJPEGRecorder(host, kind string, fps int) (*MJPEGRecorder, error) {
	return recording.NewVideo(host, kind, fps)
}

func RecordingsDirDisplay(host string) string {
	dir, err := recording.DirFor(host)
	if err != nil {
		return filepath.Join("Documents", "NodunoAdmin", "Recordings", recording.SanitizeName(host))
	}
	return dir
}

type VideoSegmentRecorder struct {
	mu      sync.Mutex
	host    string
	kind    string
	fps     int
	active  bool
	rec     *recording.VideoRecorder
	lastW   int
	lastH   int
	lastEnd string
}

func NewVideoSegmentRecorder(host, kind string, fps int) *VideoSegmentRecorder {
	if fps <= 0 {
		fps = 15
	}
	return &VideoSegmentRecorder{host: host, kind: kind, fps: fps}
}

func (v *VideoSegmentRecorder) Start(fps int) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.active {
		v.lastEnd = ""
	}
	if fps > 0 {
		v.fps = fps
	}
	v.active = true
}

func (v *VideoSegmentRecorder) Active() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.active
}

func (v *VideoSegmentRecorder) WriteImage(im image.Image) {
	if im == nil {
		return
	}
	b := im.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.active {
		return
	}
	if v.rec != nil && (v.lastW != w || v.lastH != h) {
		if p, _ := v.rec.Close(); p != "" {
			v.lastEnd = p
		}
		v.rec = nil
	}
	if v.rec == nil {
		r, err := recording.NewVideo(v.host, v.kind, v.fps)
		if err != nil {
			return
		}
		v.rec = r
		v.lastW = w
		v.lastH = h
	}
	_ = v.rec.WriteImage(im)
}

func (v *VideoSegmentRecorder) Stop() string {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.active = false
	if v.rec != nil {
		p, _ := v.rec.Close()
		v.rec = nil
		v.lastW = 0
		v.lastH = 0
		if p != "" {
			v.lastEnd = p
		}
		return p
	}
	return v.lastEnd
}
