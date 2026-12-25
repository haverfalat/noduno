package hardware

import (
	"noduno/pkg/protocol"
	"os"
	"path/filepath"
	"strings"
)

func sysValue(path string) string {
	data, _ := os.ReadFile(path)
	return strings.TrimSpace(string(data))
}

func PopulateReport(r *protocol.Report) {
	r.Model = strings.TrimSpace(sysValue("/sys/class/dmi/id/sys_vendor") + " " + sysValue("/sys/class/dmi/id/product_name"))
	cards, _ := filepath.Glob("/sys/class/drm/card[0-9]*/device/driver")
	for _, path := range cards {
		if driver, err := os.Readlink(path); err == nil {
			r.Graphics = append(r.Graphics, filepath.Base(driver))
		}
	}
	connectors, _ := filepath.Glob("/sys/class/drm/card*-*/status")
	for _, path := range connectors {
		if sysValue(path) != "connected" {
			continue
		}
		dir := filepath.Dir(path)
		modes := strings.Fields(sysValue(filepath.Join(dir, "modes")))
		label := filepath.Base(dir)
		if len(modes) > 0 {
			label += " · preferred " + modes[0]
		}
		r.Displays = append(r.Displays, label)
	}
}

func PortNames() map[string]string {
	result := map[string]string{}
	interfaces, _ := filepath.Glob("/sys/class/net/*")
	for _, dir := range interfaces {
		if driver, err := os.Readlink(filepath.Join(dir, "device/driver")); err == nil {
			kind := "Ethernet"
			if _, err := os.Stat(filepath.Join(dir, "wireless")); err == nil {
				kind = "Wi-Fi"
			}
			result[filepath.Base(dir)] = kind + " · " + filepath.Base(driver)
		}
	}
	return result
}
