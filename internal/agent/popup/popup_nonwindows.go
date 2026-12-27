//go:build !windows

package popup

import "noduno/pkg/protocol"

func Show(req protocol.PopupRequest) (protocol.PopupResult, error) {
	return ShowDirect(req)
}

func bringPopupToForeground(_ <-chan struct{}) {}
