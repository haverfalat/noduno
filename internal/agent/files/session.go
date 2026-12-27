package files

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/shirou/gopsutil/v4/disk"

	"noduno/internal/agent/openurl"
	"noduno/pkg/client"
	"noduno/pkg/protocol"
)

func Serve(conn *client.Stream) {
	conn.SetReadLimit(2 << 20)
	for {
		var req protocol.FilesFrame
		if err := conn.ReadJSON(&req); err != nil {
			return
		}
		log.Printf("File operation %s path %q", req.Op, req.Path)
		if err := fileOperation(conn, req); err != nil {
			_ = conn.WriteJSON(protocol.FilesFrame{Error: err.Error(), Done: true})
		}
		switch req.Op {
		case "download", "download-zip", "upload":
			return
		}
	}
}
func sendFile(conn *client.Stream, path string, offset int64, chunk int) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		return err
	}
	if offset < 0 || offset > stat.Size() {
		return fmt.Errorf("invalid offset")
	}
	if chunk != 0 {
		if !client.ValidChunk(chunk) || !stat.Mode().IsRegular() {
			return fmt.Errorf("invalid file or chunk size")
		}
		start := protocol.FilesFrame{ChunkSize: chunk, Offset: offset, Total: stat.Size()}
		if err := conn.WriteJSON(start); err != nil {
			return err
		}
		next, stop := conn.FileReader()
		defer stop()
		_, err := conn.SendFileBody(f, start, next, nil)
		return err
	}
	if _, err = f.Seek(offset, io.SeekStart); err != nil {
		return err
	}
	buf := make([]byte, 512<<10)
	for {
		n, err := f.Read(buf)
		if n > 0 {
			if err := conn.WriteJSON(protocol.FilesFrame{Data: buf[:n], Offset: offset, Total: stat.Size()}); err != nil {
				return err
			}
			offset += int64(n)
			var ack protocol.FilesFrame
			if err := conn.ReadJSON(&ack); err != nil {
				return err
			}
			if ack.Op == "cancel" {
				return nil
			}
			if ack.Op != "ack" || ack.Offset != offset {
				return fmt.Errorf("download acknowledgement mismatch")
			}
		}
		if err == io.EOF {
			return conn.WriteJSON(protocol.FilesFrame{Done: true, Offset: offset, Total: stat.Size()})
		}
		if err != nil {
			return err
		}
	}
}
func fileOperation(conn *client.Stream, r protocol.FilesFrame) error {
	done := func() error { return conn.WriteJSON(protocol.FilesFrame{Done: true}) }
	switch r.Op {
	case "list":
		path := r.Path
		if path == "" {
			var entries []protocol.FileEntry
			seen := map[string]bool{}
			normKey := func(p string) string {
				if runtime.GOOS == "windows" {
					p = strings.TrimSpace(p)
					if len(p) == 2 && p[1] == ':' {
						p += `\`
					}
					return strings.ToUpper(filepath.Clean(p))
				}
				return filepath.Clean(p)
			}
			addEntry := func(name, p string) {
				if p == "" {
					return
				}
				if runtime.GOOS == "windows" && len(p) == 2 && p[1] == ':' {
					p += `\`
					name = p
				}
				key := normKey(p)
				if seen[key] {
					return
				}
				seen[key] = true
				entries = append(entries, protocol.FileEntry{Name: name, Path: p, Dir: true})
			}

			home, _ := os.UserHomeDir()
			if home != "" {

				if runtime.GOOS != "windows" || !strings.Contains(strings.ToLower(home), `\config\systemprofile`) {
					addEntry("Home", home)
				}
			}
			if runtime.GOOS == "windows" {
				for drive := 'A'; drive <= 'Z'; drive++ {
					root := fmt.Sprintf("%c:\\", drive)
					if _, err := os.Stat(root); err == nil {
						name := root
						if lbl := VolumeLabel(root); lbl != "" {
							name = fmt.Sprintf("%s (%s)", root, lbl)
						}
						addEntry(name, root)
					}
				}
			} else {
				addEntry("Filesystem", "/")
			}
			if volumes, err := disk.Partitions(false); err == nil {
				for _, volume := range volumes {
					mp := strings.TrimSpace(volume.Mountpoint)
					if mp == "" {
						continue
					}
					if runtime.GOOS == "windows" && len(mp) == 2 && mp[1] == ':' {
						mp += `\`
					}
					name := mp
					if lbl := VolumeLabel(mp); lbl != "" {
						name = fmt.Sprintf("%s (%s)", mp, lbl)
					}
					addEntry(name, mp)
				}
			}
			return conn.WriteJSON(protocol.FilesFrame{Entries: entries, Done: true})
		}
		if runtime.GOOS == "windows" && len(path) == 2 && path[1] == ':' {
			path += `\`
		}
		dir, err := os.Open(path)
		if err != nil {
			return err
		}
		defer dir.Close()
		for {
			infos, err := dir.Readdir(1024)
			var entries []protocol.FileEntry
			for _, i := range infos {
				entries = append(entries, protocol.FileEntry{Name: i.Name(), Path: filepath.Join(path, i.Name()), Dir: i.IsDir(), Size: i.Size(), Mode: i.Mode().String(), ModTime: i.ModTime().Unix()})
			}
			if len(entries) > 0 {
				if err := conn.WriteJSON(protocol.FilesFrame{Path: path, Entries: entries}); err != nil {
					return err
				}
			}
			if err == io.EOF {
				return done()
			}
			if err != nil {
				return err
			}
		}
	case "download":
		return sendFile(conn, r.Path, r.Offset, r.ChunkSize)
	case "upload":
		return receiveFileUpload(conn, r)
	case "write":
		if len(r.Data) > 1<<20 {
			return fmt.Errorf("editor content exceeds 1 MiB")
		}
		file, err := os.CreateTemp(filepath.Dir(r.Path), ".noduno-edit-")
		if err != nil {
			return err
		}
		defer os.Remove(file.Name())
		mode := os.FileMode(0600)
		if stat, err := os.Stat(r.Path); err == nil {
			mode = stat.Mode().Perm()
		}
		if err := file.Chmod(mode); err != nil {
			file.Close()
			return err
		}
		_, err = file.Write(r.Data)
		if err == nil {
			err = file.Sync()
		}
		closeErr := file.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		if err := os.Rename(file.Name(), r.Path); err != nil {
			return err
		}
	case "mkdir":
		if err := os.Mkdir(r.Path, 0755); err != nil {
			return err
		}
	case "open_remote":
		if err := openurl.OpenPath(r.Path); err != nil {
			return err
		}
	case "rename", "move":
		if len(r.Paths) > 0 {
			for _, p := range r.Paths {
				dst := filepath.Join(r.Destination, filepath.Base(p))
				if err := os.Rename(p, dst); err != nil {
					return err
				}
			}
		} else if err := os.Rename(r.Path, r.Destination); err != nil {
			return err
		}
	case "delete":
		for _, path := range r.Paths {
			if err := os.RemoveAll(path); err != nil {
				return err
			}
		}
	case "copy":
		if len(r.Paths) > 0 {
			for _, p := range r.Paths {
				dst := filepath.Join(r.Destination, filepath.Base(p))
				if err := CopyTree(p, dst); err != nil {
					return err
				}
			}
		} else if err := CopyTree(r.Path, r.Destination); err != nil {
			return err
		}
	case "zip", "download-zip":
		destination := r.Destination
		if r.Op == "download-zip" {
			f, err := os.CreateTemp("", "noduno-*.zip")
			if err != nil {
				return err
			}
			destination = f.Name()
			f.Close()
			os.Remove(destination)
			defer os.Remove(destination)
		}
		cancelled := false
		onProgress := func(packed, total int64, current string) {
			if cancelled {
				return
			}
			if err := conn.WriteJSON(protocol.FilesFrame{
				Op:     "progress",
				Path:   current,
				Offset: packed,
				Total:  total,
			}); err != nil {
				cancelled = true
			}
		}
		zipErr := ZipPathsWithProgress(destination, r.Paths, r.Op != "download-zip", func() bool { return cancelled }, onProgress)
		if zipErr != nil {
			if zipErr == ErrTransferCancelled {
				return nil
			}
			return zipErr
		}
		if r.Op == "download-zip" {
			return sendFile(conn, destination, 0, r.ChunkSize)
		}
	case "extract":
		if err := ExtractZip(r.Path, r.Destination); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unknown file operation")
	}
	return done()
}
