//go:build windows

package assistant831

import (
	"context"
	"encoding/binary"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

const winIPUnicastIF = 31

func discoverOSAdapterMeta() map[string]windowsAdapterMeta {
	ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer cancel()

	cmd := exec.CommandContext(ctx, "ipconfig", "/all")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	if err != nil || len(out) == 0 {
		return nil
	}
	return parseIPconfigAllOutput(string(out))
}

func bindOSUnicastIF(network, _ string, rc syscall.RawConn, ifIndex int) error {
	if ifIndex <= 0 || rc == nil {
		return nil
	}
	if !strings.HasPrefix(network, "tcp") && !strings.HasPrefix(network, "udp") {
		return nil
	}
	if strings.HasSuffix(network, "6") {
		return nil
	}
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], uint32(ifIndex))
	netOrderVal := int(binary.LittleEndian.Uint32(b[:]))

	_ = rc.Control(func(fd uintptr) {
		// Best-effort IP_UNICAST_IF to force outbound routing through the physical NIC
		// even when a TUN adapter (Clash Meta) holds a metric-0 default route.
		_ = syscall.SetsockoptInt(syscall.Handle(fd), syscall.IPPROTO_IP, winIPUnicastIF, netOrderVal)
	})
	return nil
}
