package cut

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/cutjob"
)

// A model may rank a bounded list of locally playable candidates. It never
// receives a path, filename, lyric, subtitle, real ID, waveform or project
// history. Responses are advisory; they cannot introduce operations, assets,
// times, text or permission to export.
type studioCandidate struct {
	code, kind, id, tag string
	duration            int64
}

var studioWantsAI = regexp.MustCompile(`(?i)\bai\b|ai帮|ai来|让ai|请ai|让模型|模型选|智能选|智能挑|智能配乐|智能匹配`)
var studioVote = regexp.MustCompile(`(?i)\b[ms][0-9]+\b`)

var studioVoteHedge = regexp.MustCompile(`(?:不(?:推荐|建议|选|要|使用)|无法|没有合适|不确定|请提供|不符合|不适合|不能确定|二选一|忽略编号|放弃|(?i:\b(?:not|no|cannot|none|avoid)\b))`)

func studioTag(c dialogSource) string {
	// Return only strings from the fixed vocabulary, never arbitrary user tags.
	if matched := studioSoundTag.FindString(c.terms + " " + c.name); matched != "" {
		return matched
	}
	return "未分类"
}

func (e *Engine) studioPool(ctx context.Context, q studioSound, mood string) []studioCandidate {
	disks := dialogFixedDisks()
	var sources []dialogSource
	seen := map[string]bool{}
	take := func(query string, n int) {
		for _, src := range e.dialogLibrary(ctx, disks, q.kind, query, "", n, true) {
			if seen[src.id] {
				continue
			}
			seen[src.id] = true
			sources = append(sources, src)
		}
	}
	if q.query == "" && q.kind == "music" {
		take(mood, 4)
		for _, v := range []string{"紧张", "悬疑", "温馨", "悲伤", "氛围", "轻快"} {
			if v != mood {
				take(v, 1)
			}
		}
	}
	if q.query == "" && q.kind == "sfx" {
		// A large library is usually sorted by folder. Avoid sending
		// six near-identical effects from its first directory.
		for _, v := range []string{"转场", "脚步", "撞击", "提示", "开门", "风声"} {
			if ctx.Err() != nil {
				return nil
			}
			take(v, 1)
		}
	}
	take(q.query, 12)
	var candidates []studioCandidate
	prefix := "M"
	if q.kind == "sfx" {
		prefix = "S"
	}
	// Start with one sample per tag, then fill any remaining slots.
	distinct := map[string]bool{}
	var deferred []dialogSource
	add := func(src dialogSource) {
		if len(candidates) >= 6 || ctx.Err() != nil {
			return
		}
		if !e.dialogDecodable(ctx, src.path) {
			return
		}
		m, err := e.probe(ctx, src.path)
		if err != nil || m.Kind != "audio" || m.DurationUs < dialogMinSpan {
			return
		}
		tag := studioTag(src)
		distinct[tag] = true
		candidates = append(candidates, studioCandidate{fmt.Sprintf("%s%d", prefix, len(candidates)+1), q.kind, src.id, tag, m.DurationUs})
	}
	for _, src := range sources {
		if distinct[studioTag(src)] {
			deferred = append(deferred, src)
			continue
		}
		add(src)
	}
	for _, src := range deferred {
		add(src)
	}
	return candidates
}

func studioQuestionForSound(pool []studioCandidate, mood string, span int64, shots int) cutjob.DialogTurn {
	var text strings.Builder
	fmt.Fprintf(&text, "剪辑听感咨询。片长 %.1f 秒，画面 %d 段，氛围提示为%s。以下是已筛选的匿名选项，M 是背景音乐候选，S 是短音效候选。哪一组更合适？", float64(span)/float64(Second), shots, mood)
	for _, v := range pool {
		fmt.Fprintf(&text, " %s（%s，%.1f秒）", v.code, v.tag, float64(v.duration)/float64(Second))
	}
	text.WriteString("。请按标签和时长推荐，首行只写每类一个编号，用加号连接。下一行简述理由，不重复或对比编号。没有合适的选项请直接回答「没有合适的」。无需修改时间线，不要返回编辑动作。")
	return cutjob.DialogTurn{EditVersion: cutjob.DialogV2, Instruction: text.String(), Clips: []cutjob.Clip{{Kind: "video", ID: "shot1", MediaID: "media1", Duration: span}}, Main: []string{"shot1"}}
}

func studioVotes(pool []studioCandidate, reply string) map[string]string {
	// Never treat a refusal, an alternative or a comparison as a decision.
	if strings.ContainsAny(reply, "？?") || studioVoteHedge.MatchString(reply) {
		return nil
	}
	votes := map[string]string{}
	for _, code := range studioVote.FindAllString(strings.ToUpper(reply), -1) {
		i := slices.IndexFunc(pool, func(c studioCandidate) bool { return c.code == code })
		if i < 0 {
			return nil
		}
		c := pool[i]
		if votes[c.kind] != "" && votes[c.kind] != c.id {
			return nil
		}
		votes[c.kind] = c.id
	}
	for _, c := range pool {
		if votes[c.kind] == "" {
			return nil
		}
	}
	return votes
}

// A clear, complete first line may be followed by a caveat that the model
// cannot judge the mood from tags alone. Keep the suggested IDs for audition
// only. A refusal, missing, competing or unknown ID still invalidates the vote.
var studioVoteLead = regexp.MustCompile(`(?i)^\s*[*_]*[ms][0-9]+(?:[\s+＋、,，/和与]+[ms][0-9]+)*[*_]*\s*[：:。；;\n]`)
var studioVoteCaveat = regexp.MustCompile(`(?:无法|不能)(?:准确|完全|直接)?(?:判断|确定|确认|保证|评估)(?:其|它|音乐|配乐|音效|风格|节奏|氛围|效果|实际|具体|与画面|的)?(?:是否|能否|完全|一定|实际|具体)`)

type studioRanking struct {
	picks  map[string]string
	notice string
	review bool
}

func studioRecommendation(pool []studioCandidate, reply string) (map[string]string, bool) {
	if votes := studioVotes(pool, reply); votes != nil {
		return votes, false
	}
	lead := studioVoteLead.FindString(reply)
	if lead == "" || studioVotes(pool, lead) == nil || !studioVoteCaveat.MatchString(reply) {
		return nil, false
	}
	// Check the entire response, including the explanation. Strip just
	// epistemic caveats: explicit negatives and other IDs are never ignored.
	votes := studioVotes(pool, studioVoteCaveat.ReplaceAllString(reply, ""))
	return votes, votes != nil
}

func (e *Engine) studioRank(ctx context.Context, login soundSession, requests []studioSound, shots int, spans []dialogSpan, p *Project, stage func(string)) (studioRanking, error) {
	mood := studioMood(p, spans)
	var span int64
	for _, r := range spans {
		span += r.end - r.start
	}
	stage("正在本机筛选可播放的候选声音")
	bounded, cancel := context.WithTimeout(ctx, 16*time.Second)
	defer cancel()
	var pool []studioCandidate
	for _, q := range requests {
		picks := e.studioPool(bounded, q, mood)
		if len(picks) == 0 {
			return studioRanking{}, fmt.Errorf("本机库里没有符合要求的%s，请检查目录、关键词和文件格式", dialogKind(q.kind))
		}
		pool = append(pool, picks...)
	}
	if len(pool) == len(requests) {
		single := map[string]string{}
		for _, v := range pool {
			single[v.kind] = v.id
		}
		return studioRanking{picks: single, notice: "每类只有一条可用素材，已在本机匹配，未请求模型。"}, nil
	}
	turn := studioQuestionForSound(pool, mood, span, shots)
	if !turn.Valid() {
		return studioRanking{}, errors.New("选区时长不符合要求，未请求模型")
	}
	stage("正在请模型按剪辑节奏和匿名标签选配声音")
	var response cutjob.DialogResult
	err := e.AI.dialogRequest(ctx, login, &turn, &response)
	if err != nil {
		return studioRanking{}, err
	}
	if len(response.Actions) > 0 || response.Reply == "" {
		return studioRanking{}, errors.New("未收到模型的候选建议")
	}
	votes, review := studioRecommendation(pool, response.Reply)
	if len(votes) != len(requests) {
		return studioRanking{}, errors.New("模型推荐的编号不明确")
	}
	var picked []string
	for _, v := range pool {
		if votes[v.kind] == v.id {
			picked = append(picked, v.code+" · "+v.tag)
		}
	}
	notice := "模型建议 " + strings.Join(picked, "、") + "，由本机定位和校验。"
	if review {
		notice += "模型仅参考标签和时长，未确认听感，请试听后手动确认。"
	}
	return studioRanking{picks: votes, notice: notice, review: review}, nil
}
