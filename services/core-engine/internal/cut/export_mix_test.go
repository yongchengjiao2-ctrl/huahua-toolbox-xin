package cut

import (
	"context"
	"os"
	"reflect"
	"testing"
	"time"
)

func TestEarlyMixCompleteFailAndCancel(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("no ffmpeg")
	}
	caps := e.caps(context.Background(), false)
	for _, c := range []struct {
		name, graph  string
		cancel, fail bool
	}{
		{"complete", "anullsrc=r=48000:cl=stereo[aout]", false, false},
		{"invalid filter", "no_such_audio_filter[aout]", false, true},
		{"cancel", "anullsrc=r=48000:cl=stereo[aout]", true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			seconds := 1.
			if c.cancel {
				seconds = 3600
			}
			m := e.startEarlyMix(ctx, caps, t.TempDir(), c.graph, seconds)
			defer m.stop()
			if c.cancel {
				cancel()
			}
			select {
			case <-m.done:
			case <-time.After(5 * time.Second):
				t.Fatal("mix did not terminate")
			}
			if (m.err != nil) != c.fail {
				t.Fatalf("unexpected mix result: %v", m.err)
			}
			if !c.fail {
				if st, err := os.Stat(m.path); err != nil || st.Size() == 0 {
					t.Fatal("mix file missing or empty")
				}
			}
		})
	}
}

func TestRenderCapsCodecCache(t *testing.T) {
	e := &Engine{ffcaps: &ffCaps{
		Encoders:  map[string]bool{"h264_nvenc": true, "hevc_nvenc": true, "h264_qsv": true},
		hwResults: map[string]bool{"h264_nvenc": true, "hevc_nvenc": true, "h264_qsv": true},
	}}
	ctx := context.Background()
	for _, tt := range []struct {
		codec string
		hw    bool
		want  []string
	}{
		{"h264", true, []string{"h264_nvenc"}},
		{"hevc", true, []string{"hevc_nvenc"}},
		{"", false, nil},
		{"", true, []string{"h264_nvenc", "hevc_nvenc", "h264_qsv"}},
		{"h264", true, []string{"h264_nvenc"}},
	} {
		got := e.renderCaps(ctx, tt.hw, tt.codec)
		if !reflect.DeepEqual(got.HWEncoders, tt.want) {
			t.Fatalf("codec %q: got %v, want %v", tt.codec, got.HWEncoders, tt.want)
		}
		if len(got.HWEncoders) > 0 {
			got.HWEncoders[0] = "mutated"
		}
	}
	delete(e.ffcaps.hwResults, "h264_nvenc")
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	e.renderCaps(cancelled, true, "h264")
	if _, ok := e.ffcaps.hwResults["h264_nvenc"]; ok {
		t.Fatal("cached a cancelled hardware probe")
	}
}
