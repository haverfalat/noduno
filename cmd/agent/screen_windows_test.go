//go:build windows

package main

import "testing"

func TestRepeatedMonitorEnumeration(t *testing.T) {
	// Repeated scans must not allocate a new permanent callback per frame.
	for i := 0; i < 2200; i++ {
		for _, d := range listDisplays() {
			if d.Width <= 0 || d.Height <= 0 || !d.Connected {
				t.Fatalf("invalid display %+v", d)
			}
		}
	}
}

func TestWindowsDisplayCapture(t *testing.T) {
	if !interactiveWindowsSession() || len(listDisplays()) == 0 {
		t.Skip("requires an interactive desktop")
	}
	img, err := captureDisplay(0, 0.5)
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Empty() {
		t.Fatal("empty capture")
	}
}
