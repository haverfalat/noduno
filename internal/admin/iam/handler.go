package iam

import (
	"fyne.io/fyne/v2"
	"noduno/internal/admin/state"
)

type Handler struct{ *state.Env }

func (b *Handler) Page() fyne.CanvasObject { return b.iamPage() }
