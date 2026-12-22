package main

import (
	"archive/zip"
	"fmt"
	"github.com/shirou/gopsutil/v4/disk"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"noduno/internal/client"
	"noduno/internal/protocol"
)

func nativeFiles(conn *client.Stream) {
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
	buf := make([]byte, 64<<10)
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
				// Skip Windows SYSTEM service pseudo-home (systemprofile).
				if runtime.GOOS != "windows" || !strings.Contains(strings.ToLower(home), `\config\systemprofile`) {
					addEntry("Home", home)
				}
			}
			if runtime.GOOS == "windows" {
				for drive := 'A'; drive <= 'Z'; drive++ {
					root := fmt.Sprintf("%c:\\", drive)
					if _, err := os.Stat(root); err == nil {
						addEntry(root, root)
					}
				}
			} else {
				addEntry("Filesystem", "/")
			}
			if volumes, err := disk.Partitions(false); err == nil {
				for _, volume := range volumes {
					mp := strings.TrimSpace(volume.Mountpoint)
					if runtime.GOOS == "windows" && len(mp) == 2 && mp[1] == ':' {
						mp += `\`
					}
					addEntry(mp, mp)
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
		// Each upload owns a unique staging file and commits only on explicit finish.
		if len(r.Transfer) != 32 || strings.ContainsAny(r.Transfer, "/\\.") {
			return fmt.Errorf("invalid transfer identity")
		}
		path := r.Path + ".noduno-" + r.Transfer
		f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
		if err != nil {
			return err
		}
		defer f.Close()
		stat, err := f.Stat()
		if err != nil {
			return err
		}
		if r.Offset == -1 {
			r.Offset = stat.Size()
		}
		if r.Offset != stat.Size() {
			return fmt.Errorf("resume offset differs from staged size %d", stat.Size())
		}
		if r.ChunkSize != 0 {
			if !client.ValidChunk(r.ChunkSize) || r.Offset < 0 || r.Offset > r.Total {
				return fmt.Errorf("invalid upload parameters")
			}
			start := protocol.FilesFrame{ChunkSize: r.ChunkSize, Offset: r.Offset, Total: r.Total}
			if err := conn.WriteJSON(start); err != nil {
				return err
			}
			next, stop := conn.FileReader()
			defer stop()
			stats, err := conn.ReceiveFileBody(f, start, next, nil)
			if err != nil {
				return err
			}
			if err = f.Close(); err != nil {
				return err
			}
			if err = os.Rename(path, r.Path); err != nil {
				return err
			}
			return conn.WriteJSON(protocol.FilesFrame{Done: true, WriteUS: stats.Write.Microseconds()})
		}
		if _, err = f.Seek(r.Offset, io.SeekStart); err != nil {
			return err
		}
		offset := r.Offset
		if err := conn.WriteJSON(protocol.FilesFrame{Offset: offset}); err != nil {
			return err
		}
		for {
			var chunk protocol.FilesFrame
			if err := conn.ReadJSON(&chunk); err != nil {
				return err
			}
			if chunk.Op == "cancel" {
				f.Close()
				return os.Remove(path)
			}
			if chunk.Offset != offset {
				return fmt.Errorf("chunk out of order")
			}
			if chunk.Done {
				if offset != r.Total {
					return fmt.Errorf("upload incomplete")
				}
				if err := f.Sync(); err != nil {
					return err
				}
				f.Close()
				if err := os.Rename(path, r.Path); err != nil {
					return err
				}
				return done()
			}
			if offset+int64(len(chunk.Data)) > r.Total {
				return fmt.Errorf("upload exceeds declared size")
			}
			n, err := f.Write(chunk.Data)
			if err != nil {
				return err
			}
			offset += int64(n)
			if err := conn.WriteJSON(protocol.FilesFrame{Offset: offset, Total: r.Total}); err != nil {
				return err
			}
		}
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
		if err := openRemotePath(r.Path); err != nil {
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
				if err := copyTree(p, dst); err != nil {
					return err
				}
			}
		} else if err := copyTree(r.Path, r.Destination); err != nil {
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
		if err := zipPaths(destination, r.Paths); err != nil {
			return err
		}
		if r.Op == "download-zip" {
			return sendFile(conn, destination, 0, r.ChunkSize)
		}
	case "extract":
		if err := extractZip(r.Path, r.Destination); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unknown file operation")
	}
	return done()
}
func copyTree(src, dst string) error {
	source, err := filepath.Abs(src)
	if err != nil {
		return err
	}
	target, err := filepath.Abs(dst)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(source, target)
	if err == nil && (rel == "." || (!strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && rel != "..")) {
		return fmt.Errorf("destination is inside source")
	}
	return copyEntry(source, target)
}
func copyEntry(src, dst string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("copying symbolic links requires an explicit destination")
	}
	if info.IsDir() {
		if err := os.Mkdir(dst, info.Mode().Perm()); err != nil {
			return err
		}
		entries, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if err := copyEntry(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())); err != nil {
				return err
			}
		}
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, info.Mode().Perm())
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	closeErr := out.Close()
	if err != nil {
		return err
	}
	return closeErr
}
func zipPaths(dst string, paths []string) error {
	target, err := filepath.Abs(dst)
	if err != nil {
		return err
	}
	for _, src := range paths {
		source, err := filepath.Abs(src)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(source, target)
		if err == nil && (rel == "." || (!strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && rel != "..")) {
			return fmt.Errorf("archive destination is inside its source")
		}
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	success := false
	defer func() {
		out.Close()
		if !success {
			os.Remove(dst)
		}
	}()
	archive := zip.NewWriter(out)
	for _, src := range paths {
		err := filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("archive contains symbolic link")
			}
			header, err := zip.FileInfoHeader(info)
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(filepath.Dir(src), path)
			if err != nil {
				return err
			}
			header.Name = filepath.ToSlash(rel)
			if info.IsDir() {
				header.Name += "/"
			} else {
				header.Method = zip.Deflate
			}
			writer, err := archive.CreateHeader(header)
			if err != nil || info.IsDir() {
				return err
			}
			f, err := os.Open(path)
			if err != nil {
				return err
			}
			defer f.Close()
			_, err = io.Copy(writer, f)
			return err
		})
		if err != nil {
			return err
		}
	}
	if err := archive.Close(); err != nil {
		return err
	}
	if err := out.Sync(); err != nil {
		return err
	}
	success = true
	return nil
}
func extractZip(src, dst string) error {
	archive, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer archive.Close()
	root, err := filepath.Abs(dst)
	if err != nil {
		return err
	}
	// A new extraction root prevents existing symlinks from redirecting writes.
	if _, err := os.Lstat(root); !os.IsNotExist(err) {
		return fmt.Errorf("extraction destination already exists")
	}
	stage, err := os.MkdirTemp(filepath.Dir(root), ".noduno-extract-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	destination := root
	root = stage
	for _, item := range archive.File {
		path := filepath.Join(root, filepath.FromSlash(item.Name))
		rel, err := filepath.Rel(root, path)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || item.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("unsafe archive entry")
		}
		if item.FileInfo().IsDir() {
			if err := os.MkdirAll(path, 0755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return err
		}
		in, err := item.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, item.Mode().Perm())
		if err != nil {
			in.Close()
			return err
		}
		_, err = io.Copy(out, in)
		in.Close()
		closeErr := out.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return os.Rename(stage, destination)
}
