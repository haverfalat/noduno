package releases

import (
	"github.com/gofiber/fiber/v3"
	"noduno/internal/api/core"
)

type Handler struct{ *core.Env }

func (s *Handler) UpdateManifest(c fiber.Ctx) error      { return s.updateManifest(c) }
func (s *Handler) ReleaseBinary(c fiber.Ctx) error       { return s.releaseBinary(c) }
func (s *Handler) AdminUpdateManifest(c fiber.Ctx) error { return s.adminUpdateManifest(c) }
func (s *Handler) AdminReleaseBinary(c fiber.Ctx) error  { return s.adminReleaseBinary(c) }
func (s *Handler) PublicGroupBinary(c fiber.Ctx) error   { return s.publicGroupBinary(c) }
func (s *Handler) GroupBinary(c fiber.Ctx) error         { return s.groupBinary(c) }
func (s *Handler) ProfileBinary(c fiber.Ctx) error       { return s.profileBinary(c) }
func (s *Handler) PublicProfileBinary(c fiber.Ctx) error { return s.publicProfileBinary(c) }
func (s *Handler) ListReleases(c fiber.Ctx) error        { return s.listReleases(c) }
func (s *Handler) PublishRelease(c fiber.Ctx) error      { return s.publishRelease(c) }
func (s *Handler) TriggerGitHubSync(c fiber.Ctx) error   { return s.triggerGitHubSync(c) }
func (s *Handler) GitHubSyncStatus(c fiber.Ctx) error    { return s.githubSyncStatus(c) }
