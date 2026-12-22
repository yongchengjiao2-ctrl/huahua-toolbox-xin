package cutjob

import "testing"

func TestR17InvalidActions(t *testing.T) {
	in := Input{Clips: []Clip{{ID: "a", Duration: 3000000}}, Sources: []Source{{ID: "b", Kind: "audio", Duration: 1000000}}}
	high := 3.0
	for _, a := range []Action{
		{Kind: "open", Text: "file:///x"},
		{Kind: "delete", ClipID: "other"},
		{Kind: "delete", ClipID: "a", Text: "x"},
		{Kind: "split", ClipID: "a", At: 3000000},
		{Kind: "volume", ClipID: "a", Volume: &high},
		{Kind: "volume", ClipID: "a"},
		{Kind: "transition", ClipID: "a", Transition: "unsafe", Duration: 1000},
		{Kind: "music", MediaID: "https://example.org", Duration: 1000},
		{Kind: "sfx", MediaID: "b", Duration: 1000001},
		{Kind: "caption", Text: " ", Duration: 500000},
	} {
		if (Edit{Actions: []Action{a}}).Valid(in, "cut.agent") {
			t.Fatalf("accepted %+v", a)
		}
	}
	del := Action{Kind: "delete", ClipID: "a"}
	for _, e := range []Edit{{Actions: []Action{del, del}}, {Actions: []Action{del}, To: 1, ClipID: "a"}, {Actions: make([]Action, 65)}} {
		if e.Valid(in, "cut.agent") {
			t.Fatal("accepted invalid sequence")
		}
	}
}
