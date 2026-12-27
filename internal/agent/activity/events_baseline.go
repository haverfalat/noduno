package activity

import (
	"encoding/json"
	"fmt"
	"math"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/mem"
	"noduno/internal/agent/hardware"
	"noduno/internal/agent/spool"
	"noduno/pkg/core/events"
	"noduno/pkg/protocol"
)

type hardwareBaseline struct {
	CPUModel        string   `json:"cpu_model"`
	CPUCores        int      `json:"cpu_cores"`
	CPUThreads      int      `json:"cpu_threads"`
	RAMBytes        uint64   `json:"ram_bytes"`
	GPUs            []string `json:"gpus"`
	Model           string   `json:"model"`
	Disks           []string `json:"disks"`
	MACs            []string `json:"macs"`
	OS              string   `json:"os"`
	Platform        string   `json:"platform"`
	PlatformVersion string   `json:"platform_version"`
	KernelVersion   string   `json:"kernel_version"`
}

func baselinePath() string {
	return filepath.Join(filepath.Dir(spool.DefaultAgentEventPath()), "hardware_baseline.json")
}

func collectHardwareBaseline() hardwareBaseline {
	b := hardwareBaseline{
		OS:         runtime.GOOS,
		CPUThreads: runtime.NumCPU(),
	}
	if infos, err := cpu.Info(); err == nil && len(infos) > 0 {
		b.CPUModel = strings.TrimSpace(infos[0].ModelName)
	}
	if c, err := cpu.Counts(false); err == nil && c > 0 {
		b.CPUCores = c
	}
	if vm, err := mem.VirtualMemory(); err == nil {
		b.RAMBytes = vm.Total
	}
	var rep protocol.Report
	hardware.PopulateReport(&rep)
	b.Model = strings.TrimSpace(rep.Model)
	b.GPUs = uniqueSorted(rep.Graphics)

	if parts, err := disk.Partitions(false); err == nil {
		var dlist []string
		seen := map[string]bool{}
		for _, p := range parts {
			if p.Device == "" || seen[p.Device] {
				continue
			}
			seen[p.Device] = true
			if u, err := disk.Usage(p.Mountpoint); err == nil && u.Total > 0 {
				dlist = append(dlist, fmt.Sprintf("%s (%.0f GB)", p.Device, float64(u.Total)/(1<<30)))
			}
		}
		sort.Strings(dlist)
		b.Disks = dlist
	}

	if ifaces, err := net.Interfaces(); err == nil {
		var macs []string
		for _, ifc := range ifaces {
			if ifc.Flags&net.FlagLoopback != 0 || len(ifc.HardwareAddr) == 0 {
				continue
			}
			macs = append(macs, ifc.Name+"="+ifc.HardwareAddr.String())
		}
		b.MACs = uniqueSorted(macs)
	}

	if hi, err := host.Info(); err == nil {
		b.Platform = hi.Platform
		b.PlatformVersion = hi.PlatformVersion
		b.KernelVersion = hi.KernelVersion
	}
	return b
}

func loadBaseline() (*hardwareBaseline, bool) {
	raw, err := os.ReadFile(baselinePath())
	if err != nil {
		return nil, false
	}
	var b hardwareBaseline
	if json.Unmarshal(raw, &b) != nil {
		return nil, false
	}
	return &b, true
}

func saveBaseline(b hardwareBaseline) {
	p := baselinePath()
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	raw, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(p, raw, 0o600)
}

func checkHardwareBaseline(emit eventEmitFn, logHardware, logSystem bool) {
	cur := collectHardwareBaseline()
	prev, ok := loadBaseline()
	if !ok {
		saveBaseline(cur)
		if logHardware {
			ramGB := math.Round(float64(cur.RAMBytes)/(1<<30)*10) / 10
			gpuSummary := strings.Join(cur.GPUs, ", ")
			if gpuSummary == "" {
				gpuSummary = "none"
			}
			detail := fmt.Sprintf("%s | %.1f GB RAM | GPU: %s", cur.CPUModel, ramGB, gpuSummary)
			emit("hardware.baseline", detail, events.SevInfo, map[string]any{
				"cpu_model":        cur.CPUModel,
				"cpu_cores":        cur.CPUCores,
				"cpu_threads":      cur.CPUThreads,
				"ram_gb":           ramGB,
				"gpus":             cur.GPUs,
				"model":            cur.Model,
				"disks":            cur.Disks,
				"macs":             cur.MACs,
				"platform":         cur.Platform,
				"platform_version": cur.PlatformVersion,
				"kernel_version":   cur.KernelVersion,
			})
		}
		return
	}

	changed := false
	if logHardware {
		if cur.CPUModel != "" && prev.CPUModel != "" && (cur.CPUModel != prev.CPUModel || cur.CPUCores != prev.CPUCores) {
			changed = true
			emit("hardware.cpu.changed", prev.CPUModel+" -> "+cur.CPUModel, events.SevWarn, map[string]any{
				"old_cpu": prev.CPUModel, "new_cpu": cur.CPUModel,
				"old_cores": prev.CPUCores, "new_cores": cur.CPUCores,
			})
		}
		ramDiff := int64(cur.RAMBytes) - int64(prev.RAMBytes)
		if ramDiff < 0 {
			ramDiff = -ramDiff
		}
		if cur.RAMBytes > 0 && prev.RAMBytes > 0 && ramDiff >= (128<<20) {
			changed = true
			oldGB := math.Round(float64(prev.RAMBytes)/(1<<30)*10) / 10
			newGB := math.Round(float64(cur.RAMBytes)/(1<<30)*10) / 10
			emit("hardware.ram.changed", fmt.Sprintf("%.1f GB -> %.1f GB", oldGB, newGB), events.SevWarn, map[string]any{
				"old_ram_gb": oldGB, "new_ram_gb": newGB,
			})
		}
		if !slicesEqual(prev.GPUs, cur.GPUs) && (len(prev.GPUs) > 0 || len(cur.GPUs) > 0) {
			changed = true
			added, removed := diffStringSlices(prev.GPUs, cur.GPUs)
			emit("hardware.gpu.changed", strings.Join(cur.GPUs, ", "), events.SevWarn, map[string]any{
				"old_gpus": prev.GPUs, "new_gpus": cur.GPUs, "added": added, "removed": removed,
			})
		}
		if cur.Model != "" && prev.Model != "" && cur.Model != prev.Model {
			changed = true
			emit("hardware.model.changed", prev.Model+" -> "+cur.Model, events.SevWarn, map[string]any{
				"old_model": prev.Model, "new_model": cur.Model,
			})
		}
		if !slicesEqual(prev.Disks, cur.Disks) && (len(prev.Disks) > 0 || len(cur.Disks) > 0) {
			changed = true
			added, removed := diffStringSlices(prev.Disks, cur.Disks)
			emit("hardware.storage.changed", fmt.Sprintf("+%d / -%d disks", len(added), len(removed)), events.SevWarn, map[string]any{
				"old_disks": prev.Disks, "new_disks": cur.Disks, "added": added, "removed": removed,
			})
		}
		if !slicesEqual(prev.MACs, cur.MACs) && (len(prev.MACs) > 0 || len(cur.MACs) > 0) {
			changed = true
			added, removed := diffStringSlices(prev.MACs, cur.MACs)
			emit("hardware.mac.changed", fmt.Sprintf("+%d / -%d NICs", len(added), len(removed)), events.SevWarn, map[string]any{
				"old_macs": prev.MACs, "new_macs": cur.MACs, "added": added, "removed": removed,
			})
		}
	}
	if logSystem {
		if (cur.PlatformVersion != "" && prev.PlatformVersion != "" && cur.PlatformVersion != prev.PlatformVersion) ||
			(cur.KernelVersion != "" && prev.KernelVersion != "" && cur.KernelVersion != prev.KernelVersion) {
			changed = true
			emit("system.os.updated", fmt.Sprintf("%s %s (kernel %s)", cur.Platform, cur.PlatformVersion, cur.KernelVersion), events.SevInfo, map[string]any{
				"old_platform": prev.PlatformVersion, "new_platform": cur.PlatformVersion,
				"old_kernel": prev.KernelVersion, "new_kernel": cur.KernelVersion,
			})
		}
	}
	if changed {
		saveBaseline(cur)
	}
}

func uniqueSorted(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

func slicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func diffStringSlices(oldList, newList []string) (added, removed []string) {
	oldSet := map[string]bool{}
	newSet := map[string]bool{}
	for _, s := range oldList {
		oldSet[s] = true
	}
	for _, s := range newList {
		newSet[s] = true
		if !oldSet[s] {
			added = append(added, s)
		}
	}
	for _, s := range oldList {
		if !newSet[s] {
			removed = append(removed, s)
		}
	}
	return added, removed
}
