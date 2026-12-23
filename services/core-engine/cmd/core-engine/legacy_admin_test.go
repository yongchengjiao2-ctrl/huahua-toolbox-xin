package main

import (
	"os"
	"path/filepath"
	"testing"
)

// legacyAdminDir copies the legacy console without next/. Once the new console
// is built, /admin/ redirects to it, which would take the legacy browser tests
// away from the page they check.
func legacyAdminDir(t *testing.T, web string) string {
	t.Helper()
	src, dst := filepath.Join(web, "..", "webmaster-admin"), t.TempDir()
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(src, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dst, e.Name()), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dst
}
