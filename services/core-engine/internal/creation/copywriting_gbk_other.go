//go:build !windows

package creation

func decodeGBKCP936(raw []byte) (string, bool) {
	if len(raw) == 0 {
		return "", true
	}
	return "", false
}
