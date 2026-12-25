//go:build windows && !amd64

package camera

import "fmt"

func streamCameraMF(_, _, _ int, _ func() int, _ <-chan struct{}, _ func(w, h int, jpg []byte) bool) error {
	return fmt.Errorf("media foundation unsupported on this architecture")
}
