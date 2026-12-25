//go:build !windows

package screen

import "noduno/internal/agent/ipc"

func captureDisplayFast(int, float64, int, string, uint64, bool, bool) (ipc.Response, bool, error) {
	return ipc.Response{}, false, nil
}
