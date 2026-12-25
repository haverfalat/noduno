package files

import (
	"archive/zip"
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func CopyTree(src, dst string) error {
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
func copyEntry(src, dst string) (resultErr error) {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("copying symbolic links requires an explicit destination")
	}
	if info.IsDir() {
		entries, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		if err := os.Mkdir(dst, info.Mode().Perm()); err != nil {
			return err
		}
		created, err := os.Stat(dst)
		if err != nil {
			return err
		}
		mode := created.Mode().Perm()
		if mode&0700 != 0700 {
			if err := os.Chmod(dst, mode|0700); err != nil {
				return err
			}
			defer func() {
				if restoreErr := os.Chmod(dst, mode); resultErr == nil {
					resultErr = restoreErr
				}
			}()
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
func ZipPaths(dst string, paths []string) error {
	return zipPaths(dst, paths, true)
}

func ZipPathsFast(dst string, paths []string) error {
	return zipPaths(dst, paths, false)
}

func zipPaths(dst string, paths []string, compress bool) error {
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
	bw := bufio.NewWriterSize(out, 256<<10)
	archive := zip.NewWriter(bw)
	copyBuf := make([]byte, 256<<10)
	for _, src := range paths {
		err := filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if !info.IsDir() && !info.Mode().IsRegular() {
				return nil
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
			} else if compress {
				header.Method = zip.Deflate
			} else {
				header.Method = zip.Store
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
			_, err = io.CopyBuffer(writer, f, copyBuf)
			return err
		})
		if err != nil {
			return err
		}
	}
	if err := archive.Close(); err != nil {
		return err
	}
	if err := bw.Flush(); err != nil {
		return err
	}
	if compress {
		if err := out.Sync(); err != nil {
			return err
		}
	}
	success = true
	return nil
}
func ExtractZip(src, dst string) error {
	archive, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer archive.Close()
	root, err := filepath.Abs(dst)
	if err != nil {
		return err
	}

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
