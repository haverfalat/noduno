package sessions

import (
	"encoding/json"

	"noduno/internal/api/core"
	"noduno/pkg/core/events"
	"noduno/pkg/protocol"
)

func (s *Handler) auditLiveSessionFrame(x *remoteSession, fromAdmin bool, raw []byte) {
	if x.kind == protocol.PortForwardSession {

		if len(raw) > 1024 {
			return
		}
		var frame protocol.PortForwardFrame
		if json.Unmarshal(raw, &frame) != nil || len(frame.Data) != 0 {
			return
		}
		switch {
		case fromAdmin && frame.Kind == "open" && frame.Port > 0:
			s.RecordEvent(core.AuditInput{Username: x.username, Device: x.device, Session: x.id,
				Action: "network.port_forward.open", Category: events.CatSysMgmt,
				Metadata: map[string]any{"port": frame.Port}})
		case !fromAdmin && (frame.Kind == "ready" || frame.Kind == "error"):
			s.RecordEvent(core.AuditInput{Username: x.username, Device: x.device, Session: x.id,
				Action: "network.port_forward.result", Category: events.CatSysMgmt, Result: frame.Kind})
		}
		return
	}
	if x.kind == protocol.VPNRoutesSession {
		var frame protocol.VPNRoutesFrame
		if len(raw) > 16<<10 || json.Unmarshal(raw, &frame) != nil {
			return
		}
		switch {
		case fromAdmin && frame.Kind == "set" && frame.Settings != nil:
			if settings, err := frame.Settings.Validated(); err == nil {
				s.RecordEvent(core.AuditInput{Username: x.username, Device: x.device, Session: x.id,
					Action: "network.vpn_routes.set", Category: events.CatSysMgmt,
					Metadata: map[string]any{"exit_node": settings.ExitNode, "subnets": settings.Subnets}})
			}
		case !fromAdmin && (frame.Kind == "settings" || frame.Kind == "error"):
			s.RecordEvent(core.AuditInput{Username: x.username, Device: x.device, Session: x.id,
				Action: "network.vpn_routes.result", Category: events.CatSysMgmt, Result: frame.Kind})
		}
		return
	}

	if x.kind == "terminal" {
		var frame protocol.TerminalFrame
		if len(raw) > 16<<10 || json.Unmarshal(raw, &frame) != nil {
			return
		}
		switch {
		case fromAdmin && (frame.Kind == "open" || frame.Kind == "proc.kill"):
			s.RecordEvent(core.AuditInput{Username: x.username, Device: x.device, Session: x.id,
				Action: "terminal." + frame.Kind, Category: events.CatSysMgmt,
				Metadata: map[string]any{"user": frame.User, "context": frame.Context, "elevated": frame.Elevated, "pid": frame.PID}})
		case !fromAdmin && (frame.Kind == "exit" || frame.Kind == "error" || frame.Kind == "context"):
			res := "ok"
			if frame.Kind == "error" {
				res = "error"
			}
			s.RecordEvent(core.AuditInput{Username: x.username, Device: x.device, Session: x.id,
				Action: "terminal." + frame.Kind, Result: res, ErrText: frame.Error, Category: events.CatSysMgmt,
				Metadata: map[string]any{"exit": frame.Exit}})
		}
		return
	}
	if x.kind == "camera" {
		var frame protocol.CameraFrame
		if len(raw) > 8<<10 || json.Unmarshal(raw, &frame) != nil {
			return
		}
		if (fromAdmin && (frame.Kind == "start" || frame.Kind == "stop")) || (!fromAdmin && frame.Kind == "error") {
			res := "ok"
			if frame.Kind == "error" {
				res = "error"
			}
			s.RecordEvent(core.AuditInput{Username: x.username, Device: x.device, Session: x.id,
				Action: "camera." + frame.Kind, Result: res, ErrText: frame.Error, Category: events.CatSysMgmt,
				Metadata: map[string]any{"device": frame.Device, "fps": frame.FPS, "width": frame.Width, "height": frame.Height}})
		}
		return
	}

	var frame protocol.AudioStreamFrame
	if json.Unmarshal(raw, &frame) == nil && (frame.Kind == "start" || frame.Kind == "stop" || (!fromAdmin && frame.Kind == "error")) {
		source := protocol.AudioSourceMicrophone
		if frame.Source == protocol.AudioSourceOutput {
			source = protocol.AudioSourceOutput
		}
		res := "ok"
		if frame.Kind == "error" {
			res = "error"
		}
		s.RecordEvent(core.AuditInput{Username: x.username, Device: x.device, Session: x.id,
			Action: "audio." + frame.Kind, Result: res, ErrText: frame.Error, Category: events.CatSysMgmt,
			Metadata: map[string]any{"source": source, "sample_rate": frame.SampleRate, "binary": frame.Binary}})
	}
}
