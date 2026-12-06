package collab

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/ws"
)

func TestImportNodesAndEdgesAtomicBatchRollbackAndPermissions(t *testing.T) {
	dataDir := t.TempDir()
	hub, err := NewHubWithConfig(dataDir, "server", func(uid string) (int, string) {
		return 8, "专业版"
	}, 108)
	if err != nil {
		t.Fatalf("NewHubWithConfig: %v", err)
	}

	ownerID := "u_skill_owner"
	viewerID := "u_skill_viewer"
	room := hub.CreateRoomForUser("M14分镜一键导入画布", ownerID, "导演A")
	vwInv, _ := hub.CreateInvite(room.ID, ownerID, false, RoleViewer, 24, 5)
	_, _, _ = hub.JoinRoomByInvite(vwInv.Code, viewerID, "审阅B")

	// Start WS server so we verify live broadcast to connected peers
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uid := r.URL.Query().Get("uid")
		role, aErr := hub.AuthorizeWSConnect(room.ID, uid, false)
		if aErr != nil {
			http.Error(w, aErr.Error(), http.StatusForbidden)
			return
		}
		conn, uErr := ws.Upgrade(w, r)
		if uErr != nil {
			return
		}
		hub.ServeWSWithRole(conn, room.ID, uid, uid, "", role)
	}))
	defer srv.Close()

	viewerConn, viewerR := dialTestWS(t, srv.Listener.Addr().String(), "/ws?uid="+viewerID)
	defer viewerConn.Close()
	_ = waitWSFrameContaining(t, viewerConn, viewerR, `"room_init"`)

	// Viewer must NOT be allowed to batch-import nodes
	if _, pErr := hub.ImportNodesAndEdgesForUser(room.ID, viewerID, "审阅B", false, []*CanvasNode{
		{ID: "n_bad", Kind: "script", Title: "越权节点"},
	}, nil); !errors.Is(pErr, ErrPermissionDenied) {
		t.Fatalf("expected ErrPermissionDenied for viewer batch import, got %v", pErr)
	}

	// Seed 1 existing node to verify ImportNodesAndEdges merges without wiping existing canvas content
	seedRes, err := hub.ImportNodesAndEdges(room.ID, "导演A", []*CanvasNode{
		{ID: "existing_seed", Kind: "script", Title: "原有剧本", Prompt: "既有内容", X: 50, Y: 50},
	}, nil)
	if err != nil || len(seedRes.ImportedNodeIDs) != 1 {
		t.Fatalf("seed import failed: %+v err=%v", seedRes, err)
	}
	_ = waitWSFrameContaining(t, viewerConn, viewerR, `"existing_seed"`)

	// Atomic batch import: 4 nodes (all at 0,0 -> must auto-layout below existing node without overlap; 1 missing ID -> auto-generated)
	// + 4 edges (2 valid, 1 duplicate pair, 1 dangling missing target -> SkippedEdges == 2)
	batchNodes := []*CanvasNode{
		{ID: "skill_char_1", Kind: "character", Title: "女主设定", Prompt: "玄衣女剑客", SelectedModel: "jimeng-image-3.0", LockedBy: "spoofed"},
		{ID: "skill_scene_1", Kind: "scene", Title: "风雪古庙", Prompt: "暴雪古寺", SelectedModel: "flux-1.1-pro"},
		{ID: "skill_shot_1", Kind: "storyboard", Title: "分镜1-1", Prompt: "破门拔剑", SelectedModel: "doubao-seedance-2.0"},
		{ID: "", Kind: "audio", Title: "环境音效", Prompt: "风雪呼啸声", SelectedModel: "gpt-4o-mini-tts"},
	}
	batchEdges := []*CanvasEdge{
		{FromID: "skill_char_1", ToID: "skill_shot_1", Label: "首帧"},
		{FromID: "skill_scene_1", ToID: "skill_shot_1", Label: "背景"},
		{FromID: "skill_char_1", ToID: "skill_shot_1", Label: "重复边应去重"},
		{FromID: "skill_shot_1", ToID: "non_existent_node", Label: "孤立无效边"},
	}

	res, err := hub.ImportNodesAndEdges(room.ID, "M14短剧导演Skill", batchNodes, batchEdges)
	if err != nil {
		t.Fatalf("ImportNodesAndEdges failed: %v", err)
	}
	if len(res.ImportedNodeIDs) != 4 || len(res.ImportedEdgeIDs) != 2 || res.SkippedEdges != 2 || res.SnapshotID == "" {
		t.Fatalf("unexpected ImportNodesResult: nodes=%d edges=%d skipped=%d snap=%q",
			len(res.ImportedNodeIDs), len(res.ImportedEdgeIDs), res.SkippedEdges, res.SnapshotID)
	}
	if res.State.Nodes["existing_seed"] == nil {
		t.Fatalf("existing node should be preserved during incremental batch import")
	}
	if res.State.Nodes["skill_char_1"].LockedBy != "" {
		t.Fatalf("imported node must never keep spoofed lock ownership")
	}
	if res.State.Nodes["skill_char_1"].X == res.State.Nodes["skill_scene_1"].X && res.State.Nodes["skill_char_1"].Y == res.State.Nodes["skill_scene_1"].Y {
		t.Fatalf("expected auto-layout to avoid stacking imported nodes at identical coordinates")
	}

	// Online viewer must receive batch_import room_restored event in real time!
	frame := waitWSFrameContaining(t, viewerConn, viewerR, `"batch_import"`)
	if !strings.Contains(frame, `"skill_shot_1"`) {
		t.Fatalf("expected batch_import frame to contain skill_shot_1, got %s", frame)
	}

	// Verify safety snapshot allows 1-click rollback to pre-import state
	rolledBack, err := hub.RestoreSnapshot(room.ID, res.SnapshotID, ownerID, "导演A", false)
	if err != nil {
		t.Fatalf("RestoreSnapshot before_import failed: %v", err)
	}
	if rolledBack.Nodes["skill_shot_1"] != nil || rolledBack.Nodes["existing_seed"] == nil {
		t.Fatalf("rollback did not restore exact pre-import state")
	}
}

func TestPingPongHeartbeatOrphanLockSelfHealingAndReconnectQuota(t *testing.T) {
	dataDir := t.TempDir()
	hub, err := NewHubWithConfig(dataDir, "server", func(uid string) (int, string) {
		return 2, "免费体验版"
	}, 16)
	if err != nil {
		t.Fatalf("NewHubWithConfig: %v", err)
	}

	ownerID := "u_hb_owner"
	ed2ID := "u_hb_editor2"
	room := hub.CreateRoomForUser("心跳与重连自愈画布", ownerID, "房主")
	edInv, _ := hub.CreateInvite(room.ID, ownerID, false, RoleEditor, 24, 5)
	_, _, _ = hub.JoinRoomByInvite(edInv.Code, ed2ID, "编辑2")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uid := r.URL.Query().Get("uid")
		role, aErr := hub.AuthorizeWSConnect(room.ID, uid, false)
		if aErr != nil {
			http.Error(w, aErr.Error(), http.StatusForbidden)
			return
		}
		conn, uErr := ws.Upgrade(w, r)
		if uErr != nil {
			return
		}
		hub.ServeWSWithRole(conn, room.ID, uid, uid, "", role)
	}))
	defer srv.Close()
	addr := srv.Listener.Addr().String()

	c1, r1 := dialTestWS(t, addr, "/ws?uid="+ownerID)
	defer c1.Close()
	_ = waitWSFrameContaining(t, c1, r1, `"room_init"`)

	// 1. Ping -> Pong heartbeat verification
	writeMaskedWSJSON(t, c1, map[string]any{"type": "ping"})
	pong := waitWSFrameContaining(t, c1, r1, `"pong"`)
	if !strings.Contains(pong, `"ts"`) {
		t.Fatalf("expected pong with ts, got %s", pong)
	}

	// 2. Editor2 connects twice (simulating reconnect / dual-tab before old socket drops) -> must NOT hit editor quota!
	c2a, r2a := dialTestWS(t, addr, "/ws?uid="+ed2ID)
	defer c2a.Close()
	_ = waitWSFrameContaining(t, c2a, r2a, `"room_init"`)

	if _, authErr := hub.AuthorizeWSConnect(room.ID, ed2ID, false); authErr != nil {
		t.Fatalf("same editor reconnecting should not be blocked by MaxCollabEditors: %v", authErr)
	}

	// 3. Simulate an orphaned lock left by a vanished peerID -> CheckNodeEditable & reconnecting client MUST self-heal it!
	rm, _ := hub.findRoom(room.ID)
	rm.mu.Lock()
	rm.state.Nodes["orphan_node"] = &CanvasNode{
		ID:             "orphan_node",
		Kind:           "storyboard",
		Title:          "孤儿锁测试节点",
		LockedBy:       "ghost",
		LockedByUserID: "u_ghost",
		LockedByPeerID: "peer_dead_9999",
		Status:         "idle",
		Lamport:        10,
	}
	rm.mu.Unlock()

	if editErr := hub.CheckNodeEditable(room.ID, "orphan_node", ownerID, "房主", false); editErr != nil {
		t.Fatalf("expected CheckNodeEditable to self-heal orphan lock, got %v", editErr)
	}
	snap, _, _, _, _ := hub.GetRoomDetail(room.ID, ownerID, false)
	if snap.Nodes["orphan_node"].LockedBy != "" || snap.Nodes["orphan_node"].LockedByPeerID != "" {
		t.Fatalf("orphan lock was not cleared: %+v", snap.Nodes["orphan_node"])
	}

	// 4. CleanupStalePeers removes idle sessions & releases their locks
	writeMaskedWSJSON(t, c2a, map[string]any{"type": "node_lock", "nodeId": "orphan_node"})
	_ = waitWSFrameContaining(t, c1, r1, `"lockedBy"`)

	rm.mu.Lock()
	for _, sess := range rm.clients {
		if sess.peer.UserID == ed2ID {
			sess.peer.UpdatedAt = time.Now().Add(-10 * time.Minute)
		}
	}
	rm.mu.Unlock()

	removed := hub.CleanupStalePeers(2 * time.Minute)
	if removed != 1 {
		t.Fatalf("expected 1 stale peer cleaned up, got %d", removed)
	}
	snapAfterClean, _, _, _, _ := hub.GetRoomDetail(room.ID, ownerID, false)
	if snapAfterClean.Nodes["orphan_node"].LockedBy != "" {
		t.Fatalf("expected stale peer's node lock released after CleanupStalePeers")
	}
}

func TestVersionConflictProtectionAndLargeCanvasNonBlockingBroadcast(t *testing.T) {
	dataDir := t.TempDir()
	hub, err := NewHubWithConfig(dataDir, "local", nil, 16)
	if err != nil {
		t.Fatalf("NewHubWithConfig: %v", err)
	}
	room := hub.CreateRoomForUser("版本冲突与大画布广播压测", "local-admin", "创作者")

	// Pre-populate 100 nodes via ImportNodesAndEdges
	bulkNodes := make([]*CanvasNode, 0, 100)
	for i := 0; i < 100; i++ {
		bulkNodes = append(bulkNodes, &CanvasNode{
			ID:     fmt.Sprintf("bulk_%03d", i),
			Kind:   "storyboard",
			Title:  fmt.Sprintf("分镜 #%d", i),
			Prompt: "初始镜头提示词",
			X:      float64((i % 10) * 300),
			Y:      float64((i / 10) * 180),
		})
	}
	if _, err := hub.ImportNodesAndEdges(room.ID, "创作者", bulkNodes, nil); err != nil {
		t.Fatalf("bulk import: %v", err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uid := r.URL.Query().Get("uid")
		conn, uErr := ws.Upgrade(w, r)
		if uErr != nil {
			return
		}
		hub.ServeWSWithRole(conn, room.ID, uid, uid, "", RoleEditor)
	}))
	defer srv.Close()
	addr := srv.Listener.Addr().String()

	peerA, readerA := dialTestWS(t, addr, "/ws?uid=peerA")
	defer peerA.Close()
	initA := waitWSFrameContaining(t, peerA, readerA, `"room_init"`)
	var initEvt struct {
		State RoomSnapshot `json:"state"`
	}
	_ = json.Unmarshal([]byte(initA), &initEvt)
	baseLamport := initEvt.State.Nodes["bulk_000"].Lamport

	peerB, readerB := dialTestWS(t, addr, "/ws?uid=peerB")
	defer peerB.Close()
	_ = waitWSFrameContaining(t, peerB, readerB, `"room_init"`)

	// 1. PeerA updates title of bulk_000 (advances FieldClocks["title"] > baseLamport)
	writeMaskedWSJSON(t, peerA, map[string]any{
		"type":   "node_patch",
		"nodeId": "bulk_000",
		"fields": map[string]any{"title": "最新定稿标题V2"},
	})
	_ = waitWSFrameContaining(t, peerB, readerB, `"最新定稿标题V2"`)

	// PeerB sends a stale node_patch with old baseLamport attempting to overwrite title AND edit prompt:
	// title MUST be protected (skipped), while non-conflicting prompt applies and version_conflict is reported!
	writeMaskedWSJSON(t, peerB, map[string]any{
		"type":        "node_patch",
		"nodeId":      "bulk_000",
		"baseLamport": baseLamport,
		"fields":      map[string]any{"title": "过时旧标题", "prompt": "无冲突的新提示词"},
	})
	conflictFrame := waitWSFrameContaining(t, peerB, readerB, `"version_conflict"`)
	if !strings.Contains(conflictFrame, `"title"`) {
		t.Fatalf("expected title listed in skippedFields of version_conflict, got %s", conflictFrame)
	}
	snap1, _, _, _, _ := hub.GetRoomDetail(room.ID, "local-admin", true)
	if snap1.Nodes["bulk_000"].Title != "最新定稿标题V2" || snap1.Nodes["bulk_000"].Prompt != "无冲突的新提示词" {
		t.Fatalf("field-level version guard failed: %+v", snap1.Nodes["bulk_000"])
	}

	// 2. Simulate pruned revision history (e.g. after restart) + stale node_upsert -> must NOT clobber newer FieldClocks!
	rm, _ := hub.findRoom(room.ID)
	rm.mu.Lock()
	rm.nodeRevisions = make(map[string]map[int64]CanvasNode)
	rm.mu.Unlock()

	writeMaskedWSJSON(t, peerB, map[string]any{
		"type": "node_upsert",
		"node": map[string]any{
			"id":      "bulk_000",
			"kind":    "storyboard",
			"title":   "远古覆盖标题",
			"prompt":  "远古覆盖提示词",
			"x":       999,
			"y":       999,
			"lamport": baseLamport,
		},
	})
	_ = waitWSFrameContaining(t, peerA, readerA, `"bulk_000"`)
	snap2, _, _, _, _ := hub.GetRoomDetail(room.ID, "local-admin", true)
	if snap2.Nodes["bulk_000"].Title != "最新定稿标题V2" || snap2.Nodes["bulk_000"].Prompt != "无冲突的新提示词" {
		t.Fatalf("stale node_upsert without base revision overwrote newer fields! got %+v", snap2.Nodes["bulk_000"])
	}

	// 3. Connect a deliberately stalled slow peer (never reads frames) and send 160 moves (> 128 sendCh buffer):
	// stalled peer must be evicted cleanly without blocking healthy peerA!
	slowPeer, _ := dialTestWS(t, addr, "/ws?uid=slowPeer")
	defer slowPeer.Close()

	const totalMoves = 160
	wantLastX := fmt.Sprintf(`"x":%d`, 100+(totalMoves-1)*5)

	// Start concurrent healthy readers BEFORE bursting >128 frames so peerA (and sender peerB)
	// continuously drain frames while stalled slowPeer never reads.
	type readRes struct {
		frame string
		err   error
	}
	peerAReady := make(chan struct{})
	peerADone := make(chan readRes, 1)
	go func() {
		close(peerAReady)
		frame, rErr := readWSFrameContainingMax(peerA, readerA, wantLastX, 240, 3*time.Second)
		peerADone <- readRes{frame: frame, err: rErr}
	}()
	peerBDrainDone := make(chan struct{})
	go func() {
		defer close(peerBDrainDone)
		_, _ = readWSFrameContainingMax(peerB, readerB, wantLastX, 240, 3*time.Second)
	}()
	<-peerAReady

	start := time.Now()
	for i := 0; i < totalMoves; i++ {
		writeMaskedWSJSON(t, peerB, map[string]any{
			"type":   "node_move",
			"nodeId": "bulk_001",
			"x":      float64(100 + i*5),
			"y":      float64(200 + i*3),
		})
		// Yield briefly every 32 frames (~10ms total) so healthy writer goroutines drain sendCh
		// under heavy parallel CPU load while stalled slowPeer remains unread.
		if i%32 == 31 {
			time.Sleep(2 * time.Millisecond)
		}
	}

	select {
	case res := <-peerADone:
		if res.err != nil {
			t.Fatalf("healthy peerA failed waiting for %q: %v", wantLastX, res.err)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for healthy peerA to receive %q", wantLastX)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("broadcast was slowed down by stalled peer: took %v", elapsed)
	}
	select {
	case <-peerBDrainDone:
	case <-time.After(1 * time.Second):
	}
}

func readWSFrameContainingMax(conn interface{ SetReadDeadline(time.Time) error }, br interface {
	Read([]byte) (int, error)
}, substr string, maxFrames int, timeout time.Duration) (string, error) {
	_ = conn.SetReadDeadline(time.Now().Add(timeout))
	readFull := func(dst []byte) error {
		off := 0
		for off < len(dst) {
			n, err := br.Read(dst[off:])
			off += n
			if err != nil {
				return err
			}
		}
		return nil
	}
	for i := 0; i < maxFrames; i++ {
		hdr := make([]byte, 2)
		if err := readFull(hdr); err != nil {
			return "", fmt.Errorf("read ws frame waiting for %q failed after %d frames: %w", substr, i, err)
		}
		length := int(hdr[1] & 0x7F)
		switch length {
		case 126:
			ext := make([]byte, 2)
			if err := readFull(ext); err != nil {
				return "", fmt.Errorf("read ws ext16 header: %w", err)
			}
			length = int(ext[0])<<8 | int(ext[1])
		case 127:
			ext := make([]byte, 8)
			if err := readFull(ext); err != nil {
				return "", fmt.Errorf("read ws ext64 header: %w", err)
			}
			length = int(ext[4])<<24 | int(ext[5])<<16 | int(ext[6])<<8 | int(ext[7])
		}
		buf := make([]byte, length)
		if err := readFull(buf); err != nil {
			return "", fmt.Errorf("read ws payload: %w", err)
		}
		s := string(buf)
		if strings.Contains(s, substr) {
			return s, nil
		}
	}
	return "", fmt.Errorf("did not receive frame containing %q within %d frames", substr, maxFrames)
}

func waitWSFrameContainingMax(t *testing.T, conn interface{ SetReadDeadline(time.Time) error }, br interface {
	Read([]byte) (int, error)
}, substr string, maxFrames int) string {
	t.Helper()
	s, err := readWSFrameContainingMax(conn, br, substr, maxFrames, 3*time.Second)
	if err != nil {
		t.Fatalf("%v", err)
	}
	return s
}
