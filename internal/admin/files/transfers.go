package files

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"sync/atomic"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"

	"noduno/internal/admin/media"
	"noduno/internal/admin/platform"
	"noduno/pkg/client"
	"noduno/pkg/protocol"
)

func (f *fileBrowser) transferConnection() (*client.Stream, error) {
	stream, err := f.env.API.OpenSession(f.device, "files")
	if err != nil {
		return nil, err
	}
	unregister := f.scope.Add(func() { stream.Close() })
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
				if platform.BrowserServer() != "" {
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
					dstPath := dir + string(os.PathSeparator) + media.SanitizeRecordingName(name)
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
					platform.OpenLocalPath(dstPath)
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
		if f.list.Selection.Keys[e.Path] && e.Dir {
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
		if platform.BrowserServer() != "" {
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
				stats, err := stream.DownloadTo(&verified, request, platform.BrowserDownloadLimit, progress)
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
				stats, err := stream.DownloadFile(outFile, request, progress)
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
				} else {
					st, statErr := outFile.Stat()
					if statErr != nil {
						return errors.Join(err, statErr)
					}
					written = st.Size()
				}
				lastErr = err
			}
			return lastErr
		})
	}, f)
	if zipped {
		if len(paths) == 1 {
			save.SetFileName(RemoteBaseName(paths[0]) + ".zip")
		} else {
			save.SetFileName("selection.zip")
		}
	} else if len(paths) > 0 {
		save.SetFileName(RemoteBaseName(paths[0]))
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
		if platform.BrowserServer() == "" {
			_, err = os.Stat(uri.Path())
		}
		if err != nil {
			src.Close()
			dialog.ShowError(err, f)
			return
		}
		destination := RemoteJoin(f.path.Text, src.URI().Name())
		dialog.ShowConfirm("Upload", "Write "+destination+"? An existing file will be replaced.", func(ok bool) {
			if !ok {
				src.Close()
				return
			}
			f.progress("Upload", func(progress func(int64, int64), cancel func(func()), report func(client.FileStats, int)) error {
				src.Close()
				if platform.BrowserServer() != "" {
					return f.sendUploadSource(func() (client.FileSource, int64, func() error, error) {
						return platform.OpenBrowserFile(uri)
					}, destination, progress, cancel, report)
				}
				return f.sendUpload(uri.Path(), destination, progress, cancel, report)
			})
		}, f)
	}, f)
}
