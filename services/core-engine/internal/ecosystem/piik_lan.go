package ecosystem

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const DefaultPiikLANPort = 18787

type LANInterfaceInfo struct {
	Name      string `json:"name"`
	IP        string `json:"ip"`
	CIDR      string `json:"cidr,omitempty"`
	Subnet    string `json:"subnet"` // "192.168.x.x" | "10.x.x.x" | "172.16-31.x.x"
	Preferred bool   `json:"preferred"`
	IsVirtual bool   `json:"isVirtual"`
}

type PiikLANLaunchSpec struct {
	ExePath    string   `json:"exePath"`
	WorkDir    string   `json:"workDir"`
	Args       []string `json:"args"`
	LANAddress string   `json:"lanAddress"`
	Port       int      `json:"port"`
	LANURL     string   `json:"lanUrl"`
	HostURL    string   `json:"hostUrl"`
}

type PiikLANStatus struct {
	Detected           bool               `json:"detected"`
	ExePath            string             `json:"exePath"`
	PiikDir            string             `json:"piikDir"`
	CaptureExeDetected bool               `json:"captureExeDetected"`
	EnableLanScript    string             `json:"enableLanScript,omitempty"`
	Running            bool               `json:"running"`
	PID                int                `json:"pid,omitempty"`
	LANAddress         string             `json:"lanAddress"`
	Port               int                `json:"port"`
	LANURL             string             `json:"lanUrl"`
	HostURL            string             `json:"hostUrl"`
	QRURL              string             `json:"qrUrl"`
	PreferredAddress   string             `json:"preferredAddress"`
	Interfaces         []LANInterfaceInfo `json:"interfaces"`
	StartedAt          string             `json:"startedAt,omitempty"`
}

// IsPrivateRFC1918IPv4 strictly returns true only for routable private LAN IPv4 addresses:
// 192.168.x.x, 10.x.x.x, and 172.16.0.0 - 172.31.255.255 (excluding 127.x.x.x loopback, 169.254.x.x, .0/.255).
func IsPrivateRFC1918IPv4(ip net.IP) bool {
	if ip == nil {
		return false
	}
	v4 := ip.To4()
	if v4 == nil {
		return false
	}
	if v4.IsLoopback() || v4.IsUnspecified() || v4.IsMulticast() || v4.IsLinkLocalUnicast() || v4.IsLinkLocalMulticast() {
		return false
	}
	if v4[3] == 0 || v4[3] == 255 {
		return false
	}
	if v4[0] == 192 && v4[1] == 168 {
		return true
	}
	if v4[0] == 10 {
		return true
	}
	if v4[0] == 172 && v4[1] >= 16 && v4[1] <= 31 {
		return true
	}
	return false
}

func privateSubnetClass(ip net.IP) string {
	v4 := ip.To4()
	if v4 == nil {
		return ""
	}
	switch {
	case v4[0] == 192 && v4[1] == 168:
		return "192.168.x.x"
	case v4[0] == 10:
		return "10.x.x.x"
	case v4[0] == 172 && v4[1] >= 16 && v4[1] <= 31:
		return "172.16-31.x.x"
	default:
		return ""
	}
}

func isLikelyVirtualNICName(name string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	if low == "" {
		return false
	}
	virtualTokens := []string{
		"loopback", "vethernet", "hyper-v", "wsl", "docker", "vmware", "vmnet",
		"virtualbox", "vbox", "npcap", "bluetooth", "teredo", "isatap",
		"tailscale", "zerotier", "radmin", "wintun", "wireguard", "clash",
		"sing-box", "mihomo", "tap-windows", "openvpn", "hamachi", "meta",
		"host-only", "pseudo", "tunnel", "utun",
	}
	for _, tok := range virtualTokens {
		if strings.Contains(low, tok) {
			return true
		}
	}
	return false
}

type rawNICCandidate struct {
	Name  string
	Flags net.Flags
	IP    net.IP
	CIDR  string
}

// ListPrivateLANInterfaces enumerates all real active private RFC1918 IPv4 LAN NICs on this host,
// excluding loopback (127.0.0.1), down interfaces, link-local, and virtual adapters when physical NICs exist.
func ListPrivateLANInterfaces() []LANInterfaceInfo {
	return listPrivateLANInterfaces(hostNICs)
}

// listPrivateLANInterfaces 的网卡来源可替换，测试用固定数据走完整流程。
func listPrivateLANInterfaces(nics func() []rawNICCandidate) []LANInterfaceInfo {
	return filterPrivateLANInterfaces(nics())
}

func (s *Service) lanInterfaces() []LANInterfaceInfo {
	if s.nics != nil {
		return listPrivateLANInterfaces(s.nics)
	}
	return ListPrivateLANInterfaces()
}

// hostNICs 读出这台机器的全部网卡地址，不做筛选。
func hostNICs() []rawNICCandidate {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var cands []rawNICCandidate
	for _, iface := range ifaces {
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			var cidr string
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
				cidr = v.String()
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil {
				continue
			}
			cands = append(cands, rawNICCandidate{
				Name:  iface.Name,
				Flags: iface.Flags,
				IP:    ip,
				CIDR:  cidr,
			})
		}
	}
	return cands
}

func filterPrivateLANInterfaces(cands []rawNICCandidate) []LANInterfaceInfo {
	seen := make(map[string]bool)
	var physical []LANInterfaceInfo
	var virtual []LANInterfaceInfo

	for _, c := range cands {
		if c.Flags&net.FlagUp == 0 {
			continue
		}
		if c.Flags&net.FlagLoopback != 0 {
			continue
		}
		v4 := c.IP.To4()
		if !IsPrivateRFC1918IPv4(v4) {
			continue
		}
		ipStr := v4.String()
		if seen[ipStr] {
			continue
		}
		seen[ipStr] = true

		isVirt := isLikelyVirtualNICName(c.Name) || (c.Flags&net.FlagPointToPoint != 0)
		info := LANInterfaceInfo{
			Name:      c.Name,
			IP:        ipStr,
			CIDR:      c.CIDR,
			Subnet:    privateSubnetClass(v4),
			IsVirtual: isVirt,
		}
		if isVirt {
			virtual = append(virtual, info)
		} else {
			physical = append(physical, info)
		}
	}

	sortLAN := func(list []LANInterfaceInfo) {
		sort.Slice(list, func(i, j int) bool {
			ri, rj := lanSubnetRank(list[i].IP), lanSubnetRank(list[j].IP)
			if ri != rj {
				return ri < rj
			}
			return list[i].IP < list[j].IP
		})
	}
	sortLAN(physical)
	sortLAN(virtual)

	// Prefer physical LAN interfaces; only expose virtual RFC1918 NICs if no physical LAN NIC is active.
	out := physical
	if len(out) == 0 {
		out = virtual
	}
	if len(out) > 0 {
		out[0].Preferred = true
	}
	return out
}

func lanSubnetRank(ipStr string) int {
	switch {
	case strings.HasPrefix(ipStr, "192.168."):
		return 1
	case strings.HasPrefix(ipStr, "10."):
		return 2
	case strings.HasPrefix(ipStr, "172."):
		return 3
	default:
		return 9
	}
}

func (s *Service) SetPiikExeOverride(exePath string) {
	s.mu.Lock()
	s.overrides.PiikExe = strings.TrimSpace(exePath)
	s.mu.Unlock()
}

// BuildPiikLANLaunchSpec validates piik-app.exe and builds the real LAN bind launch spec
// (`--local --lan-address <private_ipv4> --port <port>`), strictly forbidding loopback 127.0.0.1!
func (s *Service) BuildPiikLANLaunchSpec(lanAddress string, port int) (*PiikLANLaunchSpec, error) {
	exe := s.DiscoverPiikExe()
	if exe == "" {
		return nil, fmt.Errorf("%w: 未在本机检测到 Piik 程序 (tools\\piik\\piik-app.exe)", ErrEcoNotFound)
	}
	if port <= 0 {
		port = DefaultPiikLANPort
	}
	if port < 1024 || port > 65535 {
		return nil, fmt.Errorf("%w: 端口 %d 超出合法范围 (1024..65535)", ErrEcoBadInput, port)
	}

	chosen := strings.TrimSpace(lanAddress)
	if chosen == "" {
		ifaces := s.lanInterfaces()
		if len(ifaces) == 0 {
			return nil, fmt.Errorf("%w: 未检测到可用的局域网私网 IPv4 网卡（192.168.x.x / 10.x.x.x / 172.16-31.x.x），请检查网络连接", ErrEcoBadInput)
		}
		chosen = ifaces[0].IP
	}

	parsed := net.ParseIP(chosen)
	if parsed == nil || !IsPrivateRFC1918IPv4(parsed) {
		return nil, fmt.Errorf("%w: 拒绝绑定非局域网地址 %q（禁止仅绑定 127.0.0.1，必须选择本机私网 IPv4 网卡）", ErrEcoBadInput, chosen)
	}
	lanIP := parsed.To4().String()

	return &PiikLANLaunchSpec{
		ExePath:    exe,
		WorkDir:    filepath.Dir(exe),
		Args:       []string{"--local", "--lan-address", lanIP, "--port", strconv.Itoa(port)},
		LANAddress: lanIP,
		Port:       port,
		LANURL:     fmt.Sprintf("http://%s:%d", lanIP, port),
		HostURL:    fmt.Sprintf("http://127.0.0.1:%d/?lang=zh-CN#piik-client=1", port),
	}, nil
}

// GetPiikLANStatus returns detected piik-app.exe info, all real private IPv4 LAN interfaces, and live process status.
func (s *Service) GetPiikLANStatus() PiikLANStatus {
	exe := s.DiscoverPiikExe()
	ifaces := s.lanInterfaces()
	pref := ""
	if len(ifaces) > 0 {
		pref = ifaces[0].IP
	}

	st := PiikLANStatus{
		Detected:         exe != "",
		ExePath:          exe,
		Port:             DefaultPiikLANPort,
		PreferredAddress: pref,
		LANAddress:       pref,
		Interfaces:       ifaces,
	}
	if exe != "" {
		dir := filepath.Dir(exe)
		st.PiikDir = dir
		capExe := filepath.Join(dir, "runtime", "native", "piik-capture.exe")
		if fi, err := os.Stat(capExe); err == nil && !fi.IsDir() {
			st.CaptureExeDetected = true
		}
		script := filepath.Join(dir, "Enable-Lan.ps1")
		if fi, err := os.Stat(script); err == nil && !fi.IsDir() {
			st.EnableLanScript = script
		}
	}

	s.procMu.Lock()
	running := s.piikCmd != nil && s.piikPID > 0
	if running {
		st.Running = true
		st.PID = s.piikPID
		if s.piikLANIP != "" {
			st.LANAddress = s.piikLANIP
		}
		if s.piikPort > 0 {
			st.Port = s.piikPort
		}
		if !s.piikStartedAt.IsZero() {
			st.StartedAt = s.piikStartedAt.Format(time.RFC3339)
		}
	}
	s.procMu.Unlock()

	if st.LANAddress != "" {
		st.LANURL = fmt.Sprintf("http://%s:%d", st.LANAddress, st.Port)
		st.HostURL = fmt.Sprintf("http://127.0.0.1:%d/?lang=zh-CN#piik-client=1", st.Port)
		st.QRURL = "/api/v1/ecosystem/piik/lan/qr?url=" + url.QueryEscape(st.LANURL)
	}
	return st
}

// StartPiikLAN launches real tools\piik\piik-app.exe bound to the selected private IPv4 LAN interface.
func (s *Service) StartPiikLAN(lanAddress string, port int) (*PiikLANStatus, error) {
	spec, err := s.BuildPiikLANLaunchSpec(lanAddress, port)
	if err != nil {
		return nil, err
	}

	s.procMu.Lock()
	if s.piikCmd != nil && s.piikPID > 0 {
		if s.piikLANIP == spec.LANAddress && s.piikPort == spec.Port {
			s.procMu.Unlock()
			st := s.GetPiikLANStatus()
			return &st, nil
		}
		// Stop previous instance bound to a different NIC/port
		oldCmd := s.piikCmd
		s.piikCmd = nil
		s.piikPID = 0
		s.procMu.Unlock()
		if oldCmd != nil && oldCmd.Process != nil {
			_ = oldCmd.Process.Kill()
		}
		time.Sleep(250 * time.Millisecond)
		s.procMu.Lock()
	}

	cmd := exec.Command(spec.ExePath, spec.Args...)
	cmd.Dir = spec.WorkDir
	if err := cmd.Start(); err != nil {
		s.procMu.Unlock()
		return nil, fmt.Errorf("启动 Piik 局域网服务失败: %w", err)
	}

	pid := 0
	if cmd.Process != nil {
		pid = cmd.Process.Pid
	}
	s.piikCmd = cmd
	s.piikPID = pid
	s.piikLANIP = spec.LANAddress
	s.piikPort = spec.Port
	s.piikStartedAt = time.Now()
	s.procMu.Unlock()

	exitedCh := make(chan error, 1)
	go func(c *exec.Cmd, p int) {
		waitErr := c.Wait()
		exitedCh <- waitErr
		s.procMu.Lock()
		if s.piikPID == p {
			s.piikCmd = nil
			s.piikPID = 0
		}
		s.procMu.Unlock()
	}(cmd, pid)

	// Probe up to 3.5 seconds for TCP listener on LAN IP or early exit
	deadline := time.Now().Add(3500 * time.Millisecond)
	for time.Now().Before(deadline) {
		select {
		case waitErr := <-exitedCh:
			return nil, fmt.Errorf("Piik 进程意外退出: %v", waitErr)
		default:
		}
		conn, dialErr := net.DialTimeout("tcp", fmt.Sprintf("%s:%d", spec.LANAddress, spec.Port), 250*time.Millisecond)
		if dialErr == nil {
			_ = conn.Close()
			break
		}
		time.Sleep(200 * time.Millisecond)
	}

	st := s.GetPiikLANStatus()
	return &st, nil
}

// StopPiikLAN terminates the managed piik-app.exe LAN process cleanly.
func (s *Service) StopPiikLAN() PiikLANStatus {
	s.procMu.Lock()
	cmd := s.piikCmd
	s.piikCmd = nil
	s.piikPID = 0
	s.procMu.Unlock()

	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	return s.GetPiikLANStatus()
}

// ============================================================================
// Pure-Go ISO/IEC 18004 Scannable QR Code SVG Generator (Versions 1..6, ECC-L)
// ============================================================================

type qrVersionSpec struct {
	version    int
	size       int
	dataCW     int
	eccCW      int
	alignCoord int // 0 if version 1
}

var qrSpecsL = []qrVersionSpec{
	{version: 1, size: 21, dataCW: 19, eccCW: 7, alignCoord: 0},
	{version: 2, size: 25, dataCW: 34, eccCW: 10, alignCoord: 18},
	{version: 3, size: 29, dataCW: 55, eccCW: 15, alignCoord: 22},
	{version: 4, size: 33, dataCW: 80, eccCW: 20, alignCoord: 26},
	{version: 5, size: 37, dataCW: 108, eccCW: 26, alignCoord: 30},
	{version: 6, size: 41, dataCW: 136, eccCW: 18, alignCoord: 34}, // 2 blocks for v6, handle v1..5 single-block cleanly
}

// RenderQRCodeSVG generates a real, scannable ISO/IEC 18004 QR Code SVG (ECC Level L, Byte mode).
func RenderQRCodeSVG(text string) (string, error) {
	payload := []byte(strings.TrimSpace(text))
	if len(payload) == 0 {
		return "", fmt.Errorf("%w: 二维码内容不能为空", ErrEcoBadInput)
	}
	if len(payload) > 106 {
		return "", fmt.Errorf("%w: 二维码内容长度超出单块容量 (max 106 bytes)", ErrEcoBadInput)
	}

	// Pick smallest single-block version (1..5, capacity up to 106 data bytes)
	var spec qrVersionSpec
	for i := 0; i < 5; i++ {
		if len(payload)+2 <= qrSpecsL[i].dataCW {
			spec = qrSpecsL[i]
			break
		}
	}
	if spec.version == 0 {
		return "", fmt.Errorf("%w: 无法匹配 QR 版本", ErrEcoBadInput)
	}

	// 1. Build bit stream: Byte mode (0100) + 8-bit length + bytes + terminator + pad bytes
	bits := make([]byte, 0, spec.dataCW*8)
	appendBits := func(val, count int) {
		for i := count - 1; i >= 0; i-- {
			bits = append(bits, byte((val>>i)&1))
		}
	}
	appendBits(0x4, 4) // Byte mode
	appendBits(len(payload), 8)
	for _, b := range payload {
		appendBits(int(b), 8)
	}
	rem := spec.dataCW*8 - len(bits)
	if rem > 4 {
		rem = 4
	}
	appendBits(0, rem)
	for len(bits)%8 != 0 {
		bits = append(bits, 0)
	}
	dataCW := make([]byte, 0, spec.dataCW)
	for i := 0; i < len(bits); i += 8 {
		var b byte
		for j := 0; j < 8; j++ {
			b = (b << 1) | bits[i+j]
		}
		dataCW = append(dataCW, b)
	}
	padSeq := []byte{0xEC, 0x11}
	for idx := 0; len(dataCW) < spec.dataCW; idx++ {
		dataCW = append(dataCW, padSeq[idx%2])
	}

	// 2. Reed-Solomon ECC over GF(256) with primitive polynomial 0x11D
	ecc := qrReedSolomonECC(dataCW, spec.eccCW)
	allCW := append(dataCW, ecc...)

	// 3. Place function patterns into matrix
	n := spec.size
	mat := make([][]int8, n)
	fn := make([][]bool, n)
	for r := 0; r < n; r++ {
		mat[r] = make([]int8, n)
		fn[r] = make([]bool, n)
	}
	setFn := func(r, c int, dark bool) {
		if r < 0 || r >= n || c < 0 || c >= n {
			return
		}
		fn[r][c] = true
		if dark {
			mat[r][c] = 1
		} else {
			mat[r][c] = 0
		}
	}
	placeFinder := func(top, left int) {
		for dr := -1; dr <= 7; dr++ {
			for dc := -1; dc <= 7; dc++ {
				r, c := top+dr, left+dc
				if r < 0 || r >= n || c < 0 || c >= n {
					continue
				}
				inOuter := dr >= 0 && dr <= 6 && dc >= 0 && dc <= 6
				dark := inOuter && (dr == 0 || dr == 6 || dc == 0 || dc == 6 || (dr >= 2 && dr <= 4 && dc >= 2 && dc <= 4))
				setFn(r, c, dark)
			}
		}
	}
	placeFinder(0, 0)
	placeFinder(0, n-7)
	placeFinder(n-7, 0)

	// Timing patterns
	for i := 8; i < n-8; i++ {
		dark := i%2 == 0
		setFn(6, i, dark)
		setFn(i, 6, dark)
	}
	// Alignment pattern (versions 2..5 have 1 alignment pattern at (alignCoord, alignCoord))
	if spec.alignCoord > 0 {
		ar, ac := spec.alignCoord, spec.alignCoord
		for dr := -2; dr <= 2; dr++ {
			for dc := -2; dc <= 2; dc++ {
				dark := dr == -2 || dr == 2 || dc == -2 || dc == 2 || (dr == 0 && dc == 0)
				setFn(ar+dr, ac+dc, dark)
			}
		}
	}
	// Reserve format info cells & dark module
	for i := 0; i <= 8; i++ {
		if !fn[8][i] {
			setFn(8, i, false)
		}
		if !fn[i][8] {
			setFn(i, 8, false)
		}
	}
	for i := n - 8; i < n; i++ {
		setFn(8, i, false)
		setFn(i, 8, false)
	}
	setFn(4*spec.version+9, 8, true) // Dark module

	// 4. Zig-zag data placement + mask 0 ((r+c)%2 == 0)
	const maskID = 0
	bitIdx := 0
	totalBits := len(allCW) * 8
	upward := true
	for col := n - 1; col >= 1; col -= 2 {
		if col == 6 {
			col = 5
		}
		for step := 0; step < n; step++ {
			r := n - 1 - step
			if !upward {
				r = step
			}
			for dx := 0; dx < 2; dx++ {
				c := col - dx
				if fn[r][c] {
					continue
				}
				var bit byte
				if bitIdx < totalBits {
					bit = (allCW[bitIdx/8] >> uint(7-(bitIdx%8))) & 1
					bitIdx++
				}
				if (r+c)%2 == 0 {
					bit ^= 1
				}
				mat[r][c] = int8(bit)
			}
		}
		upward = !upward
	}

	// 5. Write format info for ECC-L (01) + mask 0 (000) -> 15-bit BCH + XOR 0x5412
	fmtBits := qrFormatBitsL(maskID)
	getFmt := func(i int) bool { return ((fmtBits >> uint(14-i)) & 1) == 1 }
	// Top-left horizontal & vertical
	horiz := []int{0, 1, 2, 3, 4, 5, 7, 8}
	for i, c := range horiz {
		setFn(8, c, getFmt(i))
	}
	vert := []int{7, 5, 4, 3, 2, 1, 0}
	for i, r := range vert {
		setFn(r, 8, getFmt(8+i))
	}
	// Bottom-left vertical & top-right horizontal
	for i := 0; i < 7; i++ {
		setFn(n-1-i, 8, getFmt(i))
	}
	for i := 0; i < 8; i++ {
		setFn(8, n-8+i, getFmt(7+i))
	}

	// 6. Render crisp SVG with 4-module quiet zone
	const quiet = 4
	vb := n + quiet*2
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="220" height="220" shape-rendering="crispEdges">`, vb, vb))
	sb.WriteString(fmt.Sprintf(`<rect width="%d" height="%d" fill="#ffffff"/>`, vb, vb))
	sb.WriteString(`<path fill="#141318" d="`)
	for r := 0; r < n; r++ {
		for c := 0; c < n; c++ {
			if mat[r][c] == 1 {
				sb.WriteString(fmt.Sprintf("M%d %dh1v1h-1z", c+quiet, r+quiet))
			}
		}
	}
	sb.WriteString(`"/></svg>`)
	return sb.String(), nil
}

func qrFormatBitsL(mask int) int {
	// ECC Level L = 01 (binary)
	data := (0x1 << 3) | (mask & 0x7)
	rem := data << 10
	for i := 4; i >= 0; i-- {
		if (rem>>(uint(i+10)))&1 != 0 {
			rem ^= 0x537 << uint(i)
		}
	}
	return ((data << 10) | rem) ^ 0x5412
}

func qrReedSolomonECC(data []byte, eccLen int) []byte {
	gfMul := func(a, b byte) byte {
		var res byte
		for i := 0; i < 8; i++ {
			if (b & 1) != 0 {
				res ^= a
			}
			hi := (a & 0x80) != 0
			a <<= 1
			if hi {
				a ^= 0x1D
			}
			b >>= 1
		}
		return res
	}
	// Generator polynomial: prod_{i=0..eccLen-1} (x - alpha^i)
	gen := []byte{1}
	alpha := byte(1)
	for i := 0; i < eccLen; i++ {
		next := make([]byte, len(gen)+1)
		for j := range gen {
			next[j] ^= gen[j]
			next[j+1] ^= gfMul(gen[j], alpha)
		}
		gen = next
		alpha = gfMul(alpha, 2)
	}
	rem := make([]byte, eccLen)
	for _, b := range data {
		factor := b ^ rem[0]
		copy(rem, rem[1:])
		rem[eccLen-1] = 0
		for j := 0; j < eccLen; j++ {
			rem[j] ^= gfMul(gen[j+1], factor)
		}
	}
	return rem
}
