package collab

import (
	"bufio"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/ws"
)

func TestCollabInvitesMaxEditorsServerGuardLocksMergeAndSnapshotBroadcast(t *testing.T) {
	dataDir := t.TempDir()
	memEngine, err := membership.NewEngine(dataDir)
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}

	ownerID := "u_owner"
	ed2ID := "u_editor_2"
	ed3ID := "u_editor_3"
	viewerID := "u_viewer_1"
	commenterID := "u_commenter_1"
	strangerID := "u_stranger_x"

	memEngine.EnsureUserAccount(ownerID, "总导演房主")
	memEngine.EnsureUserAccount(ed2ID, "主分镜师B")
	memEngine.EnsureUserAccount(ed3ID, "特效师C")
	memEngine.EnsureUserAccount(viewerID, "出品方审阅D")
	memEngine.EnsureUserAccount(commenterID, "监制批注E")

	hub, err := NewHubWithConfig(dataDir, "server", func(uid string) (int, string) {
		p := memEngine.GetUserPlan(uid)
		return p.MaxCollabEditors, p.Name
	}, 108)
	if err != nil {
		t.Fatalf("NewHubWithConfig: %v", err)
	}

	// 1. Owner creates a private collaboration room in server mode (Free tier -> MaxCollabEditors = 2)
	room := hub.CreateRoomForUser("短剧第02集精修画布", ownerID, "总导演房主")
	if room.IsPublicLobby {
		t.Fatalf("user-created room must not be public lobby")
	}

	// Stranger MUST be intercepted before WS upgrade in server mode!
	if _, authErr := hub.AuthorizeWSConnect(room.ID, strangerID, false); !errors.Is(authErr, ErrNotRoomMember) {
		t.Fatalf("expected ErrNotRoomMember for uninvited stranger in server mode, got %v", authErr)
	}

	// 2. Owner generates role-specific invite codes: editor, commenter, viewer
	edInv, err := hub.CreateInvite(room.ID, ownerID, false, RoleEditor, 24, 10)
	if err != nil {
		t.Fatalf("CreateInvite editor: %v", err)
	}
	vwInv, err := hub.CreateInvite(room.ID, ownerID, false, RoleViewer, 24, 10)
	if err != nil {
		t.Fatalf("CreateInvite viewer: %v", err)
	}
	cmInv, err := hub.CreateInvite(room.ID, ownerID, false, RoleCommenter, 24, 10)
	if err != nil {
		t.Fatalf("CreateInvite commenter: %v", err)
	}

	// Editor #2 joins -> total editors = 2 (owner + ed2) == Free plan MaxCollabEditors (2) -> OK!
	if _, mem, jErr := hub.JoinRoomByInvite(edInv.Code, ed2ID, "主分镜师B"); jErr != nil || mem.Role != RoleEditor {
		t.Fatalf("Editor #2 join failed: mem=%+v err=%v", mem, jErr)
	}

	// Editor #3 tries to join -> exceeds Free plan MaxCollabEditors (2) -> MUST FAIL with upgrade prompt!
	if _, _, jErr := hub.JoinRoomByInvite(edInv.Code, ed3ID, "特效师C"); !errors.Is(jErr, ErrEditorQuotaExceeded) {
		t.Fatalf("expected ErrEditorQuotaExceeded for 3rd editor on Free plan, got %v", jErr)
	}

	// Viewer joins while editor seats are full -> MUST SUCCEED because viewer doesn't occupy editor seats!
	if _, mem, jErr := hub.JoinRoomByInvite(vwInv.Code, viewerID, "出品方审阅D"); jErr != nil || mem.Role != RoleViewer {
		t.Fatalf("Viewer join should bypass editor seat cap, got mem=%+v err=%v", mem, jErr)
	}

	// Commenter also joins cleanly -> MUST SUCCEED!
	if _, mem, jErr := hub.JoinRoomByInvite(cmInv.Code, commenterID, "监制批注E"); jErr != nil || mem.Role != RoleCommenter {
		t.Fatalf("Commenter join failed: mem=%+v err=%v", mem, jErr)
	}

	// Owner upgrades membership to Pro Monthly (MaxCollabEditors = 8) -> Editor #3 can now join!
	ord, _ := memEngine.CreateRechargeOrder(ownerID, "sub_pro_m", "local_sandbox")
	_, _, _ = memEngine.ConfirmPaymentCallback(ord.ID, "TRD_UPGRADE_PRO")
	if _, mem, jErr := hub.JoinRoomByInvite(edInv.Code, ed3ID, "特效师C"); jErr != nil || mem.Role != RoleEditor {
		t.Fatalf("Editor #3 should succeed after owner upgrades to Pro Monthly (8 seats), got err=%v", jErr)
	}

	// 3. Spin up real HTTP/WebSocket server to test live multi-peer guards, locks, merge & snapshot broadcast
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uid := r.URL.Query().Get("uid")
		name := r.URL.Query().Get("name")
		role, authErr := hub.AuthorizeWSConnect(room.ID, uid, false)
		if authErr != nil {
			http.Error(w, authErr.Error(), http.StatusForbidden)
			return
		}
		conn, uErr := ws.Upgrade(w, r)
		if uErr != nil {
			http.Error(w, uErr.Error(), http.StatusBadRequest)
			return
		}
		hub.ServeWSWithRole(conn, room.ID, uid, name, "", role)
	}))
	defer srv.Close()
	addr := srv.Listener.Addr().String()

	ownerConn, ownerR := dialTestWS(t, addr, "/ws?uid="+ownerID+"&name=Owner")
	defer ownerConn.Close()
	_ = waitWSFrameContaining(t, ownerConn, ownerR, `"room_init"`)

	ed2Conn, ed2R := dialTestWS(t, addr, "/ws?uid="+ed2ID+"&name=Editor2")
	defer ed2Conn.Close()
	_ = waitWSFrameContaining(t, ed2Conn, ed2R, `"room_init"`)

	viewerConn, viewerR := dialTestWS(t, addr, "/ws?uid="+viewerID+"&name=Viewer1")
	defer viewerConn.Close()
	_ = waitWSFrameContaining(t, viewerConn, viewerR, `"room_init"`)

	commenterConn, commenterR := dialTestWS(t, addr, "/ws?uid="+commenterID+"&name=Commenter1")
	defer commenterConn.Close()
	_ = waitWSFrameContaining(t, commenterConn, commenterR, `"room_init"`)

	// 4. Hard Server-Side WS Permission Check:
	// 4a. Viewer sends node_upsert -> MUST receive permission_denied!
	writeMaskedWSJSON(t, viewerConn, map[string]any{
		"type": "node_upsert",
		"node": map[string]any{"id": "illegal_node", "kind": "storyboard", "title": "越权节点"},
	})
	denyFrame := waitWSFrameContaining(t, viewerConn, viewerR, `"permission_denied"`)
	if !strings.Contains(denyFrame, `"viewer"`) {
		t.Fatalf("expected viewer permission_denied frame, got %s", denyFrame)
	}

	// 4b. Commenter sends comment_add -> MUST SUCCEED; Commenter sends edge_add -> MUST receive permission_denied!
	writeMaskedWSJSON(t, commenterConn, map[string]any{
		"type":    "comment_add",
		"x":       220,
		"y":       180,
		"content": "此处打光建议偏冷蓝调",
	})
	_ = waitWSFrameContaining(t, ownerConn, ownerR, `"comment_added"`)

	writeMaskedWSJSON(t, commenterConn, map[string]any{
		"type":   "edge_add",
		"fromId": "a",
		"toId":   "b",
	})
	_ = waitWSFrameContaining(t, commenterConn, commenterR, `"permission_denied"`)

	// 5. Conflict-Free 3-Way Field Merge:
	// Owner creates node_merge_1 at lamport L0
	writeMaskedWSJSON(t, ownerConn, map[string]any{
		"type": "node_upsert",
		"node": map[string]any{
			"id":            "node_merge_1",
			"kind":          "storyboard",
			"title":         "分镜02-1",
			"prompt":        "初始提示词",
			"selectedModel": "doubao-seedance-2.0",
			"x":             100,
			"y":             100,
		},
	})
	createdMsg := waitWSFrameContaining(t, ed2Conn, ed2R, `"node_merge_1"`)
	var createdEvt struct {
		Lamport int64      `json:"lamport"`
		Node    CanvasNode `json:"node"`
	}
	_ = json.Unmarshal([]byte(createdMsg), &createdEvt)
	baseLamport := createdEvt.Node.Lamport

	// Concurrently: Owner moves X/Y to (480, 320) based on baseLamport, while Editor2 updates Prompt based on same baseLamport!
	writeMaskedWSJSON(t, ownerConn, map[string]any{
		"type": "node_upsert",
		"node": map[string]any{
			"id":            "node_merge_1",
			"kind":          "storyboard",
			"title":         "分镜02-1",
			"prompt":        "初始提示词",
			"selectedModel": "doubao-seedance-2.0",
			"x":             480,
			"y":             320,
			"lamport":       baseLamport,
		},
	})
	_ = waitWSFrameContaining(t, ownerConn, ownerR, `"x":480`)

	writeMaskedWSJSON(t, ed2Conn, map[string]any{
		"type": "node_upsert",
		"node": map[string]any{
			"id":            "node_merge_1",
			"kind":          "storyboard",
			"title":         "分镜02-1",
			"prompt":        "升级后高速追逐运镜提示词",
			"selectedModel": "doubao-seedance-2.0",
			"x":             100,
			"y":             100,
			"lamport":       baseLamport,
		},
	})
	_ = waitWSFrameContaining(t, ownerConn, ownerR, `"升级后高速追逐运镜提示词"`)

	snapAfterMerge, _, _, _, _ := hub.GetRoomDetail(room.ID, ownerID, false)
	mergedNode := snapAfterMerge.Nodes["node_merge_1"]
	if mergedNode == nil || mergedNode.X != 480 || mergedNode.Y != 320 || mergedNode.Prompt != "升级后高速追逐运镜提示词" {
		t.Fatalf("3-way merge failed! expected X=480 Y=320 Prompt='升级后高速追逐运镜提示词', got %+v", mergedNode)
	}

	// 6. Explicit Node Lock Conflict & Disconnect Auto-Release:
	// Editor2 locks node_merge_1 -> Owner tries to edit without force -> receives lock_conflict!
	writeMaskedWSJSON(t, ed2Conn, map[string]any{
		"type":   "node_lock",
		"nodeId": "node_merge_1",
	})
	_ = waitWSFrameContaining(t, ownerConn, ownerR, `"lockedBy":"Editor2"`)

	writeMaskedWSJSON(t, ownerConn, map[string]any{
		"type":   "node_patch",
		"nodeId": "node_merge_1",
		"fields": map[string]any{"title": "被锁期间尝试修改"},
	})
	_ = waitWSFrameContaining(t, ownerConn, ownerR, `"lock_conflict"`)

	// Editor2 disconnects -> lock MUST auto-release!
	_ = ed2Conn.Close()
	time.Sleep(60 * time.Millisecond)
	snapAfterDisc, _, _, _, _ := hub.GetRoomDetail(room.ID, ownerID, false)
	if snapAfterDisc.Nodes["node_merge_1"].LockedBy != "" {
		t.Fatalf("expected node lock to auto-release upon peer disconnect, still locked by %q", snapAfterDisc.Nodes["node_merge_1"].LockedBy)
	}

	// 7. Snapshot Creation & One-Click Lossless Rollback with All-Hands WS Broadcast:
	savedSnap, err := hub.CreateSnapshot(room.ID, ownerID, "总导演房主", "精修定稿里程碑V1", "manual", false)
	if err != nil {
		t.Fatalf("CreateSnapshot failed: %v", err)
	}

	// Delete node_merge_1
	writeMaskedWSJSON(t, ownerConn, map[string]any{
		"type":   "node_delete",
		"nodeId": "node_merge_1",
	})
	_ = waitWSFrameContaining(t, viewerConn, viewerR, `"node_deleted"`)

	// Restore snapshot -> Viewer & Owner must both receive room_restored with node_merge_1 intact!
	restoredState, err := hub.RestoreSnapshot(room.ID, savedSnap.ID, ownerID, "总导演房主", false)
	if err != nil {
		t.Fatalf("RestoreSnapshot failed: %v", err)
	}
	if restoredState.Nodes["node_merge_1"] == nil {
		t.Fatalf("expected node_merge_1 restored in room state")
	}
	viewerRestoreFrame := waitWSFrameContaining(t, viewerConn, viewerR, `"room_restored"`)
	if !strings.Contains(viewerRestoreFrame, `"node_merge_1"`) {
		t.Fatalf("expected viewer to receive full room_restored state over WS, got %s", viewerRestoreFrame)
	}

	// 8. Export & Import JSON Project Bundle
	bundle, err := hub.ExportProject(room.ID, ownerID, false)
	if err != nil || bundle.Nodes["node_merge_1"] == nil {
		t.Fatalf("ExportProject failed: %v", err)
	}
	bundle.Nodes["node_imported_audio"] = &CanvasNode{
		ID: "node_imported_audio", Kind: "audio", Title: "导入环境风雪声", Prompt: "呼啸风雪与拔剑金属声", SelectedModel: "gpt-4o-mini-tts", X: 620, Y: 180,
	}
	importedState, err := hub.ImportProject(room.ID, ownerID, "总导演房主", false, *bundle)
	if err != nil || importedState.Nodes["node_imported_audio"] == nil {
		t.Fatalf("ImportProject failed: %v", err)
	}
}

func TestSameDisplayNameLockBypassBlockedAndPostUnlockThreeWayMerge(t *testing.T) {
	dataDir := t.TempDir()
	memEngine, _ := membership.NewEngine(dataDir)

	aliceID := "u_alice_real"
	malloryID := "u_mallory_spoof"
	sameDisplayName := "同名总导演"

	memEngine.EnsureUserAccount(aliceID, sameDisplayName)
	memEngine.EnsureUserAccount(malloryID, sameDisplayName)

	hub, err := NewHubWithConfig(dataDir, "server", func(uid string) (int, string) {
		return 8, "个人专业月卡会员"
	}, 16)
	if err != nil {
		t.Fatalf("NewHubWithConfig: %v", err)
	}

	room := hub.CreateRoomForUser("同名防绕过与解锁并发合并测试画布", aliceID, sameDisplayName)
	inv, _ := hub.CreateInvite(room.ID, aliceID, false, RoleEditor, 24, 5)
	if _, _, err := hub.JoinRoomByInvite(inv.Code, malloryID, sameDisplayName); err != nil {
		t.Fatalf("Mallory join editor: %v", err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uid := r.URL.Query().Get("uid")
		name := r.URL.Query().Get("name")
		role, aErr := hub.AuthorizeWSConnect(room.ID, uid, false)
		if aErr != nil {
			http.Error(w, aErr.Error(), http.StatusForbidden)
			return
		}
		conn, uErr := ws.Upgrade(w, r)
		if uErr != nil {
			http.Error(w, uErr.Error(), http.StatusBadRequest)
			return
		}
		hub.ServeWSWithRole(conn, room.ID, uid, name, "", role)
	}))
	defer srv.Close()
	addr := srv.Listener.Addr().String()

	aliceConn, aliceR := dialTestWS(t, addr, "/ws?uid="+aliceID+"&name=Director")
	defer aliceConn.Close()
	_ = waitWSFrameContaining(t, aliceConn, aliceR, `"room_init"`)

	malloryConn, malloryR := dialTestWS(t, addr, "/ws?uid="+malloryID+"&name=Director")
	defer malloryConn.Close()
	_ = waitWSFrameContaining(t, malloryConn, malloryR, `"room_init"`)

	// 1. Alice creates node_sec_1 and locks it
	writeMaskedWSJSON(t, aliceConn, map[string]any{
		"type": "node_upsert",
		"node": map[string]any{
			"id":            "node_sec_1",
			"kind":          "storyboard",
			"title":         "核心镜头",
			"prompt":        "解锁前原始提示词",
			"selectedModel": "doubao-seedance-2.0",
			"x":             120,
			"y":             150,
		},
	})
	_ = waitWSFrameContaining(t, malloryConn, malloryR, `"node_sec_1"`)

	writeMaskedWSJSON(t, aliceConn, map[string]any{
		"type":   "node_lock",
		"nodeId": "node_sec_1",
	})
	_ = waitWSFrameContaining(t, malloryConn, malloryR, `"lockedBy":"Director"`)

	// 2. High Regression: Mallory has the EXACT SAME DisplayName ("Director") as Alice!
	// 2a. CheckNodeEditable MUST still reject Mallory based on LockedByUserID != malloryID!
	if editErr := hub.CheckNodeEditable(room.ID, "node_sec_1", malloryID, "Director", false); !errors.Is(editErr, ErrNodeLocked) {
		t.Fatalf("SECURITY REGRESSION: Mallory bypassed CheckNodeEditable using matching DisplayName! err=%v", editErr)
	}
	// While Alice herself passes CheckNodeEditable:
	if editErr := hub.CheckNodeEditable(room.ID, "node_sec_1", aliceID, "Director", false); editErr != nil {
		t.Fatalf("Alice lock owner should pass CheckNodeEditable, got %v", editErr)
	}

	// 2b. Mallory attempts WS node_patch with matching DisplayName -> MUST get lock_conflict!
	writeMaskedWSJSON(t, malloryConn, map[string]any{
		"type":   "node_patch",
		"nodeId": "node_sec_1",
		"fields": map[string]any{"prompt": "被同名攻击者篡改"},
	})
	_ = waitWSFrameContaining(t, malloryConn, malloryR, `"lock_conflict"`)

	// 2c. Simulate server restart while node_sec_1 is locked on disk -> restarted Hub must clear stale transient locks!
	reloadedHub, rErr := NewHubWithConfig(dataDir, "server", nil, 16)
	if rErr != nil {
		t.Fatalf("reload Hub: %v", rErr)
	}
	reloadedSnap, _, _, _, _ := reloadedHub.GetRoomDetail(room.ID, aliceID, false)
	if reloadedSnap.Nodes["node_sec_1"].LockedBy != "" || reloadedSnap.Nodes["node_sec_1"].LockedByUserID != "" {
		t.Fatalf("expected stale transient locks cleared on Hub startup, got %+v", reloadedSnap.Nodes["node_sec_1"])
	}

	// 3. Medium Regression: Alice unlocks node_sec_1 -> Lamport advances -> Alice moves X/Y & Mallory concurrently updates Prompt based on post-unlock Lamport!
	writeMaskedWSJSON(t, aliceConn, map[string]any{
		"type":   "node_unlock",
		"nodeId": "node_sec_1",
	})
	unlockMsg := waitWSFrameContaining(t, malloryConn, malloryR, `"node_sec_1"`)
	_ = waitWSFrameContaining(t, aliceConn, aliceR, `"node_sec_1"`)
	var unlockEvt struct {
		Node CanvasNode `json:"node"`
	}
	_ = json.Unmarshal([]byte(unlockMsg), &unlockEvt)
	postUnlockLamport := unlockEvt.Node.Lamport
	if postUnlockLamport <= 0 || unlockEvt.Node.LockedBy != "" {
		t.Fatalf("expected unlocked node with positive lamport, got %+v", unlockEvt.Node)
	}

	// Alice moves coordinates to (640, 420) using postUnlockLamport
	writeMaskedWSJSON(t, aliceConn, map[string]any{
		"type": "node_upsert",
		"node": map[string]any{
			"id":            "node_sec_1",
			"kind":          "storyboard",
			"title":         "核心镜头",
			"prompt":        "解锁前原始提示词",
			"selectedModel": "doubao-seedance-2.0",
			"x":             640,
			"y":             420,
			"lamport":       postUnlockLamport,
		},
	})
	_ = waitWSFrameContaining(t, aliceConn, aliceR, `"x":640`)

	// Concurrently Mallory edits prompt based on the same postUnlockLamport (still holding old x=120, y=150)
	writeMaskedWSJSON(t, malloryConn, map[string]any{
		"type": "node_upsert",
		"node": map[string]any{
			"id":            "node_sec_1",
			"kind":          "storyboard",
			"title":         "核心镜头",
			"prompt":        "解锁后并发无损合并新提示词",
			"selectedModel": "doubao-seedance-2.0",
			"x":             120,
			"y":             150,
			"lamport":       postUnlockLamport,
		},
	})
	_ = waitWSFrameContaining(t, aliceConn, aliceR, `"解锁后并发无损合并新提示词"`)

	finalSnap, _, _, _, _ := hub.GetRoomDetail(room.ID, aliceID, false)
	finalNode := finalSnap.Nodes["node_sec_1"]
	if finalNode == nil || finalNode.X != 640 || finalNode.Y != 420 || finalNode.Prompt != "解锁后并发无损合并新提示词" {
		t.Fatalf("post-unlock 3-way merge lost concurrent fields! expected X=640 Y=420 Prompt='解锁后并发无损合并新提示词', got %+v", finalNode)
	}
}

func TestP010CollabInviteCodeRedactionAndRoomIDPathTraversalBlocked(t *testing.T) {
	dataDir := t.TempDir()
	hub, err := NewHubWithConfig(dataDir, "server", func(uid string) (int, string) {
		return 8, "专业版"
	}, 16)
	if err != nil {
		t.Fatalf("NewHubWithConfig: %v", err)
	}

	ownerID := "u_p010_owner"
	editorID := "u_p010_editor"
	viewerID := "u_p010_viewer"
	commenterID := "u_p010_commenter"

	room := hub.CreateRoomForUser("权限脱敏与防穿越测试画布", ownerID, "房主")
	if room.InviteCode == "" {
		t.Fatalf("expected owner room to have non-empty InviteCode")
	}
	edInv, err := hub.CreateInvite(room.ID, ownerID, false, RoleEditor, 24, 5)
	if err != nil {
		t.Fatalf("CreateInvite editor: %v", err)
	}
	vwInv, err := hub.CreateInvite(room.ID, ownerID, false, RoleViewer, 24, 5)
	if err != nil {
		t.Fatalf("CreateInvite viewer: %v", err)
	}
	cmInv, err := hub.CreateInvite(room.ID, ownerID, false, RoleCommenter, 24, 5)
	if err != nil {
		t.Fatalf("CreateInvite commenter: %v", err)
	}

	// 1. JoinRoomByInvite: viewer & commenter MUST NOT receive InviteCode or Invites!
	edSnap, _, err := hub.JoinRoomByInvite(edInv.Code, editorID, "编辑者")
	if err != nil || edSnap.InviteCode == "" || edSnap.Invites != nil {
		t.Fatalf("editor join snapshot expectation failed: code=%q invites=%v err=%v", edSnap.InviteCode, edSnap.Invites, err)
	}
	vwSnap, _, err := hub.JoinRoomByInvite(vwInv.Code, viewerID, "只读访客")
	if err != nil || vwSnap.InviteCode != "" || vwSnap.Invites != nil {
		t.Fatalf("P0-10 REGRESSION: viewer leaked InviteCode/Invites on JoinRoomByInvite! code=%q invites=%v err=%v", vwSnap.InviteCode, vwSnap.Invites, err)
	}
	cmSnap, _, err := hub.JoinRoomByInvite(cmInv.Code, commenterID, "批注审阅者")
	if err != nil || cmSnap.InviteCode != "" || cmSnap.Invites != nil {
		t.Fatalf("P0-10 REGRESSION: commenter leaked InviteCode/Invites on JoinRoomByInvite! code=%q invites=%v err=%v", cmSnap.InviteCode, cmSnap.Invites, err)
	}

	// 2. GetRoomDetail & ListRoomsForUser: viewer & commenter MUST have InviteCode="" & Invites=nil; owner & editor keep InviteCode!
	for _, tc := range []struct {
		uid          string
		isAdmin      bool
		wantCode     bool
		wantInvMap   bool
	}{
		{ownerID, false, true, true},
		{editorID, false, true, false},
		{viewerID, false, false, false},
		{commenterID, false, false, false},
		{"u_sys_admin", true, true, true},
	} {
		det, _, _, _, dErr := hub.GetRoomDetail(room.ID, tc.uid, tc.isAdmin)
		if dErr != nil {
			t.Fatalf("GetRoomDetail(%s): %v", tc.uid, dErr)
		}
		if (det.InviteCode != "") != tc.wantCode {
			t.Fatalf("GetRoomDetail(%s): got InviteCode=%q, wantCode=%v", tc.uid, det.InviteCode, tc.wantCode)
		}
		if (len(det.Invites) > 0) != tc.wantInvMap {
			t.Fatalf("GetRoomDetail(%s): got len(Invites)=%d, wantInvMap=%v", tc.uid, len(det.Invites), tc.wantInvMap)
		}

		listed := hub.ListRoomsForUser(tc.uid, tc.isAdmin)
		for _, item := range listed {
			if item.ID == room.ID {
				if (item.InviteCode != "") != tc.wantCode {
					t.Fatalf("ListRoomsForUser(%s): got InviteCode=%q, wantCode=%v", tc.uid, item.InviteCode, tc.wantCode)
				}
				if (len(item.Invites) > 0) != tc.wantInvMap {
					t.Fatalf("ListRoomsForUser(%s): got len(Invites)=%d, wantInvMap=%v", tc.uid, len(item.Invites), tc.wantInvMap)
				}
			}
		}
	}

	// 3. WebSocket room_init AND room_restored MUST redact InviteCode & Invites for viewer & commenter!
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uid := r.URL.Query().Get("uid")
		rid := r.URL.Query().Get("roomId")
		role, aErr := hub.AuthorizeWSConnect(rid, uid, false)
		if aErr != nil {
			status := http.StatusForbidden
			if errors.Is(aErr, ErrInvalidRoomID) {
				status = http.StatusBadRequest
			}
			http.Error(w, aErr.Error(), status)
			return
		}
		conn, uErr := ws.Upgrade(w, r)
		if uErr != nil {
			return
		}
		hub.ServeWSWithRole(conn, rid, uid, uid, "", role)
	}))
	defer srv.Close()
	addr := srv.Listener.Addr().String()

	checkInitFrame := func(uid string, wantCode, wantInvMap bool) (net.Conn, *bufio.Reader) {
		c, br := dialTestWS(t, addr, "/ws?roomId="+room.ID+"&uid="+uid)
		raw := waitWSFrameContaining(t, c, br, `"room_init"`)
		var initMsg struct {
			State RoomSnapshot `json:"state"`
		}
		if err := json.Unmarshal([]byte(raw), &initMsg); err != nil {
			t.Fatalf("unmarshal room_init for %s: %v", uid, err)
		}
		if (initMsg.State.InviteCode != "") != wantCode {
			t.Fatalf("WS room_init(%s): InviteCode=%q wantCode=%v", uid, initMsg.State.InviteCode, wantCode)
		}
		if (len(initMsg.State.Invites) > 0) != wantInvMap {
			t.Fatalf("WS room_init(%s): len(Invites)=%d wantInvMap=%v", uid, len(initMsg.State.Invites), wantInvMap)
		}
		if !wantCode && strings.Contains(raw, room.InviteCode) {
			t.Fatalf("P0-10 REGRESSION: raw room_init for %s leaked room InviteCode %q!", uid, room.InviteCode)
		}
		return c, br
	}

	ownerC, ownerR := checkInitFrame(ownerID, true, true)
	defer ownerC.Close()
	editorC, editorR := checkInitFrame(editorID, true, false)
	defer editorC.Close()
	viewerC, viewerR := checkInitFrame(viewerID, false, false)
	defer viewerC.Close()
	commenterC, commenterR := checkInitFrame(commenterID, false, false)
	defer commenterC.Close()

	// Trigger room_restored via ImportNodesAndEdges -> viewer & commenter frames MUST STILL redact InviteCode!
	if _, err := hub.ImportNodesAndEdgesForUser(room.ID, ownerID, "房主", false, []*CanvasNode{
		{ID: "n_p010_1", Kind: "script", Title: "脱敏广播验证节点"},
	}, nil); err != nil {
		t.Fatalf("ImportNodesAndEdgesForUser: %v", err)
	}
	vwRestored := waitWSFrameContaining(t, viewerC, viewerR, `"room_restored"`)
	cmRestored := waitWSFrameContaining(t, commenterC, commenterR, `"room_restored"`)
	edRestored := waitWSFrameContaining(t, editorC, editorR, `"room_restored"`)
	owRestored := waitWSFrameContaining(t, ownerC, ownerR, `"room_restored"`)
	if strings.Contains(vwRestored, room.InviteCode) || strings.Contains(cmRestored, room.InviteCode) {
		t.Fatalf("P0-10 REGRESSION: room_restored broadcast leaked InviteCode to viewer/commenter!")
	}
	if !strings.Contains(edRestored, room.InviteCode) || !strings.Contains(owRestored, room.InviteCode) {
		t.Fatalf("expected owner & editor room_restored frames to keep InviteCode")
	}

	// 4. Path traversal & invalid roomId enforcement across WS, HTTP APIs, AND local mode!
	localHub, err := NewHubWithConfig(dataDir, "local", nil, 16)
	if err != nil {
		t.Fatalf("local NewHubWithConfig: %v", err)
	}
	badRoomIDs := []string{
		"../../evil",
		"../outside",
		"..",
		"a/b",
		`a\b`,
		"room..id",
		"room.json",
		"%2e%2e",
		"room id",
		"room\nid",
		strings.Repeat("a", 65),
	}
	for _, bad := range badRoomIDs {
		if err := ValidateRoomID(bad); !errors.Is(err, ErrInvalidRoomID) {
			t.Fatalf("ValidateRoomID(%q) should fail with ErrInvalidRoomID, got %v", bad, err)
		}
		if _, err := hub.AuthorizeWSConnect(bad, ownerID, true); !errors.Is(err, ErrInvalidRoomID) {
			t.Fatalf("server AuthorizeWSConnect(%q) should return ErrInvalidRoomID, got %v", bad, err)
		}
		if _, err := localHub.AuthorizeWSConnect(bad, "local-admin", true); !errors.Is(err, ErrInvalidRoomID) {
			t.Fatalf("local AuthorizeWSConnect(%q) should return ErrInvalidRoomID, got %v", bad, err)
		}
		if _, _, _, _, err := hub.GetRoomDetail(bad, ownerID, true); !errors.Is(err, ErrInvalidRoomID) {
			t.Fatalf("GetRoomDetail(%q) should return ErrInvalidRoomID, got %v", bad, err)
		}
		if _, err := hub.ImportNodesAndEdges(bad, "actor", []*CanvasNode{{ID: "x"}}, nil); !errors.Is(err, ErrInvalidRoomID) {
			t.Fatalf("ImportNodesAndEdges(%q) should return ErrInvalidRoomID, got %v", bad, err)
		}
		if err := localHub.saveRoomSnapshot(&RoomSnapshot{ID: bad}); !errors.Is(err, ErrInvalidRoomID) {
			t.Fatalf("saveRoomSnapshot(%q) should return ErrInvalidRoomID, got %v", bad, err)
		}
	}
	// Ensure no escaped evil.json file was written outside collab_rooms
	if _, statErr := os.Stat(filepath.Join(dataDir, "evil.json")); !os.IsNotExist(statErr) {
		t.Fatalf("P0-10 REGRESSION: path traversal wrote file outside collab_rooms!")
	}
}

func dialTestWS(t *testing.T, addr, path string) (net.Conn, *bufio.Reader) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		t.Fatalf("dial %s: %v", addr, err)
	}
	secKey := base64.StdEncoding.EncodeToString([]byte("collab-ws-key-16"))
	req := "GET " + path + " HTTP/1.1\r\n" +
		"Host: " + addr + "\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Version: 13\r\n" +
		"Sec-WebSocket-Key: " + secKey + "\r\n\r\n"
	_, _ = conn.Write([]byte(req))
	br := bufio.NewReader(conn)
	line, err := br.ReadString('\n')
	if err != nil || !strings.Contains(line, "101") {
		t.Fatalf("expected 101 Switching Protocols, got %q err=%v", line, err)
	}
	for {
		h, err := br.ReadString('\n')
		if err != nil || h == "\r\n" {
			break
		}
	}
	return conn, br
}

func writeMaskedWSJSON(t *testing.T, conn net.Conn, v any) {
	t.Helper()
	payload, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal ws json: %v", err)
	}
	var mask [4]byte
	_, _ = rand.Read(mask[:])
	var frame []byte
	frame = append(frame, 0x81) // FIN + Text
	n := len(payload)
	if n < 126 {
		frame = append(frame, 0x80|byte(n))
	} else {
		frame = append(frame, 0x80|126, byte(n>>8), byte(n))
	}
	frame = append(frame, mask[:]...)
	masked := make([]byte, n)
	for i := 0; i < n; i++ {
		masked[i] = payload[i] ^ mask[i%4]
	}
	frame = append(frame, masked...)
	if _, err := conn.Write(frame); err != nil {
		t.Fatalf("write ws frame: %v", err)
	}
}

func waitWSFrameContaining(t *testing.T, conn net.Conn, br *bufio.Reader, substr string) string {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	for i := 0; i < 25; i++ {
		hdr := make([]byte, 2)
		if _, err := io.ReadFull(br, hdr); err != nil {
			t.Fatalf("read ws frame waiting for %q failed: %v", substr, err)
		}
		length := int(hdr[1] & 0x7F)
		switch length {
		case 126:
			ext := make([]byte, 2)
			_, _ = io.ReadFull(br, ext)
			length = int(binary.BigEndian.Uint16(ext))
		case 127:
			ext := make([]byte, 8)
			_, _ = io.ReadFull(br, ext)
			length = int(binary.BigEndian.Uint64(ext))
		}
		buf := make([]byte, length)
		if _, err := io.ReadFull(br, buf); err != nil {
			t.Fatalf("read ws payload: %v", err)
		}
		s := string(buf)
		if strings.Contains(s, substr) {
			return s
		}
	}
	t.Fatalf("did not receive frame containing %q within 25 frames", substr)
	return ""
}
