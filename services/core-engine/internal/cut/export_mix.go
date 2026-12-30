package cut

import (
	"context"
	"os"
	"path/filepath"
)

type earlyMix struct {
	cancel context.CancelFunc
	done   chan struct{}
	path   string
	err    error
}

func (m *earlyMix) wait() { <-m.done }
func (m *earlyMix) stop() { m.cancel(); m.wait() }

// Keep the same signed 16-bit clipping, 48 kHz sampling and AAC bitrate as
// the normal WAV then mux path. A codec error falls back to that path.
func (e *Engine) startEarlyMix(ctx context.Context, caps *ffCaps, work, graph string, seconds float64) *earlyMix {
	ctx, cancel := context.WithCancel(ctx)
	m := &earlyMix{cancel: cancel, done: make(chan struct{}), path: filepath.Join(work, "mix.m4a")}
	go func() {
		defer close(m.done)
		script := filepath.Join(work, "mix.graph")
		graph += ";\n[aout]aformat=sample_fmts=s16:sample_rates=48000[mix]"
		if m.err = os.WriteFile(script, []byte(graph), 0o644); m.err != nil {
			return
		}
		args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y"}
		args = append(args, scriptArgs(caps, script)...)
		args = append(args, "-map", "[mix]", "-ar", "48000", "-c:a", "aac", "-b:a", "192k", "-t", ff(seconds), m.path)
		_, m.err = ffOut(ctx, e, args...)
	}()
	return m
}
