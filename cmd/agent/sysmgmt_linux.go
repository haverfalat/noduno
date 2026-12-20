//go:build linux

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"noduno/internal/protocol"
)

func listServices() ([]protocol.ServiceInfo, error) {
	out, err := exec.Command("systemctl", "list-units", "--type=service", "--all", "--no-pager", "--no-legend").Output()
	if err != nil {
		return nil, err
	}
	var svcs []protocol.ServiceInfo
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		name := fields[0]
		active := fields[2]
		sub := fields[3]
		status := "stopped"
		if active == "active" {
			status = "running"
		} else if active == "failed" {
			status = "failed"
		}
		desc := ""
		if len(fields) > 4 {
			desc = strings.Join(fields[4:], " ")
		}
		svcs = append(svcs, protocol.ServiceInfo{
			Name:        name,
			DisplayName: strings.TrimSuffix(name, ".service"),
			Status:      status,
			Startup:     sub,
			Description: desc,
		})
	}
	return svcs, nil
}

func controlService(name, action string) error {
	if name == "" || strings.HasPrefix(name, "-") {
		return fmt.Errorf("invalid service name")
	}
	switch action {
	case "start", "stop", "restart":
		return exec.Command("systemctl", action, name).Run()
	default:
		return fmt.Errorf("unsupported service action: %s", action)
	}
}

func setServiceStartup(name, startup string) error {
	if name == "" || strings.HasPrefix(name, "-") {
		return fmt.Errorf("invalid service name")
	}
	switch startup {
	case "auto":
		return exec.Command("systemctl", "enable", name).Run()
	case "disabled", "manual":
		return exec.Command("systemctl", "disable", name).Run()
	default:
		return fmt.Errorf("unsupported startup mode: %s", startup)
	}
}

func listRegistryKey(path string) (*protocol.RegistryKey, error) {
	out, err := exec.Command("sysctl", "-a").Output()
	if err != nil {
		return nil, err
	}
	prefix := strings.TrimPrefix(path, "sysctl/")
	prefix = strings.TrimPrefix(prefix, "sysctl")
	key := &protocol.RegistryKey{Path: "sysctl"}
	for _, line := range strings.Split(string(out), "\n") {
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}
		k, v := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
		if prefix != "" && !strings.HasPrefix(k, prefix) {
			continue
		}
		key.Values = append(key.Values, protocol.RegistryValue{Name: k, Type: "SYSCTL", Data: v})
		if len(key.Values) >= 150 {
			break
		}
	}
	return key, nil
}

func setRegistryValue(_, name, _, data string) error {
	return exec.Command("sysctl", "-w", name+"="+data).Run()
}
func deleteRegistryEntry(_, _ string) error { return fmt.Errorf("not supported on Linux") }
func createRegistryKey(_ string) error      { return fmt.Errorf("not supported on Linux") }
func searchRegistry(_, query string) ([]string, error) {
	out, err := exec.Command("sysctl", "-a").Output()
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(query)
	var matches []string
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(strings.ToLower(line), q) {
			matches = append(matches, strings.TrimSpace(line))
			if len(matches) >= 100 {
				break
			}
		}
	}
	return matches, nil
}
func exportRegistry(path string) (string, error) {
	k, err := listRegistryKey(path)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, v := range k.Values {
		b.WriteString(v.Name + " = " + v.Data + "\n")
	}
	return b.String(), nil
}

func discoverHardware() protocol.HardwareInventory {
	var hw protocol.HardwareInventory
	if out, err := exec.Command("lsusb").Output(); err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			t := strings.TrimSpace(line)
			if t == "" {
				continue
			}
			hw.USB = append(hw.USB, protocol.USBDevice{ID: t, Name: t})
		}
	}
	if devs, _ := filepath.Glob("/dev/sr*"); len(devs) > 0 {
		for _, d := range devs {
			hw.Optical = append(hw.Optical, protocol.OpticalDrive{
				ID:          d,
				Name:        filepath.Base(d),
				MediaStatus: "unknown",
				CanEject:    true,
			})
		}
	}
	if bats, _ := filepath.Glob("/sys/class/power_supply/BAT*"); len(bats) > 0 {
		capBytes, _ := os.ReadFile(filepath.Join(bats[0], "capacity"))
		statBytes, _ := os.ReadFile(filepath.Join(bats[0], "status"))
		pct, _ := strconv.Atoi(strings.TrimSpace(string(capBytes)))
		hw.Battery = &protocol.BatteryInfo{
			Present:  true,
			Percent:  pct,
			Charging: strings.EqualFold(strings.TrimSpace(string(statBytes)), "Charging"),
		}
	}
	if zones, _ := filepath.Glob("/sys/class/thermal/thermal_zone*"); len(zones) > 0 {
		for _, z := range zones {
			tBytes, err := os.ReadFile(filepath.Join(z, "temp"))
			if err != nil {
				continue
			}
			milli, err := strconv.Atoi(strings.TrimSpace(string(tBytes)))
			if err != nil {
				continue
			}
			nBytes, _ := os.ReadFile(filepath.Join(z, "type"))
			name := strings.TrimSpace(string(nBytes))
			if name == "" {
				name = filepath.Base(z)
			}
			hw.Sensors = append(hw.Sensors, protocol.SensorReading{Name: name, TempC: float64(milli) / 1000.0})
		}
	}
	return hw
}

func opticalControl(driveID string, eject bool) error {
	if driveID == "" {
		driveID = "/dev/sr0"
	}
	if eject {
		return exec.Command("eject", driveID).Run()
	}
	return exec.Command("eject", "-t", driveID).Run()
}
