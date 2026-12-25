package files

import (
	"archive/zip"
	"bufio"
	"bytes"
	"fmt"
	"io"
	"noduno/internal/admin/platform"
	"os"
	"path"
	"path/filepath"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/storage"
	"noduno/internal/admin/ui"
	"noduno/pkg/client"
	"noduno/pkg/protocol"
)

func (f *fileBrowser) uploadFolder() {
	if f.path.Text == "" {
		dialog.ShowInformation("Choose a directory", "Open a destination directory first.", f)
		return
	}
	ui.ShowFolderOpen(func(uri fyne.ListableURI, err error) {
		if err != nil {
			dialog.ShowError(err, f)
			return
		}
		if uri == nil {
			return
		}
		destination := f.path.Text
		if platform.BrowserServer() != "" {
			f.uploadBrowserFolder(uri, destination)
			return
		}
		src := uri.Path()
		go func() {
			file, err := os.CreateTemp("", "noduno-folder-*.zip")
			if err != nil {
				fyne.Do(func() { dialog.ShowError(err, f) })
				return
			}
			bw := bufio.NewWriterSize(file, 256<<10)
			archive := zip.NewWriter(bw)
			copyBuf := make([]byte, 256<<10)
			err = filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
				if err != nil {
					return err
				}
				if !info.IsDir() && !info.Mode().IsRegular() {
					return nil
				}

				rel, err := filepath.Rel(src, path)
				if err != nil {
					return err
				}
				header, err := zip.FileInfoHeader(info)
				if err != nil {
					return err
				}
				header.Name = filepath.ToSlash(rel)
				if info.IsDir() {
					if rel == "." {
						return nil
					}
					header.Name += "/"
					_, err := archive.CreateHeader(header)
					return err
				}
				header.Method = zip.Store
				writer, err := archive.CreateHeader(header)
				if err != nil {
					return err
				}
				in, err := os.Open(path)
				if err != nil {
					return err
				}
				defer in.Close()
				_, err = io.CopyBuffer(writer, in, copyBuf)
				return err
			})
			if closeErr := archive.Close(); err == nil {
				err = closeErr
			}
			if flushErr := bw.Flush(); err == nil {
				err = flushErr
			}
			file.Close()
			if err != nil {
				os.Remove(file.Name())
				fyne.Do(func() { dialog.ShowError(err, f) })
				return
			}
			fyne.Do(func() {
				name := filepath.Base(src)
				remoteArchive := RemoteJoin(destination, ".noduno-"+protocol.NewID()+".zip")
				f.progress("Upload folder", func(progress func(int64, int64), cancel func(func()), report func(client.FileStats, int)) error {
					defer os.Remove(file.Name())
					if err := f.sendUpload(file.Name(), remoteArchive, progress, cancel, report); err != nil {
						return err
					}
					return f.extractUploadedFolder(remoteArchive, RemoteJoin(destination, name))
				})
			})
		}()
	}, f)
}

func (f *fileBrowser) extractUploadedFolder(remoteArchive, destination string) error {
	stream, err := f.transferConnection()
	if err != nil {
		return err
	}
	defer stream.Close()
	if err := stream.WriteJSON(protocol.FilesFrame{Op: "extract", Path: remoteArchive, Destination: destination}); err != nil {
		return err
	}
	var response protocol.FilesFrame
	if err := stream.ReadJSON(&response); err != nil {
		return err
	}
	if response.Error != "" {
		return fmt.Errorf("%s", response.Error)
	}
	cleanup, err := f.transferConnection()
	if err != nil {
		return err
	}
	defer cleanup.Close()
	if err := cleanup.WriteJSON(protocol.FilesFrame{Op: "delete", Paths: []string{remoteArchive}}); err != nil {
		return err
	}
	if err := cleanup.ReadJSON(&response); err != nil {
		return err
	}
	if response.Error != "" {
		return fmt.Errorf("%s", response.Error)
	}
	return nil
}

func (f *fileBrowser) uploadBrowserFolder(folder fyne.ListableURI, destination string) {
	f.progress("Upload folder", func(progress func(int64, int64), cancel func(func()), report func(client.FileStats, int)) error {
		var data bytes.Buffer
		archive := zip.NewWriter(&data)
		remaining := int64(platform.BrowserDownloadLimit)
		if err := zipBrowserFolder(archive, folder, "", &remaining); err != nil {
			return err
		}
		if err := archive.Close(); err != nil {
			return err
		}
		remoteArchive := RemoteJoin(destination, ".noduno-"+protocol.NewID()+".zip")
		err := f.sendUploadSource(func() (client.FileSource, int64, func() error, error) {
			return bytes.NewReader(data.Bytes()), int64(data.Len()), func() error { return nil }, nil
		}, remoteArchive, progress, cancel, report)
		if err != nil {
			return err
		}
		return f.extractUploadedFolder(remoteArchive, RemoteJoin(destination, folder.Name()))
	})
}

func zipBrowserFolder(archive *zip.Writer, folder fyne.ListableURI, prefix string, remaining *int64) error {
	children, err := folder.List()
	if err != nil {
		return err
	}
	for _, child := range children {
		name := path.Join(prefix, child.Name())
		isDir, err := storage.CanList(child)
		if err != nil {
			return err
		}
		if isDir {
			nested, err := storage.ListerForURI(child)
			if err != nil {
				return err
			}
			if _, err := archive.Create(name + "/"); err != nil {
				return err
			}
			if err := zipBrowserFolder(archive, nested, name, remaining); err != nil {
				return err
			}
			continue
		}
		source, size, closeSource, err := platform.OpenBrowserFile(child)
		if err != nil {
			return err
		}
		err = func() error {
			defer closeSource()
			if size > *remaining {
				return fmt.Errorf("folder exceeds the %d MiB browser limit", platform.BrowserDownloadLimit>>20)
			}
			*remaining -= size
			output, err := archive.Create(name)
			if err != nil {
				return err
			}
			_, err = io.Copy(output, source)
			return err
		}()
		if err != nil {
			return err
		}
	}
	return nil
}
