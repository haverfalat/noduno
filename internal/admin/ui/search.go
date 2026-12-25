package ui

import (
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"
)

func Matches(query string, values ...string) bool {
	return strings.Contains(strings.ToLower(strings.Join(values, " ")), strings.ToLower(strings.TrimSpace(query)))
}

func NewSearch(placeholder string, changed func(string)) *widget.Entry {
	entry := widget.NewEntry()
	entry.SetPlaceHolder(placeholder)
	if changed == nil {
		return entry
	}
	var mu sync.Mutex
	var timer *time.Timer
	entry.OnChanged = func(text string) {

		if a := fyne.CurrentApp(); a == nil || a.UniqueID() != "io.noduno.admin" {
			changed(text)
			return
		}
		mu.Lock()
		if timer != nil {
			timer.Stop()
		}
		if text == "" {
			mu.Unlock()
			changed("")
			return
		}
		t := text
		timer = time.AfterFunc(110*time.Millisecond, func() {
			fyne.Do(func() { changed(t) })
		})
		mu.Unlock()
	}
	return entry
}
