package ecosystem

import (
	"errors"
	"fmt"
	"sync"
	"testing"
)

func cardOf(suit int, rankIdx int) int {
	return suit*13 + rankIdx + 1
}

func TestM8DoudizhuClassifierHintBiddingAndSettlement(t *testing.T) {
	// 1. Verify pattern classification
	if p := ClassifyDdzCards([]int{53, 54}); p == nil || p.Type != "rocket" {
		t.Fatalf("expected rocket for [53,54], got %+v", p)
	}
	bomb4 := []int{cardOf(0, 3), cardOf(1, 3), cardOf(2, 3), cardOf(3, 3)} // four 6s
	if p := ClassifyDdzCards(bomb4); p == nil || p.Type != "bomb" || p.Strength != 3 {
		t.Fatalf("expected bomb of 6s (strength=3), got %+v", p)
	}
	trioPair := []int{cardOf(0, 5), cardOf(1, 5), cardOf(2, 5), cardOf(0, 1), cardOf(1, 1)} // 888 + 44
	if p := ClassifyDdzCards(trioPair); p == nil || p.Type != "trio_pair" || p.Strength != 5 {
		t.Fatalf("expected trio_pair (strength=5), got %+v", p)
	}
	straight := []int{cardOf(0, 7), cardOf(1, 8), cardOf(2, 9), cardOf(3, 10), cardOf(0, 11)} // 10,J,Q,K,A
	if p := ClassifyDdzCards(straight); p == nil || p.Type != "seq_single" || p.Strength != 11 {
		t.Fatalf("expected seq_single 10-J-Q-K-A, got %+v", p)
	}
	// Straight containing '2' (rankIdx=12) MUST be illegal!
	badStraight := []int{cardOf(0, 8), cardOf(1, 9), cardOf(2, 10), cardOf(3, 11), cardOf(0, 12)} // J,Q,K,A,2
	if p := ClassifyDdzCards(badStraight); p != nil {
		t.Fatalf("expected J-Q-K-A-2 straight to be illegal, got %+v", p)
	}
	// Airplane with single wings: 777+888 + 3 + 4
	airplane := []int{cardOf(0, 4), cardOf(1, 4), cardOf(2, 4), cardOf(0, 5), cardOf(1, 5), cardOf(2, 5), cardOf(0, 0), cardOf(0, 1)}
	if p := ClassifyDdzCards(airplane); p == nil || p.Type != "airplane_single" {
		t.Fatalf("expected airplane_single, got %+v", p)
	}

	// 2. Verify BeatsDdz & HintDdz
	if !BeatsDdz(bomb4, straight) || !BeatsDdz([]int{53, 54}, bomb4) || BeatsDdz(bomb4, []int{53, 54}) {
		t.Fatalf("BeatsDdz hierarchy (normal < bomb < rocket) failed")
	}
	hand := []int{cardOf(0, 0), cardOf(0, 2), cardOf(1, 2), cardOf(0, 9), cardOf(1, 9), 53, 54}
	prevPair4 := []int{cardOf(0, 1), cardOf(1, 1)} // pair of 4s
	hint := HintDdz(hand, prevPair4)
	if len(hint) != 2 || DdzCardRank(hint[0]) != 2 { // should suggest pair of 5s (rankIdx=2), NOT rocket!
		t.Fatalf("expected HintDdz to suggest lowest beating pair of 5s, got %+v", hint)
	}

	// 3. Full 3-Player Doudizhu Room Lifecycle (Bidding -> Landlord Bottom -> Play -> Settlement)
	svc, err := NewService(Config{DataDir: t.TempDir(), Mode: "server"})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	p1 := Actor{UserID: "u1", DisplayName: "张三"}
	p2 := Actor{UserID: "u2", DisplayName: "李四"}
	p3 := Actor{UserID: "u3", DisplayName: "王五"}

	rm, err := svc.CreateDdzRoom(p1, "一组的牌桌", false)
	if err != nil {
		t.Fatalf("CreateDdzRoom: %v", err)
	}
	if _, err := svc.JoinDdzRoom(p2, rm.ID); err != nil {
		t.Fatalf("p2 JoinDdzRoom: %v", err)
	}
	if _, err := svc.JoinDdzRoom(p3, rm.ID); err != nil {
		t.Fatalf("p3 JoinDdzRoom: %v", err)
	}
	_, _ = svc.ActDdzRoom(p2, DdzActRequest{RoomID: rm.ID, Action: "ready"})
	rm, err = svc.ActDdzRoom(p3, DdzActRequest{RoomID: rm.ID, Action: "ready"})
	if err != nil || rm.Phase != "bidding" {
		t.Fatalf("expected Phase='bidding' after all 3 ready, got %+v err=%v", rm, err)
	}

	actors := []Actor{p1, p2, p3}
	turnActor := actors[rm.Turn]
	// Bid 3 points immediately -> becomes Landlord with 20 cards!
	rm, err = svc.ActDdzRoom(turnActor, DdzActRequest{RoomID: rm.ID, Action: "bid", Bid: 3})
	if err != nil || rm.Phase != "playing" || len(rm.Bottom) != 3 {
		t.Fatalf("expected Phase='playing' after 3-point bid, got %+v err=%v", rm, err)
	}
	if rm.Players[rm.Landlord].HandCount != 20 {
		t.Fatalf("expected Landlord to hold 20 cards, got %d", rm.Players[rm.Landlord].HandCount)
	}

	// Request Hint for Landlord & play it
	llActor := actors[rm.Landlord]
	hCards, err := svc.HintDdzForActor(llActor, rm.ID)
	if err != nil || len(hCards) == 0 {
		t.Fatalf("expected non-empty HintDdzForActor for Landlord, got %+v err=%v", hCards, err)
	}
	rm, err = svc.ActDdzRoom(llActor, DdzActRequest{RoomID: rm.ID, Action: "play", Cards: hCards})
	if err != nil {
		t.Fatalf("Landlord play hinted cards failed: %v", err)
	}

	// Surrender settles room & records winner score into GameScoreJournal
	nextActor := actors[rm.Turn]
	rm, err = svc.ActDdzRoom(nextActor, DdzActRequest{RoomID: rm.ID, Action: "surrender"})
	if err != nil || rm.Phase != "finished" {
		t.Fatalf("expected Phase='finished' on surrender settlement, got %+v err=%v", rm, err)
	}
	boards := svc.GetLeaderboards()
	if len(boards["doudizhu"]) == 0 {
		t.Fatalf("expected settled Doudizhu game to record score in doudizhu leaderboard")
	}
}

func TestM8MonopolyBoardGameArcadeLeaderboardsAndPortablePetCatalog(t *testing.T) {
	svc, err := NewService(Config{DataDir: t.TempDir(), Mode: "local"})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	// 1. Portable pet-catalog.json must load >= 400 characters without host E:\ path!
	_, totalPets := svc.SearchPets("", 20)
	if totalPets < 400 {
		t.Fatalf("expected portable config/pet-catalog.json to load >=400 pets, got %d", totalPets)
	}

	// 2. Monopoly room with AI bots: roll, buy/pass, settle -> leaderboard updated
	alice := Actor{UserID: "usr_alice", DisplayName: "Alice"}
	mRoom, err := svc.CreateMonopolyRoom(alice, "漫剧大富翁", "1组", true)
	if err != nil || !mRoom.Started || len(mRoom.Players) != 3 {
		t.Fatalf("CreateMonopolyRoom(withBots=true) failed: %+v err=%v", mRoom, err)
	}
	mRoom, err = svc.ActMonopolyRoom(alice, mRoom.ID, "roll")
	if err != nil {
		t.Fatalf("Monopoly roll failed: %v", err)
	}
	if mRoom.PendingAction == "buy" {
		mRoom, err = svc.ActMonopolyRoom(alice, mRoom.ID, "buy")
		if err != nil {
			t.Fatalf("Monopoly buy failed: %v", err)
		}
	} else if mRoom.PendingAction != "" {
		_, _ = svc.ActMonopolyRoom(alice, mRoom.ID, "pass")
	}
	mRoom, err = svc.ActMonopolyRoom(alice, mRoom.ID, "settle")
	if err != nil || !mRoom.Finished || mRoom.WinnerName == "" {
		t.Fatalf("Monopoly settle failed: %+v err=%v", mRoom, err)
	}

	// 3. Submit arcade scores across tank_battle, match3, tetris, fc_emulator
	for _, gid := range []string{"tank_battle", "match3", "tetris", "fc_emulator"} {
		if _, _, err := svc.SubmitGameScore(alice, gid, 3680, 5); err != nil {
			t.Fatalf("SubmitGameScore(%s) failed: %v", gid, err)
		}
	}
	boards := svc.GetLeaderboards()
	for _, gid := range []string{"tank_battle", "match3", "tetris", "fc_emulator", "huahua_2048", "huahua_snake"} {
		if len(boards[gid]) == 0 {
			t.Fatalf("expected non-empty leaderboard for %s", gid)
		}
	}
}

func TestM8MonopolySkipActionAdvancesTurnCleanly(t *testing.T) {
	svc, err := NewService(Config{Mode: "local", DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	alice := Actor{UserID: "u_alice", DisplayName: "小花"}
	rm, err := svc.CreateMonopolyRoom(alice, "跳过测试局", "1组", true)
	if err != nil {
		t.Fatalf("CreateMonopolyRoom: %v", err)
	}
	// Deterministically set PendingAction="buy" on Alice's seat and verify "skip" succeeds with 0 errors
	svc.mu.Lock()
	internalRm := svc.data.MonopolyRooms[rm.ID]
	internalRm.Started = true
	internalRm.Turn = 0
	internalRm.PendingAction = "buy"
	svc.mu.Unlock()

	rm, err = svc.ActMonopolyRoom(alice, rm.ID, "skip")
	if err != nil || rm.PendingAction != "" {
		t.Fatalf("ActMonopolyRoom('skip') failed: rm=%+v err=%v", rm, err)
	}
}

func TestP014EcosystemConcurrentMapStressAndRaceSafety(t *testing.T) {
	svc, err := NewService(Config{DataDir: t.TempDir(), Mode: "server"})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	const workers = 16
	const opsPerWorker = 25
	var wg sync.WaitGroup
	errCh := make(chan error, workers*opsPerWorker)

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			actor := Actor{
				UserID:      fmt.Sprintf("u_stress_%d", id),
				DisplayName: fmt.Sprintf("压测成员%d", id),
			}
			for i := 0; i < opsPerWorker; i++ {
				switch (id + i) % 6 {
				case 0:
					rm, cErr := svc.CreateDdzRoom(actor, fmt.Sprintf("斗地主并发房-%d-%d", id, i), true)
					if cErr != nil {
						errCh <- cErr
						return
					}
					_, _ = svc.HintDdzForActor(actor, rm.ID)
					_, _ = svc.ActDdzRoom(actor, DdzActRequest{RoomID: rm.ID, Action: "surrender"})
				case 1:
					_ = svc.ListDdzRooms(actor)
				case 2:
					rm, cErr := svc.CreateMonopolyRoom(actor, fmt.Sprintf("大富翁并发房-%d-%d", id, i), "1组", true)
					if cErr != nil {
						errCh <- cErr
						return
					}
					_, _ = svc.ActMonopolyRoom(actor, rm.ID, "roll")
					_, _ = svc.ActMonopolyRoom(actor, rm.ID, "settle")
				case 3:
					_ = svc.ListMonopolyRooms()
				case 4:
					if _, _, sErr := svc.SubmitGameScore(actor, "huahua_2048", 1000+id*10+i, 256); sErr != nil {
						errCh <- sErr
						return
					}
					_ = svc.GetLeaderboards()
				case 5:
					en := true
					sz := 180 + (i % 40)
					if _, pErr := svc.UpdatePetState(actor, UpdatePetRequest{Enabled: &en, SizePx: &sz}); pErr != nil {
						errCh <- pErr
						return
					}
					_, _ = svc.SaveFilmProgress(actor, "", FilmWatchProgress{
						VideoKey:     fmt.Sprintf("ep_%d.mp4", i%5),
						Title:        "并发审片测试",
						PositionSec:  float64(i * 3),
						DurationSec:  120,
						PlaybackRate: 1.0,
					})
				}
			}
		}(w)
	}
	wg.Wait()
	close(errCh)
	for e := range errCh {
		t.Fatalf("concurrent ecosystem stress failed: %v", e)
	}
}

func TestP103MonopolyRentFormulaNoMidgameResetAndIdempotentSettle(t *testing.T) {
	svc, err := NewService(Config{DataDir: t.TempDir(), Mode: "server"})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	host := Actor{UserID: "u_host", DisplayName: "房主甲"}
	guest := Actor{UserID: "u_guest", DisplayName: "成员乙"}

	// 1. Create multiplayer waiting room & join
	rm, err := svc.CreateMonopolyRoom(host, "联机大富翁", "2组", false)
	if err != nil || rm.Status != "waiting" || rm.Revision != 1 {
		t.Fatalf("unexpected initial waiting room: %+v err=%v", rm, err)
	}
	// Verify tile CurrentRent == BaseRent * (1 + Level)
	if rm.Tiles[1].Kind != "estate" || rm.Tiles[1].CurrentRent != rm.Tiles[1].BaseRent {
		t.Fatalf("expected lv0 CurrentRent == BaseRent (%d), got %d", rm.Tiles[1].BaseRent, rm.Tiles[1].CurrentRent)
	}
	for lvl := 0; lvl <= 3; lvl++ {
		tile := &MonopolyTile{Kind: "estate", BaseRent: 40, Level: lvl}
		want := 40 * (1 + lvl)
		if got := CalcMonopolyTileRent(tile); got != want {
			t.Fatalf("CalcMonopolyTileRent(level=%d) = %d, want %d", lvl, got, want)
		}
	}

	// Cannot settle before game starts
	if _, err := svc.ActMonopolyRoom(host, rm.ID, "settle"); !errors.Is(err, ErrEcoBadInput) {
		t.Fatalf("expected ErrEcoBadInput settling unstarted room, got %v", err)
	}

	// Guest joins -> revision increments cleanly
	rm, err = svc.JoinMonopolyRoom(guest, rm.ID)
	if err != nil || len(rm.Players) != 2 || rm.Revision < 2 {
		t.Fatalf("JoinMonopolyRoom failed: %+v err=%v", rm, err)
	}

	// Guest cannot start host's room
	if _, err := svc.ActMonopolyRoom(guest, rm.ID, "start"); !errors.Is(err, ErrEcoForbidden) {
		t.Fatalf("expected ErrEcoForbidden when non-host starts room, got %v", err)
	}

	// Host starts room -> Status="playing"
	rm, err = svc.ActMonopolyRoom(host, rm.ID, "start")
	if err != nil || !rm.Started || rm.Status != "playing" {
		t.Fatalf("host start failed: %+v err=%v", rm, err)
	}

	// Neither host nor guest may reset an in-progress match with action="start"!
	if _, err := svc.ActMonopolyRoom(guest, rm.ID, "start"); !errors.Is(err, ErrEcoBadInput) {
		t.Fatalf("expected mid-game reset by guest to be blocked, got %v", err)
	}
	if _, err := svc.ActMonopolyRoom(host, rm.ID, "start"); !errors.Is(err, ErrEcoBadInput) {
		t.Fatalf("expected mid-game reset by host to be blocked, got %v", err)
	}

	// Guest cannot prematurely force-settle a multiplayer room
	if _, err := svc.ActMonopolyRoom(guest, rm.ID, "settle"); !errors.Is(err, ErrEcoForbidden) {
		t.Fatalf("expected non-host early settle to be blocked in multiplayer room, got %v", err)
	}

	// Simulate host upgrading tile 1 to level 2 -> CurrentRent must be BaseRent * 3
	svc.mu.Lock()
	internal := svc.data.MonopolyRooms[rm.ID]
	internal.Tiles[1].OwnerSeat = 0
	internal.Tiles[1].Level = 1
	internal.Players[0].Position = 1
	internal.Turn = 0
	internal.PendingAction = "upgrade"
	svc.mu.Unlock()

	rm, err = svc.ActMonopolyRoom(host, rm.ID, "upgrade")
	if err != nil {
		t.Fatalf("upgrade failed: %v", err)
	}
	wantRentLv2 := rm.Tiles[1].BaseRent * 3
	if rm.Tiles[1].Level != 2 || rm.Tiles[1].CurrentRent != wantRentLv2 {
		t.Fatalf("expected level=2 rent=%d, got level=%d currentRent=%d", wantRentLv2, rm.Tiles[1].Level, rm.Tiles[1].CurrentRent)
	}

	// Host settles ONCE -> MUST record EXACTLY 1 leaderboard entry (not 2!)
	boardsBefore := svc.GetLeaderboards()["board_monopoly"]
	rm, err = svc.ActMonopolyRoom(host, rm.ID, "settle")
	if err != nil || !rm.Finished || !rm.Settled || rm.Status != "finished" {
		t.Fatalf("first settle failed: %+v err=%v", rm, err)
	}
	boardsAfter1 := svc.GetLeaderboards()["board_monopoly"]
	if len(boardsAfter1) != len(boardsBefore)+1 {
		t.Fatalf("expected exactly 1 leaderboard record added on settle, before=%d after=%d", len(boardsBefore), len(boardsAfter1))
	}

	// Calling settle a SECOND time MUST be rejected and NOT add duplicate leaderboard entries!
	if _, err := svc.ActMonopolyRoom(host, rm.ID, "settle"); !errors.Is(err, ErrEcoBadInput) {
		t.Fatalf("expected duplicate settle to fail with ErrEcoBadInput, got %v", err)
	}
	boardsAfter2 := svc.GetLeaderboards()["board_monopoly"]
	if len(boardsAfter2) != len(boardsAfter1) {
		t.Fatalf("duplicate settle farmed leaderboard: before=%d after=%d", len(boardsAfter1), len(boardsAfter2))
	}
}
