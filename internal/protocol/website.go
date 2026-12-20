package protocol

import (
	"errors"
	"net/url"
	"strings"
)

// WebsiteURL validates a saved link before it is opened on any platform.
func WebsiteURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, errors.New("enter an HTTP or HTTPS website address")
	}
	return u, nil
}
