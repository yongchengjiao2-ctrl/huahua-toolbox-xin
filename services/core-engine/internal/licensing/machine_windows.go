//go:build windows

package licensing

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const (
	hkeyLocalMachine = uintptr(0x80000002)
	keyQueryValue    = uint32(0x0001)
	keyWow6464Key    = uint32(0x0100)
)

var (
	modAdvapi32            = syscall.NewLazyDLL("advapi32.dll")
	procRegOpenKeyExW      = modAdvapi32.NewProc("RegOpenKeyExW")
	procRegQueryValueExW   = modAdvapi32.NewProc("RegQueryValueExW")
	procRegCloseKey        = modAdvapi32.NewProc("RegCloseKey")
	modKernel32            = syscall.NewLazyDLL("kernel32.dll")
	procGetVolumeInfoW     = modKernel32.NewProc("GetVolumeInformationW")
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

	// 1. HKLM\SOFTWARE\Microsoft\Cryptography -> MachineGuid via fast Win32 syscall (<0.5ms)
	traits.MachineGUID = readHKLMStringValue(`SOFTWARE\Microsoft\Cryptography`, "MachineGuid")
	if traits.MachineGUID == "" {
		traits.MachineGUID = fallbackRegQueryMachineGUID(55 * time.Millisecond)
	}

	// 2. System Drive Volume Serial Number via kernel32!GetVolumeInformationW (<0.3ms)
	sysDrive := strings.TrimSpace(os.Getenv("SystemDrive"))
	if sysDrive == "" {
		sysDrive = "C:"
	}
	if !strings.HasSuffix(sysDrive, `\`) {
		sysDrive += `\`
	}
	traits.VolumeSerial = queryVolumeSerialNumber(sysDrive)

	// 3. CPU & Motherboard / BIOS traits via HKLM\HARDWARE\DESCRIPTION\System (<0.5ms, zero WMI hang)
	cpuName := readHKLMStringValue(`HARDWARE\DESCRIPTION\System\CentralProcessor\0`, "ProcessorNameString")
	cpuID := readHKLMStringValue(`HARDWARE\DESCRIPTION\System\CentralProcessor\0`, "Identifier")
	traits.CPUIdentifier = strings.TrimSpace(cpuName + "|" + cpuID)

	boardMfg := readHKLMStringValue(`HARDWARE\DESCRIPTION\System\BIOS`, "BaseBoardManufacturer")
	boardProd := readHKLMStringValue(`HARDWARE\DESCRIPTION\System\BIOS`, "BaseBoardProduct")
	sysProd := readHKLMStringValue(`HARDWARE\DESCRIPTION\System\BIOS`, "SystemProductName")
	traits.BoardIdentity = strings.TrimSpace(boardMfg + "|" + boardProd + "|" + sysProd)

	return traits
}

func readHKLMStringValue(subKey, valueName string) string {
	subKeyPtr, err := syscall.UTF16PtrFromString(subKey)
	if err != nil {
		return ""
	}
	valNamePtr, err := syscall.UTF16PtrFromString(valueName)
	if err != nil {
		return ""
	}

	var hKey uintptr
	ret, _, _ := procRegOpenKeyExW.Call(
		hkeyLocalMachine,
		uintptr(unsafe.Pointer(subKeyPtr)),
		0,
		uintptr(keyQueryValue|keyWow6464Key),
		uintptr(unsafe.Pointer(&hKey)),
	)
	if ret != 0 {
		ret, _, _ = procRegOpenKeyExW.Call(
			hkeyLocalMachine,
			uintptr(unsafe.Pointer(subKeyPtr)),
			0,
			uintptr(keyQueryValue),
			uintptr(unsafe.Pointer(&hKey)),
		)
		if ret != 0 {
			return ""
		}
	}
	defer procRegCloseKey.Call(hKey)

	var valType uint32
	var bufLen uint32 = 512
	buf := make([]uint16, 256)
	ret, _, _ = procRegQueryValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(valNamePtr)),
		0,
		uintptr(unsafe.Pointer(&valType)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&bufLen)),
	)
	if ret != 0 || bufLen == 0 {
		return ""
	}
	u16Count := int(bufLen / 2)
	if u16Count > len(buf) {
		u16Count = len(buf)
	}
	return strings.TrimSpace(syscall.UTF16ToString(buf[:u16Count]))
}

func queryVolumeSerialNumber(rootPath string) string {
	rootPtr, err := syscall.UTF16PtrFromString(rootPath)
	if err != nil {
		return ""
	}
	var serial uint32
	var maxCompLen uint32
	var fsFlags uint32
	r1, _, _ := procGetVolumeInfoW.Call(
		uintptr(unsafe.Pointer(rootPtr)),
		0,
		0,
		uintptr(unsafe.Pointer(&serial)),
		uintptr(unsafe.Pointer(&maxCompLen)),
		uintptr(unsafe.Pointer(&fsFlags)),
		0,
		0,
	)
	if r1 == 0 || serial == 0 {
		return ""
	}
	return fmt.Sprintf("%08X", serial)
}

func fallbackRegQueryMachineGUID(timeout time.Duration) string {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "reg", "query", `HKLM\SOFTWARE\Microsoft\Cryptography`, "/v", "MachineGuid")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(strings.ToLower(line), "machineguid") {
			fields := strings.Fields(line)
			if len(fields) >= 3 {
				return strings.TrimSpace(fields[len(fields)-1])
			}
		}
	}
	return ""
}
