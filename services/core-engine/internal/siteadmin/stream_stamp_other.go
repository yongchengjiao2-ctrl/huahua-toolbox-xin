//go:build !linux

package siteadmin

import "os"

func sameReleaseFile(a, b os.FileInfo) bool { return false }
