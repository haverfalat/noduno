package main

import (
	"encoding/binary"
	"fmt"
	"net"
	"net/url"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"noduno/internal/client"
	"noduno/internal/protocol"
)

var (
	lockStateMu      sync.Mutex
	currentLockState protocol.DeviceLockState
	lockAPIServer    atomic.Value
)

func setLockAPIServer(serverURL string) {
	if strings.TrimSpace(serverURL) != "" {
		lockAPIServer.Store(strings.TrimSpace(serverURL))
	}
}

func getLockAPIServer() string {
	v, _ := lockAPIServer.Load().(string)
	return v
}

func getDeviceLockState() protocol.DeviceLockState {
	lockStateMu.Lock()
	defer lockStateMu.Unlock()
	return currentLockState
}

func applyDeviceLock(st protocol.DeviceLockState) (protocol.DeviceLockState, error) {
	lockStateMu.Lock()
	defer lockStateMu.Unlock()
	srv := getLockAPIServer()
	allowed := resolveAPIAllowedIPv4s(srv)
	if st.InternetDisabled && len(allowed) > 0 {
		if u, err := url.Parse(srv); err == nil && u.Hostname() != "" {
			client.PinHostIPs(u.Hostname(), allowed)
		}
	}
	if err := applyPlatformLock(st, allowed); err != nil {
		return currentLockState, err
	}
	currentLockState = st
	return currentLockState, nil
}

func resolveAPIAllowedIPv4s(serverURL string) []net.IP {
	if serverURL == "" {
		return nil
	}
	u, err := url.Parse(serverURL)
	if err != nil {
		return nil
	}
	host := u.Hostname()
	if host == "" {
		return nil
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip4 := ip.To4(); ip4 != nil {
			return []net.IP{ip4}
		}
		return nil
	}
	ips, err := net.LookupIP(host)
	if err != nil {
		return nil
	}
	var out []net.IP
	seen := map[string]bool{}
	for _, ip := range ips {
		if ip4 := ip.To4(); ip4 != nil && !seen[ip4.String()] {
			seen[ip4.String()] = true
			out = append(out, ip4)
		}
	}
	return out
}

type ipRange struct {
	start uint32
	end   uint32
}

// computeComplementIPv4CIDRs returns exact non-overlapping IPv4 CIDRs covering
// 0.0.0.0/0 minus 127.0.0.0/8 and minus each /32 in allowedIPs.
func computeComplementIPv4CIDRs(allowedIPs []net.IP) []string {
	excluded := []ipRange{
		{start: 0x7f000000, end: 0x7fffffff}, // 127.0.0.0/8
	}
	for _, ip := range allowedIPs {
		if ip4 := ip.To4(); ip4 != nil {
			v := binary.BigEndian.Uint32(ip4)
			excluded = append(excluded, ipRange{start: v, end: v})
		}
	}
	sort.Slice(excluded, func(i, j int) bool {
		if excluded[i].start == excluded[j].start {
			return excluded[i].end < excluded[j].end
		}
		return excluded[i].start < excluded[j].start
	})
	// Merge overlapping excluded intervals.
	merged := make([]ipRange, 0, len(excluded))
	for _, r := range excluded {
		if len(merged) == 0 || uint64(r.start) > uint64(merged[len(merged)-1].end)+1 {
			merged = append(merged, r)
		} else if r.end > merged[len(merged)-1].end {
			merged[len(merged)-1].end = r.end
		}
	}

	var cidrs []string
	var cur uint64 = 0
	const maxIP uint64 = 0xffffffff
	for _, ex := range merged {
		if cur < uint64(ex.start) {
			cidrs = append(cidrs, rangeToCIDRs(uint32(cur), ex.start-1)...)
		}
		cur = uint64(ex.end) + 1
	}
	if cur <= maxIP {
		cidrs = append(cidrs, rangeToCIDRs(uint32(cur), uint32(maxIP))...)
	}
	return cidrs
}

func rangeToCIDRs(start, end uint32) []string {
	var out []string
	cur := uint64(start)
	limit := uint64(end)
	for cur <= limit {
		// Largest power-of-2 block aligned at cur that fits within [cur, limit].
		maxSize := uint64(1) << 32
		if cur != 0 {
			maxSize = cur & -cur
		}
		for cur+maxSize-1 > limit {
			maxSize >>= 1
		}
		prefix := 32
		for s := maxSize; s > 1; s >>= 1 {
			prefix--
		}
		var b [4]byte
		binary.BigEndian.PutUint32(b[:], uint32(cur))
		out = append(out, fmt.Sprintf("%d.%d.%d.%d/%d", b[0], b[1], b[2], b[3], prefix))
		cur += maxSize
	}
	return out
}
