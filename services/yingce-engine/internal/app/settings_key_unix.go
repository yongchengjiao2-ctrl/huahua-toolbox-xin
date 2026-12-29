//go:build !windows

package app

import (
	"os"
	"path/filepath"
)

func createSettingsKeyFile(path string, temporary bool) (*os.File, error) {
	if temporary {
		return os.CreateTemp(filepath.Dir(path), ".settings-key-*")
	}
	return os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
}
