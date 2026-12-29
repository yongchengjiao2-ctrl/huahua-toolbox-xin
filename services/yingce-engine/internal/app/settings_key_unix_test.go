//go:build !windows

package app

import (
	"os"
	"testing"
)

func checkPrivateSettingsKey(t *testing.T, path string) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		t.Fatalf("key permissions = %o", info.Mode().Perm())
	}
}
