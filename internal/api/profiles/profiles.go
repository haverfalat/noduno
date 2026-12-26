package profiles

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v3"

	"noduno/internal/api/core"
	"noduno/pkg/core/configuration"
	"noduno/pkg/protocol"
)

type profileRow struct {
	ID          int64
	GroupName   string
	Name        string
	Description string
	Version     int
	Settings    string
	DeviceCount int
	CreatedBy   string
	CreatedAt   string
	UpdatedAt   string
	DeletedAt   string
}

func (r profileRow) toProtocol() protocol.AgentProfile {
	cfg := configuration.DefaultAgentConfig()
	if r.Settings != "" {
		_ = json.Unmarshal([]byte(r.Settings), &cfg)
		cfg = configuration.NormalizeAgentConfig(cfg)
	}
	return protocol.AgentProfile{
		ID:          r.ID,
		GroupName:   r.GroupName,
		Name:        r.Name,
		Description: r.Description,
		Version:     r.Version,
		Settings:    cfg,
		DeviceCount: r.DeviceCount,
		CreatedBy:   r.CreatedBy,
		CreatedAt:   r.CreatedAt,
		UpdatedAt:   r.UpdatedAt,
		DeletedAt:   r.DeletedAt,
	}
}

func (s *Handler) listProfiles(c fiber.Ctx) error {
	return s.queryProfiles(c, "")
}

func (s *Handler) listGroupProfiles(c fiber.Ctx) error {
	group := strings.TrimSpace(c.Params("name"))
	if group == "" {
		return fiber.ErrBadRequest
	}
	return s.queryProfiles(c, group)
}

func (s *Handler) queryProfiles(c fiber.Ctx, group string) error {
	u := core.Current(c)
	args := []any{}
	where := "p.deleted_at is null"
	if group != "" {
		where += " and p.group_name=?"
		args = append(args, group)
	}
	var rows []profileRow
	err := s.DB.Raw(`select p.id, p.group_name, p.name, p.description, p.version, p.settings::text as settings,
 (select count(*) from devices d where d.profile_id=p.id) as device_count,
 p.created_by,
 to_char(p.created_at at time zone 'UTC','YYYY-MM-DD HH24:MI:SS') as created_at,
 to_char(p.updated_at at time zone 'UTC','YYYY-MM-DD HH24:MI:SS') as updated_at,
 coalesce(to_char(p.deleted_at at time zone 'UTC','YYYY-MM-DD HH24:MI:SS'),'') as deleted_at
 from agent_profiles p
 where `+where+`
 order by p.group_name, p.name, p.id`, args...).Scan(&rows).Error
	if err != nil {
		return err
	}
	out := make([]protocol.AgentProfile, 0, len(rows))
	for _, r := range rows {
		if !u.Admin && !s.EvaluatePermission(u.Username, "devices.view", "device_group", r.GroupName).Allowed {
			continue
		}
		out = append(out, r.toProtocol())
	}
	return c.JSON(out)
}

func (s *Handler) createProfile(c fiber.Ctx) error {
	group := strings.TrimSpace(c.Params("name"))
	ok, err := s.CanManageGroup(c, group)
	if err != nil {
		return err
	}
	if !ok {
		return fiber.ErrForbidden
	}
	var req protocol.AgentProfileRequest
	if !core.ReadJSON(c, &req) {
		return fiber.ErrBadRequest
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || len(req.Name) > 120 {
		return fiber.NewError(fiber.StatusBadRequest, "profile name is required")
	}
	cfg := configuration.NormalizeAgentConfig(req.Settings)
	if err := configuration.ValidateAgentConfig(cfg); err != nil {
		return err
	}
	raw, _ := json.Marshal(cfg)
	user := core.Current(c).Username
	var id int64
	if err := s.DB.Raw(`insert into agent_profiles(group_name,name,description,version,settings,created_by)
 values(?,?,?,1,?::jsonb,?) returning id`, group, req.Name, strings.TrimSpace(req.Description), string(raw), user).Scan(&id).Error; err != nil {
		return err
	}
	_ = s.DB.Exec(`insert into agent_profile_revisions(profile_id,version,settings,note,created_by)
 values(?,1,?::jsonb,?,?)`, id, string(raw), "Initial revision", user).Error
	s.RecordAudit(user, 0, "profile.create "+group+"/"+req.Name, "", "ok", "")
	return s.loadProfileDetail(c, id)
}

func (s *Handler) getProfile(c fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	return s.loadProfileDetail(c, id)
}

func (s *Handler) loadProfileDetail(c fiber.Ctx, id int64) error {
	var row profileRow
	err := s.DB.Raw(`select p.id, p.group_name, p.name, p.description, p.version, p.settings::text as settings,
 (select count(*) from devices d where d.profile_id=p.id) as device_count,
 p.created_by,
 to_char(p.created_at at time zone 'UTC','YYYY-MM-DD HH24:MI:SS') as created_at,
 to_char(p.updated_at at time zone 'UTC','YYYY-MM-DD HH24:MI:SS') as updated_at,
 coalesce(to_char(p.deleted_at at time zone 'UTC','YYYY-MM-DD HH24:MI:SS'),'') as deleted_at
 from agent_profiles p where p.id=?`, id).Scan(&row).Error
	if err != nil {
		return err
	}
	if row.ID == 0 {
		return fiber.ErrNotFound
	}
	u := core.Current(c)
	if !u.Admin && !s.EvaluatePermission(u.Username, "devices.view", "device_group", row.GroupName).Allowed {
		return fiber.ErrForbidden
	}

	type revRow struct {
		ProfileID int64
		Version   int
		Settings  string
		Note      string
		CreatedBy string
		CreatedAt string
	}
	var revs []revRow
	_ = s.DB.Raw(`select profile_id, version, settings::text as settings, note, created_by,
 to_char(created_at at time zone 'UTC','YYYY-MM-DD HH24:MI:SS') as created_at
 from agent_profile_revisions where profile_id=? order by version desc`, id).Scan(&revs).Error

	revOut := make([]protocol.AgentProfileRevision, 0, len(revs))
	for _, rv := range revs {
		cfg := configuration.DefaultAgentConfig()
		_ = json.Unmarshal([]byte(rv.Settings), &cfg)
		revOut = append(revOut, protocol.AgentProfileRevision{
			ProfileID: rv.ProfileID,
			Version:   rv.Version,
			Settings:  configuration.NormalizeAgentConfig(cfg),
			Note:      rv.Note,
			CreatedBy: rv.CreatedBy,
			CreatedAt: rv.CreatedAt,
		})
	}

	type devRow struct {
		ID             int64
		Host           string
		OS             string
		Arch           string
		ProfileVersion int
		SyncStatus     string
		LastSeen       string
	}
	var devs []devRow
	_ = s.DB.Raw(`select id, host, os, arch, profile_version, config_sync_status as sync_status,
 to_char(seen at time zone 'UTC','YYYY-MM-DD HH24:MI:SS') as last_seen
 from devices where profile_id=? order by host, id`, id).Scan(&devs).Error

	devOut := make([]protocol.AgentProfileDevice, 0, len(devs))
	for _, d := range devs {
		devOut = append(devOut, protocol.AgentProfileDevice{
			ID:             d.ID,
			Host:           d.Host,
			OS:             d.OS,
			Arch:           d.Arch,
			Online:         s.Presence.Online(d.ID),
			ProfileVersion: d.ProfileVersion,
			UpToDate:       d.ProfileVersion == row.Version,
			SyncStatus:     d.SyncStatus,
			LastSeen:       d.LastSeen,
		})
	}

	return c.JSON(protocol.AgentProfileDetail{
		Profile:   row.toProtocol(),
		Revisions: revOut,
		Devices:   devOut,
	})
}

func (s *Handler) updateProfile(c fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	var group string
	if err := s.DB.Raw("select group_name from agent_profiles where id=? and deleted_at is null", id).Scan(&group).Error; err != nil || group == "" {
		return fiber.ErrNotFound
	}
	ok, err := s.CanManageGroup(c, group)
	if err != nil {
		return err
	}
	if !ok {
		return fiber.ErrForbidden
	}
	var req protocol.AgentProfileRequest
	if !core.ReadJSON(c, &req) {
		return fiber.ErrBadRequest
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || len(req.Name) > 120 {
		return fiber.NewError(fiber.StatusBadRequest, "profile name is required")
	}
	cfg := configuration.NormalizeAgentConfig(req.Settings)
	if err := configuration.ValidateAgentConfig(cfg); err != nil {
		return err
	}
	raw, _ := json.Marshal(cfg)
	var newVer int
	if err := s.DB.Raw(`update agent_profiles set name=?, description=?, settings=?::jsonb, version=version+1, updated_at=now()
 where id=? and deleted_at is null returning version`, req.Name, strings.TrimSpace(req.Description), string(raw), id).Scan(&newVer).Error; err != nil {
		return err
	}
	user := core.Current(c).Username
	note := strings.TrimSpace(req.Note)
	if note == "" {
		note = "Updated configuration"
	}
	_ = s.DB.Exec(`insert into agent_profile_revisions(profile_id,version,settings,note,created_by)
 values(?,?,?::jsonb,?,?)`, id, newVer, string(raw), note, user).Error
	s.RecordAudit(user, 0, "profile.update "+group+"/"+req.Name+"@v"+strconv.Itoa(newVer), "", "ok", "")
	return s.loadProfileDetail(c, id)
}

func (s *Handler) deleteProfile(c fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	var group, name string
	row := s.DB.Raw("select group_name, name from agent_profiles where id=? and deleted_at is null", id).Row()
	if err := row.Scan(&group, &name); err != nil {
		return fiber.ErrNotFound
	}
	ok, err := s.CanManageGroup(c, group)
	if err != nil {
		return err
	}
	if !ok {
		return fiber.ErrForbidden
	}
	if err := s.DB.Exec("update agent_profiles set deleted_at=now() where id=?", id).Error; err != nil {
		return err
	}
	s.RecordAudit(core.Current(c).Username, 0, "profile.delete "+group+"/"+name, "", "ok", "")
	return nil
}

func (s *Handler) applyProfile(c fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	var group, name string
	var ver int
	row := s.DB.Raw("select group_name, name, version from agent_profiles where id=? and deleted_at is null", id).Row()
	if err := row.Scan(&group, &name, &ver); err != nil {
		return fiber.ErrNotFound
	}
	ok, err := s.CanManageGroup(c, group)
	if err != nil {
		return err
	}
	if !ok {
		return fiber.ErrForbidden
	}
	var req protocol.ApplyProfileRequest
	_ = core.ReadJSON(c, &req)
	query := "update devices set profile_version=?, config_sync_status='pending', config_sync_error='' where profile_id=?"
	args := []any{ver, id}
	if req.OnlyOutdated {
		query += " and profile_version<?"
		args = append(args, ver)
	}
	res := s.DB.Exec(query, args...)
	if res.Error != nil {
		return res.Error
	}
	s.RecordAudit(core.Current(c).Username, 0, "profile.apply "+group+"/"+name+"@v"+strconv.Itoa(ver), "", "ok", "")
	s.Changes.Notify()
	return c.JSON(fiber.Map{"updated": res.RowsAffected, "version": ver})
}
