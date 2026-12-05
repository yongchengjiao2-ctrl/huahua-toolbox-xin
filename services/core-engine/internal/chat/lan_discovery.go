package chat

import (
	"encoding/json"
	"fmt"
	"net"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	LANBeaconMagic              = "HUAHUA_LAN_V6"
	DefaultLANDiscoveryPort     = 39831
	defaultLANBroadcastInterval = 5 * time.Second
	defaultLANPeerTTL           = 30 * time.Second
)

// LANBeaconPacket is the UDP discovery JSON payload broadcast across the local network.
type LANBeaconPacket struct {
	Magic       string `json:"magic"`
	UserID      string `json:"userId"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	FriendCode  string `json:"friendCode,omitempty"`
	AvatarURL   string `json:"avatarUrl,omitempty"`
	HTTPPort    int    `json:"httpPort"`
	MachineID   string `json:"machineId,omitempty"`
	TS          int64  `json:"ts"`
}

// LANPeer represents an online Huahua Toolbox user discovered on the same LAN.
type LANPeer struct {
	UserID      string    `json:"userId"`
	Username    string    `json:"username"`
	DisplayName string    `json:"displayName"`
	FriendCode  string    `json:"friendCode,omitempty"`
	AvatarURL   string    `json:"avatarUrl,omitempty"`
	LANIP       string    `json:"lanIp"`
	HTTPPort    int       `json:"httpPort"`
	MachineID   string    `json:"machineId,omitempty"`
	LastSeen    time.Time `json:"lastSeen"`
}

// LANPeerView enriches LANPeer with friendship and pending-request badges for one-click "Add Friend".
type LANPeerView struct {
	LANPeer
	IsFriend       bool   `json:"isFriend"`
	RequestPending bool   `json:"requestPending"`
	RequestStatus  string `json:"requestStatus,omitempty"` // "" | "pending_outgoing" | "pending_incoming" | "accepted"
}

// LANDiscoveryStatus reports live UDP beacon health or graceful degradation diagnostics.
type LANDiscoveryStatus struct {
	Enabled   bool   `json:"enabled"`
	Running   bool   `json:"running"`
	Degraded  bool   `json:"degraded"`
	Port      int    `json:"port"`
	PeerCount int    `json:"peerCount"`
	MachineID string `json:"machineId,omitempty"`
	Notice    string `json:"notice,omitempty"`
	LastError string `json:"lastError,omitempty"`
}

// LANDiscoveryConfig configures the UDP LAN beacon service.
// Port == 0 (or < 0) disables UDP socket binding while still permitting offline packet testing.
type LANDiscoveryConfig struct {
	Port              int
	HTTPPort          int
	MachineID         string
	BroadcastInterval time.Duration
	PeerTTL           time.Duration
	IdentityProvider  func() LANBeaconPacket
	Now               func() time.Time
}

// DefaultLANDiscoveryConfig returns a standard configuration using UDP port 39831.
func DefaultLANDiscoveryConfig(httpPort int, machineID string) LANDiscoveryConfig {
	return LANDiscoveryConfig{
		Port:              DefaultLANDiscoveryPort,
		HTTPPort:          httpPort,
		MachineID:         machineID,
		BroadcastInterval: defaultLANBroadcastInterval,
		PeerTTL:           defaultLANPeerTTL,
	}
}

// LANDiscovery implements lightweight UDP LAN peer discovery with graceful firewall/permission fallback.
type LANDiscovery struct {
	mu                sync.RWMutex
	port              int
	httpPort          int
	machineID         string
	broadcastInterval time.Duration
	peerTTL           time.Duration
	identityProvider  func() LANBeaconPacket
	selfIdentity      LANBeaconPacket
	onPeerDiscovered  func(LANPeer)
	nowFunc           func() time.Time

	enabled   bool
	running   bool
	degraded  bool
	notice    string
	lastError string

	conn   *net.UDPConn
	stopCh chan struct{}
	wg     sync.WaitGroup

	peers map[string]*LANPeer // userId -> LANPeer
}

func NewLANDiscovery(cfg LANDiscoveryConfig) *LANDiscovery {
	interval := cfg.BroadcastInterval
	if interval <= 0 {
		interval = defaultLANBroadcastInterval
	}
	ttl := cfg.PeerTTL
	if ttl <= 0 {
		ttl = defaultLANPeerTTL
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	return &LANDiscovery{
		port:              cfg.Port,
		httpPort:          cfg.HTTPPort,
		machineID:         strings.TrimSpace(cfg.MachineID),
		broadcastInterval: interval,
		peerTTL:           ttl,
		identityProvider:  cfg.IdentityProvider,
		nowFunc:           nowFn,
		enabled:           cfg.Port > 0,
		peers:             make(map[string]*LANPeer),
	}
}

func (d *LANDiscovery) now() time.Time {
	d.mu.RLock()
	fn := d.nowFunc
	d.mu.RUnlock()
	if fn == nil {
		return time.Now()
	}
	return fn()
}

// SetNowFuncForTest overrides the discovery clock for deterministic TTL expiration tests.
func (d *LANDiscovery) SetNowFuncForTest(fn func() time.Time) {
	d.mu.Lock()
	if fn == nil {
		d.nowFunc = time.Now
	} else {
		d.nowFunc = fn
	}
	d.mu.Unlock()
}

// SetOnPeerDiscovered registers a callback invoked whenever a remote LAN peer is discovered/updated.
func (d *LANDiscovery) SetOnPeerDiscovered(fn func(LANPeer)) {
	d.mu.Lock()
	d.onPeerDiscovered = fn
	d.mu.Unlock()
}

// UpdateIdentity updates the locally broadcast personal user identity at runtime.
func (d *LANDiscovery) UpdateIdentity(pkt LANBeaconPacket) {
	d.mu.Lock()
	pkt.Magic = LANBeaconMagic
	if pkt.HTTPPort <= 0 {
		pkt.HTTPPort = d.httpPort
	}
	if strings.TrimSpace(pkt.MachineID) == "" {
		pkt.MachineID = d.machineID
	} else if d.machineID == "" {
		d.machineID = strings.TrimSpace(pkt.MachineID)
	}
	d.selfIdentity = pkt
	d.mu.Unlock()
}

// Start binds the configured UDP port and starts background beacon broadcasting & listening.
// If port <= 0, discovery stays cleanly disabled.
// If UDP socket binding fails (e.g. firewall/permission/port busy), Start gracefully degrades
// without blocking or crashing the main service and records a clear diagnostic in Status().
func (d *LANDiscovery) Start() error {
	d.mu.Lock()
	if d.running {
		d.mu.Unlock()
		return nil
	}
	if d.port <= 0 {
		d.enabled = false
		d.running = false
		d.degraded = false
		d.notice = "局域网自动发现已禁用（端口配置为 0）"
		d.mu.Unlock()
		return nil
	}

	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: d.port})
	if err != nil {
		d.enabled = true
		d.running = false
		d.degraded = true
		d.lastError = err.Error()
		d.notice = fmt.Sprintf("局域网 UDP 发现端口 %d 绑定受限（可能被防火墙/权限或端口占用拦截），已优雅降级，仍可通过账号/好友号添加好友", d.port)
		d.mu.Unlock()
		return nil
	}

	d.enabled = true
	d.running = true
	d.degraded = false
	d.lastError = ""
	d.notice = fmt.Sprintf("局域网自动发现运行中（UDP :%d）", d.port)
	d.conn = conn
	d.stopCh = make(chan struct{})
	stopCh := d.stopCh
	d.wg.Add(2)
	d.mu.Unlock()

	go d.readLoop(conn, stopCh)
	go d.broadcastLoop(conn, stopCh)
	return nil
}

// Stop cleanly shuts down background UDP loops and releases the socket. Safe to call multiple times.
func (d *LANDiscovery) Stop() {
	d.mu.Lock()
	if !d.running {
		d.mu.Unlock()
		return
	}
	d.running = false
	stopCh := d.stopCh
	conn := d.conn
	d.stopCh = nil
	d.conn = nil
	d.mu.Unlock()

	if stopCh != nil {
		close(stopCh)
	}
	if conn != nil {
		_ = conn.Close()
	}
	d.wg.Wait()
}

func (d *LANDiscovery) readLoop(conn *net.UDPConn, stopCh <-chan struct{}) {
	defer d.wg.Done()
	buf := make([]byte, 4096)
	for {
		select {
		case <-stopCh:
			return
		default:
		}
		_ = conn.SetReadDeadline(time.Now().Add(800 * time.Millisecond))
		n, remoteAddr, err := conn.ReadFromUDP(buf)
		if err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				continue
			}
			select {
			case <-stopCh:
				return
			default:
				continue
			}
		}
		if n <= 0 || remoteAddr == nil {
			continue
		}
		d.HandlePacket(buf[:n], remoteAddr.IP.String())
	}
}

func (d *LANDiscovery) broadcastLoop(conn *net.UDPConn, stopCh <-chan struct{}) {
	defer d.wg.Done()
	d.sendBroadcastOnce(conn)
	ticker := time.NewTicker(d.broadcastInterval)
	defer ticker.Stop()

	for {
		select {
		case <-stopCh:
			return
		case <-ticker.C:
			d.PruneExpired()
			d.sendBroadcastOnce(conn)
		}
	}
}

func (d *LANDiscovery) currentSelfPacket() LANBeaconPacket {
	d.mu.RLock()
	prov := d.identityProvider
	pkt := d.selfIdentity
	httpPort := d.httpPort
	machineID := d.machineID
	d.mu.RUnlock()

	if prov != nil {
		p := prov()
		if strings.TrimSpace(p.UserID) != "" {
			pkt = p
		}
	}
	pkt.Magic = LANBeaconMagic
	if pkt.HTTPPort <= 0 {
		pkt.HTTPPort = httpPort
	}
	if strings.TrimSpace(pkt.MachineID) == "" {
		pkt.MachineID = machineID
	}
	pkt.TS = d.now().Unix()
	return pkt
}

func (d *LANDiscovery) sendBroadcastOnce(conn *net.UDPConn) {
	pkt := d.currentSelfPacket()
	if strings.TrimSpace(pkt.UserID) == "" {
		return
	}
	raw, err := json.Marshal(pkt)
	if err != nil {
		return
	}
	d.mu.RLock()
	port := d.port
	d.mu.RUnlock()
	if port <= 0 {
		return
	}
	for _, dst := range collectLANBroadcastAddrs(port) {
		_, _ = conn.WriteToUDP(raw, dst)
	}
}

func collectLANBroadcastAddrs(port int) []*net.UDPAddr {
	seen := make(map[string]struct{})
	out := make([]*net.UDPAddr, 0, 4)
	addIP := func(ip net.IP) {
		ip4 := ip.To4()
		if ip4 == nil {
			return
		}
		k := ip4.String()
		if _, dup := seen[k]; dup {
			return
		}
		seen[k] = struct{}{}
		out = append(out, &net.UDPAddr{IP: ip4, Port: port})
	}

	addIP(net.IPv4bcast)

	ifaces, err := net.Interfaces()
	if err != nil {
		return out
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok || ipNet == nil {
				continue
			}
			ip4 := ipNet.IP.To4()
			if ip4 == nil || len(ipNet.Mask) != 4 {
				continue
			}
			bcast := make(net.IP, 4)
			for i := 0; i < 4; i++ {
				bcast[i] = ip4[i] | ^ipNet.Mask[i]
			}
			addIP(bcast)
		}
	}
	return out
}

// HandlePacket parses a raw LAN beacon JSON packet, filters out self beacons by userId or machineId,
// and records/refreshes the discovered remote LAN peer. Returns true if accepted as a remote peer.
func (d *LANDiscovery) HandlePacket(raw []byte, remoteIP string) bool {
	if len(raw) == 0 || len(raw) > 4096 {
		return false
	}
	var pkt LANBeaconPacket
	if err := json.Unmarshal(raw, &pkt); err != nil {
		return false
	}
	if pkt.Magic != LANBeaconMagic {
		return false
	}
	uid := strings.TrimSpace(pkt.UserID)
	if uid == "" {
		return false
	}

	self := d.currentSelfPacket()
	if self.UserID != "" && uid == strings.TrimSpace(self.UserID) {
		return false
	}
	pktMachine := strings.TrimSpace(pkt.MachineID)
	selfMachine := strings.TrimSpace(self.MachineID)
	if pktMachine != "" && selfMachine != "" && strings.EqualFold(pktMachine, selfMachine) {
		return false
	}

	disp := strings.TrimSpace(pkt.DisplayName)
	if disp == "" {
		disp = strings.TrimSpace(pkt.Username)
	}
	if disp == "" {
		disp = uid
	}
	peer := LANPeer{
		UserID:      uid,
		Username:    strings.TrimSpace(pkt.Username),
		DisplayName: disp,
		FriendCode:  strings.ToUpper(strings.TrimSpace(pkt.FriendCode)),
		AvatarURL:   strings.TrimSpace(pkt.AvatarURL),
		LANIP:       strings.TrimSpace(remoteIP),
		HTTPPort:    pkt.HTTPPort,
		MachineID:   pktMachine,
		LastSeen:    d.now(),
	}

	d.mu.Lock()
	cp := peer
	d.peers[uid] = &cp
	cb := d.onPeerDiscovered
	d.mu.Unlock()

	if cb != nil {
		cb(peer)
	}
	return true
}

// InjectPeerForTest inserts a LAN peer directly for deterministic offline testing (still filters self).
func (d *LANDiscovery) InjectPeerForTest(peer LANPeer) {
	uid := strings.TrimSpace(peer.UserID)
	if uid == "" {
		return
	}
	self := d.currentSelfPacket()
	if self.UserID != "" && uid == strings.TrimSpace(self.UserID) {
		return
	}
	if peer.MachineID != "" && self.MachineID != "" && strings.EqualFold(strings.TrimSpace(peer.MachineID), strings.TrimSpace(self.MachineID)) {
		return
	}
	if peer.LastSeen.IsZero() {
		peer.LastSeen = d.now()
	}
	peer.UserID = uid
	peer.FriendCode = strings.ToUpper(strings.TrimSpace(peer.FriendCode))
	if strings.TrimSpace(peer.DisplayName) == "" {
		peer.DisplayName = peer.Username
	}
	if strings.TrimSpace(peer.DisplayName) == "" {
		peer.DisplayName = uid
	}

	d.mu.Lock()
	cp := peer
	d.peers[uid] = &cp
	cb := d.onPeerDiscovered
	d.mu.Unlock()

	if cb != nil {
		cb(peer)
	}
}

// PruneExpired removes LAN peers whose LastSeen exceeds PeerTTL (default 30 seconds).
func (d *LANDiscovery) PruneExpired() int {
	now := d.now()
	d.mu.Lock()
	defer d.mu.Unlock()
	removed := 0
	for uid, p := range d.peers {
		if p == nil || now.Sub(p.LastSeen) > d.peerTTL {
			delete(d.peers, uid)
			removed++
		}
	}
	return removed
}

// Peers returns all currently active remote LAN peers (auto-pruning expired peers and filtering self).
func (d *LANDiscovery) Peers(selfUserID string) []LANPeer {
	now := d.now()
	selfUID := strings.TrimSpace(selfUserID)
	selfPkt := d.currentSelfPacket()
	selfMachine := strings.TrimSpace(selfPkt.MachineID)
	if selfUID == "" {
		selfUID = strings.TrimSpace(selfPkt.UserID)
	}

	d.mu.Lock()
	out := make([]LANPeer, 0, len(d.peers))
	for uid, p := range d.peers {
		if p == nil || now.Sub(p.LastSeen) > d.peerTTL {
			delete(d.peers, uid)
			continue
		}
		if selfUID != "" && uid == selfUID {
			continue
		}
		if selfMachine != "" && p.MachineID != "" && strings.EqualFold(p.MachineID, selfMachine) {
			continue
		}
		out = append(out, *p)
	}
	d.mu.Unlock()

	sort.Slice(out, func(i, j int) bool {
		if !out[i].LastSeen.Equal(out[j].LastSeen) {
			return out[i].LastSeen.After(out[j].LastSeen)
		}
		return out[i].DisplayName < out[j].DisplayName
	})
	return out
}

// Status returns current UDP beacon status, active peer count, and any graceful degradation notice.
func (d *LANDiscovery) Status() LANDiscoveryStatus {
	d.PruneExpired()
	d.mu.RLock()
	defer d.mu.RUnlock()
	return LANDiscoveryStatus{
		Enabled:   d.enabled,
		Running:   d.running,
		Degraded:  d.degraded,
		Port:      d.port,
		PeerCount: len(d.peers),
		MachineID: d.machineID,
		Notice:    d.notice,
		LastError: d.lastError,
	}
}

// =============================================================================
// chat.Service LAN Discovery Integration
// =============================================================================

// SetLANDiscovery attaches a custom LANDiscovery instance to the chat service.
func (s *Service) SetLANDiscovery(d *LANDiscovery) {
	if d != nil {
		d.SetOnPeerDiscovered(func(peer LANPeer) {
			s.SyncPersonalUser(PersonalPeer{
				UserID:      peer.UserID,
				Username:    peer.Username,
				DisplayName: peer.DisplayName,
				AvatarURL:   peer.AvatarURL,
				FriendCode:  peer.FriendCode,
			})
		})
	}
	s.mu.Lock()
	s.lanDiscovery = d
	s.mu.Unlock()
}

// LANDiscovery returns the currently attached LANDiscovery instance (may be nil if not configured).
func (s *Service) LANDiscovery() *LANDiscovery {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.lanDiscovery
}

// StartLANDiscovery creates (or replaces) and starts the UDP LAN discovery service.
func (s *Service) StartLANDiscovery(cfg LANDiscoveryConfig) LANDiscoveryStatus {
	s.StopLANDiscovery()
	d := NewLANDiscovery(cfg)
	s.SetLANDiscovery(d)
	_ = d.Start()
	return d.Status()
}

// StopLANDiscovery cleanly stops any active LAN discovery beacon.
func (s *Service) StopLANDiscovery() {
	s.mu.RLock()
	d := s.lanDiscovery
	s.mu.RUnlock()
	if d != nil {
		d.Stop()
	}
}

// LANDiscoveryStatus returns current LAN discovery diagnostics.
func (s *Service) LANDiscoveryStatus() LANDiscoveryStatus {
	s.mu.RLock()
	d := s.lanDiscovery
	s.mu.RUnlock()
	if d == nil {
		return LANDiscoveryStatus{
			Enabled: false,
			Running: false,
			Notice:  "局域网自动发现尚未启动",
		}
	}
	return d.Status()
}

// ListLANPeers returns all active LAN peers annotated with isFriend & requestPending flags
// so the user can add LAN teammates as friends in one click.
func (s *Service) ListLANPeers(selfUserID string) []LANPeerView {
	s.mu.RLock()
	d := s.lanDiscovery
	s.mu.RUnlock()
	if d == nil {
		return []LANPeerView{}
	}

	peers := d.Peers(selfUserID)
	uid := strings.TrimSpace(selfUserID)

	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]LANPeerView, 0, len(peers))
	for _, p := range peers {
		isFr := s.isFriendLocked(uid, p.UserID)
		reqStatus, _ := s.requestRelationStatusLocked(uid, p.UserID)
		out = append(out, LANPeerView{
			LANPeer:        p,
			IsFriend:       isFr,
			RequestPending: reqStatus == "pending_outgoing" || reqStatus == "pending_incoming",
			RequestStatus:  reqStatus,
		})
	}
	return out
}
