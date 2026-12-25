package platform

import (
	"bytes"
	"errors"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/storage"
	"noduno/pkg/client"
)

const BrowserDownloadLimit = 128 << 20

func OpenBrowserFile(uri fyne.URI) (client.FileSource, int64, func() error, error) {
	reader, err := storage.Reader(uri)
	if err != nil {
		return nil, 0, nil, err
	}
	file, ok := reader.(interface {
		client.FileSource
		Size() int64
	})
	if !ok {
		reader.Close()
		return nil, 0, nil, errors.New("browser file is not seekable")
	}
	return file, file.Size(), reader.Close, nil
}

func ReadBrowserFile(uri fyne.URI) ([]byte, error) {
	reader, err := storage.Reader(uri)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	var out bytes.Buffer
	_, err = out.ReadFrom(reader)
	return out.Bytes(), err
}
