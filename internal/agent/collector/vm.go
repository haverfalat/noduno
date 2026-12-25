package collector

import (
	"net"
	"slices"
	"strings"
	"sync"

	"github.com/klauspost/cpuid/v2"
	"github.com/shirou/gopsutil/v4/host"
)

type VMInfo struct {
	IsVM    bool
	Vendor  string
	Signals []string
}

var (
	vmOnce   sync.Once
	vmCached VMInfo
)

func DetectVM() VMInfo {
	vmOnce.Do(func() {
		vmCached = detectVM()
	})
	return vmCached
}

func detectVM() VMInfo {
	var signals []string
	var vendor string
	strong := false

	addSignal := func(sig, v string, isStrong bool) {
		if sig != "" && !slices.Contains(signals, sig) {
			signals = append(signals, sig)
		}
		if vendor == "" && v != "" {
			vendor = v
		}
		if isStrong {
			strong = true
		}
	}

	if cpuid.CPU.VM() {
		v := normalizeVMVendor(cpuid.CPU.VendorString)
		if v == "" {
			v = cpuidVendorName(cpuid.CPU.VendorID)
		}
		sig := "cpuid:hypervisor"
		if cpuid.CPU.VendorString != "" {
			sig = "cpuid:" + cpuid.CPU.VendorString
		}
		addSignal(sig, v, true)
	} else if v := cpuidVendorName(cpuid.CPU.VendorID); v != "" {
		addSignal("cpuid:"+v, v, true)
	}

	if sys, role, err := host.Virtualization(); err == nil && role == "guest" && sys != "" {
		v := normalizeVMVendor(sys)
		if v != "" {
			addSignal("gopsutil:"+sys, v, true)
		}
	}

	detectPlatformVM(addSignal)
	detectVMMACs(addSignal)

	isVM := strong
	if !isVM && len(signals) >= 2 {
		isVM = true
	}
	if isVM && vendor == "" {
		vendor = "Virtual Machine"
	}
	return VMInfo{
		IsVM:    isVM,
		Vendor:  vendor,
		Signals: signals,
	}
}

func cpuidVendorName(id cpuid.Vendor) string {
	switch id {
	case cpuid.VMware:
		return "VMware"
	case cpuid.KVM:
		return "QEMU/KVM"
	case cpuid.MSVM:
		return "Hyper-V"
	case cpuid.QEMU:
		return "QEMU/KVM"
	case cpuid.XenHVM:
		return "Xen"
	default:
		return ""
	}
}

func pciVendorName(vid string) string {
	switch strings.ToLower(strings.TrimPrefix(strings.TrimSpace(vid), "0x")) {
	case "15ad":
		return "VMware"
	case "80ee":
		return "VirtualBox"
	case "1af4":
		return "QEMU/KVM"
	case "1ab8":
		return "Parallels"
	case "5853":
		return "Xen"
	case "1414":
		return "Hyper-V"
	default:
		return ""
	}
}

func normalizeVMVendor(s string) string {
	low := strings.ToLower(strings.TrimSpace(s))
	if low == "" || low == "none" || low == "bare-metal" {
		return ""
	}
	switch {
	case strings.Contains(low, "vmware"):
		return "VMware"
	case strings.Contains(low, "vbox"), strings.Contains(low, "virtualbox"), strings.Contains(low, "innotek"), strings.Contains(low, "oracle"):
		return "VirtualBox"
	case strings.Contains(low, "qemu"), strings.Contains(low, "kvm"), strings.Contains(low, "red hat"), strings.Contains(low, "virtio"), strings.Contains(low, "proxmox"), strings.Contains(low, "bochs"), strings.Contains(low, "seabios"):
		return "QEMU/KVM"
	case strings.Contains(low, "hyper-v"), strings.Contains(low, "hyperv"), strings.Contains(low, "microsoft hv"), strings.Contains(low, "virtual machine"), strings.Contains(low, "msft virtual"):
		return "Hyper-V"
	case strings.Contains(low, "parallels"), strings.Contains(low, "prl hyperv"):
		return "Parallels"
	case strings.Contains(low, "xen"):
		return "Xen"
	case strings.Contains(low, "virtualmac"), strings.Contains(low, "apple virtualization"), strings.Contains(low, "apple virtual"):
		return "Apple Virtualization"
	case strings.Contains(low, "utm"):
		return "UTM"
	case strings.Contains(low, "bhyve"):
		return "bhyve"
	case strings.Contains(low, "amazon ec2"), strings.Contains(low, "aws"):
		return "AWS EC2"
	case strings.Contains(low, "google compute"):
		return "Google Cloud"
	case strings.Contains(low, "openstack"), strings.Contains(low, "nutanix"), strings.Contains(low, "ovirt"):
		return "Cloud/KVM"
	case strings.Contains(low, "wsl"):
		return "WSL"
	}
	return ""
}

func detectVMMACs(add func(sig, vendor string, strong bool)) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return
	}
	ouiMap := map[string]string{
		"00:05:69": "VMware",
		"00:0c:29": "VMware",
		"00:1c:14": "VMware",
		"00:50:56": "VMware",
		"08:00:27": "VirtualBox",
		"0a:00:27": "VirtualBox",
		"52:54:00": "QEMU/KVM",
		"00:15:5d": "Hyper-V",
		"00:1c:42": "Parallels",
		"00:16:3e": "Xen",
		"00:03:ff": "Hyper-V",
	}
	hostVirtNames := []string{"vethernet", "wsl", "docker", "virbr", "vmnet", "vboxnet", "br-", "utun", "tailscale", "wg", "zt"}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagLoopback != 0 || len(iface.HardwareAddr) < 3 {
			continue
		}
		nameLow := strings.ToLower(iface.Name)
		skipHostVirt := false
		for _, p := range hostVirtNames {
			if strings.Contains(nameLow, p) {
				skipHostVirt = true
				break
			}
		}
		if skipHostVirt {
			continue
		}
		mac := strings.ToLower(iface.HardwareAddr.String())
		if len(mac) >= 8 {
			if v, ok := ouiMap[mac[:8]]; ok {
				add("mac:"+mac[:8], v, true)
			}
		}
	}
}
