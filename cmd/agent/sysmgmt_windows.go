//go:build windows

package main

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"noduno/internal/protocol"
)

// runPowerShellUTF8 executes a PowerShell snippet with UTF-8 stdout encoding
// so accented/diacritic characters (e.g. á, é, ő, ű) in USB/drive/service names are preserved cleanly.
func runPowerShellUTF8(script string) ([]byte, error) {
	const utf8Prefix = "[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; $OutputEncoding = [System.Text.Encoding]::UTF8; "
	return exec.Command("powershell", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", utf8Prefix+script).Output()
}

func listServices() ([]protocol.ServiceInfo, error) {
	out, err := runPowerShellUTF8("Get-Service | Select-Object Name,DisplayName,Status,StartType | ConvertTo-Json -Compress")
	if err != nil {
		return nil, err
	}
	type winSvc struct {
		Name, DisplayName string
		Status            int
		StartType         int
	}
	var items []winSvc
	_ = json.Unmarshal(out, &items)
	res := make([]protocol.ServiceInfo, 0, len(items))
	for _, s := range items {
		st := "stopped"
		if s.Status == 4 {
			st = "running"
		}
		start := "manual"
		switch s.StartType {
		case 2:
			start = "auto"
		case 4:
			start = "disabled"
		}
		res = append(res, protocol.ServiceInfo{
			Name:        s.Name,
			DisplayName: s.DisplayName,
			Status:      st,
			Startup:     start,
		})
	}
	return res, nil
}

func controlService(name, action string) error {
	if name == "" || strings.HasPrefix(name, "-") {
		return fmt.Errorf("invalid service name")
	}
	switch action {
	case "start":
		return exec.Command("sc", "start", name).Run()
	case "stop":
		return exec.Command("sc", "stop", name).Run()
	case "restart":
		_ = exec.Command("sc", "stop", name).Run()
		return exec.Command("sc", "start", name).Run()
	default:
		return fmt.Errorf("unsupported action: %s", action)
	}
}

func setServiceStartup(name, startup string) error {
	mode := "demand"
	switch startup {
	case "auto":
		mode = "auto"
	case "disabled":
		mode = "disabled"
	}
	return exec.Command("sc", "config", name, "start=", mode).Run()
}

func parseRegPath(full string) (registry.Key, string, error) {
	full = strings.TrimSpace(full)
	if full == "" {
		return 0, "", nil
	}
	parts := strings.SplitN(full, `\`, 2)
	sub := ""
	if len(parts) == 2 {
		sub = parts[1]
	}
	switch strings.ToUpper(parts[0]) {
	case "HKLM", "HKEY_LOCAL_MACHINE":
		return registry.LOCAL_MACHINE, sub, nil
	case "HKCU", "HKEY_CURRENT_USER":
		return registry.CURRENT_USER, sub, nil
	case "HKCR", "HKEY_CLASSES_ROOT":
		return registry.CLASSES_ROOT, sub, nil
	case "HKU", "HKEY_USERS":
		return registry.USERS, sub, nil
	case "HKCC", "HKEY_CURRENT_CONFIG":
		return registry.CURRENT_CONFIG, sub, nil
	default:
		return 0, "", fmt.Errorf("unknown registry hive: %s", parts[0])
	}
}

func listRegistryKey(path string) (*protocol.RegistryKey, error) {
	if strings.TrimSpace(path) == "" {
		return &protocol.RegistryKey{
			Path:    "",
			Subkeys: []string{"HKEY_LOCAL_MACHINE", "HKEY_CURRENT_USER", "HKEY_CLASSES_ROOT", "HKEY_USERS", "HKEY_CURRENT_CONFIG"},
		}, nil
	}
	hive, sub, err := parseRegPath(path)
	if err != nil {
		return nil, err
	}
	k := hive
	if sub != "" {
		k, err = registry.OpenKey(hive, sub, registry.READ)
		if err != nil {
			return nil, err
		}
		defer k.Close()
	}
	subkeys, _ := k.ReadSubKeyNames(-1)
	valNames, _ := k.ReadValueNames(-1)
	vals := make([]protocol.RegistryValue, 0, len(valNames))
	for _, vn := range valNames {
		_, valType, err := k.GetValue(vn, nil)
		if err != nil {
			continue
		}
		rv := protocol.RegistryValue{Name: vn}
		switch valType {
		case registry.SZ, registry.EXPAND_SZ:
			rv.Type = "REG_SZ"
			rv.Data, _, _ = k.GetStringValue(vn)
		case registry.DWORD:
			rv.Type = "REG_DWORD"
			v, _, _ := k.GetIntegerValue(vn)
			rv.Data = strconv.FormatUint(v, 10)
		case registry.QWORD:
			rv.Type = "REG_QWORD"
			v, _, _ := k.GetIntegerValue(vn)
			rv.Data = strconv.FormatUint(v, 10)
		case registry.BINARY:
			rv.Type = "REG_BINARY"
			b, _, _ := k.GetBinaryValue(vn)
			rv.Data = hex.EncodeToString(b)
		case registry.MULTI_SZ:
			rv.Type = "REG_MULTI_SZ"
			sl, _, _ := k.GetStringsValue(vn)
			rv.Data = strings.Join(sl, "\n")
		default:
			rv.Type = fmt.Sprintf("TYPE_%d", valType)
		}
		vals = append(vals, rv)
	}
	var modTime int64
	if info, err := k.Stat(); err == nil {
		modTime = info.ModTime().Unix()
	}
	return &protocol.RegistryKey{Path: path, Subkeys: subkeys, Values: vals, ModTime: modTime}, nil
}

func setRegistryValue(path, name, valType, data string) error {
	hive, sub, err := parseRegPath(path)
	if err != nil {
		return err
	}
	k, err := registry.OpenKey(hive, sub, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	switch strings.ToUpper(valType) {
	case "REG_DWORD":
		v, err := strconv.ParseUint(data, 0, 32)
		if err != nil {
			return err
		}
		return k.SetDWordValue(name, uint32(v))
	case "REG_QWORD":
		v, err := strconv.ParseUint(data, 0, 64)
		if err != nil {
			return err
		}
		return k.SetQWordValue(name, v)
	case "REG_BINARY":
		b, err := hex.DecodeString(strings.ReplaceAll(data, " ", ""))
		if err != nil {
			return err
		}
		return k.SetBinaryValue(name, b)
	case "REG_MULTI_SZ":
		return k.SetStringsValue(name, strings.Split(data, "\n"))
	default:
		return k.SetStringValue(name, data)
	}
}

func deleteRegistryEntry(path, name string) error {
	hive, sub, err := parseRegPath(path)
	if err != nil {
		return err
	}
	if name == "" {
		return registry.DeleteKey(hive, sub)
	}
	k, err := registry.OpenKey(hive, sub, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.DeleteValue(name)
}

func createRegistryKey(path string) error {
	hive, sub, err := parseRegPath(path)
	if err != nil {
		return err
	}
	k, _, err := registry.CreateKey(hive, sub, registry.ALL_ACCESS)
	if err != nil {
		return err
	}
	return k.Close()
}

func searchRegistry(root, query string) ([]string, error) {
	if root == "" {
		root = `HKEY_LOCAL_MACHINE\SOFTWARE`
	}
	out, err := exec.Command("reg", "query", root, "/f", query, "/s").Output()
	if err != nil {
		return nil, err
	}
	var matches []string
	for _, line := range strings.Split(string(out), "\n") {
		t := strings.TrimSpace(line)
		if t != "" {
			matches = append(matches, t)
			if len(matches) >= 100 {
				break
			}
		}
	}
	return matches, nil
}

func exportRegistry(path string) (string, error) {
	out, err := exec.Command("reg", "query", path, "/s").Output()
	return string(out), err
}

func discoverHardware() protocol.HardwareInventory {
	var hw protocol.HardwareInventory
	// Removable USB storage drives with exact drive letters (e.g. D:\, E:\).
	if out, err := runPowerShellUTF8("@(Get-CimInstance Win32_LogicalDisk -Filter \"DriveType=2\" | Select-Object DeviceID,VolumeName,Size) | ConvertTo-Json -Compress"); err == nil {
		type diskRow struct {
			DeviceID   string
			VolumeName string
			Size       uint64
		}
		trimmed := strings.TrimSpace(string(out))
		var items []diskRow
		if strings.HasPrefix(trimmed, "[") {
			_ = json.Unmarshal([]byte(trimmed), &items)
		} else if strings.HasPrefix(trimmed, "{") {
			var one diskRow
			if json.Unmarshal([]byte(trimmed), &one) == nil && one.DeviceID != "" {
				items = append(items, one)
			}
		}
		for _, it := range items {
			mp := strings.TrimSpace(it.DeviceID)
			if len(mp) == 2 && mp[1] == ':' {
				mp += `\`
			}
			label := strings.TrimSpace(it.VolumeName)
			if label == "" {
				label = "Removable USB Drive"
			}
			hw.USB = append(hw.USB, protocol.USBDevice{
				ID:         "usb-disk:" + mp,
				Name:       label,
				MountPoint: mp,
				DeviceType: "storage",
				SizeBytes:  it.Size,
			})
		}
	}
	if out, err := runPowerShellUTF8("@(Get-CimInstance Win32_PnPEntity -Filter \"DeviceID LIKE 'USB%' AND Status='OK'\" | Select-Object DeviceID,Name) | ConvertTo-Json -Compress"); err == nil {
		type usbRow struct{ DeviceID, Name string }
		trimmed := strings.TrimSpace(string(out))
		var items []usbRow
		if strings.HasPrefix(trimmed, "[") {
			_ = json.Unmarshal([]byte(trimmed), &items)
		} else if strings.HasPrefix(trimmed, "{") {
			var one usbRow
			if json.Unmarshal([]byte(trimmed), &one) == nil && one.DeviceID != "" {
				items = append(items, one)
			}
		}
		for _, it := range items {
			n := strings.TrimSpace(it.Name)
			if n == "" {
				continue
			}
			low := strings.ToLower(n)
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
			hw.USB = append(hw.USB, protocol.USBDevice{ID: it.DeviceID, Name: n, DeviceType: devType})
		}
	}
	if out, err := runPowerShellUTF8("@(Get-CimInstance Win32_CDROMDrive | Select-Object Drive,Name,MediaLoaded) | ConvertTo-Json -Compress"); err == nil {
		type cdRow struct {
			Drive, Name string
			MediaLoaded bool
		}
		trimmed := strings.TrimSpace(string(out))
		var items []cdRow
		if strings.HasPrefix(trimmed, "[") {
			_ = json.Unmarshal([]byte(trimmed), &items)
		} else if strings.HasPrefix(trimmed, "{") {
			var one cdRow
			if json.Unmarshal([]byte(trimmed), &one) == nil && one.Drive != "" {
				items = append(items, one)
			}
		}
		for _, it := range items {
			st := "empty"
			if it.MediaLoaded {
				st = "loaded"
			}
			mp := strings.TrimSpace(it.Drive)
			if len(mp) == 2 && mp[1] == ':' {
				mp += `\`
			}
			hw.Optical = append(hw.Optical, protocol.OpticalDrive{ID: it.Drive, Name: it.Name, MountPoint: mp, MediaStatus: st, CanEject: true})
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

var procGetSystemPowerStatus = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetSystemPowerStatus")

func readWindowsBattery() *protocol.BatteryInfo {
	var sps winSystemPowerStatus
	r, _, _ := procGetSystemPowerStatus.Call(uintptr(unsafe.Pointer(&sps)))
	if r == 0 {
		return nil
	}
	// Bit 0x80 (128) = no system battery; 255 = unknown status/percentage.
	if sps.BatteryFlag&0x80 != 0 || sps.BatteryFlag == 255 || sps.BatteryLifePercent > 100 {
		return nil
	}
	charging := sps.ACLineStatus == 1
	return &protocol.BatteryInfo{
		Present:  true,
		Percent:  int(sps.BatteryLifePercent),
		Charging: charging,
	}
}

var procMCISendStringW = windows.NewLazySystemDLL("winmm.dll").NewProc("mciSendStringW")

func opticalControl(driveID string, eject bool) error {
	// Normalize drive letter (e.g. "D:" or "D:\" -> "D:").
	drv := strings.TrimRight(strings.TrimSpace(driveID), `\`)
	if drv == "" {
		// Fall back to first detected optical drive.
		if hw := discoverHardware(); len(hw.Optical) > 0 {
			drv = strings.TrimRight(strings.TrimSpace(hw.Optical[0].ID), `\`)
		}
	}
	if len(drv) == 2 && drv[1] == ':' {
		// Native Win32 IOCTL_STORAGE_EJECT_MEDIA / IOCTL_STORAGE_LOAD_MEDIA works in Session 0 and for USB/SATA drives.
		devPath, err := windows.UTF16PtrFromString(`\\.\` + drv)
		if err == nil {
			h, err := windows.CreateFile(devPath, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
			if err == nil {
				defer windows.CloseHandle(h)
				const (
					ioctlStorageEjectMedia = 0x002D4808
					ioctlStorageLoadMedia  = 0x002D480C
				)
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
	// Fallback to MCI for legacy drives.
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
