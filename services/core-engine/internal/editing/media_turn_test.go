package editing

import (
	"encoding/json"
	"testing"
)

func TestStreamTurn(t *testing.T) {
	for raw, want := range map[string][3]int{
		`{}`: {0, 1280, 720},
		`{"side_data_list":[{"side_data_type":"x"}]}`:                  {0, 1280, 720},
		`{"side_data_list":[{"rotation":90}]}`:                         {270, 720, 1280},
		`{"side_data_list":[{"rotation":-90}]}`:                        {90, 720, 1280},
		`{"side_data_list":[{"rotation":180}]}`:                        {180, 1280, 720},
		`{"side_data_list":[{"rotation":-180}]}`:                       {180, 1280, 720},
		`{"tags":{"rotate":"90"}}`:                                     {90, 720, 1280},
		`{"tags":{"rotate":"270"}}`:                                    {270, 720, 1280},
		`{"tags":{"rotate":"90"},"side_data_list":[{"rotation":-90}]}`: {90, 720, 1280},
	} {
		var s StreamTurn
		if err := json.Unmarshal([]byte(raw), &s); err != nil {
			t.Fatal(raw, err)
		}
		w, h := DisplaySize(1280, 720, s.Turn())
		if got := [3]int{s.Turn(), w, h}; got != want {
			t.Fatal(raw, got, want)
		}
	}
}
