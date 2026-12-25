package network

import (
	"noduno/internal/admin/state"
	"noduno/internal/admin/ui"
)

type Handler struct{ *state.Env }

func platform(osName string) string { return ui.FormatOS(osName) }
