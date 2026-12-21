package main

import (
	"image"
	"math"
	"testing"
)

func TestMultiDisplayComposeAndInputMapping(t *testing.T) {
	tiles := []capturedTile{
		{id: 1, img: image.NewRGBA(image.Rect(0, 0, 2560, 1440))},
		{id: 2, img: image.NewRGBA(image.Rect(0, 0, 1920, 1080))},
	}

	t.Run("side_by_side", func(t *testing.T) {
		dst, cm := composeMultiDisplay("side_by_side", tiles)
		if dst.Bounds().Dx() != 4480 || dst.Bounds().Dy() != 1440 {
			t.Fatalf("unexpected composite bounds: %v", dst.Bounds())
		}
		// Center of monitor 1: x = 1280/4480, y = 720/1440
		id, lx, ly, ok := cm.resolve(1280.0/4480.0, 0.5)
		if !ok || id != 1 || math.Abs(lx-0.5) > 0.01 || math.Abs(ly-0.5) > 0.01 {
			t.Fatalf("mon1 center got id=%d lx=%.3f ly=%.3f ok=%v", id, lx, ly, ok)
		}
		// Center of monitor 2: x = (2560+960)/4480, y = 540/1440
		id, lx, ly, ok = cm.resolve(3520.0/4480.0, 540.0/1440.0)
		if !ok || id != 2 || math.Abs(lx-0.5) > 0.01 || math.Abs(ly-0.5) > 0.01 {
			t.Fatalf("mon2 center got id=%d lx=%.3f ly=%.3f ok=%v", id, lx, ly, ok)
		}
		// Dead space below shorter monitor 2 should clamp cleanly to bottom of monitor 2
		id, lx, ly, ok = cm.resolve(3520.0/4480.0, 0.95)
		if !ok || id != 2 || math.Abs(lx-0.5) > 0.01 || ly != 1.0 {
			t.Fatalf("mon2 deadspace got id=%d lx=%.3f ly=%.3f ok=%v", id, lx, ly, ok)
		}
	})

	t.Run("stacked", func(t *testing.T) {
		dst, cm := composeMultiDisplay("stacked", tiles)
		if dst.Bounds().Dx() != 2560 || dst.Bounds().Dy() != 2520 {
			t.Fatalf("unexpected stacked bounds: %v", dst.Bounds())
		}
		id, lx, ly, ok := cm.resolve(960.0/2560.0, (1440.0+540.0)/2520.0)
		if !ok || id != 2 || math.Abs(lx-0.5) > 0.01 || math.Abs(ly-0.5) > 0.01 {
			t.Fatalf("stacked mon2 center got id=%d lx=%.3f ly=%.3f ok=%v", id, lx, ly, ok)
		}
	})

	t.Run("grid", func(t *testing.T) {
		dst, cm := composeMultiDisplay("grid", tiles)
		if dst.Bounds().Dx() != 5120 || dst.Bounds().Dy() != 1440 {
			t.Fatalf("unexpected grid bounds: %v", dst.Bounds())
		}
		id, lx, ly, ok := cm.resolve((2560.0+960.0)/5120.0, 540.0/1440.0)
		if !ok || id != 2 || math.Abs(lx-0.5) > 0.01 || math.Abs(ly-0.5) > 0.01 {
			t.Fatalf("grid mon2 center got id=%d lx=%.3f ly=%.3f ok=%v", id, lx, ly, ok)
		}
	})

	t.Run("single_mode_passthrough", func(t *testing.T) {
		cfg := &screenConfig{display: 2, layout: "single"}
		_, cm := composeMultiDisplay("side_by_side", tiles)
		cfg.setMultiMap(cm)
		id, lx, ly := cfg.resolveInput(0, 0.25, 0.75)
		if id != 2 || lx != 0.25 || ly != 0.75 {
			t.Fatalf("single mode got id=%d lx=%.3f ly=%.3f", id, lx, ly)
		}
	})
}
