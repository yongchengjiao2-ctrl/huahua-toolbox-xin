//go:build !windows

package licensing

import (
	"os"
	"runtime"
	"strings"
)

type rawHardwareTraits struct {
	MachineGUID   string
	VolumeSerial  string
	CPUIdentifier string
	BoardIdentity string
	Hostname      string
}

func collectPlatformHardwareTraits() rawHardwareTraits {
	var traits rawHardwareTraits
	traits.Hostname, _ = os.Hostname()
	for _, p := range []string{"/etc/machine-id", "/var/lib/dbus/machine-id"} {
		if raw, err := os.ReadFile(p); err == nil && strings.TrimSpace(string(raw)) != "" {
			traits.MachineGUID = strings.TrimSpace(string(raw))
			break
		}
	}
	traits.CPUIdentifier = runtime.GOOS + "/" + runtime.GOARCH
	return traits
}
