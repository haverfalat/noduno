package profiles

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"gorm.io/gorm"
	"reflect"
	"strconv"

	"github.com/gofiber/fiber/v3"

	"noduno/internal/api/core"
	"noduno/pkg/core/configuration"
	"noduno/pkg/protocol"
)

func (s *Handler) buildDeviceConfig(deviceID int64) (protocol.DeviceConfigState, string, error) {
	return buildDeviceConfig(s.DB, deviceID)
}

func buildDeviceConfig(db *gorm.DB, deviceID int64) (protocol.DeviceConfigState, string, error) {
	var st protocol.DeviceConfigState
	var profSettings, revSettings, ovRaw, appliedRaw string
	row := db.Raw(`select d.id, d.team, d.install_id, coalesce(d.profile_id,0), d.profile_version,
 coalesce(d.config_overrides::text,''), coalesce(d.applied_config::text,''),
 d.config_sync_status, d.config_sync_error,
 coalesce(to_char(d.config_synced_at at time zone 'UTC','YYYY-MM-DD HH24:MI:SS'),''),
 coalesce(p.name,''), coalesce(p.version,0), (p.deleted_at is not null),
 coalesce(p.settings::text,''),
 coalesce(r.settings::text,'')
 from devices d
 left join agent_profiles p on p.id=d.profile_id
 left join agent_profile_revisions r on r.profile_id=d.profile_id and r.version=d.profile_version
 where d.id=?`, deviceID).Row()

	err := row.Scan(
		&st.DeviceID, &st.GroupName, &st.InstallID, &st.ProfileID, &st.ProfileVersion,
		&ovRaw, &appliedRaw, &st.SyncStatus, &st.SyncError, &st.SyncedAt,
		&st.ProfileName, &st.LatestVersion, &st.ProfileDeleted,
		&profSettings, &revSettings,
	)
	if err != nil {
		return st, "", err
	}

	var base *protocol.AgentConfig
	if revSettings != "" {
		var c protocol.AgentConfig
		if json.Unmarshal([]byte(revSettings), &c) == nil {
			c = configuration.NormalizeAgentConfig(c)
			base = &c
		}
	} else if profSettings != "" {
		var c protocol.AgentConfig
		if json.Unmarshal([]byte(profSettings), &c) == nil {
			c = configuration.NormalizeAgentConfig(c)
			base = &c
		}
	}
	st.ProfileSettings = base

	if ovRaw != "" && ovRaw != "null" {
		var ov protocol.AgentConfigOverride
		if json.Unmarshal([]byte(ovRaw), &ov) == nil {
			st.Overrides = &ov
		}
	}
	if appliedRaw != "" && appliedRaw != "null" {
		var ap protocol.AgentConfig
		if json.Unmarshal([]byte(appliedRaw), &ap) == nil {
			ap = configuration.NormalizeAgentConfig(ap)
			st.Applied = &ap
		}
	}

	st.Effective = configuration.ResolveEffective(st.ProfileSettings, st.Overrides)
	st.UpToDate = st.ProfileID == 0 || (st.ProfileVersion >= st.LatestVersion && !st.ProfileDeleted)

	rawEff, _ := json.Marshal(st.Effective)
	sum := sha256.Sum256(rawEff)
	return st, hex.EncodeToString(sum[:8]), nil
}

func (s *Handler) agentConfig(c fiber.Ctx) error {
	id, err := s.DeviceByDigest(c)
	if err != nil {
		return err
	}
	st, hash, err := s.buildDeviceConfig(id)
	if err != nil {
		return err
	}
	return c.JSON(protocol.AgentConfigSync{
		ProfileID:      st.ProfileID,
		ProfileVersion: st.ProfileVersion,
		RevisionHash:   hash,
		NeedsAck:       st.SyncStatus != "synced" || st.Applied == nil,
		Effective:      st.Effective,
	})
}

func (s *Handler) agentConfigAck(c fiber.Ctx) error {
	id, err := s.DeviceByDigest(c)
	if err != nil {
		return err
	}
	var ack protocol.AgentConfigAck
	if !core.ReadJSON(c, &ack) {
		return fiber.ErrBadRequest
	}
	status := ack.Status
	if status != "synced" && status != "error" {
		status = "synced"
	}
	applied := configuration.NormalizeAgentConfig(ack.Applied)
	err = s.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("select id from devices where id=? for update", id).Error; err != nil {
			return err
		}
		st, _, err := buildDeviceConfig(tx, id)
		if err != nil {
			return err
		}
		if ack.ProfileID != st.ProfileID || ack.ProfileVersion != st.ProfileVersion ||
			(status == "synced" && !reflect.DeepEqual(st.Effective, applied)) {
			return fiber.ErrConflict
		}
		raw, _ := json.Marshal(applied)
		return tx.Exec(`update devices set applied_config=?::jsonb, config_sync_status=?, config_sync_error=?, config_synced_at=now() where id=?`, string(raw), status, ack.Error, id).Error
	})
	if err == nil {
		s.Changes.Notify()
	}
	return err
}

func (s *Handler) getDeviceConfig(c fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	u := core.Current(c)
	if !u.Admin && !s.EvaluatePermission(u.Username, "devices.view", "device", strconv.FormatInt(id, 10)).Allowed {
		return fiber.ErrForbidden
	}
	st, _, err := s.buildDeviceConfig(id)
	if err != nil {
		return fiber.ErrNotFound
	}
	return c.JSON(st)
}

func (s *Handler) updateDeviceConfig(c fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	u := core.Current(c)
	if !u.Admin && !s.EvaluatePermission(u.Username, "devices.manage", "device", strconv.FormatInt(id, 10)).Allowed {
		return fiber.ErrForbidden
	}
	var req protocol.DeviceConfigUpdate
	if !core.ReadJSON(c, &req) {
		return fiber.ErrBadRequest
	}
	cur, _, err := s.buildDeviceConfig(id)
	if err != nil {
		return fiber.ErrNotFound
	}
	if !configuration.BoolOrDefault(cur.Effective.AllowRemoteOverride, true) {
		return fiber.NewError(403, "Remote config overrides are locked by this device's profile; reinstall the agent with a new profile to change settings")
	}
	eff := configuration.ResolveEffective(cur.ProfileSettings, req.Overrides)
	if err := configuration.ValidateAgentConfig(eff); err != nil {
		return err
	}
	var ovVal any
	if req.Overrides != nil {
		raw, _ := json.Marshal(req.Overrides)
		ovVal = string(raw)
	}
	effectiveJSON, _ := json.Marshal(eff)
	if err := s.DB.Exec(`update devices set config_overrides=?::jsonb,
 config_sync_status=case when config_sync_status='synced' and applied_config=?::jsonb then 'synced' else 'pending' end,
 config_sync_error='' where id=?`, ovVal, string(effectiveJSON), id).Error; err != nil {
		return err
	}
	s.RecordAudit(u.Username, id, "device.config.override", "", "ok", "")
	s.Changes.Notify()
	st, _, _ := s.buildDeviceConfig(id)
	return c.JSON(st)
}

func (s *Handler) applyDeviceProfile(c fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	u := core.Current(c)
	if !u.Admin && !s.EvaluatePermission(u.Username, "devices.manage", "device", strconv.FormatInt(id, 10)).Allowed {
		return fiber.ErrForbidden
	}
	var req protocol.DeviceApplyProfileRequest
	if !core.ReadJSON(c, &req) || req.ProfileID <= 0 {
		return fiber.ErrBadRequest
	}
	var ver int
	var name string
	row := s.DB.Raw("select name, version from agent_profiles where id=? and deleted_at is null", req.ProfileID).Row()
	if err := row.Scan(&name, &ver); err != nil {
		return fiber.ErrNotFound
	}
	if err := s.DB.Exec(`update devices set profile_id=?, profile_version=?, config_sync_status='pending', config_sync_error='' where id=?`,
		req.ProfileID, ver, id).Error; err != nil {
		return err
	}
	s.RecordAudit(u.Username, id, "device.profile.apply "+name+"@v"+strconv.Itoa(ver), "", "ok", "")
	s.Changes.Notify()
	st, _, _ := s.buildDeviceConfig(id)
	return c.JSON(st)
}
