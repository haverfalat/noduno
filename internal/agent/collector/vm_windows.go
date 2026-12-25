//go:build windows

package collector

import (
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/windows/registry"
)

func detectPlatformVM(add func(sig, vendor string, strong bool)) {
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\BIOS`, registry.QUERY_VALUE); err == nil {
		defer k.Close()
		mfg, _, _ := k.GetStringValue("SystemManufacturer")
		prod, _, _ := k.GetStringValue("SystemProductName")
		biosV, _, _ := k.GetStringValue("BIOSVendor")
		boardMfg, _, _ := k.GetStringValue("BaseBoardManufacturer")
		boardProd, _, _ := k.GetStringValue("BaseBoardProduct")

		for _, field := range []struct{ name, val string }{
			{"manufacturer", mfg},
			{"product", prod},
			{"bios", biosV},
			{"board-mfg", boardMfg},
			{"board-prod", boardProd},
		} {
			if v := normalizeVMVendor(field.val); v != "" {
				// Avoid matching bare-metal Microsoft Surface devices unless product explicitly says Virtual Machine.
				if strings.EqualFold(strings.TrimSpace(field.val), "microsoft corporation") {
					continue
				}
				add("smbios:"+field.name+"="+strings.TrimSpace(field.val), v, true)
			}
		}
	}

	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `HARDWARE\ACPI\DSDT`, registry.ENUMERATE_SUB_KEYS); err == nil {
		if names, err := k.ReadSubKeyNames(-1); err == nil {
			for _, n := range names {
				up := strings.ToUpper(n)
				if v := normalizeVMVendor(up); v != "" {
					add("acpi:dsdt="+n, v, true)
				} else if strings.HasPrefix(up, "PRLS") {
					add("acpi:dsdt="+n, "Parallels", true)
				} else if strings.HasPrefix(up, "VRTUAL") {
					add("acpi:dsdt="+n, "Hyper-V", true)
				}
			}
		}
		k.Close()
	}

	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Enum\PCI`, registry.ENUMERATE_SUB_KEYS); err == nil {
		if names, err := k.ReadSubKeyNames(-1); err == nil {
			for _, n := range names {
				up := strings.ToUpper(n)
				idx := strings.Index(up, "VEN_")
				if idx >= 0 && idx+8 <= len(up) {
					vid := up[idx+4 : idx+8]
					if v := pciVendorName(vid); v != "" {
						add("pci:ven_"+strings.ToLower(vid), v, true)
					}
				}
			}
		}
		k.Close()
	}

	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Virtual Machine\Guest\Parameters`, registry.QUERY_VALUE); err == nil {
		k.Close()
		add("registry:hyperv-guest", "Hyper-V", true)
	}

	guestServices := []struct{ name, vendor string }{
		{"VBoxGuest", "VirtualBox"},
		{"VBoxSF", "VirtualBox"},
		{"VBoxMouse", "VirtualBox"},
		{"VBoxWddm", "VirtualBox"},
		{"vmhgfs", "VMware"},
		{"vmmouse", "VMware"},
		{"vmrawdsk", "VMware"},
		{"vmci", "VMware"},
		{"vm3dmp", "VMware"},
		{"vmusbmouse", "VMware"},
		{"vmxnet3", "VMware"},
		{"pvscsi", "VMware"},
		{"VMTools", "VMware"},
		{"vioscsi", "QEMU/KVM"},
		{"viostor", "QEMU/KVM"},
		{"Balloon", "QEMU/KVM"},
		{"prl_fs", "Parallels"},
		{"prl_tg", "Parallels"},
		{"xenbus", "Xen"},
		{"vmgencounter", "Hyper-V"},
		{"vmicheartbeat", "Hyper-V"},
	}
	for _, svc := range guestServices {
		if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\`+svc.name, registry.QUERY_VALUE); err == nil {
			k.Close()
			add("driver:"+svc.name, svc.vendor, true)
		}
	}

	for _, p := range []struct{ path, vendor string }{
		{`C:\Program Files\VMware\VMware Tools`, "VMware"},
		{`C:\Program Files\Oracle\VirtualBox Guest Additions`, "VirtualBox"},
	} {
		if _, err := os.Stat(p.path); err == nil {
			add("tools:"+p.vendor, p.vendor, true)
		}
	}

	for port := 0; port < 4; port++ {
		path := fmt.Sprintf(`HARDWARE\DEVICEMAP\Scsi\Scsi Port %d\Scsi Bus 0\Target Id 0\Logical Unit Id 0`, port)
		if k, err := registry.OpenKey(registry.LOCAL_MACHINE, path, registry.QUERY_VALUE); err == nil {
			id, _, _ := k.GetStringValue("Identifier")
			k.Close()
			if v := normalizeVMVendor(id); v != "" {
				add("scsi:"+strings.TrimSpace(id), v, true)
			}
		}
	}
}
