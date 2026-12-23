package cutjob

import (
	"slices"
	"strings"
	"testing"
)

func TestToolTable(t *testing.T) {
	want := strings.Fields("get_project list_media get_transcript read_script look_at_media note_media get_frame search_media analyze_media review_takes add_clip move_clip trim_clip split_clip delete_clips set_speed add_title set_captions set_bilingual_captions set_grade set_audio mix_audio set_transition set_transform freeze_frame set_track close_gaps search_audio import_audio detach_audio compose_score make_sound place_sound export submit_plan")
	crafts := []Craft{CraftMedia, CraftCut, CraftSound, CraftGrade, CraftTitle, CraftCaption, CraftDeliver}
	var got []string
	for _, tool := range Tools() {
		got = append(got, tool.Name)
		if tool.Label == "" || !slices.Contains(crafts, tool.Craft) {
			t.Errorf("incomplete tool %+v", tool)
		}
	}
	for _, tool := range Tools() {
		if desc, params := AgentToolSchema(tool.Name); desc == "" || params["type"] != "object" {
			t.Errorf("%s has no schema", tool.Name)
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("tools = %v", got)
	}
	// The model must never be able to approve its own plan.
	for _, name := range []string{"approve_plan", "execute_plan", "run_plan"} {
		if len(UnknownTools([]string{name, "export"})) != 1 {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestEffectiveTools(t *testing.T) {
	// Every existing action stays available to Skills without the field.
	legacy := EffectiveTools(nil)
	if got := AllowedActions(legacy); !slices.Equal(got, actionKinds) || len(got) != 10 {
		t.Fatalf("legacy actions = %v", got)
	}
	for _, name := range []string{"export", "get_frame", "look_at_media", "set_speed"} {
		if slices.Contains(legacy, name) {
			t.Errorf("legacy grants %s", name)
		}
	}
	got := EffectiveTools([]string{"set_captions", "get_project", "set_captions", "rm_rf"})
	if !slices.Equal(got, []string{"get_project", "set_captions", ToolSubmitPlan}) {
		t.Fatalf("effective = %v", got)
	}
	if !ActionAllowed("caption", got) || ActionAllowed("delete", got) || ActionAllowed("unknown", got) {
		t.Fatal("action whitelist")
	}
	if len(AllowedActions(EffectiveTools([]string{"get_frame"}))) != 0 {
		t.Fatal("read-only Skill can edit")
	}
}
