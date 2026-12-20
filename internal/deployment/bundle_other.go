//go:build !darwin

package deployment

import "path/filepath"

func supervisorExecutable(root string, _ bool) string {
	return filepath.Join(root, "supervisor"+extension())
}

func prepareBundle(root, src string, _ bool) error {
	return Copy(src, filepath.Join(root, "supervisor"+extension()))
}
