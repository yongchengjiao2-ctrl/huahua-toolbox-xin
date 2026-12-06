package assistant831

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

// PhysicalLANInterface describes an active physical IPv4 network interface (Ethernet/Wi-Fi)
// that can bypass L3 TUN virtual adapters such as Clash Meta / Mihomo / Tailscale / WireGuard.
type PhysicalLANInterface struct {
	Name        string
	Description string
	IfIndex     int
	LocalIP     net.IP
	GatewayIP   net.IP
	DNSServers  []net.IP
}

type windowsAdapterMeta struct {
	Description string
	Gateways    []net.IP
	DNSServers  []net.IP
}

type lanDNSCacheEntry struct {
	ips       []net.IP
	expiresAt time.Time
}

type lanDialTraceKey struct{}

// lanDialTrace records the actual physical LAN source IP and resolved target IP used by a request.
type lanDialTrace struct {
	mu          sync.Mutex
	LocalLANIP  string
	ConnectedIP string
}

func withLANDialTrace(ctx context.Context) (context.Context, *lanDialTrace) {
	tr := &lanDialTrace{}
	return context.WithValue(ctx, lanDialTraceKey{}, tr), tr
}

func (t *lanDialTrace) record(localIP, remoteIP string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	if localIP != "" {
		t.LocalLANIP = localIP
	}
	if remoteIP != "" {
		t.ConnectedIP = remoteIP
	}
	t.mu.Unlock()
}

func (t *lanDialTrace) snapshot() (localIP, remoteIP string) {
	if t == nil {
		return "", ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.LocalLANIP, t.ConnectedIP
}

var (
	physicalLANCacheMu     sync.Mutex
	physicalLANCacheVal    *PhysicalLANInterface
	physicalLANCacheExpiry time.Time

	lanDNSCacheMu sync.RWMutex
	lanDNSCache   = make(map[string]lanDNSCacheEntry)

	reIPv4Token = regexp.MustCompile(`\b((?:25[0-5]|2[0-4]\d|1?\d?\d)(?:\.(?:25[0-5]|2[0-4]\d|1?\d?\d)){3})\b`)

	excludedAdapterKeywords = []string{
		"meta",
		"clash",
		"mihomo",
		"tun",
		"tap",
		"tailscale",
		"wireguard",
		"wiresock",
		"vethernet",
		"wsl",
		"hyper-v",
		"docker",
		"vmware",
		"virtualbox",
		"vbox",
		"zerotier",
		"loopback",
		"sing-box",
		"wintun",
		"utun",
		"vpn",
		"bluetooth",
		"isatap",
		"teredo",
		"radmin",
		"hamachi",
	}

	fallbackDirectDNS = []net.IP{
		net.IPv4(223, 5, 5, 5),
		net.IPv4(119, 29, 29, 29),
	}
)

// isExcludedVirtualIP checks whether ip4 belongs to loopback, link-local (169.254.0.0/16),
// Fake-IP/TUN (198.18.0.0/15), CGNAT/Tailscale (100.64.0.0/10), multicast, or unspecified space.
func isExcludedVirtualIP(ip net.IP) bool {
	ip4 := ip.To4()
	if ip4 == nil {
		return true
	}
	if ip4.IsLoopback() || ip4.IsLinkLocalUnicast() || ip4.IsLinkLocalMulticast() || ip4.IsMulticast() || ip4.IsUnspecified() {
		return true
	}
	// 0.0.0.0/8
	if ip4[0] == 0 {
		return true
	}
	// 198.18.0.0/15 (RFC 2544 benchmark / Clash Meta Fake-IP & TUN)
	if ip4[0] == 198 && (ip4[1] == 18 || ip4[1] == 19) {
		return true
	}
	// 100.64.0.0/10 (RFC 6598 CGNAT / Tailscale)
	if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
		return true
	}
	return false
}

func isFakeIPv4(ip net.IP) bool {
	ip4 := ip.To4()
	if ip4 == nil {
		return false
	}
	return ip4[0] == 198 && (ip4[1] == 18 || ip4[1] == 19)
}

func isPrivateLANIPv4(ip net.IP) bool {
	ip4 := ip.To4()
	if ip4 == nil {
		return false
	}
	if ip4[0] == 192 && ip4[1] == 168 {
		return true
	}
	if ip4[0] == 10 {
		return true
	}
	if ip4[0] == 172 && ip4[1] >= 16 && ip4[1] <= 31 {
		return true
	}
	return false
}

func isExcludedAdapterName(nameOrDesc string) bool {
	lower := strings.ToLower(strings.TrimSpace(nameOrDesc))
	if lower == "" {
		return false
	}
	for _, kw := range excludedAdapterKeywords {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

func isVirtualMACPrefix(mac net.HardwareAddr) bool {
	if len(mac) < 3 {
		return false
	}
	// Hyper-V (00:15:5d), VMware (00:50:56 / 00:0c:29 / 00:05:69), VirtualBox (08:00:27)
	b0, b1, b2 := mac[0], mac[1], mac[2]
	if b0 == 0x00 && b1 == 0x15 && b2 == 0x5d {
		return true
	}
	if b0 == 0x00 && ((b1 == 0x50 && b2 == 0x56) || (b1 == 0x0c && b2 == 0x29) || (b1 == 0x05 && b2 == 0x69)) {
		return true
	}
	if b0 == 0x08 && b1 == 0x00 && b2 == 0x27 {
		return true
	}
	return false
}

func parseIPconfigAllOutput(raw string) map[string]windowsAdapterMeta {
	result := make(map[string]windowsAdapterMeta)
	if strings.TrimSpace(raw) == "" {
		return result
	}

	type block struct {
		desc     string
		ips      []string
		gateways []net.IP
		dns      []net.IP
	}
	var cur *block
	section := "" // "" | "gw" | "dns"

	flush := func() {
		if cur == nil || len(cur.ips) == 0 {
			return
		}
		for _, ipStr := range cur.ips {
			result[ipStr] = windowsAdapterMeta{
				Description: cur.desc,
				Gateways:    append([]net.IP(nil), cur.gateways...),
				DNSServers:  append([]net.IP(nil), cur.dns...),
			}
		}
	}

	extractValidIPv4s := func(line string) []net.IP {
		matches := reIPv4Token.FindAllStringSubmatch(line, -1)
		out := make([]net.IP, 0, len(matches))
		for _, m := range matches {
			ip := net.ParseIP(m[1]).To4()
			if ip != nil {
				out = append(out, ip)
			}
		}
		return out
	}

	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			section = ""
			continue
		}
		// New adapter header starts at column 0 and ends with ':'
		if line[0] != ' ' && line[0] != '\t' && strings.HasSuffix(trimmed, ":") {
			flush()
			cur = &block{}
			section = ""
			continue
		}
		if cur == nil {
			continue
		}

		// Detect "Field Name . . . : value" vs continuation line (heavily indented with no field label).
		colonIdx := strings.Index(line, " : ")
		if colonIdx < 0 {
			// Also handle Chinese ipconfig lines where there is no space before ':'
			if dotColon := strings.Index(line, ". :"); dotColon >= 0 {
				colonIdx = dotColon + 1
			}
		}

		if colonIdx >= 0 {
			label := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(line[:colonIdx], ".", " ")))
			val := strings.TrimSpace(line[colonIdx+2:])
			if strings.HasPrefix(val, ":") {
				val = strings.TrimSpace(val[1:])
			}
			section = ""

			switch {
			case strings.Contains(label, "description") || strings.Contains(label, "描述"):
				cur.desc = val
			case strings.Contains(label, "ipv4") || label == "ip address" || strings.Contains(label, "ip 地址"):
				for _, ip := range extractValidIPv4s(val) {
					cur.ips = append(cur.ips, ip.String())
				}
			case strings.Contains(label, "default gateway") || strings.Contains(label, "默认网关"):
				section = "gw"
				for _, ip := range extractValidIPv4s(val) {
					if !isExcludedVirtualIP(ip) {
						cur.gateways = append(cur.gateways, ip)
					}
				}
			case strings.Contains(label, "dns servers") || strings.Contains(label, "dns 服务器"):
				section = "dns"
				for _, ip := range extractValidIPv4s(val) {
					if !isExcludedVirtualIP(ip) {
						cur.dns = append(cur.dns, ip)
					}
				}
			}
			continue
		}

		// Continuation line for multi-value Default Gateway or DNS Servers (e.g. IPv6 on line 1, IPv4 on line 2)
		if section == "dns" {
			for _, ip := range extractValidIPv4s(trimmed) {
				if !isExcludedVirtualIP(ip) {
					cur.dns = append(cur.dns, ip)
				}
			}
		} else if section == "gw" {
			for _, ip := range extractValidIPv4s(trimmed) {
				if !isExcludedVirtualIP(ip) {
					cur.gateways = append(cur.gateways, ip)
				}
			}
		}
	}
	flush()
	return result
}

func readUnixResolvConfDNS() []net.IP {
	raw, err := os.ReadFile("/etc/resolv.conf")
	if err != nil {
		return nil
	}
	var out []net.IP
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "nameserver") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) >= 2 {
			ip := net.ParseIP(fields[1]).To4()
			if ip != nil && !isExcludedVirtualIP(ip) {
				out = append(out, ip)
			}
		}
	}
	return out
}

// DiscoverPhysicalLANInterface enumerates active non-loopback IPv4 interfaces, strictly excludes
// virtual/TUN adapters (Meta, Clash, Mihomo, Tailscale, WireGuard, vEthernet, WSL, Hyper-V, Docker,
// VMware, VirtualBox, ZeroTier, 198.18.0.0/15, 169.254.0.0/16, 100.64.0.0/10), and returns the
// best physical LAN interface along with its real DNS servers and public direct DNS fallbacks.
func DiscoverPhysicalLANInterface() (*PhysicalLANInterface, error) {
	physicalLANCacheMu.Lock()
	if physicalLANCacheVal != nil && time.Now().Before(physicalLANCacheExpiry) {
		cp := *physicalLANCacheVal
		cp.DNSServers = append([]net.IP(nil), physicalLANCacheVal.DNSServers...)
		physicalLANCacheMu.Unlock()
		return &cp, nil
	}
	physicalLANCacheMu.Unlock()

	found, err := discoverPhysicalLANInterfaceUncached()
	if err != nil {
		return nil, err
	}

	physicalLANCacheMu.Lock()
	cp := *found
	cp.DNSServers = append([]net.IP(nil), found.DNSServers...)
	physicalLANCacheVal = &cp
	physicalLANCacheExpiry = time.Now().Add(60 * time.Second)
	physicalLANCacheMu.Unlock()
	return found, nil
}

func discoverPhysicalLANInterfaceUncached() (*PhysicalLANInterface, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, fmt.Errorf("枚举本机网卡失败: %w", err)
	}
	winMeta := discoverOSAdapterMeta()

	type candidate struct {
		info  PhysicalLANInterface
		score int
	}
	var candidates []candidate

	for _, iface := range ifaces {
		if (iface.Flags & net.FlagUp) == 0 {
			continue
		}
		if (iface.Flags & net.FlagLoopback) != 0 {
			continue
		}
		if isExcludedAdapterName(iface.Name) {
			continue
		}

		addrs, aErr := iface.Addrs()
		if aErr != nil {
			continue
		}
		for _, addr := range addrs {
			ipNet, ok := addr.(*net.IPNet)
			if !ok || ipNet == nil {
				continue
			}
			ip4 := ipNet.IP.To4()
			if ip4 == nil || isExcludedVirtualIP(ip4) {
				continue
			}

			meta, hasMeta := winMeta[ip4.String()]
			if hasMeta && isExcludedAdapterName(meta.Description) {
				continue
			}
			if isVirtualMACPrefix(iface.HardwareAddr) && len(meta.Gateways) == 0 {
				continue
			}

			// Build ordered, deduplicated DNS list for this physical NIC
			dnsSeen := make(map[string]bool)
			var dnsList []net.IP
			addDNS := func(ip net.IP) {
				v4 := ip.To4()
				if v4 == nil || isExcludedVirtualIP(v4) {
					return
				}
				k := v4.String()
				if dnsSeen[k] {
					return
				}
				dnsSeen[k] = true
				dnsList = append(dnsList, append(net.IP(nil), v4...))
			}

			for _, d := range meta.DNSServers {
				addDNS(d)
			}
			var gwIP net.IP
			for _, g := range meta.Gateways {
				if g4 := g.To4(); g4 != nil && !isExcludedVirtualIP(g4) {
					if gwIP == nil {
						gwIP = append(net.IP(nil), g4...)
					}
					addDNS(g4)
				}
			}

			// Heuristic same-subnet .1 gateway DNS if OS metadata didn't yield one (e.g. 192.168.110.26 -> 192.168.110.1)
			if gwIP == nil && isPrivateLANIPv4(ip4) {
				guessGW := net.IPv4(ip4[0], ip4[1], ip4[2], 1)
				if !guessGW.Equal(ip4) {
					addDNS(guessGW)
				}
			}
			// On non-Windows hosts, also include non-fakeIP nameservers from /etc/resolv.conf
			if !hasMeta {
				for _, d := range readUnixResolvConfDNS() {
					addDNS(d)
				}
			}
			// Always append public direct DNS servers as guaranteed fallback
			for _, pub := range fallbackDirectDNS {
				addDNS(pub)
			}

			score := 0
			if gwIP != nil {
				score += 100
			}
			if len(meta.DNSServers) > 0 {
				score += 40
			}
			if len(iface.HardwareAddr) >= 6 && (iface.Flags&net.FlagPointToPoint) == 0 {
				score += 20
			}
			if isPrivateLANIPv4(ip4) {
				score += 10
			}

			candidates = append(candidates, candidate{
				info: PhysicalLANInterface{
					Name:        iface.Name,
					Description: meta.Description,
					IfIndex:     iface.Index,
					LocalIP:     append(net.IP(nil), ip4...),
					GatewayIP:   gwIP,
					DNSServers:  dnsList,
				},
				score: score,
			})
		}
	}

	if len(candidates) == 0 {
		return nil, errors.New("未探测到可用的物理 IPv4 网卡")
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].score != candidates[j].score {
			return candidates[i].score > candidates[j].score
		}
		return candidates[i].info.IfIndex < candidates[j].info.IfIndex
	})

	best := candidates[0].info
	return &best, nil
}

// ResolveHostViaPhysicalLAN resolves IPv4 A records for host by sending lightweight RFC 1035
// UDP:53 DNS queries strictly bound to the physical LAN interface (never hitting 198.18.0.2 TUN DNS),
// skipping any 198.18.0.0/15 Fake-IPs and caching results for 5 minutes.
func ResolveHostViaPhysicalLAN(ctx context.Context, lan *PhysicalLANInterface, host string) ([]net.IP, error) {
	cleanHost := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if cleanHost == "" {
		return nil, errors.New("域名不能为空")
	}
	if ip := net.ParseIP(cleanHost); ip != nil {
		if isFakeIPv4(ip) {
			return nil, fmt.Errorf("拒绝直连 Fake-IP 地址 %s", cleanHost)
		}
		if v4 := ip.To4(); v4 != nil {
			return []net.IP{v4}, nil
		}
		return []net.IP{ip}, nil
	}

	lanDNSCacheMu.RLock()
	if entry, ok := lanDNSCache[cleanHost]; ok && time.Now().Before(entry.expiresAt) && len(entry.ips) > 0 {
		out := make([]net.IP, len(entry.ips))
		for i, ip := range entry.ips {
			out[i] = append(net.IP(nil), ip...)
		}
		lanDNSCacheMu.RUnlock()
		return out, nil
	}
	lanDNSCacheMu.RUnlock()

	if lan == nil {
		var err error
		lan, err = DiscoverPhysicalLANInterface()
		if err != nil {
			return nil, err
		}
	}

	var lastErr error
	for _, dnsIP := range lan.DNSServers {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		ips, err := queryDNSARecordViaInterface(ctx, lan, dnsIP, cleanHost)
		if err != nil {
			lastErr = err
			continue
		}
		if len(ips) > 0 {
			lanDNSCacheMu.Lock()
			cached := make([]net.IP, len(ips))
			for i, ip := range ips {
				cached[i] = append(net.IP(nil), ip...)
			}
			lanDNSCache[cleanHost] = lanDNSCacheEntry{
				ips:       cached,
				expiresAt: time.Now().Add(5 * time.Minute),
			}
			lanDNSCacheMu.Unlock()
			return ips, nil
		}
	}

	if lastErr != nil {
		return nil, fmt.Errorf("物理网卡 DNS 解析 %s 失败: %w", cleanHost, lastErr)
	}
	return nil, fmt.Errorf("物理网卡 DNS 未返回 %s 的有效公网 A 记录", cleanHost)
}

func buildDNSAQuery(host string) (txID uint16, packet []byte, err error) {
	var idBuf [2]byte
	if _, rErr := rand.Read(idBuf[:]); rErr != nil {
		txID = uint16(time.Now().UnixNano() & 0xFFFF)
	} else {
		txID = binary.BigEndian.Uint16(idBuf[:])
	}

	labels := strings.Split(strings.TrimSuffix(strings.TrimSpace(host), "."), ".")
	if len(labels) == 0 {
		return 0, nil, errors.New("无效域名")
	}

	buf := make([]byte, 12, 64)
	binary.BigEndian.PutUint16(buf[0:2], txID)
	binary.BigEndian.PutUint16(buf[2:4], 0x0100) // Standard query, Recursion Desired
	binary.BigEndian.PutUint16(buf[4:6], 1)      // QDCOUNT = 1

	for _, lbl := range labels {
		if len(lbl) == 0 || len(lbl) > 63 {
			return 0, nil, fmt.Errorf("无效域名标签 %q", lbl)
		}
		buf = append(buf, byte(len(lbl)))
		buf = append(buf, []byte(lbl)...)
	}
	buf = append(buf, 0x00)       // Root label
	buf = append(buf, 0x00, 0x01) // QTYPE = A (1)
	buf = append(buf, 0x00, 0x01) // QCLASS = IN (1)
	return txID, buf, nil
}

func skipDNSName(pkt []byte, offset int) (int, error) {
	if offset < 0 || offset >= len(pkt) {
		return 0, errors.New("DNS 报文越界")
	}
	jumps := 0
	for {
		if offset >= len(pkt) {
			return 0, errors.New("DNS 名称截断")
		}
		length := int(pkt[offset])
		if length == 0 {
			return offset + 1, nil
		}
		// Compression pointer: top two bits are 11
		if (length & 0xC0) == 0xC0 {
			if offset+1 >= len(pkt) {
				return 0, errors.New("DNS 压缩指针截断")
			}
			return offset + 2, nil
		}
		if (length & 0xC0) != 0 {
			return 0, errors.New("无效 DNS 标签前缀")
		}
		offset += 1 + length
		jumps++
		if jumps > 128 {
			return 0, errors.New("DNS 名称过长")
		}
	}
}

func parseDNSAResponse(expectedTxID uint16, pkt []byte) ([]net.IP, error) {
	if len(pkt) < 12 {
		return nil, errors.New("DNS 响应过短")
	}
	txID := binary.BigEndian.Uint16(pkt[0:2])
	if txID != expectedTxID {
		return nil, errors.New("DNS 响应事务 ID 不匹配")
	}
	flags := binary.BigEndian.Uint16(pkt[2:4])
	if (flags & 0x8000) == 0 {
		return nil, errors.New("非 DNS 响应报文")
	}
	rcode := flags & 0x000F
	if rcode != 0 {
		return nil, fmt.Errorf("DNS 返回错误码 RCODE=%d", rcode)
	}

	qdCount := int(binary.BigEndian.Uint16(pkt[4:6]))
	anCount := int(binary.BigEndian.Uint16(pkt[6:8]))

	offset := 12
	for i := 0; i < qdCount; i++ {
		var err error
		offset, err = skipDNSName(pkt, offset)
		if err != nil {
			return nil, err
		}
		if offset+4 > len(pkt) {
			return nil, errors.New("DNS Question 截断")
		}
		offset += 4 // QTYPE + QCLASS
	}

	var ips []net.IP
	seen := make(map[string]bool)
	for i := 0; i < anCount; i++ {
		var err error
		offset, err = skipDNSName(pkt, offset)
		if err != nil {
			return nil, err
		}
		if offset+10 > len(pkt) {
			return nil, errors.New("DNS Answer 头截断")
		}
		rrType := binary.BigEndian.Uint16(pkt[offset : offset+2])
		rrClass := binary.BigEndian.Uint16(pkt[offset+2 : offset+4])
		rdLen := int(binary.BigEndian.Uint16(pkt[offset+8 : offset+10]))
		offset += 10
		if offset+rdLen > len(pkt) {
			return nil, errors.New("DNS Answer RDATA 截断")
		}
		if rrType == 1 && rrClass == 1 && rdLen == 4 {
			ip := net.IPv4(pkt[offset], pkt[offset+1], pkt[offset+2], pkt[offset+3])
			if !isExcludedVirtualIP(ip) {
				k := ip.String()
				if !seen[k] {
					seen[k] = true
					ips = append(ips, ip)
				}
			}
		}
		offset += rdLen
	}
	return ips, nil
}

func queryDNSARecordViaInterface(ctx context.Context, lan *PhysicalLANInterface, dnsIP net.IP, host string) ([]net.IP, error) {
	txID, query, err := buildDNSAQuery(host)
	if err != nil {
		return nil, err
	}

	qCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	dialer := &net.Dialer{
		Timeout:   2 * time.Second,
		LocalAddr: &net.UDPAddr{IP: lan.LocalIP, Port: 0},
		Control: func(network, address string, rc syscall.RawConn) error {
			return bindOSUnicastIF(network, address, rc, lan.IfIndex)
		},
	}
	conn, err := dialer.DialContext(qCtx, "udp4", net.JoinHostPort(dnsIP.String(), "53"))
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	if dl, ok := qCtx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	} else {
		_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	}

	if _, err := conn.Write(query); err != nil {
		return nil, err
	}

	buf := make([]byte, 4096)
	n, err := conn.Read(buf)
	if err != nil {
		return nil, err
	}
	return parseDNSAResponse(txID, buf[:n])
}

// NewPhysicalLANDirectHTTPClient constructs an *http.Client that bypasses system proxies AND L3 TUN
// adapters (Clash Meta / Mihomo / Tailscale) by resolving hostnames over UDP:53 bound to the physical
// LAN NIC and dialing TCP:443 bound to the physical LAN NIC, while preserving full standard TLS
// certificate and SNI verification (NEVER InsecureSkipVerify).
func NewPhysicalLANDirectHTTPClient() *http.Client {
	dialContext := func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		// Never force loopback traffic onto a physical LAN adapter.
		lowerHost := strings.ToLower(strings.TrimSpace(host))
		if lowerHost == "localhost" || lowerHost == "127.0.0.1" || lowerHost == "::1" {
			return (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext(ctx, network, addr)
		}

		lan, err := DiscoverPhysicalLANInterface()
		if err != nil {
			return nil, err
		}

		ips, err := ResolveHostViaPhysicalLAN(ctx, lan, host)
		if err != nil {
			return nil, err
		}

		var lastDialErr error
		for _, ip := range ips {
			dialer := &net.Dialer{
				Timeout:   10 * time.Second,
				KeepAlive: 30 * time.Second,
				LocalAddr: &net.TCPAddr{IP: lan.LocalIP, Port: 0},
				Control: func(netName, targetAddr string, rc syscall.RawConn) error {
					return bindOSUnicastIF(netName, targetAddr, rc, lan.IfIndex)
				},
			}
			conn, dErr := dialer.DialContext(ctx, "tcp4", net.JoinHostPort(ip.String(), port))
			if dErr == nil {
				if tr, ok := ctx.Value(lanDialTraceKey{}).(*lanDialTrace); ok && tr != nil {
					tr.record(lan.LocalIP.String(), ip.String())
				}
				return conn, nil
			}
			lastDialErr = dErr
		}
		if lastDialErr != nil {
			return nil, lastDialErr
		}
		return nil, fmt.Errorf("物理网卡直连 %s 失败：未获得可连接 IP", addr)
	}

	return &http.Client{
		Timeout: 20 * time.Second,
		Transport: &http.Transport{
			Proxy:                 nil,
			DialContext:           dialContext,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: 15 * time.Second,
			ForceAttemptHTTP2:     false,
			TLSClientConfig: &tls.Config{
				MinVersion: tls.VersionTLS12,
			},
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}
