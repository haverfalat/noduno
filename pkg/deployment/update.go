package deployment

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/gofrs/flock"
	"io"
	"log"
	"net/http"
	"noduno/pkg/protocol"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"noduno/pkg/client"
)

var errNoUpdate = errors.New("no update available")

type Release struct{ Version, SHA256, Path string }

func download(ctx context.Context, root string, c client.Client, r Release) (string, error) {
	if len(r.SHA256) != 64 || r.Path != "/agent/release/"+runtime.GOOS+"/"+runtime.GOARCH {
		return "", fmt.Errorf("invalid release")
	}
	if _, err := hex.DecodeString(r.SHA256); err != nil {
		return "", err
	}
	name := r.SHA256 + extension()
	dst := filepath.Join(root, name)
	if data, err := os.ReadFile(dst); err == nil {
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) == r.SHA256 {
			return name, nil
		}
		return "", fmt.Errorf("existing release corrupt")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", c.Server+r.Path+"?sha256="+r.SHA256, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	transport := http.Client{Timeout: 2 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := transport.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", fmt.Errorf("download status %d", res.StatusCode)
	}
	temp, err := os.CreateTemp(root, ".download-*"+extension())
	if err != nil {
		return "", err
	}
	defer os.Remove(temp.Name())
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(temp, hash), io.LimitReader(res.Body, 128<<20+1))
	if err == nil && (n > 128<<20 || hex.EncodeToString(hash.Sum(nil)) != r.SHA256) {
		err = fmt.Errorf("release checksum mismatch")
	}
	if err == nil {
		err = temp.Chmod(0700)
	}
	if err == nil {
		err = temp.Sync()
	}
	temp.Close()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	if err := exec.CommandContext(ctx, temp.Name(), "-self-test").Run(); err != nil {
		return "", fmt.Errorf("release probe: %w", err)
	}
	return name, os.Rename(temp.Name(), dst)
}

func Supervise(ctx context.Context, root string) {
	lock := flock.New(filepath.Join(root, "supervisor.lock"))
	locked, err := lock.TryLock()
	if err != nil || !locked {
		log.Printf("Supervisor lock unavailable: %v", err)
		return
	}
	defer lock.Unlock()
	lease := protocol.NewID()
	var state State
	if err := Read(filepath.Join(root, "state.json"), &state); err != nil {
		log.Print(err)
		return
	}
	pruneOldReleases(root, state)

	if state.Pending != "" {
		state.Rejected = state.Pending
		state.Pending = ""
		_ = Write(filepath.Join(root, "state.json"), state)
	}
	var config Config
	if err := Read(filepath.Join(root, "config.json"), &config); err != nil {
		log.Print(err)
		return
	}
	for config.Token == "" && ctx.Err() == nil {
		host, _ := os.Hostname()
		c := client.Client{Server: config.Server, Token: config.Bootstrap}
		machine := protocol.Machine{Host: host, OS: runtime.GOOS, Arch: runtime.GOARCH, CPUs: runtime.NumCPU(), UID: config.UID}
		var token string
		err := c.Do("POST", "/deploy", machine, &token)
		if err == nil {
			enrolled := config
			enrolled.Token = token
			enrolled.Bootstrap = ""
			err = Write(filepath.Join(root, "config.json"), enrolled)
			if err == nil {
				config = enrolled
				log.Print("Enrollment complete")
				break
			}
		}
		log.Printf("Enrollment retry: %v", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
	c := client.Client{Server: config.Server, Token: config.Token}
	crashes := 0
	nextCheck := time.Now().Add(15 * time.Second)
	for ctx.Err() == nil {
		candidate := state.Pending
		name := state.Active
		if candidate != "" {
			name = candidate
		}
		health := filepath.Join(root, "health-"+name)
		os.Remove(health)
		os.Remove(health + ".running")
		_ = os.WriteFile(filepath.Join(root, "supervisor.lease"), []byte(lease), 0600)
		started := time.Now()
		child := exec.CommandContext(ctx, filepath.Join(root, name), "-worker", "-lease", lease, "-config", filepath.Join(root, "config.json"), "-health", health)
		child.Dir = root
		child.Stdout = log.Writer()
		child.Stderr = log.Writer()
		if err := child.Start(); err != nil {
			log.Print(err)
			if candidate != "" {
				log.Printf("Rolling back candidate %s", candidate)
				state.Rejected = candidate
				state.Pending = ""
			}
			_ = Write(filepath.Join(root, "state.json"), state)
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
			}
			continue
		}
		exited := make(chan error, 1)
		go func() { exited <- child.Wait() }()
		tick := time.NewTicker(time.Second)
		trialEnd := time.Now().Add(60 * time.Second)
		var healthySince time.Time
		lastLeaseWrite := started
		type stagedUpdate struct {
			name string
			err  error
		}
		stagedResult := make(chan stagedUpdate, 1)
		downloading := false
		updateCtx, cancelUpdate := context.WithCancel(ctx)
		running := true
		for running {
			select {
			case <-ctx.Done():
				child.Process.Kill()
				<-exited
				tick.Stop()
				cancelUpdate()
				return
			case staged := <-stagedResult:
				downloading = false
				if staged.err != nil {
					if staged.err != errNoUpdate {
						log.Print(staged.err)
					}
					continue
				}
				log.Printf("Starting candidate %s", staged.name)
				state.Pending = staged.name
				if err := Write(filepath.Join(root, "state.json"), state); err != nil {
					state.Pending = ""
					log.Print(err)
					continue
				}
				child.Process.Kill()
				<-exited
				running = false
			case err := <-exited:
				log.Printf("worker exited: %v", err)
				if time.Since(started) < 60*time.Second {
					crashes++
				} else {
					crashes = 0
				}
				if crashes >= 3 && candidate == "" && state.Previous != "" {
					restored := state
					restored.Rejected = state.Active
					restored.Active = state.Previous
					restored.Previous = ""
					if err := Write(filepath.Join(root, "state.json"), restored); err != nil {
						log.Print(err)
					} else {
						state = restored
						crashes = 0
					}
				}
				if candidate != "" {
					log.Printf("Rolling back candidate %s", candidate)
					state.Rejected = candidate
					state.Pending = ""
					_ = Write(filepath.Join(root, "state.json"), state)
				}
				running = false
			case now := <-tick.C:
				if now.Sub(lastLeaseWrite) >= 5*time.Second {
					_ = os.WriteFile(filepath.Join(root, "supervisor.lease"), []byte(lease), 0600)
					lastLeaseWrite = now
				}
				if stat, err := os.Stat(health + ".running"); err == nil && now.Sub(stat.ModTime()) > 30*time.Second {
					log.Print("Worker stopped making progress; restarting")
					child.Process.Kill()
					continue
				}
				if candidate != "" {
					stat, err := os.Stat(health)
					if err == nil && now.Sub(stat.ModTime()) < 10*time.Second {
						if healthySince.IsZero() {
							healthySince = now
						}
						if now.Sub(healthySince) >= 10*time.Second {
							committed := state
							committed.Previous = state.Active
							committed.Active = candidate
							committed.Pending = ""
							if err := Write(filepath.Join(root, "state.json"), committed); err != nil {
								log.Print(err)
							} else {
								log.Printf("Committed healthy release %s", candidate)
								state = committed
								candidate = ""
								pruneOldReleases(root, state)
							}
						}
					} else {
						healthySince = time.Time{}
					}
					if candidate != "" && now.After(trialEnd) {
						child.Process.Kill()
						<-exited
						log.Printf("Rolling back candidate %s", candidate)
						state.Rejected = candidate
						state.Pending = ""
						_ = Write(filepath.Join(root, "state.json"), state)
						running = false
					}
				} else if !downloading && now.After(nextCheck) {
					nextCheck = now.Add(60 * time.Second)
					downloading = true
					active, rejected := state.Active, state.Rejected
					go func() {
						var release Release
						if err := c.Do("GET", "/agent/update/"+runtime.GOOS+"/"+runtime.GOARCH, nil, &release); err != nil {
							stagedResult <- stagedUpdate{err: err}
							return
						}
						name := release.SHA256 + extension()
						if release.SHA256 == "" || name == active || name == rejected {
							stagedResult <- stagedUpdate{err: errNoUpdate}
							return
						}
						name, err := download(updateCtx, root, c, release)
						stagedResult <- stagedUpdate{name: name, err: err}
					}()
				}
			}
		}
		tick.Stop()
		cancelUpdate()
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}
