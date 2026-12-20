//go:build !windows

package main

func captureDisplayFast(int, float64, int, string, uint64, bool, bool) (ipcResponse, bool, error) {
	return ipcResponse{}, false, nil
}
