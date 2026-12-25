//go:build windows

package sysmgmt

import (
	"fmt"
	"strings"
	"time"

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"noduno/pkg/protocol"
)

func ListServices() ([]protocol.ServiceInfo, error) {
	m, err := mgr.Connect()
	if err != nil {
		return nil, err
	}
	defer m.Disconnect()

	names, err := m.ListServices()
	if err != nil {
		return nil, err
	}
	res := make([]protocol.ServiceInfo, 0, len(names))
	for _, name := range names {
		s, err := m.OpenService(name)
		if err != nil {
			continue
		}
		info := protocol.ServiceInfo{Name: name, DisplayName: name, Status: "stopped", Startup: "manual"}
		if st, err := s.Query(); err == nil && st.State == svc.Running {
			info.Status = "running"
		}
		if cfg, err := s.Config(); err == nil {
			if cfg.DisplayName != "" {
				info.DisplayName = cfg.DisplayName
			}
			switch cfg.StartType {
			case mgr.StartAutomatic:
				info.Startup = "auto"
			case mgr.StartDisabled:
				info.Startup = "disabled"
			default:
				info.Startup = "manual"
			}
		}
		_ = s.Close()
		res = append(res, info)
	}
	return res, nil
}

func ControlService(name, action string) error {
	if name == "" || strings.HasPrefix(name, "-") {
		return fmt.Errorf("invalid service name")
	}
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()

	s, err := m.OpenService(name)
	if err != nil {
		return err
	}
	defer s.Close()

	stopAndWait := func() error {
		st, err := s.Control(svc.Stop)
		if err != nil {
			return err
		}
		deadline := time.Now().Add(15 * time.Second)
		for st.State != svc.Stopped && time.Now().Before(deadline) {
			time.Sleep(250 * time.Millisecond)
			if q, err := s.Query(); err == nil {
				st = q
			} else {
				break
			}
		}
		return nil
	}

	switch action {
	case "start":
		return s.Start()
	case "stop":
		return stopAndWait()
	case "restart":
		_ = stopAndWait()
		return s.Start()
	default:
		return fmt.Errorf("unsupported action: %s", action)
	}
}

func SetServiceStartup(name, startup string) error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()

	s, err := m.OpenService(name)
	if err != nil {
		return err
	}
	defer s.Close()

	cfg, err := s.Config()
	if err != nil {
		return err
	}
	switch startup {
	case "auto":
		cfg.StartType = mgr.StartAutomatic
	case "disabled":
		cfg.StartType = mgr.StartDisabled
	default:
		cfg.StartType = mgr.StartManual
	}
	return s.UpdateConfig(cfg)
}
