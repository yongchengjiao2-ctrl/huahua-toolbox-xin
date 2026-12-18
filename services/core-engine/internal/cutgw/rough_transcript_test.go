package cutgw

import (
	"huahua-toolbox/core-engine/internal/cutjob"
	"strings"
	"testing"
)

func TestR17RoughContracts(t *testing.T) {
	in := cutjob.Input{Sources: []cutjob.Source{{ID: "a", Kind: "video", Duration: 2000000}}, Frames: [][]byte{{1}}, FrameRefs: []cutjob.FrameRef{{MediaID: "a", End: 2000000, At: 300000}}}
	r := cutjob.Edit{Cuts: []cutjob.Cut{{MediaID: "a", Duration: 1000000}}, FrameRanges: []cutjob.FrameRange{{MediaID: "a", Start: 0, End: 1000000, Count: 2}}}
	if !r.Valid(in, "cut.copywrite") || !in.ValidFrames() {
		t.Fatal("rejected valid frame data")
	}
	v := roughTimedTranscript([]byte(`{"private":"ignored","segments":[{"start":0,"end":0.5,"text":"你好"}]}`), "你好", 2000000)
	b := string(frozenChat(FrozenStep{FeatureID: "cut.copywrite"}, FrozenTarget{}, in, []string{v}))
	if !strings.Contains(b, "frameRefs") || !strings.Contains(b, "segmentsSeconds") || strings.Contains(b, "ignored") {
		t.Fatal("incorrect timing context")
	}
	r.FrameRanges[0].End = 3000000
	in.FrameRefs[0].At = -1
	if r.Valid(in, "cut.copywrite") || in.ValidFrames() {
		t.Fatal("out-of-range follow-up")
	}
}
