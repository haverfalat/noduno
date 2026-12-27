package auth

import (
	"crypto/rand"
	"math"
	"noduno/internal/api/core"
	"strings"

	"github.com/gofiber/fiber/v3"

	"noduno/pkg/protocol"
)

func (s *Handler) invite(c fiber.Ctx) error {
	var group string
	if !core.ReadJSON(c, &group) {
		return fiber.ErrBadRequest
	}
	code := rand.Text()
	result := s.DB.Exec(`insert into invites(digest,team,issuer)
 select ?,name,? from (?) as allowed where name=?`, core.Digest(code), core.Current(c).Username, s.Groups(c, true).Select("name"), group)
	if err := core.Changed(result, fiber.ErrForbidden); err != nil {
		return err
	}
	return c.JSON(code)
}

func validMachine(m protocol.Machine) bool {
	return strings.TrimSpace(m.Host) != "" && len(m.Host) <= 255 &&
		name.MatchString(m.OS) && name.MatchString(m.Arch) &&
		m.CPUs >= 1 && m.CPUs <= 65536 && m.Memory <= math.MaxInt64 &&
		len(m.UID) <= 255 && len(m.Username) <= 255 && len(m.Version) <= 255 &&
		!strings.ContainsRune(m.Host+m.UID+m.Username+m.Version, 0)
}

func (s *Handler) enroll(c fiber.Ctx) error {
	var m protocol.Machine
	if !core.ReadJSON(c, &m) || !validMachine(m) {
		return fiber.ErrBadRequest
	}
	token := rand.Text()
	installID := m.InstallID
	if installID == "" {
		installID = protocol.NewID()
	}
	result := s.DB.Exec(`with used as (
 delete from invites where digest=? and expires>now() returning team,issuer
 ), allowed as (
 select used.team from used join users u on u.username=used.issuer
 left join memberships mb on mb.username=used.issuer and mb.team=used.team
 where u.admin or mb.role='operator'
 union all
 select name from groups where token=? limit 1
 )
 insert into devices(uid,team,digest,host,os,arch,cpus,username,memory,version,lastip,install_id)
 select nullif(?,''),team,?,?,?,?,?,?,?,?,?,? from allowed
 on conflict (uid) where uid is not null do update set
  team=excluded.team,
  digest=excluded.digest,
  host=excluded.host,
  os=excluded.os,
  arch=excluded.arch,
  cpus=excluded.cpus,
  username=excluded.username,
  memory=excluded.memory,
  version=excluded.version,
  lastip=excluded.lastip,
  install_id=coalesce(nullif(devices.install_id,''),excluded.install_id),
  revoked_at=null,
  seen=now()`,
		core.Bearer(c), core.Bearer(c), m.UID, core.Digest(token), m.Host, m.OS, m.Arch, m.CPUs, m.Username, m.Memory, m.Version, c.IP(), installID)
	if err := core.Changed(result, fiber.ErrUnauthorized); err != nil {
		return err
	}
	return c.JSON(token)
}

func (s *Handler) heartbeat(c fiber.Ctx) error {
	result := s.DB.Exec("update devices set seen=now(), lastip=? where digest=?", c.IP(), core.Bearer(c))
	return core.Changed(result, fiber.ErrUnauthorized)
}

func (s *Handler) machine(c fiber.Ctx) error {
	var m protocol.Machine
	if !core.ReadJSON(c, &m) || !validMachine(m) {
		return fiber.ErrBadRequest
	}
	return core.Changed(s.DB.Exec(`update devices set host=?,os=?,arch=?,cpus=?,username=?,memory=?,version=?,lastip=?,
 profile_id=coalesce(nullif(?,0),profile_id),
 profile_version=case when profile_version=0 and ?>0 then ? else profile_version end,
 install_id=case when install_id='' and ?<>'' then ? else install_id end
 where digest=?`, m.Host, m.OS, m.Arch, m.CPUs, m.Username, m.Memory, m.Version, c.IP(),
		m.ProfileID, m.ProfileVersion, m.ProfileVersion, m.InstallID, m.InstallID, core.Bearer(c)), fiber.ErrUnauthorized)
}

func (s *Handler) deploy(c fiber.Ctx) error {
	var m protocol.Machine
	if !core.ReadJSON(c, &m) || !validMachine(m) || m.UID == "" {
		return fiber.ErrBadRequest
	}
	token := rand.Text()
	result := s.DB.Exec(`insert into devices(uid,team,digest,host,os,arch,cpus,username,memory,version,lastip)
 select ?,name,?,?,?,?,?,?,?,?,? from groups where token=?
 on conflict(uid) where uid is not null do update set digest=excluded.digest
 where devices.team=excluded.team`,
		m.UID, core.Digest(token), m.Host, m.OS, m.Arch, m.CPUs, m.Username, m.Memory, m.Version, c.IP(), core.Bearer(c))
	if err := core.Changed(result, fiber.ErrUnauthorized); err != nil {
		return err
	}
	return c.JSON(token)
}
