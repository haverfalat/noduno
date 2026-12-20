package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/fasthttp/websocket"
	"noduno/internal/client"
	"noduno/internal/protocol"
)

func remoteConnection(t *testing.T, handler func(*client.Stream)) *client.Stream {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var upgrade websocket.Upgrader
		conn, err := upgrade.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		handler(&client.Stream{Conn: conn})
	}))
	t.Cleanup(server.Close)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	return &client.Stream{Conn: conn}
}
func TestNativeTerminal(t *testing.T) {
	input := "printf 'native-terminal-ready\\n'; exit 7\n"
	if runtime.GOOS == "windows" {
		input = "Write-Output ('native-' + 'terminal-ready'); exit 7\r"
	} else {
		t.Setenv("SHELL", "/bin/sh")
	}
	conn := remoteConnection(t, nativeTerminal)
	conn.WriteJSON(protocol.TerminalFrame{Kind: "open", Columns: 100, Rows: 30})
	conn.WriteJSON(protocol.TerminalFrame{Kind: "resize", Columns: 110, Rows: 35})
	conn.WriteJSON(protocol.TerminalFrame{Kind: "input", Data: []byte(input)})
	var output strings.Builder
	for {
		var frame protocol.TerminalFrame
		if err := conn.ReadJSON(&frame); err != nil {
			t.Fatal(err)
		}
		if frame.Error != "" {
			t.Fatal(frame.Error)
		}
		output.Write(frame.Data)
		if frame.Kind == "exit" {
			if frame.Exit != 7 || !strings.Contains(output.String(), "native-terminal-ready") {
				t.Fatal(frame, output.String())
			}
			break
		}
	}
}
func TestNativeFileTransfersAndResume(t *testing.T) {
	root := t.TempDir()
	dst := filepath.Join(root, "received")
	content := bytes.Repeat([]byte("transfer"), 100000)
	transfer := protocol.NewID()
	// Interrupt the first connection after one confirmed chunk.
	upload := func(offset int64, finish bool) {
		conn := remoteConnection(t, nativeFiles)
		conn.WriteJSON(protocol.FilesFrame{Op: "upload", Path: dst, Transfer: transfer, Total: int64(len(content)), Offset: offset})
		var response protocol.FilesFrame
		if err := conn.ReadJSON(&response); err != nil {
			t.Fatal(err)
		}
		if response.Error != "" {
			t.Fatal(response.Error)
		}
		end := len(content)
		if !finish {
			end = 64000
		}
		for int(offset) < end {
			next := min(int(offset)+64000, end)
			conn.WriteJSON(protocol.FilesFrame{Data: content[offset:next], Offset: offset})
			if err := conn.ReadJSON(&response); err != nil {
				t.Fatal(err)
			}
			if response.Error != "" {
				t.Fatal(response.Error)
			}
			offset = int64(next)
		}
		if finish {
			conn.WriteJSON(protocol.FilesFrame{Done: true, Offset: offset})
			if err := conn.ReadJSON(&response); err != nil {
				t.Fatal(err)
			}
			if response.Error != "" {
				t.Fatal(response.Error)
			}
		}
		conn.Close()
	}
	upload(0, false)
	upload(64000, true)
	conn := remoteConnection(t, nativeFiles)
	conn.WriteJSON(protocol.FilesFrame{Op: "download", Path: dst, Offset: 0})
	hash := sha256.New()
	for {
		var response protocol.FilesFrame
		if err := conn.ReadJSON(&response); err != nil {
			t.Fatal(err)
		}
		if response.Error != "" {
			t.Fatal(response.Error)
		}
		hash.Write(response.Data)
		if len(response.Data) > 0 {
			if err := conn.WriteJSON(protocol.FilesFrame{Op: "ack", Offset: response.Offset + int64(len(response.Data))}); err != nil {
				t.Fatal(err)
			}
		}
		if response.Done {
			break
		}
	}
	want := sha256.Sum256(content)
	if !bytes.Equal(hash.Sum(nil), want[:]) {
		t.Fatal("file corrupted")
	}
}
func TestArchivesRejectEscapesAndRecursiveCopy(t *testing.T) {
	root := t.TempDir()
	if err := copyTree(root, filepath.Join(root, "child")); err == nil {
		t.Fatal("recursive copy permitted")
	}
	if err := zipPaths(filepath.Join(root, "self.zip"), []string{root}); err == nil {
		t.Fatal("recursive archive permitted")
	}
	archive := filepath.Join(root, "bad.zip")
	out, _ := os.Create(archive)
	writer := zip.NewWriter(out)
	entry, _ := writer.Create("../escape")
	io.WriteString(entry, "bad")
	writer.Close()
	out.Close()
	if err := extractZip(archive, filepath.Join(root, "extracted")); err == nil {
		t.Fatal("zip escape permitted")
	}
}

func TestArchiveAndCopyRoundTrip(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	if err := os.Mkdir(source, 0755); err != nil {
		t.Fatal(err)
	}
	content := []byte("archive contents")
	if err := os.WriteFile(filepath.Join(source, "file.txt"), content, 0644); err != nil {
		t.Fatal(err)
	}
	copy := filepath.Join(root, "copy")
	if err := copyTree(source, copy); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(copy, "file.txt")); err != nil || !bytes.Equal(data, content) {
		t.Fatal("copy mismatch", err)
	}
	archive := filepath.Join(root, "archive.zip")
	if err := zipPaths(archive, []string{source}); err != nil {
		t.Fatal(err)
	}
	extracted := filepath.Join(root, "extracted")
	if err := extractZip(archive, extracted); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(extracted, "source", "file.txt")); err != nil || !bytes.Equal(data, content) {
		t.Fatal("archive mismatch", err)
	}
}

func TestScreenClipboardOptIn(t *testing.T) {
	var cfg screenConfig
	cfg.apply(protocol.ScreenFrame{Kind: "config", FPS: 12})
	if cfg.syncClipboard {
		t.Fatal("clipboard enabled by default")
	}
	cfg.apply(protocol.ScreenFrame{Kind: "config", SyncClipboard: true})
	if !cfg.syncClipboard {
		t.Fatal("clipboard did not enable")
	}
	cfg.apply(protocol.ScreenFrame{Kind: "config"})
	if cfg.syncClipboard {
		t.Fatal("clipboard did not disable")
	}
}

func TestDesktopLaunch(t *testing.T) {
	for _, tc := range []struct {
		os, token                            string
		desktop, install, worker, user, want bool
	}{
		{"windows", "group", false, false, false, false, false},
		{"windows", "group", true, false, false, false, true},
		{"windows", "group", true, true, false, false, false},
		{"windows", "group", true, false, true, false, false},
		{"windows", "group", true, false, false, true, false},
		{"windows", "", true, false, false, false, false},
		{"darwin", "group", true, false, false, false, false},
		{"linux", "group", true, false, false, false, false},
	} {
		if desktopLaunch(tc.os, tc.token, tc.desktop, tc.install, tc.worker, tc.user) != tc.want {
			t.Errorf("unexpected launch mode for %+v", tc)
		}
	}
}
