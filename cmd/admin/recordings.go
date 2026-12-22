package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

func sanitizeRecordingName(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "device"
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}

// recordingsRoot returns ~/Documents/NodunoAdmin/Recordings (creating it if needed).
func recordingsRoot() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = os.TempDir()
	}
	dir := filepath.Join(home, "Documents", "NodunoAdmin", "Recordings")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

// recordingsDirFor returns ~/Documents/NodunoAdmin/Recordings/<host>/<YYYY-MM-DD>.
func recordingsDirFor(host string) (string, error) {
	root, err := recordingsRoot()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, sanitizeRecordingName(host), time.Now().Format("2006-01-02"))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

// saveSnapshotImage writes a PNG snapshot into ~/Documents/NodunoAdmin/Recordings/<host>/<date>/.
func saveSnapshotImage(host, kind string, img image.Image) (string, error) {
	if img == nil {
		return "", fmt.Errorf("no image frame available yet")
	}
	dir, err := recordingsDirFor(host)
	if err != nil {
		return "", err
	}
	name := fmt.Sprintf("%s_%s.png", time.Now().Format("150405"), sanitizeRecordingName(kind))
	path := filepath.Join(dir, name)
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	return path, nil
}

// wavRecorder writes standard 16-bit PCM WAV files with zero external dependencies.
type wavRecorder struct {
	mu         sync.Mutex
	f          *os.File
	path       string
	sampleRate uint32
	channels   uint16
	dataBytes  uint32
	closed     bool
}

func newWAVRecorder(host, kind string, sampleRate, channels int) (*wavRecorder, error) {
	if sampleRate <= 0 {
		sampleRate = 24000
	}
	if channels <= 0 {
		channels = 1
	}
	dir, err := recordingsDirFor(host)
	if err != nil {
		return nil, err
	}
	name := fmt.Sprintf("%s_%s.wav", time.Now().Format("150405"), sanitizeRecordingName(kind))
	path := filepath.Join(dir, name)
	f, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	var hdr [44]byte
	if _, err := f.Write(hdr[:]); err != nil {
		_ = f.Close()
		return nil, err
	}
	return &wavRecorder{
		f:          f,
		path:       path,
		sampleRate: uint32(sampleRate),
		channels:   uint16(channels),
	}, nil
}

func (r *wavRecorder) Path() string { return r.path }

func (r *wavRecorder) WritePCM(pcm []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || r.f == nil || len(pcm) == 0 {
		return nil
	}
	n, err := r.f.Write(pcm)
	r.dataBytes += uint32(n)
	return err
}

func (r *wavRecorder) Close() (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || r.f == nil {
		return r.path, nil
	}
	r.closed = true
	var hdr [44]byte
	copy(hdr[0:4], "RIFF")
	binary.LittleEndian.PutUint32(hdr[4:8], 36+r.dataBytes)
	copy(hdr[8:12], "WAVE")
	copy(hdr[12:16], "fmt ")
	binary.LittleEndian.PutUint32(hdr[16:20], 16)
	binary.LittleEndian.PutUint16(hdr[20:22], 1) // PCM
	binary.LittleEndian.PutUint16(hdr[22:24], r.channels)
	binary.LittleEndian.PutUint32(hdr[24:28], r.sampleRate)
	byteRate := r.sampleRate * uint32(r.channels) * 2
	binary.LittleEndian.PutUint32(hdr[28:32], byteRate)
	binary.LittleEndian.PutUint16(hdr[32:34], r.channels*2)
	binary.LittleEndian.PutUint16(hdr[34:36], 16)
	copy(hdr[36:40], "data")
	binary.LittleEndian.PutUint32(hdr[40:44], r.dataBytes)
	_, _ = r.f.WriteAt(hdr[:], 0)
	err := r.f.Close()
	r.f = nil
	return r.path, err
}

// mjpegRecorder writes standard RIFF MJPEG-in-AVI (.avi) video files with zero external dependencies.
type mjpegRecorder struct {
	mu          sync.Mutex
	f           *os.File
	path        string
	width       uint32
	height      uint32
	fps         uint32
	frames      uint32
	moviPayload uint32
	maxChunk    uint32
	started     time.Time
	offsets     []aviIdxEntry
	closed      bool
}

type aviIdxEntry struct {
	offset uint32
	size   uint32
}

const aviHeaderSize = 224 // RIFF(12) + LIST hdrl(192) + LIST movi header(12) + 8 pad = exact fixed offset

func newMJPEGRecorder(host, kind string, fps int) (*mjpegRecorder, error) {
	if fps <= 0 {
		fps = 15
	}
	dir, err := recordingsDirFor(host)
	if err != nil {
		return nil, err
	}
	name := fmt.Sprintf("%s_%s.avi", time.Now().Format("150405"), sanitizeRecordingName(kind))
	path := filepath.Join(dir, name)
	f, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	var blank [aviHeaderSize]byte
	if _, err := f.Write(blank[:]); err != nil {
		_ = f.Close()
		return nil, err
	}
	return &mjpegRecorder{
		f:       f,
		path:    path,
		fps:     uint32(fps),
		started: time.Now(),
	}, nil
}

func (r *mjpegRecorder) Path() string { return r.path }

func (r *mjpegRecorder) WriteImage(img image.Image) error {
	if img == nil {
		return nil
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 84}); err != nil {
		return err
	}
	b := img.Bounds()
	return r.WriteJPEG(buf.Bytes(), b.Dx(), b.Dy())
}

func (r *mjpegRecorder) WriteJPEG(jpegBytes []byte, w, h int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || r.f == nil || len(jpegBytes) == 0 {
		return nil
	}
	if r.width == 0 && w > 0 && h > 0 {
		r.width = uint32(w)
		r.height = uint32(h)
	}
	sz := uint32(len(jpegBytes))
	if sz > r.maxChunk {
		r.maxChunk = sz
	}
	// Offset relative to "movi" FourCC (which is at aviHeaderSize - 4).
	relOff := 4 + r.moviPayload
	var chdr [8]byte
	copy(chdr[0:4], "00dc")
	binary.LittleEndian.PutUint32(chdr[4:8], sz)
	if _, err := r.f.Write(chdr[:]); err != nil {
		return err
	}
	if _, err := r.f.Write(jpegBytes); err != nil {
		return err
	}
	pad := sz & 1
	if pad != 0 {
		if _, err := r.f.Write([]byte{0}); err != nil {
			return err
		}
	}
	r.offsets = append(r.offsets, aviIdxEntry{offset: relOff, size: sz})
	r.frames++
	r.moviPayload += 8 + sz + pad
	return nil
}

func (r *mjpegRecorder) Close() (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || r.f == nil {
		return r.path, nil
	}
	r.closed = true
	if r.width == 0 {
		r.width, r.height = 1280, 720
	}
	// Compute actual average FPS from elapsed time so playback speed is accurate.
	elapsed := time.Since(r.started).Seconds()
	fps := r.fps
	if r.frames > 2 && elapsed > 0.5 {
		est := uint32(float64(r.frames)/elapsed + 0.5)
		if est >= 1 && est <= 60 {
			fps = est
		}
	}
	if fps == 0 {
		fps = 15
	}

	// Write idx1 chunk at end of file so players can seek cleanly.
	idxBytes := uint32(len(r.offsets) * 16)
	var idxHdr [8]byte
	copy(idxHdr[0:4], "idx1")
	binary.LittleEndian.PutUint32(idxHdr[4:8], idxBytes)
	_, _ = r.f.Write(idxHdr[:])
	var entry [16]byte
	copy(entry[0:4], "00dc")
	binary.LittleEndian.PutUint32(entry[4:8], 0x10) // AVIIF_KEYFRAME
	for _, e := range r.offsets {
		binary.LittleEndian.PutUint32(entry[8:12], e.offset)
		binary.LittleEndian.PutUint32(entry[12:16], e.size)
		_, _ = r.f.Write(entry[:])
	}

	// Build exact 224-byte RIFF/hdrl/movi header.
	var hdr bytes.Buffer
	w32 := func(v uint32) { _ = binary.Write(&hdr, binary.LittleEndian, v) }
	w16 := func(v uint16) { _ = binary.Write(&hdr, binary.LittleEndian, v) }

	totalFileSize := uint32(aviHeaderSize) + r.moviPayload + 8 + idxBytes
	// RIFF header (12 bytes)
	hdr.WriteString("RIFF")
	w32(totalFileSize - 8)
	hdr.WriteString("AVI ")

	// LIST hdrl (12 + 64 + 124 = 200 bytes -> ends at offset 212)
	hdr.WriteString("LIST")
	w32(192) // 4 ("hdrl") + 64 (avih) + 124 (LIST strl)
	hdr.WriteString("hdrl")

	// avih chunk (8 + 56 = 64 bytes)
	hdr.WriteString("avih")
	w32(56)
	w32(1000000 / fps)          // dwMicroSecPerFrame
	w32(r.maxChunk * fps)       // dwMaxBytesPerSec
	w32(0)                      // dwPaddingGranularity
	w32(0x10)                   // dwFlags (AVIF_HASINDEX)
	w32(r.frames)               // dwTotalFrames
	w32(0)                      // dwInitialFrames
	w32(1)                      // dwStreams
	w32(r.maxChunk)             // dwSuggestedBufferSize
	w32(r.width)                // dwWidth
	w32(r.height)               // dwHeight
	w32(0); w32(0); w32(0); w32(0)

	// LIST strl (12 + 64 + 48 = 124 bytes)
	hdr.WriteString("LIST")
	w32(116) // 4 ("strl") + 64 (strh) + 48 (strf)
	hdr.WriteString("strl")

	// strh chunk (8 + 56 = 64 bytes)
	hdr.WriteString("strh")
	w32(56)
	hdr.WriteString("vids")
	hdr.WriteString("MJPG")
	w32(0)          // dwFlags
	w16(0); w16(0)  // wPriority, wLanguage
	w32(0)          // dwInitialFrames
	w32(1)          // dwScale
	w32(fps)        // dwRate
	w32(0)          // dwStart
	w32(r.frames)   // dwLength
	w32(r.maxChunk) // dwSuggestedBufferSize
	w32(0)          // dwQuality
	w32(0)          // dwSampleSize
	w16(0); w16(0); w16(uint16(r.width)); w16(uint16(r.height))

	// strf chunk (8 + 40 = 48 bytes BITMAPINFOHEADER)
	hdr.WriteString("strf")
	w32(40)
	w32(40) // biSize
	w32(r.width)
	w32(r.height)
	w16(1)  // biPlanes
	w16(24) // biBitCount
	hdr.WriteString("MJPG")
	w32(r.width * r.height * 3) // biSizeImage
	w32(0); w32(0); w32(0); w32(0)

	// LIST movi header (12 bytes -> offset 212..224 == aviHeaderSize!)
	hdr.WriteString("LIST")
	w32(4 + r.moviPayload)
	hdr.WriteString("movi")

	_, _ = r.f.WriteAt(hdr.Bytes(), 0)
	err := r.f.Close()
	r.f = nil
	return r.path, err
}

// recordingsDirDisplay returns the recordings directory path for display or opening.
func recordingsDirDisplay(host string) string {
	dir, err := recordingsDirFor(host)
	if err != nil {
		return filepath.Join("Documents", "NodunoAdmin", "Recordings", sanitizeRecordingName(host))
	}
	return dir
}

// mediaViewControl lets an outer aggregator (such as Surveillance) control
// recording and snapshots on a live Screen or Camera session view.
type mediaViewControl struct {
	setAutoRecord func(bool)
	snapshot      func() (string, error)
	isRecording   func() bool
}

// videoSegmentRecorder wraps mjpegRecorder and rolls over cleanly to a new .avi
// segment whenever the incoming frame dimensions change (for example when
// switching displays or cameras mid-recording).
type videoSegmentRecorder struct {
	mu      sync.Mutex
	host    string
	kind    string
	fps     int
	active  bool
	rec     *mjpegRecorder
	lastW   int
	lastH   int
	lastEnd string
}

func newVideoSegmentRecorder(host, kind string, fps int) *videoSegmentRecorder {
	if fps <= 0 {
		fps = 15
	}
	return &videoSegmentRecorder{host: host, kind: kind, fps: fps}
}

func (v *videoSegmentRecorder) Start(fps int) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if fps > 0 {
		v.fps = fps
	}
	v.active = true
}

func (v *videoSegmentRecorder) Active() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.active
}

func (v *videoSegmentRecorder) WriteImage(im image.Image) {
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
		p, _ := v.rec.Close()
		if p != "" {
			v.lastEnd = p
		}
		v.rec = nil
	}
	if v.rec == nil {
		r, err := newMJPEGRecorder(v.host, v.kind, v.fps)
		if err != nil {
			return
		}
		v.rec = r
		v.lastW = w
		v.lastH = h
	}
	_ = v.rec.WriteImage(im)
}

func (v *videoSegmentRecorder) Stop() string {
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
