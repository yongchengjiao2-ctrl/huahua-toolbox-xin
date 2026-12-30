package cut

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"huahua-toolbox/core-engine/internal/runtimehub"
)

type dialogAudioItem struct {
	Name       string `json:"name"`
	AtUs       int64  `json:"atUs"`
	DurationUs int64  `json:"durationUs"`
	LibraryID  string `json:"libraryId,omitempty"`
}

var (
	errDialogAudioInvalid = errors.New("音频参数或选区无效，请检查数量、时间范围和所选片段")
	errDialogAudioLocked  = errors.New("选中轨道已锁定，请先解锁")
)

type dialogSpan struct{ start, end int64 }

const dialogMinSpan = 100000

func mergeDialogSpans(ranges []dialogSpan) []dialogSpan {
	sort.Slice(ranges, func(i, j int) bool { return ranges[i].start < ranges[j].start })
	merged := ranges[:0]
	for _, r := range ranges {
		if n := len(merged); n > 0 && merged[n-1].end >= r.start {
			merged[n-1].end = max(merged[n-1].end, r.end)
		} else {
			merged = append(merged, r)
		}
	}
	return merged
}

// Split the union of the selected ranges, never their bounding box.
func dialogSlots(p *Project, count int, at, d int64, ids []string) ([]dialogSpan, error) {
	end := p.DurationUs()
	if count < 1 || count > 20 || at < 0 || at >= end || d < 0 || d > end-at || len(ids) > 4096 {
		return nil, errDialogAudioInvalid
	}
	if d > 0 {
		end = at + d
	}
	ranges := []dialogSpan{}
	if len(ids) == 0 {
		ranges = append(ranges, dialogSpan{at, end})
	}
	seen := map[string]bool{}
	for _, id := range ids {
		tr, _, c := p.FindClip(id)
		if id == "" || tr == nil || c == nil || tr.Hidden || seen[id] {
			return nil, errDialogAudioInvalid
		}
		if tr.Locked {
			return nil, errDialogAudioLocked
		}
		seen[id] = true
		a, b := max(at, c.StartUs), min(end, c.EndUs())
		if b > a {
			ranges = append(ranges, dialogSpan{a, b})
		}
	}
	merged := mergeDialogSpans(ranges)
	n := make([]int, len(merged))
	// Cover each selected island before subdividing a long one. Never
	// silently skip the short end of a discontinuous music selection.
	placed := 0
	if count >= len(merged) {
		for i, r := range merged {
			if r.end-r.start < dialogMinSpan {
				return nil, errDialogAudioInvalid
			}
			n[i] = 1
			placed++
		}
	}
	for i := placed; i < count; i++ {
		best := -1
		var longest int64
		for j, r := range merged {
			span := (r.end - r.start) / int64(n[j]+1)
			if span >= dialogMinSpan && span > longest {
				longest = span
				best = j
			}
		}
		if best < 0 {
			return nil, errDialogAudioInvalid
		}
		n[best]++
	}
	var out []dialogSpan
	for j, r := range merged {
		for i := 0; i < n[j]; i++ {
			step := (r.end - r.start) / int64(n[j])
			b := r.start + step*int64(i+1)
			if i+1 == n[j] {
				b = r.end
			}
			out = append(out, dialogSpan{r.start + step*int64(i), b})
		}
	}
	return out, nil
}

// Reject remote volumes before probing any selected file. Do not follow links.
type dialogDisks map[string]bool

func dialogFixedDisks() dialogDisks {
	drives := dialogDisks{}
	if runtime.GOOS == "windows" {
		drives[runtimehub.SystemDriveLetter()] = true
		for _, v := range runtimehub.EnumerateNonSystemFixedDrives() {
			drives[v.Drive] = true
		}
	}
	return drives
}
func (drives dialogDisks) local(path string) bool {
	if !filepath.IsAbs(path) || strings.HasPrefix(strings.ReplaceAll(path, "\\", "/"), "//") {
		return false
	}
	if runtime.GOOS == "windows" && !drives[strings.ToUpper(filepath.VolumeName(path))] {
		return false
	}
	var parts []string
	for f := filepath.Clean(path); f != filepath.Dir(f); f = filepath.Dir(f) {
		parts = append(parts, f)
	}
	for i := len(parts) - 1; i >= 0; i-- {
		fi, err := os.Lstat(parts[i])
		if err != nil || musicLink(fi) {
			return false
		}
	}
	return true
}

type dialogSource struct {
	id, name, path, terms string
	duration              int64
}

func dialogKind(kind string) string {
	if kind == "music" {
		return "音乐"
	}
	return "音效"
}

func (e *Engine) dialogLibrary(ctx context.Context, disks dialogDisks, kind, query, want string, limit int, strict bool) []dialogSource {
	var out []dialogSource
	if e.Music == nil {
		return nil
	}
	match := sfxMatch(query, nil)
	seen := map[string]bool{}
	checked := map[string]bool{}
	add := func(c dialogSource, root string) {
		if len(out) >= limit || ctx.Err() != nil || want != "" && c.id != want || c.name == "" || strings.ContainsAny(c.name, "/\\\r\n") || !match(nil, strings.ToLower(c.name+" "+c.terms)) {
			return
		}
		key := strings.ToLower(filepath.Clean(c.path))
		if seen[key] || !audioExts[strings.ToLower(filepath.Ext(c.path))] || (!strings.HasPrefix(c.id, "local_") && !disks.local(c.path)) {
			return
		}
		if root != "" && !checkPersonalParent(root, c.path, checked) {
			return
		}
		fi, err := os.Lstat(c.path)
		if err != nil || !fi.Mode().IsRegular() || musicLink(fi) || fi.Size() == 0 {
			return
		}
		seen[key] = true
		out = append(out, c)
	}
	lib := e.Music
	// Only the explicit personal binding may refer to a share. No discovery or LX.
	lib.loadPersonal()
	l := &lib.personal
	notes, _ := lib.sfxNotes()
	l.mu.RLock()
	bound := l.binding.Path != "" || l.binding.SFXPath != "" || len(l.binding.Collections) > 0
	for _, f := range l.files {
		if len(out) >= limit || ctx.Err() != nil {
			break
		}
		if f.item.Kind != dialogKind(kind) {
			continue
		}
		note := notes[f.item.ID]
		add(dialogSource{f.item.ID, f.item.Name, f.path, f.blob + " " + strings.Join(note.Tags, " ") + " " + note.Description, int64(f.item.DurationSec * 1e6)}, f.root)
	}
	l.mu.RUnlock()
	if strict && bound {
		return out
	}
	if len(out) >= limit || ctx.Err() != nil {
		return out
	}
	// Read the explicit private index locally. The general-purpose library API
	// probes remote roots and may fall back to cloud copies, forbidden here.
	index := strings.TrimSpace(os.Getenv("HUAHUA_AUDIO_INDEX_PATH"))
	if !disks.local(index) {
		return out
	}
	fi, err := os.Stat(index)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > 64<<20 {
		return out
	}
	var doc struct {
		RootPath  string
		RootPaths []string
		Items     []struct {
			Name, FullPath, SourceRoot, Kind, Folder, SearchText string
			DurationSeconds                                      float64
		}
	}
	raw, err := os.ReadFile(index)
	if err != nil || json.Unmarshal([]byte(strings.TrimPrefix(string(raw), "\ufeff")), &doc) != nil {
		return out
	}
	for i, it := range doc.Items {
		if len(out) >= limit || ctx.Err() != nil {
			break
		}
		id := fmt.Sprintf("idx_%05d", i+1)
		if want != "" && id != want {
			continue
		}
		if it.Kind == "" && it.DurationSeconds > 0 {
			it.Kind = "音效"
			if it.DurationSeconds >= 15 {
				it.Kind = "音乐"
			}
		}
		if it.Kind != dialogKind(kind) {
			continue
		}
		roots := []string{it.SourceRoot}
		if it.SourceRoot == "" {
			roots = append([]string{doc.RootPath}, doc.RootPaths...)
		}
		for _, root := range roots {
			if root == "" || !filepath.IsAbs(root) {
				continue
			}
			rel, err := filepath.Rel(root, it.FullPath)
			if err != nil || !filepath.IsLocal(rel) {
				continue
			}
			name := strings.TrimSpace(it.Name)
			if name == "" {
				name = filepath.Base(it.FullPath)
			}
			add(dialogSource{id, name, it.FullPath, it.Folder + " " + it.SearchText, int64(it.DurationSeconds * 1e6)}, root)
			break
		}
	}
	return out
}

// One cue per time bin. Prefer real shot changes, then clip edges and cached
// beats; never report an inferred event when placing an evenly spaced cue.
type dialogCue struct {
	at   int64
	rank int
	hint string
}

func (e *Engine) dialogCues(ctx context.Context, p *Project, disks dialogDisks, slots []dialogSpan, ids []string) []dialogCue {
	var cues []dialogCue
	start, end := slots[0].start, slots[len(slots)-1].end
	selected := map[string]bool{}
	for _, id := range ids {
		selected[id] = true
	}
	scan, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	budget := int64(90) * Second
	for _, t := range p.Tracks {
		if t.Hidden {
			continue
		}
		for _, c := range t.Clips {
			if ctx.Err() != nil {
				return nil
			}
			if c.EndUs() <= start || c.StartUs >= end || len(ids) > 0 && !selected[c.ID] {
				continue
			}
			if c.Kind == "video" || c.Kind == "image" {
				if c.StartUs > start {
					cues = append(cues, dialogCue{c.StartUs, 3, "转场"})
				}
			}
			m := p.FindMedia(c.MediaID)
			if m == nil || c.Kind != "video" && c.Kind != "audio" {
				continue
			}
			span := sourceSpan(c)
			if span <= 0 {
				continue
			}
			add := func(off int64, rank int, hint string) {
				if off <= 0 || off >= span {
					return
				}
				at := scenePosition(c, off)
				if at >= start && at < end {
					cues = append(cues, dialogCue{at, rank, hint})
				}
			}
			cached := e.analysisOf(p.ID, m.ID)
			if cached != nil {
				for _, b := range cached.Beats {
					add(b-c.InUs, 2, "鼓点")
				}
				for _, s := range cached.Shots {
					hint := "转场"
					if tags := autoSFXTags(s.Desc + " " + strings.Join(s.Tags, " ")); len(tags) > 0 {
						hint = tags[0]
					}
					add(s.InUs-c.InUs, 4, hint)
				}
			}
			if c.Kind != "video" || cached != nil && len(cached.Shots) > 1 || scan.Err() != nil || budget <= 0 || !disks.local(m.Path) {
				continue
			}
			// Bound real frame inspection to the requested source interval.
			lo, hi := max(c.StartUs, start)-c.StartUs, min(c.EndUs(), end)-c.StartUs
			a, b := int64(srcOffset(c, float64(lo))), int64(srcOffset(c, float64(hi)))
			if c.Reversed {
				a, b = span-b, span-a
			}
			a = max(0, a)
			b = min(span, b, a+budget)
			if b <= a {
				continue
			}
			budget -= b - a
			offsets, err := dialogueCuts(scan, e, []string{"-hide_banner", "-nostats", "-protocol_whitelist", "file,pipe", "-ss", fmt.Sprintf("%.6f", float64(c.InUs+a)/1e6), "-t", fmt.Sprintf("%.6f", float64(b-a)/1e6), "-i", m.Path, "-an"})
			if err == nil {
				for _, off := range offsets {
					add(a+off, 4, "转场")
				}
			}
		}
	}
	for _, mark := range p.Markers {
		if mark != nil && (strings.HasPrefix(mark.Label, "音效：") || strings.HasPrefix(mark.Label, "音效:")) {
			cues = append(cues, dialogCue{mark.AtUs, 5, strings.TrimPrefix(strings.TrimPrefix(mark.Label, "音效："), "音效:")})
		}
	}
	return cues
}

var dialogFX = []string{"转场掠风", "清亮提示", "低频撞击", "气泡弹跳", "星光闪现", "轻敲鼓点", "呼吸起伏", "电子滑音"}
var dialogMoods = []string{"温馨", "氛围", "紧张", "悬疑", "悲伤"}

// Decode a short PCM prefix rather than trusting the suffix, cached duration
// or an ffprobe container header. Only the preview matcher calls this.
func (e *Engine) dialogDecodable(ctx context.Context, path string) bool {
	if ctx.Err() != nil || !e.FFmpeg.Available {
		return false
	}
	probe, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(probe, e.FFmpeg.FFmpegPath, "-nostdin", "-v", "error", "-xerror", "-protocol_whitelist", "file,pipe", "-i", path, "-map", "0:a:0", "-t", "0.05", "-ac", "1", "-ar", "8000", "-f", "s16le", "pipe:1")
	hideWindow(cmd)
	pcm, err := cmd.Output()
	return err == nil && len(pcm) > 0
}

func (e *Engine) matchDialogAudio(ctx context.Context, p *Project, kind string, count int, query string, at, d int64, ids []string, only ...bool) ([]dialogAudioItem, string, error) {
	return e.matchStudioAudio(ctx, p, kind, count, query, at, d, ids, len(only) > 0 && only[0], studioMatchOptions{})
}

type studioMatchOptions struct {
	preferred  string
	fillMusic  bool // studio probes the actual file and loops it to cover the slot
	reuseMusic bool // no explicit count was requested for a disjoint selection
}

func (e *Engine) matchStudioAudio(ctx context.Context, p *Project, kind string, count int, query string, at, d int64, ids []string, strict bool, opts studioMatchOptions) ([]dialogAudioItem, string, error) {
	preferred := opts.preferred
	query = strings.TrimSpace(query)
	if p == nil || kind != "music" && kind != "sfx" || utf8.RuneCountInString(query) > 64 || strings.ContainsAny(query, "/\\:\x00\n\r") || strings.Contains(query, "..") {
		return nil, "", errDialogAudioInvalid
	}
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	slots, err := dialogSlots(p, count, at, d, ids)
	if err != nil {
		return nil, "", err
	}
	disks := dialogFixedDisks()
	candidates := e.dialogLibrary(ctx, disks, kind, query, "", 64, strict)
	if preferred != "" {
		found := e.dialogLibrary(ctx, disks, kind, query, preferred, 1, true)
		if len(found) != 1 {
			return nil, "", errAudioUnavailable
		}
		filtered := found
		for _, v := range candidates {
			if v.id != preferred {
				filtered = append(filtered, v)
			}
		}
		candidates = filtered
	}
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	label := dialogKind(kind)
	limited := len(candidates) == 64
	var cues []dialogCue
	names := dialogMoods
	if kind == "sfx" {
		names = dialogFX
		cues = e.dialogCues(ctx, p, disks, slots, ids)
	}
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	var presets []string
	for _, name := range names {
		if sfxMatch(query, nil)(nil, name) {
			presets = append(presets, name)
		}
	}
	probeCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	used := map[string]int{}
	ranks := map[int]bool{}
	var out []dialogAudioItem
	builtin := 0
	reused := 0
	for i, slot := range slots {
		cue := dialogCue{at: slot.start}
		if kind == "sfx" {
			for _, v := range cues {
				if v.at < slot.start || v.at > slot.end-dialogMinSpan || v.rank <= cue.rank {
					continue
				}
				cue = v
			}
			ranks[cue.rank] = true
		}
		length := slot.end - cue.at
		if kind == "sfx" {
			length = min(length, 1200000)
		}
		item := dialogAudioItem{AtUs: cue.at, DurationUs: length}
		reuse := kind == "music" && opts.reuseMusic && i > 0 && out[0].LibraryID != ""
		for len(candidates) > 0 && probeCtx.Err() == nil && !(reuse && preferred != "") {
			best, score := 0, math.Inf(-1)
			for j, c := range candidates {
				v := -float64(used[strings.ToLower(c.name)]) * 10
				if preferred != "" && c.id == preferred {
					v += 100
				}
				if cue.hint != "" && sfxMatch(cue.hint, nil)(nil, strings.ToLower(c.terms+" "+c.name)) {
					v += 3
				}
				if c.duration > 0 {
					v -= math.Abs(float64(c.duration-length)) / float64(max(c.duration, length))
				}
				if v > score {
					score = v
					best = j
				}
			}
			source := candidates[best]

			candidates = append(candidates[:best], candidates[best+1:]...)
			if !e.dialogDecodable(probeCtx, source.path) {
				if preferred != "" && source.id == preferred {
					return nil, "", errAudioUnavailable
				}
				continue
			}
			used[strings.ToLower(source.name)]++
			item.Name, item.LibraryID = source.name, source.id
			if !(opts.fillMusic && kind == "music") && source.duration >= dialogMinSpan {
				item.DurationUs = min(source.duration, length)
			}
			break
		}
		if err := ctx.Err(); err != nil {
			return nil, "", err
		}
		if item.LibraryID == "" && reuse {
			item.LibraryID, item.Name = out[0].LibraryID, out[0].Name
			reused++
		}
		if item.LibraryID == "" {
			if strict || len(presets) == 0 {
				qualifier := "符合条件的可用"
				if limited || probeCtx.Err() != nil {
					qualifier = "本次限时检查已确认的可用"
				}
				return nil, "", fmt.Errorf("本地%s库中%s%s只有 %d 条，需要 %d 条。请到「音频 → 本机库」绑定或补充素材，或更换关键词后重试", label, qualifier, label, i, count)
			}
			best, score := "", -10000
			for _, name := range presets {
				v := -used[name] * 10
				if cue.hint != "" && sfxMatch(cue.hint, nil)(nil, name) {
					v++
				}
				if v > score {
					best = name
					score = v
				}
			}
			used[best]++
			builtin++
			item.Name = fmt.Sprintf("内置%s · %s · %02d", label, best, i+1)
			if kind == "music" && length > 600*Second {
				return nil, "", errors.New("内置配乐单段最长 10 分钟，请缩短范围")
			}
		}
		out = append(out, item)
	}
	msg := fmt.Sprintf("本地%s库 %d 条", label, count-builtin-reused)
	if reused > 0 {
		msg += fmt.Sprintf("，跨 %d 个不相连选区复用，不覆盖中间画面", reused+1)
	}
	if builtin > 0 {
		msg += fmt.Sprintf("，库内匹配不足，另用内置本机合成 %d 条", builtin)
	}
	var why []string
	for i, v := range []string{"均匀分布", "", "已有节拍", "片段边界", "镜头切点", "音效标记"} {
		if ranks[i] {
			why = append(why, v)
		}
	}
	if len(why) > 0 {
		msg += "；定位依据：" + strings.Join(why, "、")
	}
	return out, msg, nil
}

// These cues are deterministic so that approval can verify the exact bytes
// heard at preview. Only names generated by the matcher are accepted.
func dialogRender(ctx context.Context, item dialogAudioItem, kind string) ([]byte, error) {
	parts := strings.Split(item.Name, " · ")
	if len(parts) != 3 || parts[0] != "内置"+dialogKind(kind) || item.DurationUs < dialogMinSpan || item.DurationUs > 600*Second {
		return nil, errDialogAudioInvalid
	}
	var variation int
	if _, err := fmt.Sscanf(parts[2], "%d", &variation); err != nil || variation < 1 || variation > 20 {
		return nil, errDialogAudioInvalid
	}
	const rate = 32000
	n := int((item.DurationUs*rate + Second - 1) / Second)
	if kind == "music" {
		palette, ok := palettes[parts[1]]
		if !ok {
			return nil, errDialogAudioInvalid
		}
		wave := make([]byte, 44, 44+n*2)
		for remaining := n; remaining > 0; {
			frames := min(remaining, 30*rate)
			cue := scoreCue{parts[1], palette.tempo, variation}
			data, err := cue.render(ctx, max(Second, int64(frames)*Second/rate))
			if err != nil {
				return nil, err
			}
			copy(wave[:44], data[:44])
			wave = append(wave, data[44:44+frames*2]...)
			remaining -= frames
			variation++
		}
		binary.LittleEndian.PutUint32(wave[4:], uint32(len(wave)-8))
		binary.LittleEndian.PutUint32(wave[40:], uint32(len(wave)-44))
		return wave, nil
	}
	if kind != "sfx" || item.DurationUs > 1200000 {
		return nil, errDialogAudioInvalid
	}
	wave := make([]byte, 44+n*2)
	copy(wave, "RIFF----WAVEfmt ")
	put := binary.LittleEndian.PutUint32
	put(wave[4:], uint32(len(wave)-8))
	put(wave[16:], 16)
	put(wave[20:], 0x10001)
	put(wave[24:], rate)
	put(wave[28:], rate*2)
	put(wave[32:], 0x100002)
	copy(wave[36:], "data")
	put(wave[40:], uint32(n*2))
	seed := uint32(variation)
	var low float64
	for i := 0; i < n; i++ {
		t := float64(i) / rate
		x := float64(i) / float64(n)
		phase := 2 * math.Pi * t * (1 + .012*float64(variation))
		seed = 1664525*seed + 1013904223
		noise := float64(seed)/2147483648 - 1
		low += .24 * (noise - low)
		var y float64
		switch parts[1] {
		case "转场掠风":
			y = low * math.Sin(math.Pi*x)
		case "清亮提示":
			y = (.6*math.Sin(phase*880) + .3*math.Sin(phase*1320)) * math.Exp(-7*t)
		case "低频撞击":
			y = (.75*math.Sin(phase*(55+50*math.Exp(-12*t))) + .25*noise) * math.Exp(-11*t)
		case "气泡弹跳":
			y = math.Sin(phase*(390+1000*t)) * math.Exp(-14*t)
		case "星光闪现":
			y = (.45*math.Sin(phase*1568) + .35*math.Sin(phase*1976)) * math.Exp(-5*t)
		case "轻敲鼓点":
			y = (.65*math.Sin(phase*170) + .3*noise) * math.Exp(-26*t)
		case "呼吸起伏":
			y = low * math.Pow(math.Sin(math.Pi*x), 3) * (.7 + .3*math.Sin(phase*4))
		case "电子滑音":
			y = math.Sin(phase*(700-280*x)) * math.Exp(-4*t)
		default:
			return nil, errDialogAudioInvalid
		}
		edge := min(1., float64(i)/96, float64(n-i)/480)
		binary.LittleEndian.PutUint16(wave[44+i*2:], uint16(int16(23000*edge*y)))
	}
	return wave, nil
}

// p is a disposable staging project; the caller owns the final atomic import.
func (e *Engine) stageDialogAudio(ctx context.Context, p *Project, item dialogAudioItem, kind string) (*Media, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if p == nil || !filepath.IsLocal(p.ID) || filepath.Base(p.ID) != p.ID || p.ID == "." || kind != "music" && kind != "sfx" {
		return nil, errDialogAudioInvalid
	}
	var media *Media
	failure := errors.New("本机音频不可用或已变更，请重新预览")
	if item.LibraryID != "" {
		found := e.dialogLibrary(ctx, dialogFixedDisks(), kind, "", item.LibraryID, 1, false)
		if len(found) != 1 || found[0].name != item.Name {
			return nil, failure
		}
		m, err := e.probe(ctx, found[0].path)
		if err != nil || m.Kind != "audio" || m.DurationUs <= 0 {
			return nil, failure
		}
		m.Source = "library"
		media = m
	} else {
		data, err := dialogRender(ctx, item, kind)
		if err != nil {
			return nil, err
		}
		dir := e.ProjectDir(p.ID)
		if os.MkdirAll(dir, 0700) != nil {
			return nil, failure
		}
		f, err := os.CreateTemp(dir, "local-*.wav")
		if err != nil {
			return nil, failure
		}
		_, err = f.Write(data)
		if closeErr := f.Close(); closeErr != nil || err != nil {
			os.Remove(f.Name())
			return nil, failure
		}
		media = &Media{ID: newID("m"), Name: item.Name, Kind: "audio", HasAudio: true, Path: f.Name(), DurationUs: item.DurationUs, Source: "local"}
	}
	p.Media = append(p.Media, media)
	return media, nil
}
