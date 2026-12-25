//go:build !windows

package sysmgmt

import (
	"os/exec"
	"strings"
)

func SetRegistryValue(_, name, _, data string) error {
	return exec.Command("sysctl", "-w", name+"="+data).Run()
}

func SearchRegistry(_, query string) ([]string, error) {
	out, err := exec.Command("sysctl", "-a").Output()
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(query)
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
	for _, v := range k.Values {
		b.WriteString(v.Name + " = " + v.Data + "\n")
	}
	return b.String(), nil
}
