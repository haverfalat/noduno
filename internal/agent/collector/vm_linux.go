//go:build linux

package collector

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func detectPlatformVM(add func(sig, vendor string, strong bool)) {
	dmiFiles := []string{
		"/sys/class/dmi/id/sys_vendor",
		"/sys/class/dmi/id/product_name",
		"/sys/class/dmi/id/bios_vendor",
		"/sys/class/dmi/id/board_vendor",
		"/sys/class/dmi/id/chassis_vendor",
	}
	for _, p := range dmiFiles {
		if raw, err := os.ReadFile(p); err == nil {
			val := strings.TrimSpace(string(raw))
			if v := normalizeVMVendor(val); v != "" {
				add("dmi:"+val, v, true)
			}
		}
	}

	if matches, err := filepath.Glob("/sys/bus/pci/devices/*/vendor"); err == nil {
		for _, p := range matches {
			if raw, err := os.ReadFile(p); err == nil {
				vid := strings.TrimSpace(string(raw))
				if v := pciVendorName(vid); v != "" {
					add("pci:"+strings.ToLower(vid), v, true)
				}
			}
		}
	}

	if raw, err := os.ReadFile("/proc/modules"); err == nil {
		txt := string(raw)
		for _, mod := range []struct{ name, vendor string }{
			{"vmw_balloon", "VMware"},
			{"vmw_vsock_vmci_transport", "VMware"},
			{"vmw_pvscsi", "VMware"},
			{"vmwgfx", "VMware"},
			{"vboxguest", "VirtualBox"},
			{"vboxsf", "VirtualBox"},
			{"virtio_balloon", "QEMU/KVM"},
			{"xen_blkfront", "Xen"},
			{"hv_vmbus", "Hyper-V"},
		} {
			if strings.Contains(txt, mod.name+" ") {
				add("module:"+mod.name, mod.vendor, true)
			}
		}
	}

	if raw, err := os.ReadFile("/sys/hypervisor/type"); err == nil {
		val := strings.TrimSpace(string(raw))
		if val != "" {
			add("sysfs:hypervisor="+val, normalizeVMVendor(val), true)
		}
	}

	if raw, err := os.ReadFile("/proc/cpuinfo"); err == nil {
		txt := string(raw)
		for _, line := range strings.Split(txt, "\n") {
			low := strings.ToLower(line)
			if strings.HasPrefix(low, "flags") && strings.Contains(low, " hypervisor") {
				add("cpu:hypervisor", "", true)
			}
			if strings.HasPrefix(low, "model name") {
				if v := normalizeVMVendor(line); v != "" {
					add("cpu:model", v, true)
				}
			}
		}
	}

	for _, dev := range []struct{ path, vendor string }{
		{"/dev/vboxguest", "VirtualBox"},
		{"/dev/vmci", "VMware"},
		{"/proc/xen", "Xen"},
	} {
		if _, err := os.Stat(dev.path); err == nil {
			add("device:"+dev.path, dev.vendor, true)
		}
	}

	if raw, err := os.ReadFile("/proc/scsi/scsi"); err == nil {
		if v := normalizeVMVendor(string(raw)); v != "" {
			add("scsi:proc", v, true)
		}
	}

	if _, err := exec.LookPath("systemd-detect-virt"); err == nil {
		if out, err := exec.Command("systemd-detect-virt", "--vm").Output(); err == nil {
			val := strings.TrimSpace(string(out))
			if val != "" && val != "none" {
				add("systemd:"+val, normalizeVMVendor(val), true)
			}
		}
	}
}
