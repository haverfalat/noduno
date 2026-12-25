package hardware

import (
	"context"
	"encoding/json"
	"os/exec"
	"strings"
	"time"

	"golang.org/x/sys/unix"
	"noduno/pkg/protocol"
)

func macInfo(program string, args ...string) []byte {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	output, _ := exec.CommandContext(ctx, program, args...).Output()
	return output
}

func PopulateReport(r *protocol.Report) {
	r.Model, _ = unix.Sysctl("hw.model")
	if version := strings.TrimSpace(string(macInfo("/usr/bin/sw_vers", "-productVersion"))); version != "" {
		r.System = "macOS " + version
	}
	var profile struct {
		Cards []struct {
			Model    string `json:"sppci_model"`
			Cores    string `json:"sppci_cores"`
			Displays []struct {
				Name       string `json:"_name"`
				Resolution string `json:"_spdisplays_pixels"`
			} `json:"spdisplays_ndrvs"`
		} `json:"SPDisplaysDataType"`
	}
	if json.Unmarshal(macInfo("/usr/sbin/system_profiler", "SPDisplaysDataType", "-json"), &profile) != nil {
		return
	}
	for _, card := range profile.Cards {
		name := card.Model
		if card.Cores != "" {
			name += " · " + card.Cores + " GPU cores"
		}
		r.Graphics = append(r.Graphics, name)
		for _, display := range card.Displays {
			r.Displays = append(r.Displays, strings.TrimSpace(display.Name+" "+display.Resolution))
		}
	}
}

func PortNames() map[string]string {
	names := map[string]string{}
	var port string
	for _, line := range strings.Split(string(macInfo("/usr/sbin/networksetup", "-listallhardwareports")), "\n") {
		if value, ok := strings.CutPrefix(line, "Hardware Port: "); ok {
			port = value
		}
		if device, ok := strings.CutPrefix(line, "Device: "); ok {
			names[device] = port
		}
	}
	return names
}
