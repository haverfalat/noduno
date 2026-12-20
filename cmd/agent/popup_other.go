//go:build !darwin && !linux && !windows

package main

import (
	"fmt"
	"noduno/internal/protocol"
)

func showNativePopup(protocol.PopupRequest) (protocol.PopupResult, error) {
	return protocol.PopupResult{}, fmt.Errorf("popups unsupported on this platform")
}
