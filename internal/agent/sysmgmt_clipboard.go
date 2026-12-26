package agent

import (
	"time"

	"noduno/pkg/core/configuration"
	"noduno/pkg/protocol"
)

func applyClipboardOperation(req protocol.SysMgmtFrame, reply *protocol.SysMgmtFrame) {
	switch req.Op {
	case "clip.get":
		txt, err := getClipboardText()
		if err != nil {
			reply.Error = err.Error()
			return
		}
		truncated := false
		const maxClip = configuration.MaxClipboardBytes
		if len(txt) > maxClip {
			txt = txt[:maxClip]
			truncated = true
		}
		fmtName := "text/plain"
		if txt == "" {
			fmtName = "empty"
		}
		reply.Clipboard = &protocol.ClipboardInfo{
			Available: true,
			Format:    fmtName,
			Text:      txt,
			ByteSize:  len(txt),
			Truncated: truncated,
			UpdatedAt: time.Now().UTC().Format(time.RFC3339),
		}
		reply.OK = true
	case "clip.set":
		if len(req.ClipText) > configuration.MaxClipboardBytes {
			reply.Error = "clipboard text exceeds size limit"
			break
		}
		if err := setClipboardText(req.ClipText); err != nil {
			reply.Error = err.Error()
			break
		}
		reply.Clipboard = &protocol.ClipboardInfo{
			Available: true,
			Format:    "text/plain",
			ByteSize:  len(req.ClipText),
			UpdatedAt: time.Now().UTC().Format(time.RFC3339),
		}
		reply.OK = true
	case "clip.clear":
		if err := setClipboardText(""); err != nil {
			reply.Error = err.Error()
			break
		}
		reply.Clipboard = &protocol.ClipboardInfo{
			Available: true,
			Format:    "empty",
			ByteSize:  0,
			UpdatedAt: time.Now().UTC().Format(time.RFC3339),
		}
		reply.OK = true
	}
}
