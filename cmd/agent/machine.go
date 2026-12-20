package main

import (
	"os"
	"os/user"
	"runtime"
	"runtime/debug"

	"github.com/shirou/gopsutil/v4/mem"

	"noduno/internal/protocol"
)

func machineInfo() (protocol.Machine, error) {
	host, err := os.Hostname()
	if err != nil {
		return protocol.Machine{}, err
	}
	info := protocol.Machine{
		Host:    host,
		OS:      runtime.GOOS,
		Arch:    runtime.GOARCH,
		CPUs:    runtime.NumCPU(),
		Version: "dev",
	}
	if account, err := user.Current(); err == nil {
		info.Username = account.Username
	}
	if memory, err := mem.VirtualMemory(); err == nil {
		info.Memory = memory.Total
	}
	if build, ok := debug.ReadBuildInfo(); ok && build.Main.Version != "" && build.Main.Version != "(devel)" {
		info.Version = build.Main.Version
	}
	return info, nil
}
