package sessions

import (
	"encoding/json"
	"strconv"
	"strings"

	"noduno/internal/api/core"
	"noduno/pkg/core/events"
	"noduno/pkg/core/permissions"
	"noduno/pkg/protocol"
)

func (s *Handler) allowDeviceAction(x *remoteSession, permission string) bool {
	if s.EvaluatePermission(x.username, permission, permissions.ScopeDevice, strconv.FormatInt(x.device, 10)).Allowed {
		return true
	}
	s.RecordEvent(core.AuditInput{Username: x.username, Device: x.device, Action: "session.denied." + permission, Session: x.id, Result: "denied", Category: events.CatAuth, Severity: events.SevWarn})
	return false
}

func (s *Handler) allowSysFrame(x *remoteSession, audit bool, raw []byte) bool {
	var op protocol.SysMgmtFrame
	if json.Unmarshal(raw, &op) != nil {
		return false
	}
	if strings.HasPrefix(op.Op, "media.") {
		if audit {
			if !s.allowDeviceAction(x, permissions.PermMediaPlay) {
				return false
			}
			if req := op.MediaReq; req != nil {
				if req.MediaUpload && !s.allowDeviceAction(x, permissions.PermFilesUpload) {
					return false
				}
				if req.Broadcast {
					perm := permissions.PermMediaBroadcastVideo
					if req.Kind == "audio" {
						perm = permissions.PermMediaBroadcastAudio
					}
					if !s.allowDeviceAction(x, perm) {
						return false
					}
				}
			}
		}
		if op.Op == "media.status" && op.Error == "" {
			return true
		}
	}
	if audit {
		switch op.Op {
		case "ui.popup":
			title := ""
			if op.Popup != nil {
				title = op.Popup.Title
			}
			s.RecordEvent(core.AuditInput{
				Username: x.username, Device: x.device, Action: "popup.send " + title, Session: x.id,
				Category: events.CatNotifications, RequestID: op.ID, TraceID: x.id,
			})
		case "clip.get", "clip.set", "clip.clear":
			s.RecordEvent(core.AuditInput{
				Username: x.username, Device: x.device, Action: "clipboard." + strings.TrimPrefix(op.Op, "clip."), Session: x.id,
				Category: events.CatClipboard, RequestID: op.ID, TraceID: x.id,
				Metadata: map[string]any{"bytes": len(op.ClipText), "redacted": true},
			})
		case "loc.get":
			s.RecordEvent(core.AuditInput{
				Username: x.username, Device: x.device, Action: "location.get", Session: x.id,
				Category: events.CatLocation, RequestID: op.ID, TraceID: x.id,
				Metadata: map[string]any{"stage": "request"},
			})
		default:
			if op.Op != "" {
				s.RecordEvent(core.AuditInput{
					Username: x.username, Device: x.device, Action: "sysmgmt." + op.Op + " " + op.Service + op.Path + op.DriveID + op.PowerAction + op.DiagTarget, Session: x.id,
					Category: events.CatSysMgmt, RequestID: op.ID, TraceID: x.id,
					Metadata: map[string]any{"op": op.Op, "service": op.Service, "path": op.Path, "pid": op.PID},
				})
			}
		}
	} else if op.Op == "loc.get" && op.Location != nil {
		res := "ok"
		if !op.Location.Available {
			res = "unavailable"
		}
		s.RecordEvent(core.AuditInput{
			Username: x.username, Device: x.device, Action: "location.result", Session: x.id,
			Result: res, ErrText: op.Location.Error, Category: events.CatLocation, RequestID: op.ID, TraceID: x.id,
			Metadata: map[string]any{
				"available":         op.Location.Available,
				"provider":          op.Location.Provider,
				"source":            op.Location.Source,
				"permission_status": op.Location.PermissionStatus,
				"accuracy_m":        op.Location.AccuracyM,
				"collected_at":      op.Location.Timestamp,
			},
		})
	} else if op.Op == "ui.popup" && op.PopupRes != nil {
		detail := "clicked=" + op.PopupRes.Clicked
		if op.PopupRes.Input != "" {
			detail += " reply=" + op.PopupRes.Input
		}
		if op.PopupRes.OpenedLink {
			detail += " opened_link=true"
		}
		s.RecordEvent(core.AuditInput{
			Username: x.username, Device: x.device, Action: "popup.response " + detail, Session: x.id,
			Category: events.CatNotifications, RequestID: op.ID, TraceID: x.id,
		})
	} else if op.Op != "" && op.Op != "clip.get" && op.Op != "clip.set" && op.Op != "clip.clear" {
		res := "ok"
		if op.Error != "" {
			res = "error"
		}
		s.RecordEvent(core.AuditInput{
			Username: x.username, Device: x.device, Action: "sysmgmt." + op.Op + ".response", Session: x.id,
			Result: res, ErrText: op.Error, Category: events.CatSysMgmt, RequestID: op.ID, TraceID: x.id,
			Metadata: map[string]any{
				"op":        op.Op,
				"processes": len(op.Processes),
				"services":  len(op.Services),
				"startup":   len(op.Startup),
				"tasks":     len(op.Tasks),
			},
		})
	}
	return true
}
