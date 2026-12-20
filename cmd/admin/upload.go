package main

import (
	"fmt"
	"noduno/internal/client"
	"os"
	"sync/atomic"
	"time"

	"noduno/internal/protocol"
)

func (f *fileBrowser) sendUpload(local, destination string, progress func(int64, int64), registerCancel func(func()), report func(client.FileStats, int)) error {
	return f.sendUploadSource(func() (client.FileSource, int64, func() error, error) {
		src, err := os.Open(local)
		if err != nil {
			return nil, 0, nil, err
		}
		stat, err := src.Stat()
		if err != nil {
			src.Close()
			return nil, 0, nil, err
		}
		return src, stat.Size(), src.Close, nil
	}, destination, progress, registerCancel, report)
}

func (f *fileBrowser) sendUploadSource(open func() (client.FileSource, int64, func() error, error), destination string, progress func(int64, int64), registerCancel func(func()), report func(client.FileStats, int)) error {
	transfer := protocol.NewID()
	var canceled atomic.Bool
	var failure error
	for attempt := 0; attempt < 3; attempt++ {
		if canceled.Load() {
			return fmt.Errorf("canceled")
		}
		if attempt > 0 {
			time.Sleep(time.Second)
		}
		failure = func() error {
			src, size, closeSource, err := open()
			if err != nil {
				return err
			}
			defer closeSource()
			stream, err := f.transferConnection()
			if err != nil {
				return err
			}
			defer stream.Close()
			registerCancel(func() { canceled.Store(true); stream.Close() })
			stats, err := stream.UploadFile(src, protocol.FilesFrame{Op: "upload", Path: destination, Total: size, Transfer: transfer, Offset: -1}, progress)
			report(stats, attempt)
			return err
		}()
		if failure == nil {
			return nil
		}
	}
	return failure
}
