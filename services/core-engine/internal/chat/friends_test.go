package chat

import (
	"encoding/json"
	"errors"
	"net"
	"strings"
	"testing"
	"time"
)

func TestNoMandatoryCompanyGroupPresets(t *testing.T) {
	for _, mode := range []string{"local", "server"} {
		svc, err := NewServiceWithConfig(Config{
			DataDir: t.TempDir(),
			Mode:    mode,
			UserDirectory: func() []UserDirectoryItem {
				return []UserDirectoryItem{
					{UserID: "usr_u1", Username: "u1", DisplayName: "独立创作者1", FriendCode: "HH-AAA111"},
					{UserID: "usr_u2", Username: "u2", DisplayName: "独立创作者2", FriendCode: "HH-BBB222", IsAdmin: true},
				}
			},
		})
		if err != nil {
			t.Fatalf("mode=%s NewServiceWithConfig: %v", mode, err)
		}

		// 1. No legacy company group channels (group:drama-prod / group:831-ops / 1组~8组)
		for _, ch := range svc.Channels() {
			if ch.ID == "group:drama-prod" || ch.ID == "group:831-ops" {
				t.Fatalf("mode=%s still contains legacy preset channel %+v", mode, ch)
			}
			for _, bad := range []string{"1组", "2组", "3组", "4组", "5组", "6组", "7组", "8组"} {
				if strings.Contains(ch.Name, bad) {
					t.Fatalf("mode=%s channel %q unexpectedly contains company group label %q", mode, ch.Name, bad)
				}
			}
		}

		// 2. Contacts and Profiles MUST NOT carry default "1组" or company TeamRole tags
		for _, c := range svc.Contacts() {
			if c.GroupName != "" || c.TeamRole != "" {
				t.Fatalf("mode=%s contact %s unexpectedly carries legacy group/teamRole: %+v", mode, c.UserID, c)
			}
		}
		prof := svc.GetProfile(Actor{UserID: "usr_u1", Username: "u1", DisplayName: "独立创作者1"})
		if prof.GroupName != "" || prof.TeamRole != "" {
			t.Fatalf("mode=%s GetProfile unexpectedly carries legacy group/teamRole: %+v", mode, prof)
		}
	}
}

func TestSearchMaskingAndCompleteFriendLifecycleWithPersistence(t *testing.T) {
	dir := t.TempDir()
	svc, err := NewServiceWithConfig(Config{DataDir: dir, Mode: "server"})
	if err != nil {
		t.Fatalf("NewServiceWithConfig: %v", err)
	}

	alice := PersonalPeer{
		UserID:      "usr_alice",
		Username:    "alice_v6",
		DisplayName: "爱丽丝",
		AvatarURL:   "/api/v1/auth/avatar/avt_alice.png",
		Signature:   "独立漫剧作者",
		FriendCode:  "HH-ALICE1",
		Phone:       "13800138888",
	}
	bob := PersonalPeer{
		UserID:      "usr_bob",
		Username:    "bob_v6",
		DisplayName: "鲍勃剪辑",
		AvatarURL:   "/api/v1/auth/avatar/avt_bob.png",
		Signature:   "后期调色师",
		FriendCode:  "HH-BOB222",
		Phone:       "13900139999",
	}
	svc.SyncPersonalUser(alice)
	svc.SyncPersonalUser(bob)

	// 1. Search by username, displayName, friendCode (case-insensitive), and exact phone -> ALWAYS mask phone!
	for _, q := range []string{"bob_v6", "鲍勃剪辑", "HH-BOB222", "hh-bob222", "13900139999"} {
		hits := svc.SearchUsers(alice.UserID, q)
		if len(hits) != 1 || hits[0].UserID != bob.UserID {
			t.Fatalf("SearchUsers(%q) expected Bob, got %+v", q, hits)
		}
		if hits[0].PhoneMasked != "139****9999" {
			t.Fatalf("SearchUsers(%q) expected masked phone 139****9999, got %q", q, hits[0].PhoneMasked)
		}
		raw, _ := json.Marshal(hits[0])
		if strings.Contains(string(raw), "13900139999") {
			t.Fatalf("SECURITY BREACH: SearchUsers JSON leaked raw phone: %s", string(raw))
		}
		if hits[0].IsFriend || hits[0].RequestStatus != "" {
			t.Fatalf("expected non-friend initial status, got %+v", hits[0])
		}
	}
	// Self must be excluded from search
	if selfHits := svc.SearchUsers(alice.UserID, "alice_v6"); len(selfHits) != 0 {
		t.Fatalf("expected self excluded from SearchUsers, got %+v", selfHits)
	}

	// 2. Self friend request MUST be rejected
	if _, err := svc.SendFriendRequest(alice, alice.UserID, "加自己", "search"); !errors.Is(err, ErrFriendSelfForbidden) {
		t.Fatalf("expected ErrFriendSelfForbidden, got %v", err)
	}

	// 3. Send friend request + block duplicate pending + test reject flow
	req1, err := svc.SendFriendRequest(alice, bob.UserID, "你好，一起做漫剧吗？", "friend_code")
	if err != nil || req1.Status != "pending" || req1.Source != "friend_code" {
		t.Fatalf("SendFriendRequest req1 failed: req=%+v err=%v", req1, err)
	}
	if _, err := svc.SendFriendRequest(alice, bob.UserID, "重复申请", "search"); !errors.Is(err, ErrFriendRequestExists) {
		t.Fatalf("expected ErrFriendRequestExists on duplicate pending, got %v", err)
	}

	// Search reflects pending_outgoing for Alice and pending_incoming for Bob
	if hits := svc.SearchUsers(alice.UserID, "bob_v6"); len(hits) != 1 || hits[0].RequestStatus != "pending_outgoing" {
		t.Fatalf("expected pending_outgoing for Alice, got %+v", hits)
	}
	if hits := svc.SearchUsers(bob.UserID, "alice_v6"); len(hits) != 1 || hits[0].RequestStatus != "pending_incoming" {
		t.Fatalf("expected pending_incoming for Bob, got %+v", hits)
	}

	// Non-recipient (Alice) CANNOT respond to Bob's incoming request
	if _, _, err := svc.RespondFriendRequest(alice.UserID, req1.ID, true); !errors.Is(err, ErrFriendRequestForbidden) {
		t.Fatalf("expected ErrFriendRequestForbidden when sender accepts own request, got %v", err)
	}

	// Bob rejects req1
	rej, chNil, err := svc.RespondFriendRequest(bob.UserID, req1.ID, false)
	if err != nil || rej.Status != "rejected" || chNil != nil {
		t.Fatalf("reject friend request failed: req=%+v ch=%+v err=%v", rej, chNil, err)
	}
	if svc.IsFriend(alice.UserID, bob.UserID) {
		t.Fatalf("rejected request MUST NOT establish friendship")
	}

	// 4. Alice sends a new request -> Bob accepts -> bidirectional friendship + auto 1v1 DM channel!
	req2, err := svc.SendFriendRequest(alice, bob.UserID, "再次认识一下", "search")
	if err != nil {
		t.Fatalf("SendFriendRequest req2 failed: %v", err)
	}
	bobIn, _ := svc.ListFriendRequests(bob.UserID)
	_, aliceOut := svc.ListFriendRequests(alice.UserID)
	if len(bobIn) != 2 || bobIn[0].ID != req2.ID || len(aliceOut) != 2 {
		t.Fatalf("ListFriendRequests unexpected counts: bobIn=%+v aliceOut=%+v", bobIn, aliceOut)
	}

	accReq, dmCh, err := svc.RespondFriendRequest(bob.UserID, req2.ID, true)
	if err != nil || accReq.Status != "accepted" || dmCh == nil || dmCh.Kind != "direct" {
		t.Fatalf("accept friend request failed: req=%+v ch=%+v err=%v", accReq, dmCh, err)
	}
	wantDM, _ := DirectChannelID(alice.UserID, bob.UserID)
	if dmCh.ID != wantDM {
		t.Fatalf("expected auto-opened DM %q, got %q", wantDM, dmCh.ID)
	}
	if !svc.IsFriend(alice.UserID, bob.UserID) || !svc.IsFriend(bob.UserID, alice.UserID) {
		t.Fatalf("expected bidirectional friendship after accept")
	}

	// Already friends -> idempotent ErrAlreadyFriends
	if _, err := svc.SendFriendRequest(alice, bob.UserID, "已经是好友了", "search"); !errors.Is(err, ErrAlreadyFriends) {
		t.Fatalf("expected ErrAlreadyFriends, got %v", err)
	}

	// Both Alice & Bob see the auto-created 1v1 DM channel in ChannelsForActor and can chat!
	aliceActor := Actor{UserID: alice.UserID, Username: alice.Username, DisplayName: alice.DisplayName}
	bobActor := Actor{UserID: bob.UserID, Username: bob.Username, DisplayName: bob.DisplayName}
	hasDM := func(chs []Channel) bool {
		for _, c := range chs {
			if c.ID == wantDM {
				return true
			}
		}
		return false
	}
	if !hasDM(svc.ChannelsForActor(aliceActor)) || !hasDM(svc.ChannelsForActor(bobActor)) {
		t.Fatalf("expected auto-created DM %s visible to both friends", wantDM)
	}
	if _, err := svc.SendRich(aliceActor, SendInput{ChannelID: wantDM, Text: "哈喽，好友私聊已自动开通！"}); err != nil {
		t.Fatalf("send to auto-opened friend DM failed: %v", err)
	}

	// 5. Restart service from same DataDir -> chat_friends.json recovers friendships & DM channels!
	reloaded, err := NewServiceWithConfig(Config{DataDir: dir, Mode: "server"})
	if err != nil {
		t.Fatalf("reload chat service: %v", err)
	}
	aliceFriends := reloaded.ListFriends(alice.UserID)
	if len(aliceFriends) != 1 || aliceFriends[0].UserID != bob.UserID || aliceFriends[0].ChannelID != wantDM || aliceFriends[0].PhoneMasked != "139****9999" {
		t.Fatalf("reloaded ListFriends mismatch: %+v", aliceFriends)
	}

	// 6. RemoveFriend deletes bidirectional relation cleanly
	if err := reloaded.RemoveFriend(alice.UserID, bob.UserID); err != nil {
		t.Fatalf("RemoveFriend failed: %v", err)
	}
	if reloaded.IsFriend(alice.UserID, bob.UserID) || reloaded.IsFriend(bob.UserID, alice.UserID) {
		t.Fatalf("expected friendship removed in both directions")
	}
	if err := reloaded.RemoveFriend(alice.UserID, bob.UserID); !errors.Is(err, ErrFriendNotFound) {
		t.Fatalf("expected ErrFriendNotFound on second remove, got %v", err)
	}
}

func TestPersonalGroupByRegularUserInviteAndLeave(t *testing.T) {
	svc, err := NewServiceWithConfig(Config{DataDir: t.TempDir(), Mode: "server"})
	if err != nil {
		t.Fatalf("NewServiceWithConfig: %v", err)
	}

	alice := PersonalPeer{UserID: "usr_alice", Username: "alice", DisplayName: "Alice", FriendCode: "HH-A00001"}
	bob := PersonalPeer{UserID: "usr_bob", Username: "bob", DisplayName: "Bob", FriendCode: "HH-B00002"}
	charlie := PersonalPeer{UserID: "usr_charlie", Username: "charlie", DisplayName: "Charlie", FriendCode: "HH-C00003"}
	dave := PersonalPeer{UserID: "usr_dave", Username: "dave", DisplayName: "Dave", FriendCode: "HH-D00004"}
	eve := PersonalPeer{UserID: "usr_eve", Username: "eve", DisplayName: "Eve", FriendCode: "HH-E00005"}
	for _, p := range []PersonalPeer{alice, bob, charlie, dave, eve} {
		svc.SyncPersonalUser(p)
	}

	makeFriends := func(a, b PersonalPeer) {
		t.Helper()
		req, err := svc.SendFriendRequest(a, b.UserID, "加个好友", "search")
		if err != nil {
			t.Fatalf("SendFriendRequest %s->%s: %v", a.UserID, b.UserID, err)
		}
		if _, _, err := svc.RespondFriendRequest(b.UserID, req.ID, true); err != nil {
			t.Fatalf("RespondFriendRequest %s: %v", b.UserID, err)
		}
	}
	// Alice is friends with Bob & Charlie (NOT Eve); Bob is friends with Dave
	makeFriends(alice, bob)
	makeFriends(alice, charlie)
	makeFriends(bob, dave)

	// 1. Regular non-admin Alice CANNOT add non-friend Eve to personal group -> ErrNotFriendForGroup
	if _, err := svc.CreatePersonalGroup(alice, "周末配音小队", []string{bob.UserID, eve.UserID}); !errors.Is(err, ErrNotFriendForGroup) {
		t.Fatalf("expected ErrNotFriendForGroup when adding stranger Eve, got %v", err)
	}

	// 2. Regular non-admin Alice freely creates personal group with friends Bob & Charlie!
	grpCh, err := svc.CreatePersonalGroup(alice, "周末配音小队", []string{bob.UserID, charlie.UserID})
	if err != nil {
		t.Fatalf("CreatePersonalGroup failed: %v", err)
	}
	if grpCh.Kind != "custom" || grpCh.OwnerID != alice.UserID || len(grpCh.MemberIDs) != 3 {
		t.Fatalf("unexpected created personal group: %+v", grpCh)
	}

	// 3. Regular group member Bob (neither admin nor owner!) invites HIS friend Dave into the group!
	bobActor := Actor{UserID: bob.UserID, Username: bob.Username, DisplayName: bob.DisplayName, IsAdmin: false}
	if _, err := svc.InviteFriendsToGroup(bobActor, grpCh.ID, []string{eve.UserID}); !errors.Is(err, ErrNotFriendForGroup) {
		t.Fatalf("expected ErrNotFriendForGroup when Bob invites non-friend Eve, got %v", err)
	}
	updatedCh, err := svc.InviteFriendsToGroup(bobActor, grpCh.ID, []string{dave.UserID})
	if err != nil || len(updatedCh.MemberIDs) != 4 {
		t.Fatalf("Bob InviteFriendsToGroup(Dave) failed: ch=%+v err=%v", updatedCh, err)
	}

	// Dave can now send & read messages in the group; Eve still gets 403 Forbidden!
	daveActor := Actor{UserID: dave.UserID, Username: dave.Username, DisplayName: dave.DisplayName}
	eveActor := Actor{UserID: eve.UserID, Username: eve.Username, DisplayName: eve.DisplayName}
	if _, err := svc.SendRich(daveActor, SendInput{ChannelID: grpCh.ID, Text: "大家好，我是 Bob 拉进来的！"}); err != nil {
		t.Fatalf("Dave send to personal group failed: %v", err)
	}
	if _, err := svc.QueryHistoryAuthorized(eveActor, grpCh.ID, 0, 20, ""); !errors.Is(err, ErrChannelForbidden) {
		t.Fatalf("stranger Eve MUST still get ErrChannelForbidden, got %v", err)
	}

	// 4. Owner Alice leaves -> ownership transfers to Bob; Alice loses access
	aliceActor := Actor{UserID: alice.UserID, Username: alice.Username, DisplayName: alice.DisplayName}
	if err := svc.LeavePersonalGroup(aliceActor, grpCh.ID); err != nil {
		t.Fatalf("Alice LeavePersonalGroup failed: %v", err)
	}
	if _, err := svc.QueryHistoryAuthorized(aliceActor, grpCh.ID, 0, 20, ""); !errors.Is(err, ErrChannelForbidden) {
		t.Fatalf("expected Alice to lose access after leaving group, got %v", err)
	}
	// Remaining members leave -> last exit deactivates the empty group cleanly
	charlieActor := Actor{UserID: charlie.UserID, Username: charlie.Username, DisplayName: charlie.DisplayName}
	for _, a := range []Actor{bobActor, charlieActor, daveActor} {
		if err := svc.LeavePersonalGroup(a, grpCh.ID); err != nil {
			t.Fatalf("%s LeavePersonalGroup failed: %v", a.UserID, err)
		}
	}
	if err := svc.LeavePersonalGroup(daveActor, grpCh.ID); !errors.Is(err, ErrChannelNotFound) {
		t.Fatalf("expected ErrChannelNotFound after all members left empty group, got %v", err)
	}
}

func TestLANDiscoveryBeaconFilterExpiryFriendBadgesAndGracefulDegrade(t *testing.T) {
	now := time.Date(2026, 12, 5, 14, 0, 0, 0, time.UTC)
	svc, err := NewServiceWithConfig(Config{DataDir: t.TempDir(), Mode: "local"})
	if err != nil {
		t.Fatalf("NewServiceWithConfig: %v", err)
	}

	// 1. Offline deterministic packet parsing + self-filtering + 30s TTL cleanup (Port=0 disables real UDP socket)
	disc := NewLANDiscovery(LANDiscoveryConfig{
		Port:      0,
		HTTPPort:  18900,
		MachineID: "HHM-SELF-0001",
		PeerTTL:   30 * time.Second,
		Now:       func() time.Time { return now },
	})
	disc.UpdateIdentity(LANBeaconPacket{
		UserID:      "usr_me",
		Username:    "me_creator",
		DisplayName: "我自己",
		FriendCode:  "HH-ME0001",
		HTTPPort:    18900,
		MachineID:   "HHM-SELF-0001",
	})
	svc.SetLANDiscovery(disc)
	_ = disc.Start()
	if st := disc.Status(); st.Enabled || st.Running {
		t.Fatalf("Port=0 expected disabled discovery, got %+v", st)
	}

	// Self packet by userId MUST be filtered out
	selfByUID, _ := json.Marshal(LANBeaconPacket{
		Magic: LANBeaconMagic, UserID: "usr_me", Username: "me_creator", DisplayName: "我自己", MachineID: "OTHER-M", TS: now.Unix(),
	})
	if disc.HandlePacket(selfByUID, "192.168.1.10") {
		t.Fatalf("expected self beacon by userId to be filtered out")
	}

	// Self packet by machineId MUST be filtered out
	selfByMach, _ := json.Marshal(LANBeaconPacket{
		Magic: LANBeaconMagic, UserID: "usr_other_tab", Username: "tab", DisplayName: "同机多开", MachineID: "HHM-SELF-0001", TS: now.Unix(),
	})
	if disc.HandlePacket(selfByMach, "192.168.1.10") {
		t.Fatalf("expected self beacon by machineId to be filtered out")
	}

	// Invalid magic / corrupt JSON MUST be rejected
	if disc.HandlePacket([]byte(`{"magic":"WRONG","userId":"u1"}`), "192.168.1.22") {
		t.Fatalf("expected wrong magic packet to be rejected")
	}
	if disc.HandlePacket([]byte(`not-json`), "192.168.1.22") {
		t.Fatalf("expected malformed JSON packet to be rejected")
	}

	// Valid remote LAN peer packet MUST be discovered with LAN IP & friend badges
	remoteRaw, _ := json.Marshal(LANBeaconPacket{
		Magic:       LANBeaconMagic,
		UserID:      "usr_lan_peer",
		Username:    "lan_buddy",
		DisplayName: "隔壁工位小王",
		FriendCode:  "HH-LAN888",
		AvatarURL:   "/api/v1/auth/avatar/avt_wang.png",
		HTTPPort:    18900,
		MachineID:   "HHM-REMOTE-9999",
		TS:          now.Unix(),
	})
	if !disc.HandlePacket(remoteRaw, "192.168.1.88") {
		t.Fatalf("expected valid LAN peer packet to be accepted")
	}

	peers := svc.ListLANPeers("usr_me")
	if len(peers) != 1 || peers[0].UserID != "usr_lan_peer" || peers[0].LANIP != "192.168.1.88" || peers[0].IsFriend || peers[0].RequestPending {
		t.Fatalf("unexpected initial ListLANPeers: %+v", peers)
	}

	// Send LAN friend request -> ListLANPeers reflects RequestPending=true; after accept -> IsFriend=true!
	mePeer := PersonalPeer{UserID: "usr_me", Username: "me_creator", DisplayName: "我自己", FriendCode: "HH-ME0001"}
	lanReq, err := svc.SendFriendRequest(mePeer, "usr_lan_peer", "同局域网加个好友", "lan")
	if err != nil || lanReq.Source != "lan" {
		t.Fatalf("SendFriendRequest(lan) failed: %v", err)
	}
	peersPending := svc.ListLANPeers("usr_me")
	if len(peersPending) != 1 || !peersPending[0].RequestPending || peersPending[0].IsFriend {
		t.Fatalf("expected RequestPending=true after sending LAN request, got %+v", peersPending)
	}
	if _, _, err := svc.RespondFriendRequest("usr_lan_peer", lanReq.ID, true); err != nil {
		t.Fatalf("RespondFriendRequest(lan) failed: %v", err)
	}
	peersFriend := svc.ListLANPeers("usr_me")
	if len(peersFriend) != 1 || !peersFriend[0].IsFriend || peersFriend[0].RequestPending {
		t.Fatalf("expected IsFriend=true & RequestPending=false after accept, got %+v", peersFriend)
	}

	// Advance clock by 31s (> 30s TTL) -> peer auto-pruned as offline!
	now = now.Add(31 * time.Second)
	if afterExp := svc.ListLANPeers("usr_me"); len(afterExp) != 0 {
		t.Fatalf("expected LAN peer expired after 31s without heartbeat, got %+v", afterExp)
	}

	// 2. Test graceful degradation when UDP port is already occupied (MUST NOT crash or error out!)
	occupyConn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		t.Fatalf("listen dummy UDP port: %v", err)
	}
	defer occupyConn.Close()
	busyPort := occupyConn.LocalAddr().(*net.UDPAddr).Port

	degradedDisc := NewLANDiscovery(LANDiscoveryConfig{
		Port:      busyPort,
		HTTPPort:  18900,
		MachineID: "HHM-DEGRADE",
	})
	if err := degradedDisc.Start(); err != nil {
		t.Fatalf("LANDiscovery.Start must gracefully degrade instead of returning fatal error, got %v", err)
	}
	st := degradedDisc.Status()
	if !st.Degraded || st.Running || st.Notice == "" || st.LastError == "" {
		t.Fatalf("expected graceful Degraded status on occupied UDP port %d, got %+v", busyPort, st)
	}
	degradedDisc.Stop()

	// 3. Test InjectPeerForTest helper
	disc.InjectPeerForTest(LANPeer{
		UserID:      "usr_injected",
		Username:    "injected_u",
		DisplayName: "测试注入同伴",
		LANIP:       "10.0.0.55",
		HTTPPort:    18900,
		MachineID:   "HHM-INJECT",
	})
	if got := svc.ListLANPeers("usr_me"); len(got) != 1 || got[0].UserID != "usr_injected" {
		t.Fatalf("InjectPeerForTest expected 1 peer, got %+v", got)
	}

	// 4. Real UDP socket send/receive verification on an ephemeral port (no conflict with 39831)
	probe, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		t.Fatalf("probe free UDP port: %v", err)
	}
	freePort := probe.LocalAddr().(*net.UDPAddr).Port
	_ = probe.Close()

	liveDisc := NewLANDiscovery(LANDiscoveryConfig{
		Port:              freePort,
		HTTPPort:          18900,
		MachineID:         "HHM-LIVE-SELF",
		BroadcastInterval: 10 * time.Second,
		PeerTTL:           30 * time.Second,
	})
	liveDisc.UpdateIdentity(LANBeaconPacket{
		UserID:      "usr_live_me",
		Username:    "live_me",
		DisplayName: "实时测试本机",
		MachineID:   "HHM-LIVE-SELF",
	})
	if err := liveDisc.Start(); err != nil {
		t.Fatalf("liveDisc Start: %v", err)
	}
	defer liveDisc.Stop()
	if st := liveDisc.Status(); !st.Running || st.Degraded {
		t.Fatalf("expected liveDisc running cleanly on port %d, got %+v", freePort, st)
	}

	sender, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: freePort})
	if err != nil {
		t.Fatalf("dial local UDP: %v", err)
	}
	defer sender.Close()
	wirePkt, _ := json.Marshal(LANBeaconPacket{
		Magic:       LANBeaconMagic,
		UserID:      "usr_udp_peer",
		Username:    "udp_neighbor",
		DisplayName: "局域网真实UDP邻居",
		FriendCode:  "HH-UDP777",
		HTTPPort:    18901,
		MachineID:   "HHM-UDP-PEER",
		TS:          time.Now().Unix(),
	})
	if _, err := sender.Write(wirePkt); err != nil {
		t.Fatalf("write UDP beacon: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	foundUDP := false
	for time.Now().Before(deadline) {
		for _, p := range liveDisc.Peers("usr_live_me") {
			if p.UserID == "usr_udp_peer" && p.FriendCode == "HH-UDP777" && p.LANIP == "127.0.0.1" {
				foundUDP = true
				break
			}
		}
		if foundUDP {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !foundUDP {
		t.Fatalf("expected live UDP listener on port %d to receive remote beacon packet", freePort)
	}
}
