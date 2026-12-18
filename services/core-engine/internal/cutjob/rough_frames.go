package cutjob

// Empty metadata is the legacy one-thumbnail-per-source representation.
func (in Input) ValidFrames() bool {
	if len(in.FrameRefs) == 0 {
		return true
	}
	if len(in.FrameRefs) != len(in.Frames) || len(in.Frames) > 32 {
		return false
	}
	sources := map[string]Source{}
	for _, s := range in.Sources {
		if _, dup := sources[s.ID]; dup || s.ID == "" {
			return false
		}
		sources[s.ID] = s
	}
	seen := map[string]map[int64]bool{}
	for _, f := range in.FrameRefs {
		s, ok := sources[f.MediaID]
		if !ok {
			return false
		}
		switch s.Kind {
		case "image":
			if f.Start != 0 || f.End != 0 || f.At != 0 {
				return false
			}
		case "video":
			if f.Start < 0 || f.At < f.Start || f.At >= f.End || f.End > s.Duration {
				return false
			}
		default:
			return false
		}
		if seen[s.ID] == nil {
			seen[s.ID] = map[int64]bool{}
		}
		if seen[s.ID][f.At] {
			return false
		}
		seen[s.ID][f.At] = true
	}
	return true
}

// Suggested follow-up ranges never authorize extra frames on the current task.
func (in Input) ValidRanges(ranges []FrameRange) bool {
	if len(ranges) == 0 {
		return true
	}
	if len(ranges) > 32 {
		return false
	}
	video := map[string]int64{}
	budget := 32
	for _, m := range in.Sources {
		if m.Kind == "video" || m.Kind == "image" {
			budget--
		}
		if m.Kind == "video" {
			video[m.ID] = m.Duration
		}
	}
	for _, r := range ranges {
		if r.Start < 0 || r.End <= r.Start || r.End > video[r.MediaID] || r.Count < 1 || r.Count > 8 {
			return false
		}
		budget -= r.Count
	}
	return budget >= 0
}
