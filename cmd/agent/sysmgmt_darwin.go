//go:build darwin

package main

import (
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"noduno/internal/protocol"
)

func listServices() ([]protocol.ServiceInfo, error) {
	out, err := exec.Command("launchctl", "list").Output()
	if err != nil {
		return nil, err
	}
	var svcs []protocol.ServiceInfo
	for i, line := range strings.Split(string(out), "\n") {
		if i == 0 || strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		pidStr, exitStr, label := fields[0], fields[1], fields[2]
		status := "stopped"
		if pidStr != "-" {
			status = "running"
		} else if exitStr != "0" {
			status = "failed"
		}
		svcs = append(svcs, protocol.ServiceInfo{
			Name:        label,
			DisplayName: label,
			Status:      status,
			Startup:     "auto",
			Description: "launchd job (PID " + pidStr + ", exit " + exitStr + ")",
		})
	}
	return svcs, nil
}

func controlService(name, action string) error {
	if name == "" || strings.HasPrefix(name, "-") {
		return fmt.Errorf("invalid service name")
	}
	switch action {
	case "start":
		return exec.Command("launchctl", "start", name).Run()
	case "stop":
		return exec.Command("launchctl", "stop", name).Run()
	case "restart":
		_ = exec.Command("launchctl", "stop", name).Run()
		return exec.Command("launchctl", "start", name).Run()
	default:
		return fmt.Errorf("unsupported service action: %s", action)
	}
}

func setServiceStartup(name, startup string) error {
	if name == "" || strings.HasPrefix(name, "-") {
		return fmt.Errorf("invalid service name")
	}
	switch startup {
	case "disabled":
		return exec.Command("launchctl", "disable", "system/"+name).Run()
	case "auto", "manual":
		return exec.Command("launchctl", "enable", "system/"+name).Run()
	default:
		return fmt.Errorf("unsupported startup mode: %s", startup)
	}
}

// macOS platform configuration browser (sysctl / defaults).
func listRegistryKey(path string) (*protocol.RegistryKey, error) {
	if path == "" || path == "sysctl" {
		out, err := exec.Command("sysctl", "-a").Output()
		if err != nil {
			return nil, err
		}
		key := &protocol.RegistryKey{Path: "sysctl"}
		seenPrefix := map[string]bool{}
		for _, line := range strings.Split(string(out), "\n") {
			parts := strings.SplitN(line, ":", 2)
			if len(parts) != 2 {
				continue
			}
			k := strings.TrimSpace(parts[0])
			v := strings.TrimSpace(parts[1])
			if dot := strings.IndexByte(k, '.'); dot > 0 {
				sub := k[:dot]
				if !seenPrefix[sub] {
					seenPrefix[sub] = true
					key.Subkeys = append(key.Subkeys, sub)
				}
			}
			if len(key.Values) < 100 {
				key.Values = append(key.Values, protocol.RegistryValue{Name: k, Type: "SYSCTL", Data: v})
			}
		}
		return key, nil
	}
	prefix := strings.TrimPrefix(path, "sysctl\\")
	prefix = strings.TrimPrefix(prefix, "sysctl/")
	out, err := exec.Command("sysctl", prefix).Output()
	if err != nil {
		return nil, err
	}
	key := &protocol.RegistryKey{Path: "sysctl/" + prefix}
	for _, line := range strings.Split(string(out), "\n") {
		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			continue
		}
		key.Values = append(key.Values, protocol.RegistryValue{
			Name: strings.TrimSpace(parts[0]),
			Type: "SYSCTL",
			Data: strings.TrimSpace(parts[1]),
		})
	}
	return key, nil
}

func setRegistryValue(_, name, _, data string) error {
	return exec.Command("sysctl", "-w", name+"="+data).Run()
}
func deleteRegistryEntry(_, _ string) error { return fmt.Errorf("not supported on macOS") }
func createRegistryKey(_ string) error      { return fmt.Errorf("not supported on macOS") }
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
	// USB devices via ioreg
	if out, err := exec.Command("ioreg", "-p", "IOUSB", "-l", "-w", "0").Output(); err == nil {
		var cur protocol.USBDevice
		for _, line := range strings.Split(string(out), "\n") {
			t := strings.TrimSpace(line)
			if strings.Contains(t, "+-o ") {
				if cur.Name != "" {
					hw.USB = append(hw.USB, cur)
				}
				name := strings.TrimSpace(strings.Split(strings.Split(t, "+-o ")[1], "<")[0])
				cur = protocol.USBDevice{ID: name, Name: name}
			} else if strings.HasPrefix(t, `"USB Vendor Name"`) {
				if p := strings.SplitN(t, "=", 2); len(p) == 2 {
					cur.Vendor = strings.Trim(strings.TrimSpace(p[1]), `"`)
				}
			} else if strings.HasPrefix(t, `"USB Product Name"`) {
				if p := strings.SplitN(t, "=", 2); len(p) == 2 {
					cur.Product = strings.Trim(strings.TrimSpace(p[1]), `"`)
				}
			}
		}
		if cur.Name != "" {
			hw.USB = append(hw.USB, cur)
		}
	}
	// Battery via pmset
	if out, err := exec.Command("pmset", "-g", "batt").Output(); err == nil {
		s := string(out)
		if m := regexp.MustCompile(`(\d+)%`).FindStringSubmatch(s); len(m) == 2 {
			pct, _ := strconv.Atoi(m[1])
			hw.Battery = &protocol.BatteryInfo{
				Present:  true,
				Percent:  pct,
				Charging: strings.Contains(s, "charging") && !strings.Contains(s, "discharging"),
			}
		}
	}
	// Optical drives via drutil
	if out, err := exec.Command("drutil", "status").Output(); err == nil {
		s := string(out)
		if !strings.Contains(s, "No device") && strings.TrimSpace(s) != "" {
			status := "empty"
			if strings.Contains(s, "Type:") && !strings.Contains(s, "No Media") {
				status = "loaded"
			}
			hw.Optical = append(hw.Optical, protocol.OpticalDrive{
				ID:          "drutil-0",
				Name:        "Optical Drive",
				MediaStatus: status,
				CanEject:    true,
			})
		}
	}
	return hw
}

func opticalControl(_ string, eject bool) error {
	if eject {
		return exec.Command("drutil", "tray", "eject").Run()
	}
	return exec.Command("drutil", "tray", "close").Run()
}
