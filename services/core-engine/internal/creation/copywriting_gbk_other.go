//go:build !windows

package creation

import (
	"bytes"
	"os/exec"
)

func decodeGBKCP936(raw []byte) (string, bool) {
	if len(raw) == 0 {
		return "", true
	}
	cmd := exec.Command("iconv", "-f", "GBK", "-t", "UTF-8")
	cmd.Stdin = bytes.NewReader(raw)
	out, err := cmd.Output()
	if err != nil {
		return "", false
	}
	return string(out), true
}
