package cut

import (
	"encoding/json"
	"testing"
)

func TestDetachDialogue(t *testing.T) {
	c := &Clip{ID: "v", MediaID: "m", Kind: "video", InUs: 100, StartUs: 300, DurationUs: 500, Speed: 2, Volume: 0.6, Keyframes: []Keyframe{{Property: "volume", Value: .7}, {Property: "scale", Value: 1}}}
	p := &Project{Media: []*Media{{ID: "m", HasAudio: true}}, Tracks: []*Track{{ID: "main", Clips: []*Clip{c}, Main: true, Kind: TrackVideo}}}
	raw := json.RawMessage(`{"clipId":"v"}`)
	result, err := opDetachAudio(p, raw)
	if err != nil {
		t.Fatal(err)
	}
	tr, _, a := p.FindClip(result.ClipIDs[0])
	if a.InUs != 100 || a.StartUs != 300 || a.DurationUs != 500 || a.Speed != 2 || a.Volume != .6 || c.Volume != 0 || len(a.Keyframes) != 1 || len(c.Keyframes) != 1 || tr.AudioRole != "dialogue" {
		t.Fatal(a)
	}
	if _, err = opDetachAudio(p, raw); err == nil {
		t.Fatal("double audio")
	}
}
func TestDramaMethods(t *testing.T) {
	e := testEngine(t)
	methods := e.Skills.Methods()
	if len(methods) != 2 {
		t.Fatal(methods)
	}
	for _, m := range methods {
		if _, s, err := e.Skills.Get(m.Name, ""); err != nil || len(s) < 100 {
			t.Fatal(m)
		}
		e.UpdateSettings(Settings{EditingSkill: m.Name})
		if e.EditingMethod() != m.Name {
			t.Fatal(m)
		}
	}
}

func TestEditLocalSkill(t *testing.T) {
	s := newSkills(t.TempDir())
	text := "---\nname: local\ndescription: test\n---\nhello"
	if _, err := s.Create(text); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(text); err == nil {
		t.Fatal("duplicate")
	}
	if _, err := s.Update("manju-single", text); err == nil {
		t.Fatal("builtin mutation")
	}
	if _, err := s.Update("local", text+" world"); err != nil {
		t.Fatal(err)
	}
	if _, body, err := s.Get("local", ""); err != nil || body != text+" world" {
		t.Fatal(body, err)
	}
}
