package files

import (
	"fmt"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"

	"noduno/pkg/client"
)

func (f *fileBrowser) progress(title string, work func(func(int64, int64), func(func()), func(client.FileStats, int)) error) {
	window := fyne.CurrentApp().NewWindow(title + ", Noduno")
	bar := widget.NewProgressBar()
	text := widget.NewLabel("Connecting…")
	var cancel func()
	canceled := false
	var gate sync.Mutex
	paused := false
	wake := make(chan struct{})
	pause := widget.NewButton("Pause", nil)
	pause.OnTapped = func() {
		gate.Lock()
		paused = !paused
		if !paused {
			close(wake)
			wake = make(chan struct{})
		}
		gate.Unlock()
		if paused {
			pause.SetText("Resume")
		} else {
			pause.SetText("Pause")
		}
	}
	var retry *widget.Button
	var button *widget.Button
	var run func()
	stop := func() {
		canceled = true
		gate.Lock()
		if paused {
			paused = false
			close(wake)
			wake = make(chan struct{})
		}
		gate.Unlock()
		if cancel != nil {
			cancel()
		}
	}
	retry = widget.NewButton("Retry", func() {
		canceled = false
		retry.Disable()
		pause.Enable()
		button.SetText("Cancel")
		button.OnTapped = stop
		text.SetText("Retrying…")
		go run()
	})
	retry.Disable()
	button = widget.NewButton("Cancel", stop)
	window.SetOnClosed(stop)
	window.SetContent(container.NewPadded(container.NewVBox(text, bar, container.NewHBox(layout.NewSpacer(), retry, pause, button))))
	window.Resize(fyne.NewSize(500, 155))
	window.Show()
	run = func() {
		started := time.Now()
		last := time.Time{}
		var summary string
		err := work(func(done, total int64) {
			for {
				gate.Lock()
				waiting := paused
				ready := wake
				gate.Unlock()
				if !waiting {
					break
				}
				<-ready
			}
			now := time.Now()
			if now.Sub(last) < 100*time.Millisecond && done != total {
				return
			}
			last = now
			rate := float64(done) / max(time.Since(started).Seconds(), .001)
			label := fmt.Sprintf("%s / %s, %s/s", TransferSize(done), TransferSize(total), TransferSize(int64(rate)))
			if total > done && rate > 0 {
				label += fmt.Sprintf(", %ds remaining", int(float64(total-done)/rate))
			}
			fyne.Do(func() {
				text.SetText(label)
				if total > 0 {
					bar.SetValue(float64(done) / float64(total))
				}
			})
		}, func(close func()) {
			fyne.Do(func() {
				cancel = close
				if canceled {
					close()
				}
			})
		}, func(stats client.FileStats, retries int) {
			speed := func(t time.Duration) string {
				if t <= 0 {
					return "Unavailable"
				}
				return TransferSize(int64(float64(stats.Bytes)/t.Seconds())) + "/s"
			}
			verify := "legacy"
			if stats.Verified {
				verify = "SHA-256 verified"
			}
			routePart := ""
			if stats.Route != "" {
				routePart = stats.Route + ", "
			}
			summary = fmt.Sprintf("%s%s, %d retries, %s\nRead %s, transfer %s, write %s", routePart, time.Since(started).Round(time.Millisecond), retries, verify, speed(stats.Read), speed(stats.Elapsed), speed(stats.Write))
		})
		fyne.Do(func() {
			pause.Disable()
			button.SetText("Close")
			button.OnTapped = window.Close
			if canceled {
				text.SetText("Canceled")
			} else if err != nil {
				text.SetText("Failed: " + err.Error())
				retry.Enable()
			} else {
				text.SetText("Completed, " + summary)
				bar.SetValue(1)
				f.refresh()
			}
		})
	}
	go run()
}
