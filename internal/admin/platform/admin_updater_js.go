//go:build js

package platform

import "errors"

func SelfUpdateAdmin(_, _ string) error {
	return errors.New("browser console updates automatically on page reload")
}

func RelaunchAdmin() error {
	return nil
}
