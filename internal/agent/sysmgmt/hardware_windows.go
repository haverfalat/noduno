//go:build windows

package sysmgmt

import (
	"fmt"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"noduno/pkg/protocol"
)

var (
	kernel32                 = windows.NewLazySystemDLL("kernel32.dll")
	procGetLogicalDrives     = kernel32.NewProc("GetLogicalDrives")
	procGetSystemPowerStatus = kernel32.NewProc("GetSystemPowerStatus")
	procMCISendStringW       = windows.NewLazySystemDLL("winmm.dll").NewProc("mciSendStringW")
)

func DiscoverHardware() protocol.HardwareInventory {
	var hw protocol.HardwareInventory

	mask, _, _ := procGetLogicalDrives.Call()
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		root := fmt.Sprintf("%c:\\", 'A'+i)
		rootPtr, err := windows.UTF16PtrFromString(root)
		if err != nil {
			continue
		}
		switch windows.GetDriveType(rootPtr) {
		case windows.DRIVE_REMOVABLE:
			var volName [261]uint16
			_ = windows.GetVolumeInformation(rootPtr, &volName[0], uint32(len(volName)), nil, nil, nil, nil, 0)
			label := strings.TrimSpace(windows.UTF16ToString(volName[:]))
			if label == "" {
				label = "Removable USB Drive"
			}
			var totalBytes uint64
			_ = windows.GetDiskFreeSpaceEx(rootPtr, nil, &totalBytes, nil)
			hw.USB = append(hw.USB, protocol.USBDevice{
				ID:         "usb-disk:" + root,
				Name:       label,
				MountPoint: root,
				DeviceType: "storage",
				SizeBytes:  totalBytes,
			})
		case windows.DRIVE_CDROM:
			var volName [261]uint16
			mediaLoaded := windows.GetVolumeInformation(rootPtr, &volName[0], uint32(len(volName)), nil, nil, nil, nil, 0) == nil
			st := "empty"
			if mediaLoaded {
				st = "loaded"
			}
			name := strings.TrimSpace(windows.UTF16ToString(volName[:]))
			if name == "" {
				name = "Optical Drive (" + root[:2] + ")"
			}
			hw.Optical = append(hw.Optical, protocol.OpticalDrive{
				ID:          root[:2],
				Name:        name,
				MountPoint:  root,
				MediaStatus: st,
				CanEject:    true,
			})
		}
	}

	if usbRoot, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Enum\USB`, registry.READ); err == nil {
		vendors, _ := usbRoot.ReadSubKeyNames(-1)
		_ = usbRoot.Close()
		for _, v := range vendors {
			vk, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Enum\USB\`+v, registry.READ)
			if err != nil {
				continue
			}
			insts, _ := vk.ReadSubKeyNames(-1)
			_ = vk.Close()
			for _, inst := range insts {
				ik, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Enum\USB\`+v+`\`+inst, registry.READ)
				if err != nil {
					continue
				}
				name, _, _ := ik.GetStringValue("FriendlyName")
				if name == "" {
					name, _, _ = ik.GetStringValue("DeviceDesc")
					if idx := strings.LastIndex(name, ";"); idx >= 0 {
						name = name[idx+1:]
					}
				}
				_ = ik.Close()
				name = strings.TrimSpace(name)
				if name == "" {
					continue
				}
				low := strings.ToLower(name)
				devType := "other"
				switch {
				case strings.Contains(low, "keyboard"):
					devType = "keyboard"
				case strings.Contains(low, "mouse") || strings.Contains(low, "pointing"):
					devType = "mouse"
				case strings.Contains(low, "audio") || strings.Contains(low, "microphone") || strings.Contains(low, "headset"):
					devType = "audio"
				case strings.Contains(low, "storage") || strings.Contains(low, "mass"):
					devType = "storage"
				}
				hw.USB = append(hw.USB, protocol.USBDevice{ID: `USB\` + v + `\` + inst, Name: name, DeviceType: devType})
				if len(hw.USB) >= 120 {
					break
				}
			}
			if len(hw.USB) >= 120 {
				break
			}
		}
	}

	if bat := readWindowsBattery(); bat != nil {
		hw.Battery = bat
	}
	return hw
}

type winSystemPowerStatus struct {
	ACLineStatus        byte
	BatteryFlag         byte
	BatteryLifePercent  byte
	SystemStatusFlag    byte
	BatteryLifeTime     uint32
	BatteryFullLifeTime uint32
}

const (
	batteryFlagNone        = 0x80
	batteryFlagUnknown     = 0xFF
	ioctlStorageEjectMedia = 0x002D4808
	ioctlStorageLoadMedia  = 0x002D480C
)

func readWindowsBattery() *protocol.BatteryInfo {
	var sps winSystemPowerStatus
	r, _, _ := procGetSystemPowerStatus.Call(uintptr(unsafe.Pointer(&sps)))
	if r == 0 {
		return nil
	}
	b := &protocol.BatteryInfo{}
	if sps.ACLineStatus <= 1 {
		online := sps.ACLineStatus == 1
		b.ACOnline = &online
	}
	if sps.BatteryFlag != batteryFlagUnknown && sps.BatteryFlag&batteryFlagNone == 0 && sps.BatteryLifePercent <= 100 {
		b.Present = true
		b.Percent = int(sps.BatteryLifePercent)
		b.Charging = sps.BatteryFlag&8 != 0
	}
	return b
}

func OpticalControl(driveID string, eject bool) error {
	drv := strings.TrimRight(strings.TrimSpace(driveID), `\`)
	if drv == "" {
		if hw := DiscoverHardware(); len(hw.Optical) > 0 {
			drv = strings.TrimRight(strings.TrimSpace(hw.Optical[0].ID), `\`)
		}
	}
	if len(drv) == 2 && drv[1] == ':' {
		devPath, err := windows.UTF16PtrFromString(`\\.\` + drv)
		if err == nil {
			h, err := windows.CreateFile(devPath, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
			if err == nil {
				defer windows.CloseHandle(h)
				code := uint32(ioctlStorageLoadMedia)
				if eject {
					code = ioctlStorageEjectMedia
				}
				var returned uint32
				if err := windows.DeviceIoControl(h, code, nil, 0, nil, 0, &returned, nil); err == nil {
					return nil
				}
			}
		}
	}
	cmd := "set cdaudio door closed"
	if eject {
		cmd = "set cdaudio door open"
	}
	p, err := windows.UTF16PtrFromString(cmd)
	if err != nil {
		return err
	}
	r, _, _ := procMCISendStringW.Call(uintptr(unsafe.Pointer(p)), 0, 0, 0)
	if r != 0 {
		return fmt.Errorf("optical control failed for %s (mci=%d)", drv, r)
	}
	return nil
}
