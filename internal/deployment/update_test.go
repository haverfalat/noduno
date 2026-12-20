//go:build !windows

package deployment

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"noduno/internal/client"
)

func TestVerifiedStaging(t *testing.T) {
	data := []byte("#!/bin/sh\nexit 0\n")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(data) }))
	defer server.Close()
	c := client.Client{Server: server.URL}
	sum := sha256.Sum256(data)
	release := Release{SHA256: hex.EncodeToString(sum[:]), Path: "/agent/release/darwin/arm64"}
	// Set the platform path without depending on the test host.
	release.Path = "/agent/release/" + runtime.GOOS + "/" + runtime.GOARCH
	root := t.TempDir()
	name, err := download(context.Background(), root, c, release)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, name)); err != nil {
		t.Fatal(err)
	}
	bad := release
	bad.SHA256 = hex.EncodeToString(make([]byte, 32))
	if _, err := download(context.Background(), root, c, bad); err == nil {
		t.Fatal("corrupt binary accepted")
	}
	entries, _ := os.ReadDir(root)
	if len(entries) != 1 {
		t.Fatal("staging files leaked")
	}
}

func TestInterruptedTrialAndCrashRecovery(t *testing.T) {
	root := t.TempDir()
	worker := []byte("#!/bin/sh\necho start >> starts\nexit 1\n")
	// Workers start from the service working directory in production.
	if err := os.WriteFile(filepath.Join(root, "old"), worker, 0700); err != nil {
		t.Fatal(err)
	}
	Write(filepath.Join(root, "config.json"), Config{Server: "https://127.0.0.1:1", Token: "test"})
	Write(filepath.Join(root, "state.json"), State{Active: "old", Pending: "broken"})
	ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer cancel()
	Supervise(ctx, root)
	var state State
	if err := Read(filepath.Join(root, "state.json"), &state); err != nil {
		t.Fatal(err)
	}
	if state.Active != "old" || state.Pending != "" || state.Rejected != "broken" {
		t.Fatal(state)
	}
	starts, _ := os.ReadFile(filepath.Join(root, "starts"))
	if strings.Count(string(starts), "start") < 2 {
		t.Fatal("crashing worker did not restart")
	}
	entries, _ := filepath.Glob(filepath.Join(root, ".state-*"))
	if len(entries) != 0 {
		t.Fatal("state temporary files leaked")
	}
}

func TestCrashingUpdateRollsBack(t *testing.T) {
	candidate := []byte("#!/bin/sh\nif [ \"$1\" = \"-self-test\" ]; then exit 0; fi\nexit 1\n")
	sum := sha256.Sum256(candidate)
	hash := hex.EncodeToString(sum[:])
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/agent/update/") {
			json.NewEncoder(w).Encode(Release{Version: "test", SHA256: hash, Path: "/agent/release/" + runtime.GOOS + "/" + runtime.GOARCH})
			return
		}
		if r.URL.Query().Get("sha256") != hash {
			t.Error("download did not pin hash")
		}
		w.Write(candidate)
	}))
	defer server.Close()
	original := http.DefaultTransport
	http.DefaultTransport = server.Client().Transport
	defer func() { http.DefaultTransport = original }()
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "old"), []byte("#!/bin/sh\necho start >> starts\nwhile :; do sleep 1; done\n"), 0700)
	Write(filepath.Join(root, "config.json"), Config{Server: server.URL, Token: "test"})
	Write(filepath.Join(root, "state.json"), State{Active: "old"})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { Supervise(ctx, root); close(done) }()
	defer func() {
		cancel()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Error("supervisor failed to stop")
		}
	}()
	deadline := time.After(24 * time.Second)
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-deadline:
			t.Fatal("candidate never rolled back")
		case <-tick.C:
			var state State
			if Read(filepath.Join(root, "state.json"), &state) == nil && state.Rejected == hash+extension() {
				if state.Active != "old" || state.Pending != "" {
					t.Fatal(state)
				}
				// Wait for the restored worker to start.
				time.Sleep(1200 * time.Millisecond)
				starts, _ := os.ReadFile(filepath.Join(root, "starts"))
				if strings.Count(string(starts), "start") < 2 {
					t.Fatal("old worker was not restarted")
				}
				return
			}
		}
	}
}
