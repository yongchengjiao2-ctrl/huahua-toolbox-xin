//go:build !windows

package cut

func fileInUse(error) bool    { return false }
func cloudOnly(string) bool   { return false }
func mappedDrive(string) bool { return false }
