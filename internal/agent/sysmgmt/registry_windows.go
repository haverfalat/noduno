//go:build windows

package sysmgmt

import (
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/sys/windows/registry"

	"noduno/pkg/protocol"
)

func parseRegPath(full string) (registry.Key, string, error) {
	full = strings.TrimSpace(full)
	if full == "" {
		return 0, "", nil
	}
	parts := strings.SplitN(full, `\`, 2)
	sub := ""
	if len(parts) == 2 {
		sub = strings.Trim(parts[1], `\`)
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

func formatHexBytes(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	parts := make([]string, len(b))
	for i, v := range b {
		parts[i] = fmt.Sprintf("%02x", v)
	}
	return strings.Join(parts, " ")
}

func cleanHexInput(s string) string {
	replacer := strings.NewReplacer(" ", "", "\t", "", "\n", "", "\r", "", ",", "", ":", "", "-", "", "0x", "", "0X", "")
	return replacer.Replace(strings.TrimSpace(s))
}

func ListRegistryKey(path string) (*protocol.RegistryKey, error) {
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
	sort.Slice(subkeys, func(i, j int) bool {
		return strings.ToLower(subkeys[i]) < strings.ToLower(subkeys[j])
	})
	valNames, _ := k.ReadValueNames(-1)
	vals := make([]protocol.RegistryValue, 0, len(valNames))
	for _, vn := range valNames {
		_, valType, err := k.GetValue(vn, nil)
		if err != nil {
			continue
		}
		rv := protocol.RegistryValue{Name: vn}
		switch valType {
		case registry.SZ:
			rv.Type = "REG_SZ"
			rv.Data, _, _ = k.GetStringValue(vn)
		case registry.EXPAND_SZ:
			rv.Type = "REG_EXPAND_SZ"
			rv.Data, _, _ = k.GetStringValue(vn)
		case registry.DWORD, registry.DWORD_BIG_ENDIAN:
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
			rv.Data = formatHexBytes(b)
		case registry.MULTI_SZ:
			rv.Type = "REG_MULTI_SZ"
			sl, _, _ := k.GetStringsValue(vn)
			rv.Data = strings.Join(sl, "\n")
		case registry.NONE:
			rv.Type = "REG_NONE"
		case registry.LINK:
			rv.Type = "REG_LINK"
		case registry.RESOURCE_LIST:
			rv.Type = "REG_RESOURCE_LIST"
		default:
			rv.Type = fmt.Sprintf("TYPE_%d", valType)
		}
		vals = append(vals, rv)
	}
	sort.Slice(vals, func(i, j int) bool {
		return strings.ToLower(vals[i].Name) < strings.ToLower(vals[j].Name)
	})
	var modTime int64
	if info, err := k.Stat(); err == nil {
		modTime = info.ModTime().Unix()
	}
	return &protocol.RegistryKey{Path: path, Subkeys: subkeys, Values: vals, ModTime: modTime}, nil
}

func SetRegistryValue(path, name, valType, data string) error {
	hive, sub, err := parseRegPath(path)
	if err != nil {
		return err
	}
	if name == "(Default)" {
		name = ""
	}
	k := hive
	if sub != "" {
		k, err = registry.OpenKey(hive, sub, registry.SET_VALUE)
		if err != nil {
			return err
		}
		defer k.Close()
	}
	switch strings.ToUpper(strings.TrimSpace(valType)) {
	case "REG_EXPAND_SZ":
		return k.SetExpandStringValue(name, data)
	case "REG_DWORD":
		v, err := strconv.ParseUint(strings.TrimSpace(data), 0, 32)
		if err != nil {
			return fmt.Errorf("invalid DWORD value %q: %w", data, err)
		}
		return k.SetDWordValue(name, uint32(v))
	case "REG_QWORD":
		v, err := strconv.ParseUint(strings.TrimSpace(data), 0, 64)
		if err != nil {
			return fmt.Errorf("invalid QWORD value %q: %w", data, err)
		}
		return k.SetQWordValue(name, v)
	case "REG_BINARY":
		b, err := hex.DecodeString(cleanHexInput(data))
		if err != nil {
			return fmt.Errorf("invalid hex for REG_BINARY: %w", err)
		}
		return k.SetBinaryValue(name, b)
	case "REG_MULTI_SZ":
		normalized := strings.ReplaceAll(data, "\r\n", "\n")
		return k.SetStringsValue(name, strings.Split(normalized, "\n"))
	default:
		return k.SetStringValue(name, data)
	}
}

func DeleteRegistryEntry(path, name string) error {
	hive, sub, err := parseRegPath(path)
	if err != nil {
		return err
	}
	if name == "" {
		if sub == "" {
			return fmt.Errorf("cannot delete root hive")
		}
		return registry.DeleteKey(hive, sub)
	}
	if name == "(Default)" {
		name = ""
	}
	k := hive
	if sub != "" {
		k, err = registry.OpenKey(hive, sub, registry.SET_VALUE)
		if err != nil {
			return err
		}
		defer k.Close()
	}
	return k.DeleteValue(name)
}

func CreateRegistryKey(path string) error {
	hive, sub, err := parseRegPath(path)
	if err != nil {
		return err
	}
	if sub == "" {
		return fmt.Errorf("subkey path required")
	}
	k, _, err := registry.CreateKey(hive, sub, registry.ALL_ACCESS)
	if err != nil {
		return err
	}
	return k.Close()
}

func SearchRegistry(root, query string) ([]string, error) {
	if strings.TrimSpace(root) == "" {
		root = `HKEY_LOCAL_MACHINE\SOFTWARE`
	}
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil, nil
	}
	var matches []string
	var walk func(path string, depth int)
	walk = func(path string, depth int) {
		if len(matches) >= 100 || depth > 8 {
			return
		}
		key, err := ListRegistryKey(path)
		if err != nil {
			return
		}
		if strings.Contains(strings.ToLower(path), q) {
			matches = append(matches, path)
		}
		for _, v := range key.Values {
			if len(matches) >= 100 {
				return
			}
			if strings.Contains(strings.ToLower(v.Name), q) || strings.Contains(strings.ToLower(v.Data), q) {
				matches = append(matches, fmt.Sprintf("%s\\%s = %s", path, v.Name, v.Data))
			}
		}
		for _, sub := range key.Subkeys {
			if len(matches) >= 100 {
				return
			}
			walk(path+`\`+sub, depth+1)
		}
	}
	walk(root, 0)
	return matches, nil
}

func ExportRegistry(path string) (string, error) {
	var b strings.Builder
	var walk func(p string, depth int)
	walk = func(p string, depth int) {
		if depth > 6 || b.Len() > 256<<10 {
			return
		}
		key, err := ListRegistryKey(p)
		if err != nil {
			return
		}
		fmt.Fprintf(&b, "[%s]\n", p)
		for _, v := range key.Values {
			fmt.Fprintf(&b, "  %s (%s) = %s\n", v.Name, v.Type, v.Data)
		}
		for _, sub := range key.Subkeys {
			walk(p+`\`+sub, depth+1)
		}
	}
	walk(path, 0)
	return b.String(), nil
}
