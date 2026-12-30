package cut

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"

	"huahua-toolbox/core-engine/internal/cutjob"
)

var (
	studioLibrary      = regexp.MustCompile(`(?:本地|本机|个人|我的|已绑定的?)?(?:音乐音效|音效音乐|音乐和音效|音效和音乐|音乐|音效|音频|素材|配乐)库`)
	studioAddSound     = regexp.MustCompile(`增加|添加|加上|选曲|选音乐|选配乐|插入|放入|铺上|铺满|添加到|加到|选用|挑选|选择|选一|选个|上点|加|配上|配点|搭配|自动配乐|智能配乐|匹配|安排|配个|调用|配音效|来一|放一|来点|选取|选首|挑一|选[0-9]+`)
	studioSoundWords   = regexp.MustCompile(`(?:从|用|调用|取自|模型|来|帮忙|帮|我|选曲|本地库|本机库|本地|本机|个人|已绑定|我的|里|中|面|的|给|到|在|视频|影片|画面|片段|素材|镜头|片子|这段|这个|时间线|选择|选用|挑选|选取|匹配|适合|适当|合适|一些|一个|一点|点|智能|自动|随机|根据|按照?|和|跟|及|与|再|直接|一起|也|添加到|添加|插入|加上|加个|加入|加|上|放入|放|铺满|铺上|铺|配上|搭配|安排|增加|来|选|挑|配|个|一下|进去|进|全程|帮我|背景|原片|同时|情绪|节奏|情节|场景|内容|剧情|ai)+`)
	studioSoundCount   = regexp.MustCompile(`([0-9]+|一|两|二|三|四|五|六|七|八|九|十)(?:首|条|段|个|份)`)
	studioNoSound      = regexp.MustCompile(`不要|不用|别|关闭|取消|去掉|删除|移除|替换|更换|不加|不需|不使用|静音|音量|响度|淡入|淡出|调低|调高|换掉|不能|不想|暂停|停止|试听|播放|介绍|推荐|不放|不配|无法`)
	studioMusic        = regexp.MustCompile(`背景音乐|背景乐|bgm|配乐|音乐|伴奏|歌曲`)
	studioFX           = regexp.MustCompile(`特效音|音效|效果音|sfx`)
	studioSoundTag     = regexp.MustCompile(`悬疑|紧张|温馨|悲伤|伤感|轻松|欢快|轻快|搞笑|古风|战斗|恐怖|浪漫|热血|科幻|史诗|欢快|舒缓|氛围|激昂|开心|治愈|钢琴|危险|神秘|卡点|惊讶|转场|鼓点|提示|爆炸|惊吓|笑声|敲门|开门|关门|脚步|刀剑|打斗|心跳|雨声|风声|铃声|雷声|掌声|撞击|呼吸|鸟鸣|闪现|玻璃破碎|水声|汽车|键盘|金属|碎裂|布料|木门`)
	studioHere         = regexp.MustCompile(`(?:从|在|到)?(?:这个位置|当前位置|播放头(?:这里|处|所在位置)?|光标位置|此处|这里)(?:开始|是|起)?`)
	studioLibraryCheck = regexp.MustCompile(`^(?:检查|识别|查看|刷新|重新扫描|扫描|检测|看看|列出|看一下)(?:一下|我的|个人|本地|本机|已绑定的?)*(?:音乐|音效|音频|音乐音效|配乐)库(?:里有多少|数量|状态|素材)?$`)
)

func (s *studioCommand) sound(part string) bool {
	if studioLibraryCheck.MatchString(part) {
		s.edit("library", "", "检查本地库", nil)
		return true
	}
	// An isolated noun isn't an edit request. It can complete an explicit
	// first clause, as in “添加背景音乐、音效”.
	continuation := len(s.audio) > 0 && (part == "音效" || part == "背景音乐")
	if studioNoSound.MatchString(part) || (!studioAddSound.MatchString(part) && !(strings.HasPrefix(part, "配") && part != "配乐") && !continuation) {
		return false
	}
	request := studioLibrary.ReplaceAllString(part, "")
	if studioHere.MatchString(request) {
		request = studioHere.ReplaceAllString(request, "")
		s.fromPlayhead = true
	}
	music, fx := studioMusic.MatchString(request), studioFX.MatchString(request)
	if !music && !fx && studioLibrary.MatchString(part) {
		music, fx = studioMusic.MatchString(part), studioFX.MatchString(part)
	}
	if !music && !fx {
		return false
	}
	n := 0
	if v := studioSoundCount.FindStringSubmatch(request); v != nil {
		n, _ = strconv.Atoi(v[1])
		if n == 0 {
			n = map[string]int{"一": 1, "两": 2, "二": 2, "三": 3, "四": 4, "五": 5, "六": 6, "七": 7, "八": 8, "九": 9, "十": 10}[v[1]]
		}
		if n < 1 || n > 20 {
			return s.invalid("音频条数", 1, 20)
		}
	}
	left := studioSoundCount.ReplaceAllString(request, "")
	left = studioMusic.ReplaceAllString(studioFX.ReplaceAllString(left, ""), "")
	var mood, hint string
	for _, tag := range studioSoundTag.FindAllString(left, -1) {
		if fx && (!music || len(autoSFXTags(tag)) > 0 || tag == "惊讶" || tag == "鼓点" || tag == "爆炸" || tag == "提示") {
			hint = tag
		} else {
			mood = tag
		}
	}
	left = studioSoundWords.ReplaceAllString(studioSoundTag.ReplaceAllString(left, ""), "")
	if left != "" {
		return false
	}
	appendSound := func(kind, query string, count int) {
		for _, it := range s.audio {
			if it.kind == kind {
				s.problem = "同类声音请合在一条要求里，例如「添加 3 条转场音效」。"
				return
			}
		}
		s.audio = append(s.audio, studioSound{kind, query, count})
	}
	if music {
		k := n
		if fx && strings.Contains(request, "条") {
			k = 0
		}
		appendSound("music", mood, k)
	}
	if fx {
		if music && strings.Contains(request, "首") {
			n = 0
		}
		appendSound("sfx", hint, n)
	}
	return true
}

func studioMood(p *Project, ranges []dialogSpan) string {
	var shots, speech []*Clip
	for _, tr := range p.Tracks {
		if tr.Hidden {
			continue
		}
		for _, c := range tr.Clips {
			for _, r := range ranges {
				if c.StartUs >= r.end || c.EndUs() <= r.start {
					continue
				}
				if tr.Main {
					shots = append(shots, c)
				}
				if tr.Kind == TrackText {
					speech = append(speech, c)
				}
				break
			}
		}
	}
	mood := scoreMood(shots, speech, nil, ranges[0].start, ranges[len(ranges)-1].end)
	if mood == "氛围" && len(shots) >= 4 {
		var dur int64
		for _, c := range shots {
			dur += c.DurationUs
		}
		if dur < int64(len(shots))*2*Second {
			mood = "紧张"
		}
	}
	return mood
}

func studioAudioSpans(p *Project, ids []string) []dialogSpan {
	var spans []dialogSpan
	for _, id := range ids {
		_, _, c := p.FindClip(id)
		if c != nil {
			spans = append(spans, dialogSpan{c.StartUs, c.EndUs()})
		}
	}
	return mergeDialogSpans(spans)
}

func (e *Engine) studioAudio(ctx context.Context, login soundSession, p *Project, d *dialogDraft, t cutjob.DialogTurn, s *studioCommand, stage func(string)) (*dialogAudioPlan, error) {
	if e.Music == nil {
		return nil, errors.New("本地库尚未就绪，请打开音乐音效面板检查绑定")
	}
	if !e.FFmpeg.Available {
		return nil, errors.New("请检查花花剪辑自带的音频解码组件")
	}
	ids, err := s.targets(d, t, "picture")
	if err != nil {
		return nil, err
	}
	spans := studioAudioSpans(d.p, ids)
	var at int64
	if s.fromPlayhead {
		at = t.PlayheadUs
		if at < 0 || at >= d.p.DurationUs() {
			return nil, errors.New("请将播放头移到要配乐的画面内再添加声音")
		}
		kept := spans[:0]
		for _, r := range spans {
			r.start = max(at, r.start)
			if r.end > r.start {
				kept = append(kept, r)
			}
		}
		spans = kept
		if len(spans) == 0 {
			return nil, errors.New("播放头已超过所选画面，请先移到选区内再添加声音")
		}
		d.notes = append(d.notes, fmt.Sprintf("从播放头 %s 起，只在所选画面范围内安排声音。", secs(at)))
	}
	if len(spans) == 0 {
		return nil, errDialogAudioInvalid
	}
	if len(spans) > 20 {
		return nil, errors.New("选区有超过 20 处不相连的画面，请分批配乐")
	}
	a := &dialogAudioPlan{prefix: len(d.steps)}
	e.Music.loadPersonal()
	var preferred map[string]string
	if !s.filmPreset && studioWantsAI.MatchString(t.Instruction) {
		for _, q := range s.audio {
			for _, tr := range d.p.Tracks {
				if tr.Locked && tr.AudioRole == q.kind {
					return nil, fmt.Errorf("请先解锁%s轨", dialogKind(q.kind))
				}
			}
			if q.kind == "music" {
				for _, r := range spans {
					if existingMusic(d.p, r.start, r.end) {
						return nil, errAudioConflict
					}
				}
			}
		}
		ranking, err := e.studioRank(ctx, login, s.audio, len(ids), spans, d.p, stage)
		preferred = ranking.picks
		why := ranking.notice
		s.manualOnly = s.manualOnly || ranking.review
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			// A revoked account must never receive a fallback plan. A
			// rate-limited model can still be handled locally, with approval.
			if accessErr := e.checkDialogAccess(ctx, login); accessErr != nil {
				return nil, accessErr
			}
			s.manualOnly = true
			failure := "模型没有完成选配"
			if errors.Is(err, errDialogCutOff) {
				failure = "模型流式输出中断"
			} else if errors.Is(err, errDialogQuota) {
				failure = "模型暂时限流或额度不足"
			}
			why = failure + "，以下是本机备选。请先试听并手动确认。"
		}
		d.notes = append(d.notes, why)
	}
	for _, q := range s.audio {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		for _, tr := range d.p.Tracks {
			if tr.Kind == TrackAudio && tr.AudioRole == q.kind && tr.Locked {
				return nil, fmt.Errorf("请先解锁%s轨", dialogKind(q.kind))
			}
		}
		count := max(1, q.count)
		auto := ""
		if q.kind == "music" {
			for _, r := range spans {
				if existingMusic(d.p, r.start, r.end) {
					return nil, errAudioConflict
				}
			}
			if q.count > 0 && q.count < len(spans) {
				return nil, errors.New("所选画面不连续，请增加配乐数量或改选连续片段")
			}
			count = max(count, len(spans))
			if q.query == "" && preferred[q.kind] == "" {
				auto = studioMood(d.p, spans)
			}
		}
		query := firstNonEmpty(q.query, auto)
		stage(fmt.Sprintf("正在本机从素材库匹配%s%s，并检查可播放性", query, dialogKind(q.kind)))
		opts := studioMatchOptions{preferred: preferred[q.kind], fillMusic: true, reuseMusic: q.count == 0}
		items, why, err := e.matchStudioAudio(ctx, d.p, q.kind, count, query, at, 0, ids, true, opts)
		if err != nil && ctx.Err() == nil && auto != "" {
			items, why, err = e.matchStudioAudio(ctx, d.p, q.kind, count, "", at, 0, ids, true, opts)
			if err == nil {
				why += "（库中无对应情绪标签，按可用素材选择）"
			}
		} else if err == nil && query != "" {
			why += " · " + query
		}
		if err != nil {
			if ctx.Err() == nil {
				if hint := e.Music.studioLocationHint(); hint != "" {
					return nil, errors.New(hint)
				}
			}
			return nil, err
		}
		d.notes = append(d.notes, why+"。")
		for _, it := range items {
			if it.LibraryID == "" {
				return nil, errAudioUnavailable
			}
			length := it.DurationUs
			if q.kind == "music" {
				m, err := e.stageDialogAudio(ctx, &Project{ID: "preview"}, it, q.kind)
				if err != nil || m.DurationUs < dialogMinSpan {
					return nil, errAudioUnavailable
				}
				length = min(length, m.DurationUs)
				if length < it.DurationUs {
					if (it.DurationUs-1)/length >= 64 {
						return nil, errors.New("所选音乐过短，请选择较长的音乐或缩短选区")
					}
					d.notes = append(d.notes, "短曲在选区内循环至画面结束。")
				}
			}
			for remain := it.DurationUs; remain > 0; {
				next := it
				next.AtUs += it.DurationUs - remain
				next.DurationUs = min(remain, length)
				a.items = append(a.items, next)
				a.roles = append(a.roles, q.kind)
				remain -= next.DurationUs
			}
		}
	}
	if len(a.items) == 0 || a.prefix+len(a.items) > 512 {
		return nil, errDialogAudioInvalid
	}
	stage("正在核对音频时长与文件内容")
	scratch, err := e.audioScratch()
	if err != nil {
		return nil, errAudioUnavailable
	}
	defer os.RemoveAll(scratch)
	preview := &EditPlan{hurry: newHurry(), ID: newID("preview"), ProjectID: p.ID, Steps: d.steps, audio: a}
	work, ops, _, err := e.prepareDialogAudio(ctx, p, preview, scratch, false)
	if err != nil {
		return nil, err
	}
	a.preview = work
	seen := map[string]bool{}
	for i, item := range a.items {
		label := fmt.Sprintf("%s · %s · %s · %.1f 秒", dialogKind(a.roles[i]), item.Name, secs(item.AtUs), float64(a.durations[i])/float64(Second))
		step := &PlanStep{Label: label, Group: "音频", Op: ops[a.prefix+i]}
		if !seen[item.LibraryID] {
			step.PreviewSound = dialogKind(a.roles[i]) + " · " + item.Name
			seen[item.LibraryID] = true
		}
		d.steps = append(d.steps, step)
	}
	return a, nil
}
