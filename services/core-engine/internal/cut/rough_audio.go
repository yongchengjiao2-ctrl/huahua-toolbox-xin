package cut

import (
	"huahua-toolbox/core-engine/internal/cutjob"
	"os"
	"path/filepath"
)

// Audio bytes are part of the approved digest. Never trust a provider path or
// URL. Import into the same snapshot as the picture and compensate on failure.
func (e *Engine) roughAudioOps(work *Project, r cutjob.Result, paths *[]string) ([]Op, error) {
	if len(r.AudioTracks) == 0 {
		return nil, nil
	}
	if len(r.AudioTracks) > 2 || work.MainTrack() == nil {
		return nil, errMedia
	}
	verified := cutjob.Result{Feature: r.Feature, Edit: r.Edit}
	dir := filepath.Join(e.ProjectDir(work.ID), "generated")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	var ops []Op
	for i, a := range r.AudioTracks {
		if !verified.AddRoughSound(cutjob.Result{Feature: a.Feature, Audio: a.Audio}, a.Start) || verified.AudioTracks[i].Duration != a.Duration {
			return nil, errMedia
		}
		name := "粗剪配音"
		if a.Feature == "cut.sfx.text" {
			name = "粗剪音效"
		}
		f, err := os.CreateTemp(dir, "rough-*.wav")
		if err != nil {
			return nil, err
		}
		*paths = append(*paths, f.Name())
		_, err = f.Write(a.Audio)
		closeErr := f.Close()
		if err != nil || closeErr != nil {
			return nil, errMedia
		}
		mid := newID("m")
		work.Media = append(work.Media, &Media{ID: mid, Kind: "audio", Path: f.Name(), Name: name, DurationUs: cutjob.WAVDuration(a.Audio), Source: "ai", HasAudio: true})
		ops = append(ops, mustOp("add_clip", map[string]any{"mediaId": mid, "startUs": trackEnd(work.MainTrack()) + a.Start, "durationUs": a.Duration}))
	}
	return ops, nil
}

func verifyRoughAudio(before, work *Project, audio []cutjob.RoughAudio, results []*OpResult) error {
	if len(audio) != len(results) {
		return errChanged
	}
	for i, a := range audio {
		if results[i] == nil || len(results[i].ClipIDs) != 1 {
			return errChanged
		}
		tr, _, c := work.FindClip(results[i].ClipIDs[0])
		if c == nil || tr == nil || c.Kind != "audio" || c.StartUs != trackEnd(before.MainTrack())+a.Start || c.DurationUs != a.Duration || overlaps(tr, c.StartUs, c.DurationUs, c.ID) {
			return errChanged
		}
	}
	return nil
}
