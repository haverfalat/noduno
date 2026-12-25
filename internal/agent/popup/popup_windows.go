//go:build windows

package popup

import (
	"time"

	"noduno/internal/agent/ipc"
	"noduno/pkg/protocol"
)

func Show(req protocol.PopupRequest) (protocol.PopupResult, error) {
	if ipc.IsSession0() {
		resp, err := ipc.Call(ipc.Request{Op: "popup", Popup: &req}, 3*time.Minute)
		if err != nil {
			return protocol.PopupResult{}, err
		}
		if resp.PopupRes != nil {
			return *resp.PopupRes, nil
		}
		return protocol.PopupResult{}, nil
	}
	return ShowDirect(req)
}
