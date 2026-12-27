//go:build darwin

package sysmgmt

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os/exec"
	"sort"
	"strconv"
	"strings"

	"noduno/pkg/protocol"
)

func validMacToken(s string) bool {
	if s == "" || strings.HasPrefix(s, "-") {
		return false
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func ListRegistryKey(path string) (*protocol.RegistryKey, error) {
	p := strings.TrimSpace(strings.ReplaceAll(path, `\`, "/"))
	p = strings.Trim(p, "/")
	if p == "" {
		return &protocol.RegistryKey{
			Path:    "",
			Subkeys: []string{"defaults", "sysctl"},
		}, nil
	}
	if p == "defaults" {
		return listDefaultsDomains()
	}
	if strings.HasPrefix(p, "defaults/") {
		domain := strings.TrimPrefix(p, "defaults/")
		return listDefaultsDomain(domain)
	}
	if p == "sysctl" || strings.HasPrefix(p, "sysctl/") {
		prefix := strings.TrimPrefix(p, "sysctl")
		prefix = strings.TrimPrefix(prefix, "/")
		prefix = strings.ReplaceAll(prefix, "/", ".")
		return listDarwinSysctl(prefix)
	}
	return listDarwinSysctl(strings.ReplaceAll(p, "/", "."))
}

func listDefaultsDomains() (*protocol.RegistryKey, error) {
	out, err := exec.Command("defaults", "domains").Output()
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{"NSGlobalDomain": true}
	domains := []string{"NSGlobalDomain"}
	for _, part := range strings.Split(string(out), ",") {
		d := strings.TrimSpace(part)
		if d != "" && !seen[d] {
			seen[d] = true
			domains = append(domains, d)
		}
	}
	sort.Slice(domains, func(i, j int) bool {
		return strings.ToLower(domains[i]) < strings.ToLower(domains[j])
	})
	return &protocol.RegistryKey{Path: "defaults", Subkeys: domains}, nil
}

func listDefaultsDomain(domain string) (*protocol.RegistryKey, error) {
	if !validMacToken(domain) {
		return nil, fmt.Errorf("invalid defaults domain")
	}
	xmlOut, err := exec.Command("defaults", "export", domain, "-").Output()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command("plutil", "-convert", "json", "-o", "-", "-")
	cmd.Stdin = bytes.NewReader(xmlOut)
	jsonOut, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var raw map[string]any
	if err := json.Unmarshal(jsonOut, &raw); err != nil {
		return nil, err
	}
	vals := make([]protocol.RegistryValue, 0, len(raw))
	for k, v := range raw {
		rv := protocol.RegistryValue{Name: k}
		switch val := v.(type) {
		case string:
			rv.Type = "PLIST_STRING"
			rv.Data = val
		case bool:
			rv.Type = "PLIST_BOOL"
			rv.Data = strconv.FormatBool(val)
		case float64:
			if math.Trunc(val) == val && math.Abs(val) < 1e15 {
				rv.Type = "PLIST_INT"
				rv.Data = strconv.FormatInt(int64(val), 10)
			} else {
				rv.Type = "PLIST_FLOAT"
				rv.Data = strconv.FormatFloat(val, 'f', -1, 64)
			}
		default:
			rv.Type = "PLIST_JSON"
			b, _ := json.Marshal(val)
			rv.Data = string(b)
		}
		vals = append(vals, rv)
	}
	sort.Slice(vals, func(i, j int) bool {
		return strings.ToLower(vals[i].Name) < strings.ToLower(vals[j].Name)
	})
	return &protocol.RegistryKey{Path: "defaults/" + domain, Values: vals}, nil
}

func listDarwinSysctl(prefix string) (*protocol.RegistryKey, error) {
	var out []byte
	var err error
	if prefix == "" {
		out, err = exec.Command("sysctl", "-a").Output()
	} else {
		if !validMacToken(prefix) {
			return nil, fmt.Errorf("invalid sysctl prefix")
		}
		out, err = exec.Command("sysctl", prefix).Output()
	}
	if err != nil {
		return nil, err
	}
	display := "sysctl"
	if prefix != "" {
		display = "sysctl/" + strings.ReplaceAll(prefix, ".", "/")
	}
	seenSub := map[string]bool{}
	var subkeys []string
	var vals []protocol.RegistryValue
	matchPrefix := ""
	if prefix != "" {
		matchPrefix = prefix + "."
	}
	for _, line := range strings.Split(string(out), "\n") {
		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			continue
		}
		k := strings.TrimSpace(parts[0])
		v := strings.TrimSpace(parts[1])
		rest := k
		if matchPrefix != "" {
			if !strings.HasPrefix(k, matchPrefix) {
				if k == prefix {
					t := "SYSCTL_STR"
					if _, err := strconv.ParseInt(v, 10, 64); err == nil {
						t = "SYSCTL_INT"
					}
					vals = append(vals, protocol.RegistryValue{Name: k, Type: t, Data: v})
				}
				continue
			}
			rest = strings.TrimPrefix(k, matchPrefix)
		}
		if dot := strings.IndexByte(rest, '.'); dot > 0 {
			sub := rest[:dot]
			if !seenSub[sub] {
				seenSub[sub] = true
				subkeys = append(subkeys, sub)
			}
		} else if rest != "" {
			t := "SYSCTL_STR"
			if _, err := strconv.ParseInt(v, 10, 64); err == nil {
				t = "SYSCTL_INT"
			}
			vals = append(vals, protocol.RegistryValue{Name: rest, Type: t, Data: v})
		}
	}
	sort.Strings(subkeys)
	sort.Slice(vals, func(i, j int) bool { return vals[i].Name < vals[j].Name })
	return &protocol.RegistryKey{Path: display, Subkeys: subkeys, Values: vals}, nil
}

func SetRegistryValue(path, name, valType, data string) error {
	p := strings.Trim(strings.ReplaceAll(strings.TrimSpace(path), `\`, "/"), "/")
	if strings.HasPrefix(p, "defaults/") {
		domain := strings.TrimPrefix(p, "defaults/")
		if !validMacToken(domain) || !validMacToken(name) {
			return fmt.Errorf("invalid defaults domain or key")
		}
		flag := "-string"
		val := data
		switch strings.ToUpper(strings.TrimSpace(valType)) {
		case "PLIST_INT":
			if _, err := strconv.ParseInt(strings.TrimSpace(data), 0, 64); err != nil {
				return fmt.Errorf("invalid integer: %w", err)
			}
			flag = "-int"
			val = strings.TrimSpace(data)
		case "PLIST_FLOAT":
			if _, err := strconv.ParseFloat(strings.TrimSpace(data), 64); err != nil {
				return fmt.Errorf("invalid float: %w", err)
			}
			flag = "-float"
			val = strings.TrimSpace(data)
		case "PLIST_BOOL":
			b, err := strconv.ParseBool(strings.TrimSpace(data))
			if err != nil {
				return fmt.Errorf("invalid boolean (use true/false): %w", err)
			}
			flag = "-bool"
			if b {
				val = "TRUE"
			} else {
				val = "FALSE"
			}
		case "PLIST_DATA":
			flag = "-data"
			val = strings.ReplaceAll(strings.TrimSpace(data), " ", "")
		}
		return exec.Command("defaults", "write", domain, name, flag, val).Run()
	}

	key := strings.TrimSpace(name)
	if !strings.Contains(key, ".") && strings.HasPrefix(p, "sysctl/") {
		prefix := strings.ReplaceAll(strings.TrimPrefix(p, "sysctl/"), "/", ".")
		key = prefix + "." + key
	}
	if !validMacToken(key) {
		return fmt.Errorf("invalid sysctl key")
	}
	return exec.Command("sysctl", "-w", key+"="+data).Run()
}

func DeleteRegistryEntry(path, name string) error {
	p := strings.Trim(strings.ReplaceAll(strings.TrimSpace(path), `\`, "/"), "/")
	if strings.HasPrefix(p, "defaults/") {
		domain := strings.TrimPrefix(p, "defaults/")
		if !validMacToken(domain) {
			return fmt.Errorf("invalid defaults domain")
		}
		if strings.TrimSpace(name) == "" {
			return exec.Command("defaults", "delete", domain).Run()
		}
		if !validMacToken(name) {
			return fmt.Errorf("invalid defaults key")
		}
		return exec.Command("defaults", "delete", domain, name).Run()
	}
	return fmt.Errorf("sysctl keys cannot be deleted on macOS (use defaults/<domain>)")
}

func CreateRegistryKey(_ string) error {
	return fmt.Errorf("creating keys is only supported on Windows; on macOS write directly to defaults/<domain>")
}

func SearchRegistry(_, query string) ([]string, error) {
	out, err := exec.Command("sysctl", "-a").Output()
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(query))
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

func ExportRegistry(path string) (string, error) {
	k, err := ListRegistryKey(path)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "[%s]\n", k.Path)
	for _, v := range k.Values {
		fmt.Fprintf(&b, "  %s (%s) = %s\n", v.Name, v.Type, v.Data)
	}
	return b.String(), nil
}
