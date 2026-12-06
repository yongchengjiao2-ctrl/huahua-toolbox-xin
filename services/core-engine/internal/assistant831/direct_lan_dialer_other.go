//go:build !windows

package assistant831

import "syscall"

func discoverOSAdapterMeta() map[string]windowsAdapterMeta {
	return nil
}

func bindOSUnicastIF(_, _ string, _ syscall.RawConn, _ int) error {
	return nil
}
