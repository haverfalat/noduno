package main

import (
	"testing"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
)

func TestBgTaskManagerLifecycle(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()

	m := newBgTaskManager()
	if m.View().Visible() {
		t.Fatal("empty bgTaskManager should start hidden")
	}

	m.Upsert(bgTask{
		ID:       "media:1",
		Icon:     theme.MediaPlayIcon(),
		Label:    "Media (PC-1): clip.mp4",
		Progress: 0.4,
	})
	if !m.View().Visible() {
		t.Fatal("bgTaskManager should be visible after Upsert")
	}
	if len(m.rows) != 1 {
		t.Fatalf("expected 1 row, got %d", len(m.rows))
	}

	m.Upsert(bgTask{
		ID:       "broadcast:audio",
		Icon:     theme.VolumeUpIcon(),
		Label:    "Broadcast Audio (3 / 3 devices)",
		Progress: 0.7,
	})
	if len(m.rows) != 2 {
		t.Fatalf("expected 2 rows, got %d", len(m.rows))
	}

	m.Remove("media:1")
	if len(m.rows) != 1 {
		t.Fatalf("expected 1 row after Remove, got %d", len(m.rows))
	}

	m.Clear()
	if m.View().Visible() {
		t.Fatal("bgTaskManager should hide when empty")
	}
}
