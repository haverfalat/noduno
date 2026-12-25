//go:build darwin

package collector

import (
	"os"
	"os/exec"
	"strings"
)

func detectPlatformVM(add func(sig, vendor string, strong bool)) {
	if out, err := exec.Command("sysctl", "-n", "kern.hv_vmm_present").Output(); err == nil {
		if strings.TrimSpace(string(out)) == "1" {
			add("sysctl:hv_vmm_present", "", true)
		}
	}

	if out, err := exec.Command("sysctl", "-n", "machdep.cpu.features").Output(); err == nil {
		for _, f := range strings.Fields(string(out)) {
			if f == "VMM" {
				add("cpu:VMM", "", true)
				break
			}
		}
	}

	if out, err := exec.Command("sysctl", "-n", "hw.model").Output(); err == nil {
		model := strings.TrimSpace(string(out))
		if v := normalizeVMVendor(model); v != "" {
			add("sysctl:hw.model="+model, v, true)
		}
	}

	if out, err := exec.Command("ioreg", "-rd1", "-c", "IOPlatformExpertDevice").Output(); err == nil {
		txt := string(out)
		if v := normalizeVMVendor(txt); v != "" {
			add("ioreg:platform", v, true)
		}
	}

	if out, err := exec.Command("system_profiler", "SPHardwareDataType", "SPPCIDataType").Output(); err == nil {
		txt := string(out)
		if v := normalizeVMVendor(txt); v != "" {
			add("profiler:hardware", v, true)
		}
		if strings.Contains(strings.ToLower(txt), "0x15ad") {
			add("pci:0x15ad", "VMware", true)
		}
		if strings.Contains(strings.ToLower(txt), "0x80ee") {
			add("pci:0x80ee", "VirtualBox", true)
		}
	}

	if _, err := os.Stat("/Library/Application Support/VMware Tools"); err == nil {
		add("tools:VMware", "VMware", true)
	}
}
