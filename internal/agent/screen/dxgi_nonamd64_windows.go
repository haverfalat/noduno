//go:build windows && !amd64

package screen

import (
	"fmt"
	"image"
)

func captureDXGI(_ winRect, _ float64) (*image.RGBA, error) {
	return nil, fmt.Errorf("dxgi unsupported on this architecture")
}
