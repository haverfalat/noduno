//go:build linux

package sysmgmt

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"noduno/pkg/protocol"
)

const procSysRoot = "/proc/sys"

func resolveProcSysPath(rel string) (string, string, error) {
	p := strings.TrimSpace(rel)
	p = strings.ReplaceAll(p, `\`, "/")
	p = strings.TrimPrefix(p, "/")
	if p == "" {
		return "", "", nil
	}
	if p == "sysctl" {
		return "sysctl", procSysRoot, nil
	}
	sub := strings.TrimPrefix(p, "sysctl/")
	if !strings.Contains(sub, "/") && strings.Contains(sub, ".") {
		sub = strings.ReplaceAll(sub, ".", "/")
	}
	sub = strings.Trim(sub, "/")
	if sub == "" {
		return "sysctl", procSysRoot, nil
	}
	cleaned := filepath.Clean(filepath.Join(procSysRoot, sub))
	if cleaned != procSysRoot && !strings.HasPrefix(cleaned, procSysRoot+"/") {
		return "", "", fmt.Errorf("path escapes /proc/sys")
	}
	display := "sysctl/" + strings.TrimPrefix(cleaned, procSysRoot+"/")
	return display, cleaned, nil
}

func inferSysctlType(val string) string {
	if _, err := strconv.ParseInt(strings.TrimSpace(val), 10, 64); err == nil {
		return "SYSCTL_INT"
	}
	return "SYSCTL_STR"
}

func ListRegistryKey(path string) (*protocol.RegistryKey, error) {
	if strings.TrimSpace(path) == "" {
		return &protocol.RegistryKey{
			Path:    "",
			Subkeys: []string{"sysctl"},
		}, nil
	}
	display, fsPath, err := resolveProcSysPath(path)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(fsPath)
	if err != nil {
		return nil, err
	}
	var subkeys []string
	var vals []protocol.RegistryValue
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() {
			subkeys = append(subkeys, name)
			continue
		}
		raw, err := os.ReadFile(filepath.Join(fsPath, name))
		if err != nil {
			continue
		}
		if len(raw) > 4096 {
			raw = raw[:4096]
		}
		val := strings.TrimRight(string(raw), "\r\n")
		vals = append(vals, protocol.RegistryValue{
			Name: name,
			Type: inferSysctlType(val),
			Data: val,
		})
	}
	sort.Strings(subkeys)
	sort.Slice(vals, func(i, j int) bool { return vals[i].Name < vals[j].Name })
	return &protocol.RegistryKey{
		Path:    display,
		Subkeys: subkeys,
		Values:  vals,
	}, nil
}

func SetRegistryValue(path, name, _, data string) error {
	target := strings.TrimSpace(name)
	if target == "" {
		return fmt.Errorf("sysctl parameter name required")
	}
	var joined string
	if strings.Contains(target, ".") || strings.Contains(target, "/") {
		joined = "sysctl/" + strings.ReplaceAll(strings.TrimPrefix(target, "sysctl/"), ".", "/")
	} else {
		base := strings.TrimRight(strings.TrimSpace(path), `/\`)
		if base == "" {
			base = "sysctl"
		}
		joined = base + "/" + target
	}
	_, fsPath, err := resolveProcSysPath(joined)
	if err != nil {
		return err
	}
	info, err := os.Stat(fsPath)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return fmt.Errorf("%s is a sysctl directory, not a parameter", target)
	}
	return os.WriteFile(fsPath, []byte(strings.TrimRight(data, "\r\n")+"\n"), 0o644)
}

func DeleteRegistryEntry(_, _ string) error {
	return fmt.Errorf("Linux /proc/sys parameters cannot be deleted")
}

func CreateRegistryKey(_ string) error {
	return fmt.Errorf("Linux /proc/sys directories cannot be created")
}

func SearchRegistry(root, query string) ([]string, error) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil, nil
	}
	startPath := procSysRoot
	if strings.TrimSpace(root) != "" {
		if _, p, err := resolveProcSysPath(root); err == nil && p != "" {
			startPath = p
		}
	}
	var matches []string
	_ = filepath.WalkDir(startPath, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if len(matches) >= 100 {
			return fs.SkipAll
		}
		rel, _ := filepath.Rel(procSysRoot, p)
		dotted := strings.ReplaceAll(rel, "/", ".")
		if strings.Contains(strings.ToLower(dotted), q) {
			raw, _ := os.ReadFile(p)
			val := strings.TrimRight(string(raw), "\r\n")
			matches = append(matches, fmt.Sprintf("%s = %s", dotted, val))
		}
		return nil
	})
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
