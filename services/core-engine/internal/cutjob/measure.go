package cutjob

import "slices"

// The two durations a price per minute can be based on. Desktop and server
// both call these functions, so a quote and its verification cannot disagree.

// EmptyMaterialUs is charged when neither videos nor a timeline exist.
const EmptyMaterialUs = 60000000

// TimelineUs is the end of the last clip on any track, zero when empty.
func (in Input) TimelineUs() (end int64) {
	for _, c := range in.Clips {
		end = max(end, c.Start+c.Duration)
	}
	return end
}

// AllSourcesUs is every listed source. Speech recognition is bounded by it, so
// that imported voice recordings stay covered even though they are not priced.
func (in Input) AllSourcesUs() (total int64) {
	for _, m := range in.Sources {
		total += m.Duration
	}
	return total
}

// MaterialUs is the length of the imported videos, each counted once. Pictures,
// music and effects are free. Without any video the timeline counts instead.
func (in Input) MaterialUs() (total int64) {
	var seen []string
	for _, m := range in.Sources {
		if m.Kind == "video" && !slices.Contains(seen, m.ID) {
			seen = append(seen, m.ID)
			total += m.Duration
		}
	}
	if total == 0 {
		total = in.TimelineUs()
	}
	if total == 0 {
		total = EmptyMaterialUs
	}
	return total
}

// QuotedMaterialUs is what a new quote reports. Only Agent Skills use the
// video rule: transcribing a sound file is still priced by that sound file,
// and so is a Skill without its own price, which passes on the supplier rate.
func (in Input) QuotedMaterialUs(feature string, priced bool) int64 {
	if feature == "cut.agent" && priced {
		return in.MaterialUs()
	}
	return in.AllSourcesUs()
}

// MaterialMatches also accepts the sum of all sources: tasks confirmed before
// the video rule, and older desktops, reported that. It must finish as quoted.
func (in Input) MaterialMatches(feature string, quoted int64) bool {
	return quoted == in.AllSourcesUs() || feature == "cut.agent" && quoted == in.MaterialUs()
}
