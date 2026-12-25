package core

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"gorm.io/gorm"

	"noduno/internal/api/realtime"
	"noduno/pkg/core/events"
	"noduno/pkg/core/permissions"
	"noduno/pkg/protocol"
)

const WebSessionDigestKey = "noduno-web-login-digest"

type User struct {
	Username string `gorm:"primaryKey"`
	Password []byte
	Admin    bool
}

type Membership struct {
	Username string `gorm:"primaryKey"`
	Team     string `gorm:"primaryKey"`
	Role     string
}

type AuditInput struct {
	Username   string
	Device     int64
	Action     string
	Session    string
	Result     string
	ErrText    string
	Category   string
	Severity   string
	RequestID  string
	TraceID    string
	DurationMs int64
	Metadata   map[string]any
}

type Env struct {
	DB                  *gorm.DB
	Hub                 *realtime.Hub
	Changes             *realtime.Changes
	Presence            *realtime.Presence
	CloseDeviceSessions func(int64)
}

func Digest(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

func Bearer(c fiber.Ctx) []byte {
	if webDigest := fiber.Locals[[]byte](c, WebSessionDigestKey); webDigest != nil {
		return webDigest
	}
	token, ok := strings.CutPrefix(c.Get("Authorization"), "Bearer ")
	if !ok {
		return nil
	}
	return Digest(token)
}

func ReadJSON(c fiber.Ctx, v any) bool {
	d := json.NewDecoder(bytes.NewReader(c.BodyRaw()))
	d.DisallowUnknownFields()
	return d.Decode(v) == nil && d.Decode(new(any)) == io.EOF
}

func Current(c fiber.Ctx) User { return fiber.Locals[User](c, "user") }

func (e *Env) NotifyAfter(handler fiber.Handler) fiber.Handler {
	return func(c fiber.Ctx) error {
		if err := handler(c); err != nil {
			return err
		}
		e.Changes.Notify()
		return nil
	}
}

func (e *Env) Authenticate(c fiber.Ctx) error {
	var user User
	err := e.DB.Select("users.username,admin").Joins("join sessions using(username)").
		Take(&user, "digest=? and expires>now() and coalesce(users.status,'active')='active' and (users.expires_at is null or users.expires_at>now())", Bearer(c)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return fiber.ErrUnauthorized
	}
	if err != nil {
		return err
	}
	c.Locals("user", user)
	return c.Next()
}

func (e *Env) DeviceByDigest(c fiber.Ctx) (int64, error) {
	var id int64
	err := e.DB.Table("devices").Select("id").Take(&id, "digest=?", Bearer(c)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, fiber.ErrUnauthorized
	}
	return id, err
}

func (e *Env) EvaluatePermission(username, perm, scopeType, scopeID string) protocol.EffectiveDecision {
	return EvaluatePermission(e.DB, username, perm, scopeType, scopeID)
}

func (e *Env) RequirePerm(perm string) fiber.Handler {
	return func(c fiber.Ctx) error {
		dec := e.EvaluatePermission(Current(c).Username, perm, permissions.ScopeGlobal, "")
		if !dec.Allowed {
			return fiber.NewError(403, dec.Reason)
		}
		return c.Next()
	}
}

func (e *Env) CanOperate(c fiber.Ctx, device int64) (bool, error) {
	var d struct{ Team string }
	err := e.DB.Table("devices").Select("team").Take(&d, "id=?", device).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, fiber.ErrNotFound
	}
	if err != nil {
		return false, err
	}
	if Current(c).Admin {
		return true, nil
	}
	return CanOperateScope(e.DB, Current(c).Username, "device", strconv.FormatInt(device, 10)), nil
}

func (e *Env) CanManageGroup(c fiber.Ctx, team string) (bool, error) {
	if Current(c).Admin {
		return true, nil
	}
	return CanOperateScope(e.DB, Current(c).Username, "device_group", team), nil
}

func (e *Env) CanOperateScope(username, scopeType, scopeID string) bool {
	return CanOperateScope(e.DB, username, scopeType, scopeID)
}

var ValidName = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,48}$`)

func Changed(tx *gorm.DB, missing error) error {
	if tx.Error != nil {
		return tx.Error
	}
	if tx.RowsAffected == 0 {
		return missing
	}
	return nil
}

func (e *Env) Groups(c fiber.Ctx, manage bool) *gorm.DB {
	q := e.DB.Table("groups")
	if Current(c).Admin {
		return q
	}
	if manage {
		return q.Where("name in (select team from memberships where username=? and role='operator')", Current(c).Username)
	}
	return q.Where("name in (select team from memberships where username=?)", Current(c).Username)
}

func (e *Env) RecordEvent(in AuditInput) {
	if in.Result == "" {
		in.Result = "ok"
	}
	if in.Category == "" {
		in.Category = events.InferCategory(in.Action)
	}
	if in.Severity == "" {
		in.Severity = events.SevInfo
		if in.Result == "denied" || in.Result == "error" || in.ErrText != "" {
			in.Severity = events.SevWarn
		}
	}
	dev := max(0, in.Device)
	metaJSON := "{}"
	if len(in.Metadata) > 0 {
		if b, err := json.Marshal(events.RedactMap(in.Metadata)); err == nil {
			metaJSON = string(b)
		}
	}
	var prevHash string
	_ = e.DB.Raw("select record_hash from audit where record_hash<>'' order by id desc limit 1").Scan(&prevHash).Error
	nowUTC := time.Now().UTC().Format(time.RFC3339Nano)
	h := sha256.Sum256([]byte(fmt.Sprintf("%s|%s|%v|%s|%s|%s|%s|%s|%s|%s",
		prevHash, in.Username, dev, in.Action, in.Category, in.Severity, in.Result, in.ErrText, metaJSON, nowUTC)))
	entryHash := hex.EncodeToString(h[:])

	_ = e.DB.Exec(`insert into audit(username, device, action, session, result, error, category, severity, request_id, trace_id, duration_ms, metadata, prev_hash, record_hash)
		values(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?::jsonb, ?, ?)`,
		in.Username, dev, in.Action, in.Session, in.Result, in.ErrText,
		in.Category, in.Severity, in.RequestID, in.TraceID, in.DurationMs, metaJSON, prevHash, entryHash).Error
}

func (e *Env) RecordAudit(username string, device int64, action, session, result, errText string) {
	e.RecordEvent(AuditInput{
		Username: username, Device: device, Action: action,
		Session: session, Result: result, ErrText: errText,
	})
}
