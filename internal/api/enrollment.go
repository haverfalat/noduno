package api

import (
	"crypto/rand"
	"math"
	"strings"

	"github.com/gofiber/fiber/v3"

	"noduno/internal/protocol"
)

func (s server) invite(c fiber.Ctx) error {
	var group string
	if !read(c, &group) {
		return fiber.ErrBadRequest
	}
	code := rand.Text()
	result := s.db.Exec(`insert into invites(digest,team,issuer)
 select ?,name,? from (?) as allowed where name=?`, digest(code), current(c).Username, s.groups(c, true).Select("name"), group)
	if err := changed(result, fiber.ErrForbidden); err != nil {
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

// enroll consumes the invite and registers the device in one statement.
func (s server) enroll(c fiber.Ctx) error {
	var m protocol.Machine
	if !read(c, &m) || !validMachine(m) {
		return fiber.ErrBadRequest
	}
	token := rand.Text()
	result := s.db.Exec(`with used as (
 delete from invites where digest=? and expires>now() returning team,issuer
 ), allowed as (
 select used.team from used join users u on u.username=used.issuer
 left join memberships mb on mb.username=used.issuer and mb.team=used.team
 where u.admin or mb.role='operator'
 union all
 select name from groups where token=? limit 1
 )
 insert into devices(uid,team,digest,host,os,arch,cpus,username,memory,version,lastip)
 select nullif(?,''),team,?,?,?,?,?,?,?,?,? from allowed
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
  revoked_at=null,
  seen=now()`,
		bearer(c), bearer(c), m.UID, digest(token), m.Host, m.OS, m.Arch, m.CPUs, m.Username, m.Memory, m.Version, c.IP())
	if err := changed(result, fiber.ErrUnauthorized); err != nil {
		return err
	}
	return c.JSON(token)
}

func (s server) heartbeat(c fiber.Ctx) error {
	result := s.db.Exec("update devices set seen=now() where digest=?", bearer(c))
	return changed(result, fiber.ErrUnauthorized)
}

func (s server) machine(c fiber.Ctx) error {
	var m protocol.Machine
	if !read(c, &m) || !validMachine(m) {
		return fiber.ErrBadRequest
	}
	return changed(s.db.Exec("update devices set host=?,os=?,arch=?,cpus=?,username=?,memory=?,version=? where digest=?", m.Host, m.OS, m.Arch, m.CPUs, m.Username, m.Memory, m.Version, bearer(c)), fiber.ErrUnauthorized)
}

// deploy retries safely when the server enrolled a device but the response or
// local token write was interrupted. The group credential cannot move devices.
func (s server) deploy(c fiber.Ctx) error {
	var m protocol.Machine
	if !read(c, &m) || !validMachine(m) || m.UID == "" {
		return fiber.ErrBadRequest
	}
	token := rand.Text()
	result := s.db.Exec(`insert into devices(uid,team,digest,host,os,arch,cpus,username,memory,version,lastip)
 select ?,name,?,?,?,?,?,?,?,?,? from groups where token=?
 on conflict(uid) where uid is not null do update set digest=excluded.digest
 where devices.team=excluded.team`,
		m.UID, digest(token), m.Host, m.OS, m.Arch, m.CPUs, m.Username, m.Memory, m.Version, c.IP(), bearer(c))
	if err := changed(result, fiber.ErrUnauthorized); err != nil {
		return err
	}
	return c.JSON(token)
}
