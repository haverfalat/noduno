//go:build linux

package screen

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/kbinani/screenshot"
)

func decodeTempPNG(path string) (image.Image, bool) {
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return nil, false
	}
	im, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, false
	}
	return im, true
}

func makeTempPNGPath(prefix string) (string, bool) {
	f, err := os.CreateTemp("", prefix+"-*.png")
	if err != nil {
		return "", false
	}
	p := f.Name()
	_ = f.Close()
	// Make readable/writable when the capture tool runs under the active desktop user's UID.
	_ = os.Chmod(p, 0o666)
	return p, true
}

func captureWithGrim(d linuxDisplay, scale float64) (image.Image, bool) {
	if _, err := exec.LookPath("grim"); err != nil {
		return nil, false
	}
	args := []string{"-t", "png", "-l", "0"}
	if d.name != "" && !strings.HasPrefix(d.name, "Display ") && d.name != "fb0" {
		args = append(args, "-o", d.name)
	}
	args = append(args, "-")
	out, err := runLinuxCmdOutput(4*time.Second, "grim", args...)
	if err != nil || len(out) == 0 {
		out, err = runLinuxCmdOutput(4*time.Second, "grim", "-t", "png", "-l", "0", "-")
		if err != nil || len(out) == 0 {
			return nil, false
		}
	}
	im, derr := png.Decode(bytes.NewReader(out))
	if derr != nil {
		return nil, false
	}
	return scaleLinuxImage(im, scale), true
}

func captureWithSpectacle(scale float64) (image.Image, bool) {
	if _, err := exec.LookPath("spectacle"); err != nil {
		return nil, false
	}
	tmp, ok := makeTempPNGPath("noduno-spectacle")
	if !ok {
		return nil, false
	}
	defer os.Remove(tmp)
	if err := runLinuxCmd(5*time.Second, "spectacle", "-b", "-n", "-o", tmp); err != nil {
		return nil, false
	}
	im, ok := decodeTempPNG(tmp)
	if !ok {
		return nil, false
	}
	return scaleLinuxImage(im, scale), true
}

func captureWithGnome(scale float64) (image.Image, bool) {
	tmp, ok := makeTempPNGPath("noduno-gnome")
	if !ok {
		return nil, false
	}
	defer os.Remove(tmp)

	if _, err := exec.LookPath("gnome-screenshot"); err == nil {
		if err := runLinuxCmd(5*time.Second, "gnome-screenshot", "-f", tmp); err == nil {
			if im, ok := decodeTempPNG(tmp); ok {
				return scaleLinuxImage(im, scale), true
			}
		}
	}
	if _, err := exec.LookPath("gdbus"); err == nil {
		if err := runLinuxCmd(5*time.Second, "gdbus", "call", "--session",
			"--dest", "org.gnome.Shell.Screenshot",
			"--object-path", "/org/gnome/Shell/Screenshot",
			"--method", "org.gnome.Shell.Screenshot.Screenshot",
			"false", "false", tmp); err == nil {
			if im, ok := decodeTempPNG(tmp); ok {
				return scaleLinuxImage(im, scale), true
			}
		}
	}
	return nil, false
}

func captureWithX11Tools(scale float64) (image.Image, bool) {
	tmp, ok := makeTempPNGPath("noduno-x11")
	if !ok {
		return nil, false
	}
	defer os.Remove(tmp)

	if _, err := exec.LookPath("scrot"); err == nil {
		if err := runLinuxCmd(4*time.Second, "scrot", "-o", tmp); err == nil {
			if im, ok := decodeTempPNG(tmp); ok {
				return scaleLinuxImage(im, scale), true
			}
		}
	}
	if _, err := exec.LookPath("import"); err == nil {
		if err := runLinuxCmd(4*time.Second, "import", "-window", "root", tmp); err == nil {
			if im, ok := decodeTempPNG(tmp); ok {
				return scaleLinuxImage(im, scale), true
			}
		}
	}
	return nil, false
}

// captureFromFramebuffer reads /dev/fb0 directly in pure Go so console/TTY login
// screens and fbdev greeters can be viewed even without X11 or Wayland running.
func captureFromFramebuffer(scale float64) (image.Image, bool) {
	sizeRaw, err := os.ReadFile("/sys/class/graphics/fb0/virtual_size")
	if err != nil {
		return nil, false
	}
	parts := strings.Split(strings.TrimSpace(string(sizeRaw)), ",")
	if len(parts) != 2 {
		return nil, false
	}
	w, _ := strconv.Atoi(parts[0])
	h, _ := strconv.Atoi(parts[1])
	if w <= 0 || h <= 0 || w > 8192 || h > 8192 {
		return nil, false
	}
	bpp := 32
	if bRaw, err := os.ReadFile("/sys/class/graphics/fb0/bits_per_pixel"); err == nil {
		if v, err := strconv.Atoi(strings.TrimSpace(string(bRaw))); err == nil && (v == 16 || v == 24 || v == 32) {
			bpp = v
		}
	}
	bytesPerPixel := bpp / 8
	stride := w * bytesPerPixel
	if sRaw, err := os.ReadFile("/sys/class/graphics/fb0/stride"); err == nil {
		if v, err := strconv.Atoi(strings.TrimSpace(string(sRaw))); err == nil && v >= stride {
			stride = v
		}
	}
	f, err := os.Open("/dev/fb0")
	if err != nil {
		return nil, false
	}
	defer f.Close()

	buf := make([]byte, stride*h)
	n, err := f.Read(buf)
	if err != nil || n < stride*h {
		return nil, false
	}
	rgba := nextLinuxCapRGBA(w, h)
	pix := rgba.Pix
	for y := 0; y < h; y++ {
		row := buf[y*stride : y*stride+w*bytesPerPixel]
		dstRow := pix[y*w*4 : (y+1)*w*4]
		switch bpp {
		case 32:
			for x := 0; x < w; x++ {
				si, di := x*4, x*4
				dstRow[di] = row[si+2]   // R
				dstRow[di+1] = row[si+1] // G
				dstRow[di+2] = row[si]   // B
				dstRow[di+3] = 255
			}
		case 24:
			for x := 0; x < w; x++ {
				si, di := x*3, x*4
				dstRow[di] = row[si+2]
				dstRow[di+1] = row[si+1]
				dstRow[di+2] = row[si]
				dstRow[di+3] = 255
			}
		case 16:
			for x := 0; x < w; x++ {
				px := binary.LittleEndian.Uint16(row[x*2:])
				di := x * 4
				dstRow[di] = byte(((px >> 11) & 0x1f) * 255 / 31)
				dstRow[di+1] = byte(((px >> 5) & 0x3f) * 255 / 63)
				dstRow[di+2] = byte((px & 0x1f) * 255 / 31)
				dstRow[di+3] = 255
			}
		}
	}
	return scaleLinuxImage(rgba, scale), true
}

func captureLinuxDisplay(d linuxDisplay, scale float64) (image.Image, bool) {
	if isWaylandSession() {
		if im, ok := captureWithGrim(d, scale); ok {
			return im, true
		}
		if im, ok := captureWithSpectacle(scale); ok {
			return im, true
		}
		if im, ok := captureWithGnome(scale); ok {
			return im, true
		}
	}

	if d.w > 0 && d.h > 0 && d.name != "fb0" {
		if img, err := screenshot.CaptureRect(image.Rect(d.x, d.y, d.x+d.w, d.y+d.h)); err == nil && img != nil {
			return scaleLinuxImage(img, scale), true
		}
		if im, ok := captureWithX11Tools(scale); ok {
			return im, true
		}
	}

	if !isWaylandSession() {
		if im, ok := captureWithGrim(d, scale); ok {
			return im, true
		}
	}

	if im, ok := captureFromFramebuffer(scale); ok {
		return im, true
	}
	return nil, false
}
