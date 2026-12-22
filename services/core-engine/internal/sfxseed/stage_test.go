package sfxseed

import (
	"context"
	"testing"
)

func TestStageVideoConfiguration(t *testing.T) {
	t.Setenv("CUT_SFX_STAGE_TOKEN", "fixture")
	t.Setenv("CUT_SFX_STAGE_BUCKET", "private-test")
	for _, ep := range []string{"", "http://example.test", "https://example.test/upload?token=unwanted", "https://user@example.test/"} {
		t.Setenv("CUT_SFX_STAGE_URL", ep)
		if VideoEnabled() {
			t.Errorf("accepted invalid endpoint %s", ep)
		}
	}
	t.Setenv("CUT_SFX_STAGE_URL", "https://example.test/upload")
	if !VideoEnabled() {
		t.Fatal("private endpoint not enabled")
	}
	if _, err := StageVideo(context.Background(), []byte("not video")); err == nil {
		t.Fatal("invalid input accepted")
	}
	t.Setenv("CUT_SFX_STAGE_TOKEN", "")
	if VideoEnabled() {
		t.Fatal("missing token")
	}
}
