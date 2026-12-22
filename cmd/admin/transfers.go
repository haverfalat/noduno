package main

import (
	"bytes"
	"errors"
	"fmt"
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
	"noduno/internal/client"
	"noduno/internal/protocol"
	"os"
	"sync"
	"sync/atomic"
	"time"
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
			label := fmt.Sprintf("%s / %s, %s/s", transferSize(done), transferSize(total), transferSize(int64(rate)))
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
				return transferSize(int64(float64(stats.Bytes)/t.Seconds())) + "/s"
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
func (f *fileBrowser) transferConnection() (*client.Stream, error) {
	stream, err := f.dashboard.api.OpenSession(f.device, "files")
	if err != nil {
		return nil, err
	}
	unregister := f.scope.add(func() { stream.Close() })
	stream.AfterClose(unregister)
	return stream, nil
}
func (f *fileBrowser) openRemote() {
	f.single(func(src string) {
		f.operation(protocol.FilesFrame{Op: "open_remote", Path: src})
	})
}

func (f *fileBrowser) openSelected() {
	f.single(func(src string) {
		for _, e := range f.entries {
			if e.Path == src {
				if e.Dir {
					f.path.SetText(e.Path)
					f.refresh()
					return
				}
				if browserServer() != "" {
					dialog.ShowInformation("Open file", "Direct local open is available in the desktop Admin app. Use Download or Edit in the browser.", f)
					return
				}
				name := e.Name
				if name == "" {
					s := src
					for i := len(s) - 1; i >= 0; i-- {
						if s[i] == '/' || s[i] == '\\' {
							s = s[i+1:]
							break
						}
					}
					name = s
				}
				f.progress("Open "+name, func(progress func(int64, int64), cancel func(func()), report func(client.FileStats, int)) error {
					dir, err := os.MkdirTemp("", "noduno-open-*")
					if err != nil {
						return err
					}
					dstPath := dir + string(os.PathSeparator) + sanitizeRecordingName(name)
					outFile, err := os.OpenFile(dstPath, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0600)
					if err != nil {
						return err
					}
					stream, err := f.transferConnection()
					if err != nil {
						_ = outFile.Close()
						return err
					}
					defer stream.Close()
					cancel(func() { stream.Close() })
					stats, err := stream.DownloadFile(outFile, protocol.FilesFrame{Op: "download", Path: src}, progress)
					_ = outFile.Close()
					report(stats, 0)
					if err != nil {
						return err
					}
					openLocalPath(dstPath)
					return nil
				})
				return
			}
		}
	})
}

func (f *fileBrowser) download() {
	paths := f.selection()
	if len(paths) == 0 {
		return
	}
	zipped := len(paths) > 1
	for _, e := range f.entries {
		if f.list.selection.keys[e.Path] && e.Dir {
			zipped = true
		}
	}
	save := dialog.NewFileSave(func(dst fyne.URIWriteCloser, err error) {
		if err != nil {
			dialog.ShowError(err, f)
			return
		}
		if dst == nil {
			return
		}
		if browserServer() != "" {
			f.progress("Download", func(progress func(int64, int64), cancel func(func()), report func(client.FileStats, int)) error {
				stream, err := f.transferConnection()
				if err != nil {
					return err
				}
				defer stream.Close()
				cancel(func() { stream.Close() })
				request := protocol.FilesFrame{Op: "download", Path: paths[0]}
				if zipped {
					request = protocol.FilesFrame{Op: "download-zip", Paths: paths}
				}
				var verified bytes.Buffer
				stats, err := stream.DownloadTo(&verified, request, browserDownloadLimit, progress)
				report(stats, 0)
				if err != nil {
					return err
				}
				if _, err := verified.WriteTo(dst); err != nil {
					return err
				}
				return dst.Close()
			})
			return
		}
		var written int64
		dstPath := dst.URI().Path()
		_ = dst.Close()
		f.progress("Download", func(progress func(int64, int64), cancel func(func()), report func(client.FileStats, int)) error {
			outFile, err := os.OpenFile(dstPath, os.O_CREATE|os.O_RDWR, 0644)
			if err != nil {
				return err
			}
			defer outFile.Close()
			var canceled atomic.Bool
			var lastErr error
			for attempt := 0; attempt < 3; attempt++ {
				if attempt > 0 {
					time.Sleep(time.Second)
				}
				if canceled.Load() {
					return fmt.Errorf("canceled")
				}
				if zipped {
					written = 0
				}
				if err := outFile.Truncate(written); err != nil {
					return err
				}
				stream, err := f.transferConnection()
				if err != nil {
					lastErr = err
					continue
				}
				cancel(func() { canceled.Store(true); stream.Close() })
				request := protocol.FilesFrame{Op: "download", Path: paths[0], Offset: written}
				if zipped {
					request = protocol.FilesFrame{Op: "download-zip", Paths: paths}
				}
				stats, err := stream.DownloadFile(outFile, request, func(done, total int64) { written = done; progress(done, total) })
				stream.Close()
				report(stats, attempt)
				if err == nil {
					return nil
				}
				if errors.Is(err, client.ErrIntegrity) {
					written = 0
					if err := outFile.Truncate(0); err != nil {
						return err
					}
				}
				lastErr = err
			}
			return lastErr
		})
	}, f)
	if zipped {
		if len(paths) == 1 {
			save.SetFileName(remoteBaseName(paths[0]) + ".zip")
		} else {
			save.SetFileName("selection.zip")
		}
	} else if len(paths) > 0 {
		save.SetFileName(remoteBaseName(paths[0]))
	}
	save.Show()
}
func (f *fileBrowser) upload() {
	if f.path.Text == "" {
		dialog.ShowInformation("Choose a directory", "Open a destination directory first.", f)
		return
	}
	dialog.ShowFileOpen(func(src fyne.URIReadCloser, err error) {
		if err != nil {
			dialog.ShowError(err, f)
			return
		}
		if src == nil {
			return
		}
		uri := src.URI()
		if browserServer() == "" {
			_, err = os.Stat(uri.Path())
		}
		if err != nil {
			src.Close()
			dialog.ShowError(err, f)
			return
		}
		destination := remoteJoin(f.path.Text, src.URI().Name())
		dialog.ShowConfirm("Upload", "Write "+destination+"? An existing file will be replaced.", func(ok bool) {
			if !ok {
				src.Close()
				return
			}
			f.progress("Upload", func(progress func(int64, int64), cancel func(func()), report func(client.FileStats, int)) error {
				src.Close()
				if browserServer() != "" {
					return f.sendUploadSource(func() (client.FileSource, int64, func() error, error) {
						return openBrowserFile(uri)
					}, destination, progress, cancel, report)
				}
				return f.sendUpload(uri.Path(), destination, progress, cancel, report)
			})
		}, f)
	}, f)
}
