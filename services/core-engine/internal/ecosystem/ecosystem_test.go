package ecosystem

import (
	"errors"
	"testing"
)

func TestDesktopPetSizeBoundsSearchAndGameLeaderboard(t *testing.T) {
	dir := t.TempDir()
	svc, err := NewService(Config{DataDir: dir, Mode: "server"})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	alice := Actor{UserID: "u_alice", DisplayName: "Alice"}
	bob := Actor{UserID: "u_bob", DisplayName: "Bob"}

	// Default 205px per DESIGN.md 5.5.74
	st, err := svc.GetPetState(alice, "")
	if err != nil || st.SizePx != 205 {
		t.Fatalf("expected default pet size 205px, got %+v err=%v", st, err)
	}

	// Clamp size to 120..360 and switch to whale-musume
	en := true
	tooBig := 999
	st, err = svc.UpdatePetState(alice, UpdatePetRequest{
		Enabled:     &en,
		CharacterID: "whale-musume",
		Action:      "wave",
		SizePx:      &tooBig,
	})
	if err != nil || st.SizePx != 360 || st.CharacterID != "whale-musume" {
		t.Fatalf("unexpected updated pet state: %+v err=%v", st, err)
	}

	// Cross-user isolation in server mode -> ErrEcoForbidden
	if _, err := svc.GetPetState(bob, "u_alice"); !errors.Is(err, ErrEcoForbidden) {
		t.Fatalf("expected ErrEcoForbidden on cross-user pet state, got %v", err)
	}

	pets, total := svc.SearchPets("鲸鱼娘", 10)
	if len(pets) == 0 || total < 5 {
		t.Fatalf("expected whale-musume in pet search, got len=%d total=%d", len(pets), total)
	}

	// GameScoreJournal persistence & ordering
	_, boards, err := svc.SubmitGameScore(alice, "huahua_2048", 9999, 1024)
	if err != nil || len(boards["huahua_2048"]) == 0 || boards["huahua_2048"][0].Score != 9999 {
		t.Fatalf("expected top score 9999 on huahua_2048 leaderboard, got %+v err=%v", boards["huahua_2048"], err)
	}

	// Film progress user isolation
	if _, err := svc.SaveFilmProgress(alice, "", FilmWatchProgress{VideoKey: "ep01.mp4", Title: "第1集", PositionSec: 42.5, DurationSec: 120, PlaybackRate: 1.25}); err != nil {
		t.Fatalf("SaveFilmProgress: %v", err)
	}
	if _, err := svc.ListFilmProgress(bob, "u_alice"); !errors.Is(err, ErrEcoForbidden) {
		t.Fatalf("expected ErrEcoForbidden on cross-user film progress, got %v", err)
	}
}
