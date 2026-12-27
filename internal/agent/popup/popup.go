package popup

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/ncruces/zenity"
	"github.com/skratchdot/open-golang/open"

	"noduno/pkg/protocol"
)

func safeURL(u string) bool {
	u = strings.TrimSpace(u)
	return strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://")
}

func OpenWinURLDirect(rawURL string) error {
	u, err := protocol.WebsiteURL(rawURL)
	if err != nil {
		return err
	}
	return open.Start(u.String())
}

func ShowDirect(req protocol.PopupRequest) (protocol.PopupResult, error) {
	if req.AutoOpen {
		rawURL := strings.TrimSpace(req.LinkURL)
		if rawURL == "" {
			rawURL = strings.TrimSpace(req.ActionURL)
		}
		if err := OpenWinURLDirect(rawURL); err != nil {
			return protocol.PopupResult{}, err
		}
		return protocol.PopupResult{Clicked: "Open", OpenedLink: true}, nil
	}
	if req.Title == "" {
		req.Title = "Noduno"
	}
	if len(req.Buttons) == 0 {
		req.Buttons = []string{"OK"}
	}

	ctx := context.Background()
	var cancel context.CancelFunc
	if req.TimeoutSec > 0 {
		ctx, cancel = context.WithTimeout(ctx, time.Duration(req.TimeoutSec)*time.Second)
		defer cancel()
	}

	opts := []zenity.Option{
		zenity.Context(ctx),
		zenity.Title(req.Title),
		zenity.OKLabel(req.Buttons[0]),
		zenity.Modal(),
	}
	doneFG := make(chan struct{})
	defer close(doneFG)
	go bringPopupToForeground(doneFG)
	if len(req.Buttons) > 1 {
		opts = append(opts, zenity.CancelLabel(req.Buttons[1]))
	}
	if len(req.Buttons) > 2 {
		opts = append(opts, zenity.ExtraButton(req.Buttons[2]))
	}

	msg := req.Message
	if safeURL(req.LinkURL) {
		if req.LinkText != "" {
			msg += "\n\n" + req.LinkText + ": " + req.LinkURL
		} else {
			msg += "\n\n" + req.LinkURL
		}
	}

	var res protocol.PopupResult
	switch {
	case req.InputPrompt:
		text, err := zenity.Entry(msg, opts...)
		switch {
		case err == nil:
			res.Clicked = req.Buttons[0]
			res.Input = text
		case errors.Is(err, context.DeadlineExceeded):
			res.Clicked = "timeout"
		case errors.Is(err, zenity.ErrExtraButton) && len(req.Buttons) > 2:
			res.Clicked = req.Buttons[2]
		case errors.Is(err, zenity.ErrCanceled) && len(req.Buttons) > 1:
			res.Clicked = req.Buttons[1]
		default:
			res.Clicked = "closed"
		}
	case len(req.Buttons) > 1:
		err := zenity.Question(msg, opts...)
		switch {
		case err == nil:
			res.Clicked = req.Buttons[0]
		case errors.Is(err, context.DeadlineExceeded):
			res.Clicked = "timeout"
		case errors.Is(err, zenity.ErrExtraButton) && len(req.Buttons) > 2:
			res.Clicked = req.Buttons[2]
		case errors.Is(err, zenity.ErrCanceled):
			res.Clicked = req.Buttons[1]
		default:
			res.Clicked = "closed"
		}
	default:
		var err error
		switch req.Icon {
		case "warning":
			err = zenity.Warning(msg, opts...)
		case "error":
			err = zenity.Error(msg, opts...)
		default:
			err = zenity.Info(msg, opts...)
		}
		switch {
		case err == nil:
			res.Clicked = req.Buttons[0]
		case errors.Is(err, context.DeadlineExceeded):
			res.Clicked = "timeout"
		default:
			res.Clicked = "closed"
		}
	}

	if safeURL(req.ActionURL) && (res.Clicked == req.Buttons[0] || strings.EqualFold(res.Clicked, "ok")) {
		if OpenWinURLDirect(req.ActionURL) == nil {
			res.OpenedLink = true
		}
	}
	return res, nil
}
