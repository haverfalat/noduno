package deployment

import (
	"context"
	"fmt"
	"github.com/gofrs/flock"
	"gopkg.in/natefinch/lumberjack.v2"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"

	"github.com/kardianos/service"
)

type program struct {
	root   string
	cancel context.CancelFunc
	done   chan struct{}
}

func (p *program) Start(service.Service) error {
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	p.done = make(chan struct{})
	go func() {
		defer close(p.done)
		Supervise(ctx, p.root)
		if ctx.Err() == nil {
			os.Exit(1)
		}
	}()
	return nil
}
func (p *program) Stop(service.Service) error { p.cancel(); <-p.done; return nil }
func UserRoot() string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		switch runtime.GOOS {
		case "darwin":
			return filepath.Join(home, "Library", "Application Support", "Noduno")
		case "windows":
			return filepath.Join(home, "AppData", "Local", "Noduno")
		default:
			return filepath.Join(home, ".local", "share", "noduno")
		}
	}
	return Root()
}

func serviceName(instanceID string) string {
	if instanceID == "" {
		return "io.noduno.agent"
	}
	return "io.noduno.agent." + instanceID
}

func nativeWithMode(root, instanceID, serverLabel string, userMode bool) (service.Service, error) {
	args := []string{"-service"}
	opts := service.KeyValue{
		"RunAtLoad": true, "KeepAlive": true, "Restart": "always",
		"OnFailure": "restart", "OnFailureDelayDuration": "5s", "OnFailureResetPeriod": 86400,
	}
	if instanceID != "" {
		args = append(args, "-instance", instanceID)
	}
	if userMode {
		args = append(args, "-user")
		opts["UserService"] = true
	}
	display := "Noduno Agent"
	if serverLabel != "" {
		display = "Noduno Agent (" + serverLabel + ")"
	}
	return service.New(&program{root: root}, &service.Config{
		Name: serviceName(instanceID), DisplayName: display, Description: "School device management agent",
		Executable: supervisorExecutable(root, userMode), Arguments: args,
		WorkingDirectory: root, Option: opts,
	})
}
func extension() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}
func Run() error {
	return RunWithMode(false)
}
func RunWithMode(userMode bool) error {
	return RunWithInstance("", userMode)
}
func RunWithInstance(instanceID string, userMode bool) error {
	root := InstanceRoot(instanceID, userMode)
	log.SetOutput(&lumberjack.Logger{Filename: filepath.Join(root, "agent.log"), MaxSize: 2, MaxBackups: 1, MaxAge: 7, Compress: true})
	log.SetFlags(log.LstdFlags | log.LUTC)

	var cfg Config
	_ = Read(filepath.Join(root, "config.json"), &cfg)
	s, err := nativeWithMode(root, instanceID, ServerHostLabel(cfg.Server), userMode)
	if err != nil {
		return err
	}
	return s.Run()
}
func Install(config Config) error {
	return InstallWithMode(config, false)
}
func InstallWithMode(config Config, userMode bool) error {
	instanceID, root := ResolveInstance(config.Server, userMode)
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	lockPath := filepath.Join(root, "install.lock")
	lock := flock.New(lockPath)
	locked, err := lock.TryLock()
	if err != nil {
		return err
	}
	if !locked {
		return fmt.Errorf("installation already running")
	}
	defer func() {
		_ = lock.Unlock()
		_ = os.Remove(lockPath)
	}()
	if _, err := os.Stat(filepath.Join(root, "config.json")); err == nil {
		return fmt.Errorf("already installed; use the update mechanism")
	}
	if err := restrict(root); err != nil {
		return err
	}
	var installed bool
	defer func() {
		if !installed {
			for _, name := range []string{"supervisor" + extension(), "initial" + extension(), "config.json", "state.json"} {
				os.Remove(filepath.Join(root, name))
			}
		}
	}()
	src, err := os.Executable()
	if err != nil {
		return err
	}
	if err := prepareBundle(root, src, userMode); err != nil {
		return err
	}
	if err := Copy(src, filepath.Join(root, "initial"+extension())); err != nil {
		return err
	}
	if err := Write(filepath.Join(root, "config.json"), config); err != nil {
		return err
	}
	if err := Write(filepath.Join(root, "state.json"), State{Active: "initial" + extension()}); err != nil {
		return err
	}
	s, err := nativeWithMode(root, instanceID, ServerHostLabel(config.Server), userMode)
	if err != nil {
		return err
	}
	if err = s.Install(); err != nil {
		return err
	}
	if err = s.Start(); err != nil {
		_ = s.Uninstall()
		return err
	}
	installed = true
	return nil
}
func Copy(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Sync()
	}
	closeErr := out.Close()
	if err != nil {
		return err
	}
	return closeErr
}
