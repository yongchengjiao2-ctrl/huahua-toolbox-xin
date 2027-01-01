package cut

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/cutjob"
	"huahua-toolbox/core-engine/internal/speech"
)

// 漫剧一键成片的总流程：听 → 选 → 排 → 修 → 分 → 字幕 → 声音 → 调色。
// 任一步做不了只跳过那一步，并写明怎么补；整次只排一份预览，应用后一步撤销。

// filmSwitch 是站长给一键成片开的步骤，GET /api/v1/cut/dialog 的 film.comic。没写的按开处理。
type filmSwitch struct {
	Enabled   *bool `json:"enabled,omitempty"`
	Dedupe    *bool `json:"dedupe,omitempty"`
	Bilingual *bool `json:"bilingual,omitempty"`
	Music     *bool `json:"music,omitempty"`
	SFX       *bool `json:"sfx,omitempty"`
	Grade     *bool `json:"grade,omitempty"`
}

type filmSettings struct {
	Comic filmSwitch `json:"comic"`
}

func filmOn(v *bool) bool { return v == nil || *v }

// filmAsk 是一次一键成片的全部输入，换备选时原样再用一次。
type filmAsk struct {
	script    string
	keepMain  bool
	translate bool
	set       filmSwitch
	picks     map[int]string
	hint      string // 价格提示
}

// filmReport 给预览卡看：每句用了哪条、为什么、还能换哪条，缺哪句，哪些素材没用，每一步做没做。
type filmReport struct {
	Mode   string       `json:"mode"` // script 按剧本 | speech 没有剧本 | order 没有选片 | keep 保留主轨
	Steps  []filmStep   `json:"steps"`
	Lines  []filmPick   `json:"lines"`
	Scenes []filmEmpty  `json:"scenes,omitempty"` // 没有台词的场次
	Unused []filmUnused `json:"unused,omitempty"`
}

type filmStep struct {
	Name  string `json:"name"`
	State string `json:"state"` // done | partial | skipped
	Note  string `json:"note,omitempty"`
	Fix   string `json:"fix,omitempty"` // speech = 去安装语音识别；sound = 去音频面板
}

type filmPick struct {
	Index   int          `json:"index"`
	Scene   string       `json:"scene,omitempty"`
	Speaker string       `json:"speaker,omitempty"`
	Text    string       `json:"text"`
	Take    string       `json:"take,omitempty"` // 空 = 没有用上
	Why     string       `json:"why,omitempty"`
	Skipped bool         `json:"skipped,omitempty"` // 用户选了不用
	AtUs    int64        `json:"atUs"`
	Takes   []filmOption `json:"takes,omitempty"`
}

type filmOption struct {
	ID      string `json:"id"`
	MediaID string `json:"mediaId"`
	Name    string `json:"name"`
	InUs    int64  `json:"inUs"`
	OutUs   int64  `json:"outUs"`
	Heard   string `json:"heard"`
	Note    string `json:"note,omitempty"`
	Weak    bool   `json:"weak,omitempty"` // 和剧本对不准，不会自动选
}

type filmEmpty struct {
	Title string `json:"title"`
	Name  string `json:"name,omitempty"` // 用了哪条空镜；空 = 没有合适的
}

type filmUnused struct {
	MediaID string `json:"mediaId"`
	Name    string `json:"name"`
	Why     string `json:"why"`
}

var filmPhrase = regexp.MustCompile(`^(?:(?:请|帮我|麻烦|给我|为我|我要|我想|直接)*(?:根据|按照?|照着?|用|依据)(?:我的|这个|这份|现有|已有)?(?:剧本|脚本|台词)(?:来|帮我|给我|自动|智能|直接|进行)*)?(?:请|帮我|麻烦你?|给我|为我|我要|我想要?|直接|自动|执行|调用|使用|打开|做一下|做|进行|来个?|开始)*(?:漫剧|短剧)?(?:一键成片|一键出片)(?:·?中英双语)?(?:吧|一下)?$`)
var filmByScript = regexp.MustCompile(`^(?:请|帮我|麻烦你?|给我|为我|我要|我想要?|直接)*(?:根据|按照?|照着?|用|依据|引用)(?:我的|这个|这份|现有|已有)?(?:剧本|脚本|台词)(?:来|帮我|给我|进行)*(?:自动|智能|一键)?(?:剪辑|剪片|成片|粗剪|剪好|剪成片|剪)(?:视频|素材|成片|短剧|漫剧)?(?:吧|一下)?$`)

// filmRequest 认得「漫剧一键成片」的各种说法。第二行起只认「画面：保留主轨」。
func filmRequest(text string) (keep, ok bool) {
	head, rest, more := strings.Cut(strings.TrimSpace(text), "\n")
	head = strings.Map(func(r rune) rune {
		if strings.ContainsRune(" 　\t！!。", r) {
			return -1
		}
		return r
	}, head)
	if !filmPhrase.MatchString(head) && !filmByScript.MatchString(head) {
		return false, false
	}
	if more {
		switch strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(rest), " ", ""), ":", "：") {
		case "画面：保留主轨":
			return true, true
		case "", "画面：重新选片":
		default:
			return false, false
		}
	}
	return false, true
}

// filmMaterialUs 是这次要处理的素材总长，报价按它算。
func filmMaterialUs(p *Project, keep bool) (total int64) {
	if keep {
		return filmInputDuration(p, cutjob.DialogTurn{})
	}
	for _, m := range p.Media {
		if m.Kind == "video" {
			total += max(0, m.DurationUs)
		}
	}
	return total
}

// filmRun 是一次生成的中间状态。
type filmRun struct {
	e       *Engine
	d       *dialogDraft
	ask     filmAsk
	login   soundSession
	stage   func(string)
	out     *filmReport
	before  []string // 原来就有的片段
	sources []*filmSource
	scenes  []speech.ScriptScene
	units   []filmUnit
	takes   [][]*filmTake
	shots   []*filmShot
	lines   []filmLine
	parts   []filmScene
	heard   bool // 至少听出了一条素材里的话
}

func (r *filmRun) note(name, state, text, fix string) {
	r.out.Steps = append(r.out.Steps, filmStep{name, state, text, fix})
}

// try 单独跑一步。出错就退回这一步开始前，只记下没做成，不影响别的步骤。
func (r *filmRun) try(ctx context.Context, name, fix string, fn func() (string, error)) error {
	d := r.d
	work, steps, notes, refs := cloneProject(d.p), len(d.steps), len(d.notes), maps.Clone(d.refs)
	text, err := fn()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		d.p, d.steps, d.notes, d.refs = work, d.steps[:steps], d.notes[:notes], refs
		r.note(name, "skipped", strings.TrimSuffix(err.Error(), "。")+"。", fix)
		return nil
	}
	r.note(name, "done", text, "")
	return nil
}

// planFilm 排出整份预览。只有完全没有画面可用时才报错。
func (e *Engine) planFilm(ctx context.Context, login soundSession, p *Project, ask filmAsk, stage func(string)) ([]*PlanStep, string, *filmReport, error) {
	if !filmOn(ask.set.Enabled) {
		return nil, "", nil, errors.New("站长暂时关闭了一键成片")
	}
	main := p.MainTrack()
	if main == nil || main.Locked {
		return nil, "", nil, errors.New("请先解锁视频主轨")
	}
	if ask.keepMain && len(main.Clips) == 0 {
		ask.keepMain = false
	}
	r := &filmRun{e: e, d: &dialogDraft{p: cloneProject(p), refs: map[string]string{}}, ask: ask, login: login, stage: stage, out: &filmReport{Steps: []filmStep{}, Lines: []filmPick{}}}
	r.d.skipMusic, r.d.skipSFX = !filmOn(ask.set.Music), !filmOn(ask.set.SFX)
	for _, t := range p.Tracks {
		for _, c := range t.Clips {
			r.before = append(r.before, c.ID)
		}
	}
	if err := r.listen(ctx); err != nil {
		return nil, "", nil, err
	}
	if err := r.choose(ctx); err != nil {
		return nil, "", nil, err
	}
	if err := r.build(ctx); err != nil {
		return nil, "", nil, err
	}
	steps := []struct {
		name, fix string
		on        bool
		run       func(context.Context) (string, error)
	}{
		{"原声", "", true, r.voices},
		{"字幕", "", true, r.captions},
		{"音乐音效", "sound", !r.d.skipMusic || !r.d.skipSFX, r.sound},
		{"调色", "", filmOn(ask.set.Grade), r.grade},
	}
	for _, s := range steps {
		if !s.on {
			r.note(s.name, "skipped", "站长关闭了这一步。", "")
			continue
		}
		if s.name == "字幕" && len(r.lines) == 0 {
			if r.heard {
				r.note(s.name, "skipped", "成片里没有听到台词，没有加字幕。", "")
			} else if r.ready() {
				r.note(s.name, "skipped", "没有听到台词，没有加字幕。", "")
			} else {
				r.note(s.name, "skipped", "没有听台词，做不了字幕。装好本机语音识别后再做一次。", "speech")
			}
			continue
		}
		if err := r.try(ctx, s.name, s.fix, func() (string, error) { return s.run(ctx) }); err != nil {
			return nil, "", nil, err
		}
	}
	if len(r.d.steps) == 0 {
		return nil, r.summary(), nil, nil
	}
	if err := r.d.add(mustOp(opFilm, filmOpArg{Action: "mark", ClipIDs: r.before}), "标记这次新放的内容，再做一次时只换这些"); err != nil {
		return nil, "", nil, err
	}
	return r.d.steps, r.summary(), r.out, nil
}

func (r *filmRun) ready() bool { return r.e.Speech.Ready() }

// listen 听每条素材。一条听不了不影响别的。
func (r *filmRun) listen(ctx context.Context) error {
	p := r.d.p
	var list []*Media
	if r.ask.keepMain {
		for _, c := range p.MainTrack().Clips {
			if m := p.FindMedia(c.MediaID); m != nil && m.Kind == "video" && !slices.Contains(list, m) {
				list = append(list, m)
			}
		}
	} else {
		for _, m := range p.Media {
			if m.Kind == "video" && m.DurationUs > 0 {
				list = append(list, m)
			}
		}
		if len(list) == 0 {
			return errors.New("请先导入视频素材")
		}
	}
	unheard, failed := 0, []string{}
	for i, m := range list {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		src := &filmSource{Media: m, Order: i}
		r.sources = append(r.sources, src)
		if fileKey(m.Path) == "" {
			src.Err = errors.New("文件找不到了")
			failed = append(failed, m.Name)
			continue
		}
		if !m.HasAudio {
			continue
		}
		at := fmt.Sprintf("听台词 %d/%d", i+1, len(list))
		r.stage(at)
		segs, err := r.e.hearDialog(ctx, p, m, func(s string) { r.stage(at + " · " + s) })
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			src.Err = err
			if r.ready() {
				failed = append(failed, m.Name)
			} else {
				unheard++
			}
			continue
		}
		for _, l := range speechLines(segs) {
			src.Words = append(src.Words, l.Words...)
		}
		// 识别偶尔给出倒退的时间，按先后理顺
		slices.SortStableFunc(src.Words, func(a, b speech.Word) int { return int(a.S - b.S) })
		if len(src.Words) > 0 {
			r.heard = true
		}
	}
	gone := 0
	r.stage("检查声音大小和黑场")
	if err := roughParallel(ctx, len(r.sources), func(i int) error {
		if r.sources[i].Err == nil || !r.ready() && fileKey(r.sources[i].Media.Path) != "" {
			r.sources[i].Scan = r.e.filmScanOf(ctx, r.sources[i].Media)
		}
		return nil
	}); err != nil {
		return err
	}
	for _, s := range r.sources {
		if fileKey(s.Media.Path) == "" {
			gone++
		}
	}
	if gone == len(r.sources) && gone > 0 {
		return errors.New("素材文件都找不到了，请重新连接素材后再试")
	}
	switch {
	case unheard > 0 && !r.heard:
		r.note("听台词", "skipped", speechReason(r.e.Speech.Status())+"，所以没有听台词，也没有选片。", "speech")
	case unheard > 0:
		r.note("听台词", "partial", fmt.Sprintf("%d 条素材还没听过：%s。", unheard, speechReason(r.e.Speech.Status())), "speech")
	case len(failed) > 0:
		r.note("听台词", "partial", fmt.Sprintf("%d 条没有听成：%s。其余照常。", len(failed), nameList(failed)), "")
	case !r.heard:
		r.note("听台词", "done", fmt.Sprintf("听了 %d 条素材，没有听到说话。", len(r.sources)), "")
	default:
		r.note("听台词", "done", fmt.Sprintf("听了 %d 条素材。", len(r.sources)), "")
	}
	return nil
}

func nameList(names []string) string {
	for i, v := range names {
		names[i] = clip(v, 20)
	}
	if len(names) > 3 {
		return strings.Join(names[:3], "、") + " 等"
	}
	return strings.Join(names, "、")
}

// choose 选片。有剧本按剧本；没有就同样的话只留最好的一遍。
func (r *filmRun) choose(ctx context.Context) error {
	r.scenes = speech.ParseScenes(r.ask.script)
	if r.ask.keepMain {
		r.out.Mode = "keep"
		r.note("选片", "skipped", "按你的选择，保留主轨画面和顺序。", "")
		return nil
	}
	if !r.heard {
		r.out.Mode = "order"
		if r.ready() {
			r.note("选片", "skipped", "素材里没有听到台词，按导入顺序排，去掉了头尾静音。", "")
		} else {
			r.note("选片", "skipped", "没有选片：按导入顺序全部放上，只去掉头尾静音。重复的和说错的还在。", "speech")
		}
		return nil
	}
	r.stage("按剧本选每句最好的一遍")
	note := ""
	if units := filmUnits(r.scenes); len(units) > 0 {
		takes := filmTakes(units, r.sources)
		if slices.ContainsFunc(takes, func(l []*filmTake) bool { return slices.ContainsFunc(l, func(t *filmTake) bool { return t.OK }) }) {
			r.units, r.takes, r.out.Mode = units, takes, "script"
		} else {
			note = "剧本和素材里说的话一句都对不上，可能不是同一部。"
		}
	} else if strings.TrimSpace(r.ask.script) == "" {
		note = "没有剧本。"
	} else {
		note = "剧本里没有找到台词。"
	}
	if r.out.Mode != "script" {
		r.out.Mode = "speech"
		r.scenes = nil
		r.units, r.takes = filmUtterances(r.sources, filmOn(r.ask.set.Dedupe))
		if filmOn(r.ask.set.Dedupe) {
			note += "同样的话只留最好的一遍，按素材原来的顺序排。"
		} else {
			note += "站长关闭了去重，按素材原来的顺序排。"
		}
	}
	chosen := chooseTakes(r.units, r.takes, r.ask.picks)
	r.lay(chosen)
	missing := 0
	for i, u := range r.units {
		v := filmPick{Index: i, Speaker: u.Speaker, Text: u.Text}
		if u.Scene < len(r.scenes) {
			v.Scene = clip(r.scenes[u.Scene].Title, 40)
		}
		for _, t := range r.takes[i][:min(len(r.takes[i]), 12)] {
			v.Takes = append(v.Takes, filmOption{ID: t.ID, MediaID: t.Media.ID, Name: t.Media.Name, InUs: t.InUs, OutUs: t.OutUs, Heard: clip(t.heard(), 120), Note: strings.Join(t.Issues, "、"), Weak: !t.OK})
		}
		_, byUser := r.ask.picks[i]
		switch {
		case chosen[i] != nil:
			v.Take, v.Why = chosen[i].ID, takeReason(chosen[i], r.takes[i], byUser)
			if !slices.ContainsFunc(v.Takes, func(o filmOption) bool { return o.ID == v.Take }) {
				t := chosen[i]
				v.Takes = append(v.Takes, filmOption{ID: t.ID, MediaID: t.Media.ID, Name: t.Media.Name, InUs: t.InUs, OutUs: t.OutUs, Heard: clip(t.heard(), 120), Note: strings.Join(t.Issues, "、"), Weak: !t.OK})
			}
		case byUser && r.ask.picks[i] == filmSkip:
			v.Skipped, v.Why = true, "你选了不用这句"
		default:
			missing++
			ok := slices.ContainsFunc(r.takes[i], func(t *filmTake) bool { return t.OK })
			switch {
			case ok:
				v.Why = "剧本里这句出现了几次，素材不够分"
			case len(v.Takes) > 0:
				v.Why = "没有说对的。下面几条有点像，可以自己选"
			case u.Speaker == "" && r.out.Mode == "script":
				v.Why = "素材里没有听到。如果这是动作描写，可以不管"
			default:
				v.Why = "素材里没有听到这句"
			}
		}
		r.out.Lines = append(r.out.Lines, v)
	}
	used := len(r.units) - missing
	for _, v := range r.out.Lines {
		if v.Skipped {
			used--
		}
	}
	text := fmt.Sprintf("选了 %d 句，每句用最好的一遍，按剧本顺序排。", used)
	if r.out.Mode == "speech" {
		text = note + fmt.Sprintf("共 %d 句。", used)
	}
	state := "done"
	if missing > 0 {
		state = "partial"
		text += fmt.Sprintf("有 %d 句没找到，没有拿别的顶替。", missing)
	}
	r.note("选片", state, text, "")
	if len(r.shots) == 0 {
		return errors.New("没有留下任何画面，请至少选一句")
	}
	return ctx.Err()
}

// lay 把选好的几遍和空镜按顺序排成镜头，并记下没用上的素材。
func (r *filmRun) lay(chosen []*filmTake) {
	scan := map[*Media]*filmScan{}
	for _, s := range r.sources {
		scan[s.Media] = s.Scan
	}
	spoken := speechShots(r.units, chosen, func(m *Media) *filmScan { return scan[m] })
	taken := map[*Media]bool{}
	hasLine := map[*Media]bool{}
	for i := range r.takes {
		for _, t := range r.takes[i] {
			hasLine[t.Media] = true
		}
	}
	for _, s := range spoken {
		taken[s.Media] = true
	}
	var silent []*filmSource // 没有对上任何台词的素材才当空镜
	for _, s := range r.sources {
		if !hasLine[s.Media] && fileKey(s.Media.Path) != "" && speech.Size(speech.Join(s.Words)) < 6 && !redoCall.MatchString(speech.Join(s.Words)) {
			silent = append(silent, s)
		}
	}
	if r.out.Mode == "script" {
		analysis := func(m *Media) *MediaAnalysis { return r.e.analysisOf(r.d.p.ID, m.ID) }
		broll := matchBroll(r.scenes, silent, analysis)
		k := 0
		for i, s := range r.scenes {
			for k < len(spoken) && spoken[k].Scene == i {
				r.shots = append(r.shots, spoken[k])
				k++
			}
			if len(s.Lines) > 0 || s.Title == "" {
				continue
			}
			v := filmEmpty{Title: clip(s.Title, 40)}
			if src := broll[i]; src != nil {
				shot := brollShot(src, i)
				shot.Mark = filmMark("scene", s.Title)
				r.shots = append(r.shots, shot)
				taken[src.Media] = true
				v.Name = src.Media.Name
			}
			r.out.Scenes = append(r.out.Scenes, v)
		}
	} else {
		// 没有剧本：没说话的素材留在它原来的位置，听不出能不能删
		// 选中的那遍可能来自后面的素材，仍按这句话第一次出现的先后
		first := func(s *filmShot) int {
			return slices.MinFunc(r.takes[s.Units[0]], func(a, b *filmTake) int { return a.Order - b.Order }).Order
		}
		k := 0
		for _, src := range r.sources {
			for k < len(spoken) && first(spoken[k]) <= src.Order {
				r.shots = append(r.shots, spoken[k])
				k++
			}
			if slices.Contains(silent, src) {
				a, b := src.Scan.sounding(src.Media.DurationUs)
				r.shots = append(r.shots, &filmShot{Media: src.Media, InUs: a, OutUs: b, Mark: filmMark("media", src.Media.ID)})
				taken[src.Media] = true
			}
		}
		r.shots = append(r.shots, spoken[k:]...)
	}
	for _, s := range r.sources {
		if taken[s.Media] {
			continue
		}
		why := "没有台词，也没有对得上的场次"
		heard := speech.Join(s.Words)
		switch {
		case fileKey(s.Media.Path) == "":
			why = "文件找不到了"
		case s.Err != nil:
			why = "没有听过台词"
		case hasLine[s.Media]:
			why = "说的都有更好的一遍"
		case heard != "" && redoCall.MatchString(heard):
			why = "说错了：「" + clip(heard, 24) + "」"
		case heard != "":
			why = "和剧本对不上：「" + clip(heard, 24) + "」"
		}
		r.out.Unused = append(r.out.Unused, filmUnused{s.Media.ID, s.Media.Name, why})
	}
}

// unitMarks 给每句台词一个不随剪辑变化的记号，同一句出现几次分别编号。
func unitMarks(units []filmUnit) []string {
	n := map[string]int{}
	out := make([]string, len(units))
	for i, u := range units {
		n[u.Key]++
		out[i] = filmMark("line", u.Key+"#"+strconv.Itoa(n[u.Key]))
	}
	return out
}

// build 写主轨，并把每句台词、每场戏换算成成片时间。
func (r *filmRun) build(ctx context.Context) error {
	p := r.d.p
	main := p.MainTrack()
	if r.ask.keepMain {
		if len(filmStale(p, true)) > 0 {
			if err := r.d.add(mustOp(opFilm, filmOpArg{Action: "build", KeepMain: true}), "清掉上次一键成片加的字幕、音乐和音效"); err != nil {
				return err
			}
		}
		r.hearMain()
		return nil
	}
	if r.out.Mode == "order" {
		for _, s := range r.sources {
			if fileKey(s.Media.Path) == "" {
				continue
			}
			a, b := s.Scan.sounding(s.Media.DurationUs)
			if s.Scan != nil && overlapUs(s.Scan.black, a, b)*20 > (b-a)*19 {
				r.out.Unused = append(r.out.Unused, filmUnused{s.Media.ID, s.Media.Name, "整条是黑场"})
				continue
			}
			r.shots = append(r.shots, &filmShot{Media: s.Media, InUs: a, OutUs: b, Mark: filmMark("media", s.Media.ID)})
		}
		if len(r.shots) == 0 {
			return errors.New("没有可用的画面，请检查素材")
		}
	}
	marks := unitMarks(r.units)
	for _, s := range r.shots {
		if len(s.Units) > 0 {
			s.Mark = marks[s.Units[len(s.Units)-1]]
		}
	}
	had, film := len(main.Clips), hasFilm(main)
	r.shots = keepUserClips(p, r.shots, marks)
	arg := filmOpArg{Action: "build"}
	var total, kept int64
	for _, s := range r.shots {
		if s.Keep != nil {
			arg.Clips = append(arg.Clips, filmClipArg{ClipID: s.Keep.ID})
			kept++
			continue
		}
		arg.Clips = append(arg.Clips, filmClipArg{MediaID: s.Media.ID, InUs: s.InUs, DurationUs: s.OutUs - s.InUs, Mark: s.Mark})
	}
	if len(arg.Clips) > 2000 {
		return errors.New("这份剧本太长，请分集处理")
	}
	if err := r.d.add(mustOp(opFilm, arg), fmt.Sprintf("按顺序排好 %d 个镜头", len(arg.Clips))); err != nil {
		return err
	}
	clips := p.MainTrack().Clips
	if len(clips) != len(r.shots) {
		return errors.New("排片没有完成，请重试")
	}
	begin, end := map[int]int64{}, map[int]int64{}
	line := map[int]int{}
	for i, s := range r.shots {
		c := clips[i]
		total += c.DurationUs
		if s.Keep != nil {
			continue
		}
		if _, ok := begin[s.Scene]; !ok {
			begin[s.Scene] = c.StartUs
		}
		end[s.Scene] = c.EndUs()
		for _, u := range s.Units {
			t := r.take(u)
			if t == nil {
				continue
			}
			a := c.StartUs + max(0, max(t.InUs, s.wordS)-c.InUs)
			b := min(c.EndUs(), c.StartUs+min(t.OutUs, s.wordE)-c.InUs)
			if k, ok := line[u]; ok {
				r.lines[k].EndUs = b
				continue
			}
			line[u] = len(r.lines)
			r.lines = append(r.lines, filmLine{StartUs: a, EndUs: b, Text: r.units[u].Text, ClipID: c.ID})
			r.out.Lines[u].AtUs = a
		}
	}
	for i, s := range r.scenes {
		if b, ok := begin[i]; ok {
			r.parts = append(r.parts, filmScene{b, end[i], s.Title, s.Text})
		}
	}
	if len(r.parts) == 0 {
		r.parts = []filmScene{r.whole()}
	}
	var raw int64
	for _, s := range r.sources {
		raw += s.Media.DurationUs
	}
	text := fmt.Sprintf("去掉头尾和过长的停顿，素材共 %.1f 秒，成片 %.1f 秒。", sec(raw), sec(total))
	if had > 0 && !film {
		text += fmt.Sprintf("主轨原来的 %d 段会换成剪好的片子，撤销可恢复。", had)
	}
	if kept > 0 {
		text += fmt.Sprintf("你自己加的 %d 段画面保留。", kept)
	}
	r.note("修剪", "done", text, "")
	return ctx.Err()
}

func (r *filmRun) take(unit int) *filmTake {
	for _, t := range r.takes[unit] {
		if t.ID == r.out.Lines[unit].Take {
			return t
		}
	}
	return nil
}

// whole 没有场次时，整片算一场。
func (r *filmRun) whole() filmScene {
	var text []string
	for _, l := range r.lines {
		text = append(text, l.Text)
	}
	return filmScene{0, r.d.p.DurationUs(), "", firstNonEmpty(strings.Join(text, "\n"), strings.TrimSpace(r.ask.script))}
}

// hearMain 保留主轨时，把已有画面里说的话对到剧本，供字幕和配乐用。
func (r *filmRun) hearMain() {
	p := r.d.p
	units := filmUnits(r.scenes)
	lines := make([]string, len(units))
	for i, u := range units {
		lines[i] = u.Text
	}
	where := map[int][2]int64{}
	for _, c := range p.MainTrack().Clips {
		i := slices.IndexFunc(r.sources, func(s *filmSource) bool { return s.Media.ID == c.MediaID })
		if i < 0 || c.Kind != "video" || c.Reversed || c.Ramp != nil || c.Speed <= 0 {
			continue
		}
		var words []speech.Word
		for _, w := range r.sources[i].Words {
			if mid := (w.S + w.E) / 2; mid >= c.InUs && mid < c.InUs+sourceSpan(c) {
				words = append(words, w)
			}
		}
		at := func(us int64) int64 {
			return min(c.EndUs(), max(c.StartUs, c.StartUs+int64(float64(us-c.InUs)/c.Speed)))
		}
		put := func(ws []speech.Word, text string) {
			if speech.Size(text) > 0 && at(ws[len(ws)-1].E) > at(ws[0].S) {
				r.lines = append(r.lines, filmLine{at(ws[0].S), at(ws[len(ws)-1].E), text, c.ID})
			}
		}
		rest := func(ws []speech.Word) { // 剧本里没有的话照听到的写
			for a := 0; a < len(ws); {
				b := a + 1
				for b < len(ws) && ws[b].S-ws[b-1].E < 500_000 && !strings.ContainsAny(ws[b-1].T, "。！？!?") {
					b++
				}
				put(ws[a:b], speech.Join(ws[a:b]))
				a = b
			}
		}
		done := 0
		for _, s := range speech.Takes(lines, words) {
			if !s.Usable() || s.From < done {
				continue
			}
			rest(words[done:s.From])
			put(words[s.From:s.To], units[s.Line].Text)
			done = s.To
			v, ok := where[units[s.Line].Scene]
			if !ok {
				v[0] = c.StartUs
			}
			v[1] = c.EndUs()
			where[units[s.Line].Scene] = v
		}
		rest(words[done:])
	}
	for i, s := range r.scenes {
		if v, ok := where[i]; ok && (len(r.parts) == 0 || v[0] >= r.parts[len(r.parts)-1].EndUs) {
			r.parts = append(r.parts, filmScene{v[0], v[1], s.Title, s.Text})
		}
	}
	if len(r.parts) == 0 {
		r.parts = []filmScene{r.whole()}
	}
}

// voices 统一响度，再把原声分到单独的轨道。先调响度：分出去的原声会带着调好的音量。
func (r *filmRun) voices(ctx context.Context) (string, error) {
	p := r.d.p
	var ids, loud []string
	for _, c := range p.MainTrack().Clips {
		m := p.FindMedia(c.MediaID)
		if c.Kind != "video" || m == nil || !m.HasAudio || !clipAudible(p, p.MainTrack(), c) || !r.ask.keepMain && c.Film == "" {
			continue
		}
		ids = append(ids, c.ID)
		if !hasKeys(c, "volume") {
			loud = append(loud, c.ID)
		}
	}
	if len(ids) == 0 {
		return "原声已经分离过，没有重复处理。", nil
	}
	text := ""
	if len(loud) > 0 {
		r.stage(fmt.Sprintf("统一 %d 段原声的响度", len(loud)))
		n, err := r.level(ctx, loud)
		switch {
		case ctx.Err() != nil:
			return "", ctx.Err()
		case err != nil:
			text = "响度没有统一：" + err.Error() + "。"
		case n > 0:
			text = fmt.Sprintf("统一了 %d 段原声的响度。", n)
		}
	}
	if err := r.d.add(mustOp("detach_audio", map[string]any{"clipIds": ids}), fmt.Sprintf("分离 %d 段原声", len(ids))); err != nil {
		return "", err
	}
	return fmt.Sprintf("分离了 %d 段原声。", len(ids)) + text, nil
}

// level 量响度并写入。同一段素材量过就不再量。
func (r *filmRun) level(ctx context.Context, ids []string) (int, error) {
	p := r.d.p
	key := func(c *Clip) string {
		m := p.FindMedia(c.MediaID)
		return fmt.Sprintf("loud|%s|%d|%d", fileKey(m.Path), c.InUs, sourceSpan(c))
	}
	gains := map[string]float64{}
	var todo []string
	for _, id := range ids {
		_, _, c := p.FindClip(id)
		if v, ok := r.e.film.get(key(c)); ok {
			if g := v.(*float64); g != nil {
				gains[id] = *g
			}
		} else {
			todo = append(todo, id)
		}
	}
	if len(todo) > 0 {
		op := mustOp("mix_audio", map[string]any{"action": "normalize", "clipIds": todo, "targetDb": loudnessLUFS})
		a, err := decodeMix(op.Args)
		if err != nil {
			return 0, err
		}
		if op, err = r.e.measureLoudnessIn(ctx, p, op, a); err != nil {
			return 0, err
		}
		if a, err = decodeMix(op.Args); err != nil {
			return 0, err
		}
		for _, id := range todo {
			_, _, c := p.FindClip(id)
			var g *float64
			if v, ok := a.Gains[id]; ok {
				g, gains[id] = &v, v
			}
			r.e.film.put(key(c), g)
		}
	}
	if len(gains) == 0 {
		return 0, nil
	}
	var on []string
	for _, id := range ids {
		if _, ok := gains[id]; ok {
			on = append(on, id)
		}
	}
	return len(on), r.d.add(mustOp("mix_audio", map[string]any{"action": "normalize", "clipIds": on, "targetDb": loudnessLUFS, "gains": gains}), fmt.Sprintf("统一 %d 段原声响度", len(on)))
}

func (r *filmRun) captions(ctx context.Context) (string, error) {
	login := r.login
	why := ""
	if !filmOn(r.ask.set.Bilingual) {
		why = "站长关闭了英文字幕，只加中文。"
	} else if !r.ask.translate {
		why = "没有允许发送台词去翻译，只加中文。"
	}
	if why != "" {
		login = soundSession{} // 空账号不会发出任何翻译请求
	}
	notes, err := r.e.filmCaptions(ctx, r.d, login, r.lines, r.stage)
	if err != nil {
		return "", err
	}
	return why + strings.Join(notes, ""), nil
}

func (r *filmRun) sound(ctx context.Context) (string, error) {
	r.stage("按场次配音乐和音效")
	notes, err := r.e.filmSound(ctx, r.d, r.parts, r.stage)
	if err != nil {
		return "", err
	}
	return strings.Join(notes, ""), nil
}

// grade 逐段测量明暗和颜色。用户自己加的画面和已经调过色的不动。
func (r *filmRun) grade(ctx context.Context) (string, error) {
	p := r.d.p
	arg := filmOpArg{Action: "grade"}
	clips := slices.DeleteFunc(slices.Clone(p.MainTrack().Clips), func(c *Clip) bool {
		return c.Grade != nil || c.Kind != "video" || !r.ask.keepMain && c.Film == ""
	})
	failed := 0
	values := make([]map[string]float64, len(clips))
	if err := roughParallel(ctx, len(clips), func(i int) error {
		c := clips[i]
		m := p.FindMedia(c.MediaID)
		if m == nil {
			return nil
		}
		key := fmt.Sprintf("grade|%s|%d|%d", fileKey(m.Path), c.InUs, c.DurationUs)
		if v, ok := r.e.film.get(key); ok {
			values[i] = v.(map[string]float64)
			return nil
		}
		r.stage(fmt.Sprintf("测量画面明暗和颜色 %d/%d", i+1, len(clips)))
		v, err := r.e.dialogGrade(ctx, p, c, 0.74)
		if err == nil {
			values[i] = v
			r.e.film.put(key, v)
		}
		return nil
	}); err != nil {
		return "", err
	}
	for i, c := range clips {
		if values[i] == nil {
			failed++
			continue
		}
		raw, _ := json.Marshal(values[i])
		g := &Grade{}
		if json.Unmarshal(raw, g) != nil {
			failed++
			continue
		}
		arg.ClipIDs, arg.Grades = append(arg.ClipIDs, c.ID), append(arg.Grades, g)
	}
	if len(arg.ClipIDs) == 0 {
		if failed > 0 {
			return "", errors.New("读不到画面，没有调色。请检查素材文件")
		}
		return "画面都调过色了，没有重复处理。", nil
	}
	if err := r.d.add(mustOp(opFilm, arg), fmt.Sprintf("给 %d 个镜头调色", len(arg.ClipIDs))); err != nil {
		return "", err
	}
	text := fmt.Sprintf("给 %d 个镜头调了明暗和颜色。", len(arg.ClipIDs))
	if failed > 0 {
		text += fmt.Sprintf("%d 个读不到画面，没有调。", failed)
	}
	return text, nil
}

// summary 一句话说清结果。没做成的步骤写在前面看得到的地方。
func (r *filmRun) summary() string {
	var out []string
	if r.ask.hint != "" {
		out = append(out, r.ask.hint)
	}
	for _, s := range r.out.Steps {
		if s.Name == "选片" || s.State != "done" && !strings.HasPrefix(s.Note, "站长关闭") {
			out = append(out, s.Name+"："+s.Note)
		}
	}
	out = append(out, r.d.notes...)
	return strings.Join(out, " ") + " 应用后可以一步撤销。"
}

// ---------- 换一条备选 ----------

// replanFilm 用户在预览卡里换了某句的素材：原地重排这份预览，时间线不动。
func (e *Engine) replanFilm(ctx context.Context, id string, picks map[int]string) (*EditPlan, error) {
	login, err := e.AI.currentDialogLogin()
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	old := e.plans[id]
	if old == nil || old.film == nil {
		e.mu.Unlock()
		return nil, errors.New("这份预览不能换素材，请重新点一次一键成片")
	}
	if old.Status != "pending" {
		e.mu.Unlock()
		return nil, errors.New("这份预览已经处理过了")
	}
	if old.dialogOwner != login.owner() {
		e.mu.Unlock()
		return nil, errors.New("工具箱账号已切换，请重新发送指令")
	}
	if old.filmBusy {
		e.mu.Unlock()
		return nil, errors.New("正在换上一条，请稍等")
	}
	old.filmBusy = true
	ask := *old.film
	rev, pid, created := *old.expectedRev, old.ProjectID, old.CreatedAt
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		old.filmBusy = false
		e.mu.Unlock()
	}()
	p, err := e.GetProject(pid)
	if err != nil {
		return nil, err
	}
	if p.Rev != rev {
		return nil, errors.New("时间线已经改过，请重新点一次一键成片")
	}
	ask.picks = maps.Clone(ask.picks)
	if ask.picks == nil {
		ask.picks = map[int]string{}
	}
	for k, v := range picks {
		if v == "" {
			delete(ask.picks, k)
		} else {
			ask.picks[k] = v
		}
	}
	steps, notice, report, err := e.planFilm(ctx, login, p, ask, func(string) {})
	if err != nil {
		return nil, err
	}
	stale := false
	plan, err := e.submitPlanAt(pid, "对话改片", "一键成片预览", filmTitle(report), steps, true, &rev, func(plan *EditPlan) {
		if e.plans[id] != old || old.Status != "pending" { // 换的时候用户点了应用或放弃
			stale = true
			plan.Status = "discarded"
			return
		}
		plan.ID, plan.CreatedAt = id, created
		plan.Notice, plan.Film, plan.film, plan.dialogOwner = notice, report, &ask, login.owner()
	})
	if stale {
		return nil, errors.New("这份预览已经处理过了")
	}
	return plan, err
}

func filmTitle(r *filmReport) string {
	if r == nil {
		return "一键成片"
	}
	used, missing := 0, 0
	for _, l := range r.Lines {
		if l.Take != "" {
			used++
		} else if !l.Skipped {
			missing++
		}
	}
	text := map[string]string{"script": "按剧本剪好", "speech": "没有剧本，同样的话只留一遍", "order": "没有选片，按导入顺序排", "keep": "保留主轨画面"}[r.Mode]
	if used > 0 {
		text += fmt.Sprintf("，用了 %d 句", used)
	}
	if missing > 0 {
		text += fmt.Sprintf("，缺 %d 句", missing)
	}
	return text
}

func (s *Server) filmSwap(w http.ResponseWriter, r *http.Request) {
	var a struct {
		Picks map[string]string `json:"picks"`
	}
	if !readJSON(w, r, &a) {
		return
	}
	picks := map[int]string{}
	for k, v := range a.Picks {
		n, err := strconv.Atoi(k)
		if err != nil || n < 0 || len(v) > 200 {
			fail(w, 400, errors.New("选择无效，请刷新后再试"))
			return
		}
		picks[n] = v
	}
	if len(picks) == 0 || len(picks) > 200 {
		fail(w, 400, errors.New("请选择要换的那句"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	plan, err := s.E.replanFilm(ctx, r.PathValue("id"), picks)
	reply(w, plan, err)
}
