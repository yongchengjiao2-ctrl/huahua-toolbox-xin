package cut

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"huahua-toolbox/core-engine/internal/editing"
)

// 预览用的文件：播放器直接读原片读不动、读不了时，在后台做一份 720p、关键帧很密的小文件；
// 分离出来的原声只要声音，单独抽成小文件，不用为了听声音再读一遍视频。
// 只给预览用，导出始终读原片。都放在草稿的 cache 目录里，「清理缓存」会一起清掉。

const (
	playWhole  = 5 * 60 * Second      // 素材不长于这么多就整份做，剪辑时怎么拖都盖得住
	pieceHead  = 600 * Second / 1000  // 先做的一小段：前面多留的，够提前起播
	pieceTail  = 1200 * Second / 1000 // 后面多留的，够垫在转场底下
	pieceNear  = 4 * Second           // 这么近的先单独做，不等整份
	pieceFull  = 60 * Second          // 素材不超过这么长，才考虑一口气做整份小的
	soundWhole = 30 * 60 * Second     // 抽声音快得多
	playMargin = 5 * Second           // 只做用到的一段时，两头多做一点
	playRetry  = 3 * time.Second      // 找不到文件的，隔这么久再看一眼
	playLook   = 3 * time.Second      // 等离播放头近的素材看完格式，最多这么久
	playKeyGap = 2.5                  // 关键帧隔得比这久（秒）的，原片直接播会一顿一顿
)

// PlayFile 一份预览文件：第 0 秒是素材的 FromUs。
type PlayFile struct {
	Status   string  `json:"status"` // ready | working | failed
	Progress float64 `json:"progress"`
	File     string  `json:"file,omitempty"`
	FromUs   int64   `json:"fromUs"`
	ToUs     int64   `json:"toUs"`
}

// PlayMedia 一份素材播放时该读什么。没有 Picture 就直接读原片。
type PlayMedia struct {
	// Why：为什么不直接读原片 network | big | codec | rate | keys | slow | broken | all
	Why string `json:"why,omitempty"`
	// Bad：原片读不到 missing 文件不在 | offline 网络盘连不上 | damaged 打不开
	Bad     string     `json:"bad,omitempty"`
	Codec   string     `json:"codec,omitempty"`
	Picture []PlayFile `json:"picture,omitempty"`
	Sound   []PlayFile `json:"sound,omitempty"`
}

type playProbe struct {
	done                   bool
	at                     time.Time
	bad, codec, pix, wrap  string
	w, h                   int
	fps, bitRate           float64
	audioCodec             string
	audioStart             float64 // 声音比文件晚开始几秒
	keyGap                 float64 // 两个关键帧最长隔几秒
	hasVideo, hasAudio, ok bool
}

// work 解这一段要花的力气：换算成多少秒 1080P 24 帧。要先从前一个关键帧解过来。
func (p *playProbe) work(r playRange) float64 {
	return (float64(r.to-r.from)/1e6 + min(float64(r.from)/1e6, p.keyGap*0.4)) * float64(p.w*p.h) * max(24, p.fps) / (1920 * 1080 * 24)
}

// playAtOnce 要不要一口气做整份小的。sum：一段段做一共要花的力气；used：这些片段一共播几秒；full：整份的力气。
// 一段段做也跟得上播放的（普通 1080P）不做整份：整份要占好几秒，会堵住别的素材马上要用的。
func playAtOnce(sum, used, full float64, cpus int) bool {
	keeps := sum*0.4/float64(cpus) < 0.8*used
	return !keeps && sum > 0.8*full
}

// playPace 这台电脑做小段有多快：按刚做完的几段估，做得慢就少接来不及的。
type playPace struct{ perWork float64 }

func (p *playPace) need(work float64) int64 {
	per := p.perWork
	if per == 0 {
		per = 0.4 / float64(runtime.NumCPU())
	}
	return int64(work * per * float64(Second))
}

func (p *playPace) saw(work float64, took time.Duration) {
	if work <= 0 {
		return
	}
	per := took.Seconds() / work
	if p.perWork > 0 {
		per = (per + p.perWork) / 2
	}
	p.perWork = per
}

type playJob struct {
	PlayFile
	project, path string
	media         Media
	sound         bool
	copySound     bool
	piece         bool // 只做一个片段用到的那一小段，先顶上
	work          float64
	ctx           context.Context
	rank          int64 // 离播放头多远，近的先做
	started       bool
	waiting       bool // 没做成，过一会儿再试
}

type playWait struct {
	rank  int64
	until time.Time // 最多等到这时
}

type playJobs struct {
	mu     sync.Mutex
	probes map[string]*playProbe // 素材内容 → 看到的格式
	jobs   map[string]*playJob   // 输出文件 → 进度
	broken map[string]bool       // 播放器说放不了的
	slow   map[string]bool       // 播放器说读不动的
	stop   map[string]context.CancelFunc
	ctx    map[string]context.Context
	at     map[string]int64    // 草稿 → 播放头最近在哪
	tries  map[string]int      // 输出文件 → 没做成过几次
	unseen map[string]playWait // 草稿 → 还没看过格式的素材里，离播放头最近的有多远
	active [3]bool             // 小段画面、声音、整份画面，各一次只做一个，不和播放抢
	pace   playPace
	busy   int // 还在做的有几个
	// playing：界面正在播放，编码要让出 CPU
	playing, agent atomic.Bool
	// quiet：播放时会被暂停的后台进程。引擎退出时要一起结束，被暂停的自己不会退
	quiet   sync.Map
	leaving atomic.Bool // 正在退出，不再起新的
}

func playKey(m *Media, sound bool) string {
	kind := "play1"
	if sound {
		kind = "sound1"
	}
	return cacheKey(m.cacheID(), m.Stamp, kind)
}

// pieceKey 先顶上的小段。和整份分开放，不会被当成做好的整份。
func pieceKey(m *Media) string { return cacheKey(m.cacheID(), m.Stamp, "piece1") }

func (e *Engine) playDir(projectID string) string {
	return filepath.Join(e.cacheDir(projectID), "play")
}

// StopPlayJobs 停掉后台正在做的预览文件；keep 是要留着的草稿，空 = 全部停。全部停时等 FFmpeg 退出（最多几秒）。
func (e *Engine) StopPlayJobs(keep string) {
	e.play.mu.Lock()
	for id, stop := range e.play.stop {
		if id != keep || keep == "" {
			stop()
			delete(e.play.stop, id)
			delete(e.play.ctx, id)
		}
	}
	for path, j := range e.play.jobs {
		if j.project != keep || keep == "" {
			delete(e.play.jobs, path)
			delete(e.play.tries, path)
		}
	}
	e.play.mu.Unlock()
	for t := time.Now(); keep == "" && time.Since(t) < 4*time.Second; time.Sleep(20 * time.Millisecond) { // 网络盘断开时可能一直不返回，不能陪着等
		e.play.mu.Lock()
		n := e.play.busy
		e.play.mu.Unlock()
		if n == 0 {
			return
		}
	}
}

func (e *Engine) playReadyLocked() {
	if e.play.jobs == nil {
		e.play.jobs, e.play.probes, e.play.broken = map[string]*playJob{}, map[string]*playProbe{}, map[string]bool{}
		e.play.slow, e.play.unseen, e.play.at = map[string]bool{}, map[string]playWait{}, map[string]int64{}
		e.play.tries = map[string]int{}
		e.play.stop, e.play.ctx = map[string]context.CancelFunc{}, map[string]context.Context{}
	}
}

// PlayMedia 草稿里用到的每份素材该怎么播。没准备好的马上开始在后台准备，好了发 play 事件。
func (e *Engine) PlayMedia(projectID string, atUs int64, broken, slow []string) (map[string]*PlayMedia, error) {
	p, err := e.GetProject(projectID)
	if err != nil {
		return nil, err
	}
	mode := e.GetSettings().PreviewFiles
	out := map[string]*PlayMedia{}
	picture, sound := map[string][]playRange{}, map[string][]playRange{}
	pieces := map[string][]playPiece{}
	rank := map[string]int64{} // 每份素材离播放头多远：马上要播到的最先，播过的排后面
	var order []*Media
	for _, l := range leaves(p) {
		c, m := l.clip, p.FindMedia(l.clip.MediaID)
		if m == nil || m.Kind == "image" {
			continue
		}
		if out[m.ID] == nil {
			out[m.ID] = &PlayMedia{}
			order = append(order, m)
		}
		d := l.a - atUs
		if l.b <= atUs {
			d = atUs - l.b + 3600*Second
		}
		if old, ok := rank[m.ID]; !ok || d < old {
			rank[m.ID] = d
		}
		s := playRange{max(0, c.InUs), min(m.DurationUs, c.InUs+sourceSpan(c))}
		if s.to <= s.from {
			continue
		}
		if c.Kind == "audio" {
			sound[m.ID] = append(sound[m.ID], s)
		} else {
			picture[m.ID] = append(picture[m.ID], s)
			pieces[m.ID] = append(pieces[m.ID], playPiece{s, d})
		}
	}
	e.play.mu.Lock()
	defer e.play.mu.Unlock()
	e.playReadyLocked()
	for _, id := range broken {
		if m := p.FindMedia(id); m != nil {
			key := playKey(m, false)
			if pr := e.play.probes[key]; !e.play.broken[key] && (pr == nil || pr.bad == "") {
				e.play.broken[key] = true
				delete(e.play.probes, key) // 也可能是文件刚被挪走、网络盘断了：先重新看一眼，再决定要不要做预览文件
			}
		}
	}
	for _, id := range slow {
		if m := p.FindMedia(id); m != nil {
			e.play.slow[playKey(m, false)] = true
		}
	}
	ctx := e.play.ctx[projectID]
	if ctx == nil {
		ctx, e.play.stop[projectID] = context.WithCancel(context.Background())
		e.play.ctx[projectID] = ctx
	}
	e.play.at[projectID] = atUs
	dir := e.playDir(projectID)
	var probes []func()
	var have []string
	if ents, err := os.ReadDir(dir); err == nil {
		for _, x := range ents {
			have = append(have, x.Name())
		}
	}
	unseen := int64(math.MaxInt64)
	slices.SortStableFunc(order, func(a, b *Media) int { return cmp.Compare(rank[a.ID], rank[b.ID]) }) // 马上要播的先看格式
	for _, m := range order {
		v, key := out[m.ID], playKey(m, false)
		pr := e.play.probes[key]
		if pr == nil || pr.done && !pr.ok && time.Since(pr.at) > playRetry {
			if pr == nil {
				pr = &playProbe{}
				e.play.probes[key] = pr
			}
			pr.done = false
			e.play.busy++
			probes = append(probes, func() { e.probePlay(ctx, projectID, *m, pr) })
		}
		if pr.at.IsZero() { // 还没看过格式，看完会再通知界面来问
			unseen = min(unseen, rank[m.ID])
			continue
		}
		v.Bad, v.Codec = pr.bad, pr.codec
		if m.Kind == "video" {
			made := slices.ContainsFunc(have, func(n string) bool {
				return (strings.HasPrefix(n, key+"_") || strings.HasPrefix(n, pieceKey(m)+"_")) && strings.HasSuffix(n, ".mp4")
			}) // 以前播起来卡、已经做好的：重新打开软件后接着用
			v.Why = playWhy(m, pr, e.play.broken[key], e.play.slow[key] || made, mode)
		} else if networkPath(m.Path) && mode != "off" {
			v.Why = "network"
		}
		if v.Why != "" && len(picture[m.ID]) > 0 {
			v.Picture = e.playFilesLocked(ctx, projectID, dir, have, m, picture[m.ID], false, pr.ok, false)
			if pr.ok {
				v.Picture = append(v.Picture, e.playPiecesLocked(ctx, projectID, dir, have, m, pieces[m.ID], v.Picture, pr)...)
			}
		}
		if len(sound[m.ID]) > 0 && mode != "off" && (m.Kind == "video" || v.Why != "") {
			v.Sound = e.playFilesLocked(ctx, projectID, dir, have, m, sound[m.ID], true, pr.ok, pr.audioCodec == "aac" && math.Abs(pr.audioStart) < 0.002 && strings.Contains(pr.wrap, "mp4"))
		}
	}
	if len(probes) > 0 { // 一次只看 3 个：刚导入几十个素材时一起看，会把电脑占满
		next := make(chan func(), len(probes))
		for _, f := range probes {
			next <- f
		}
		close(next)
		for range 3 {
			go func() {
				for f := range next {
					f()
				}
			}()
		}
	}
	for _, j := range e.play.jobs {
		if d, ok := rank[j.media.ID]; ok && j.project == projectID && !j.piece {
			j.rank = d
		}
	}
	if w, ok := e.play.unseen[projectID]; unseen == math.MaxInt64 {
		delete(e.play.unseen, projectID)
	} else {
		if !ok {
			w.until = time.Now().Add(playLook)
			time.AfterFunc(playLook, func() {
				e.play.mu.Lock()
				defer e.play.mu.Unlock()
				e.pumpPlayLocked()
			})
		}
		w.rank = unseen
		e.play.unseen[projectID] = w
	}
	e.pumpPlayLocked()
	return out, nil
}

// pumpPlayLocked 空着就挑离播放头最近的一份开始做。
func (e *Engine) pumpPlayLocked() {
	for lane := range e.play.active {
		if e.play.active[lane] || lane == lanePiece && e.play.agent.Load() { // 外接工具在剪：不起小段，剪完再补
			continue
		}
		if lane == laneWhole && e.play.active[lanePiece] {
			continue
		}
		var next *playJob
		for _, j := range e.play.jobs {
			if j.lane() == lane && !j.started && j.ctx.Err() == nil && !e.nearerUnseenLocked(j) && (next == nil || j.rank < next.rank) {
				next = j
			}
		}
		if lane == laneWhole && next != nil && e.piecesLeftLocked() {
			continue // 先把马上要用的小段做完
		}
		if next != nil {
			next.started = true
			e.play.active[lane] = true
			e.play.busy++
			go e.makePlayFile(next.ctx, next, lane)
		}
	}
}

// playPiece 一个片段用到的素材范围，和它离播放头多远。
type playPiece struct {
	playRange
	rank int64
}

const (
	lanePiece = iota
	laneSound
	laneWhole
)

func (j *playJob) lane() int {
	switch {
	case j.sound:
		return laneSound
	case j.piece:
		return lanePiece
	}
	return laneWhole
}

// piecesLeftLocked 还有没做完的小段。
func (e *Engine) piecesLeftLocked() bool {
	if e.play.agent.Load() {
		return false
	}
	for _, j := range e.play.jobs {
		if j.piece && j.Status == "working" && !j.waiting && j.ctx.Err() == nil {
			return true
		}
	}
	return false
}

// playPiecesLocked 整份要做好几秒到几分钟，等不及：先按片段一小段一小段做，做好一段用一段；整份好了小段就不要了。
func (e *Engine) playPiecesLocked(ctx context.Context, projectID, dir string, have []string, m *Media, need []playPiece, whole []PlayFile, pr *playProbe) (out []PlayFile) {
	const ext = ".mp4"
	prefix := pieceKey(m) + "_"
	full := playRange{0, m.DurationUs}
	covered := func(list []PlayFile, r playRange) bool {
		return slices.ContainsFunc(list, func(f PlayFile) bool { return f.Status == "ready" && f.FromUs <= r.from+1000 && f.ToUs >= r.to-1000 })
	}
	for _, name := range have {
		if a, b, ok := playSpan(name, prefix, ext); ok {
			out = append(out, PlayFile{Status: "ready", Progress: 1, File: name, FromUs: a, ToUs: b})
		}
	}
	wanted := map[string]bool{}
	playing := e.play.playing.Load()
	fast := e.play.jobs[filepath.Join(dir, playFileName(prefix, full, ext))]
	var todo []playPiece
	var sum, used float64
	for _, n := range need {
		if covered(whole, n.playRange) || covered(out, n.playRange) {
			continue
		}
		used += float64(n.to-n.from) / 1e6
		n.playRange = playRange{max(0, n.from-pieceHead), min(m.DurationUs, n.to+pieceTail)}
		if n.to-n.from > 20*Second && m.DurationUs > pieceFull { // 省不了多少，直接等整份
			continue
		}
		todo = append(todo, n)
		sum += pr.work(n.playRange)
	}
	late := func(n playPiece, r playRange) int64 { // 播放中，轮到时肯定做不完的，让给后面的
		if playing && n.rank < e.play.pace.need(pr.work(r)) {
			return n.rank + 1800*Second
		}
		return n.rank
	}
	begun := fast != nil && fast.started
	if len(todo) > 0 && m.DurationUs <= pieceFull && (begun || playAtOnce(sum, used, pr.work(full), runtime.NumCPU())) {
		// 关键帧隔得久、又用了好几处：一段段做，每段都要重新解一大截，不如一口气做完整份小的。还没开始播时，马上要用的先单独做
		one, rest := playPiece{full, math.MaxInt64}, todo
		todo = nil
		for _, n := range rest {
			if !playing && !begun && n.rank < pieceNear {
				todo = append(todo, n)
			} else {
				one.rank = min(one.rank, late(n, full))
			}
		}
		if len(todo) < len(rest) {
			todo = append(todo, one)
		}
	} else {
		for i := range todo {
			todo[i].rank = late(todo[i], todo[i].playRange)
		}
	}
	for _, n := range todo {
		path := filepath.Join(dir, playFileName(prefix, n.playRange, ext))
		wanted[path] = true
		j := e.play.jobs[path]
		if j == nil {
			j = &playJob{PlayFile: PlayFile{Status: "working", FromUs: n.from, ToUs: n.to}, project: projectID, media: *m, piece: true, work: pr.work(n.playRange), ctx: ctx, path: path, rank: n.rank}
			e.play.jobs[path] = j
		} else if !j.started {
			j.rank = n.rank
		}
		out = append(out, j.PlayFile)
	}
	for path, j := range e.play.jobs { // 剪掉了、整份已经好了的，不用再做
		if j.piece && !j.started && j.project == projectID && j.media.ID == m.ID && !wanted[path] {
			delete(e.play.jobs, path)
		}
	}
	if len(whole) == 1 && whole[0].Status == "ready" && whole[0].FromUs == 0 && whole[0].ToUs == m.DurationUs {
		for _, name := range have { // 正在播的在 Windows 上删不掉，下次再删
			if strings.HasPrefix(name, prefix) && strings.HasSuffix(name, ext) {
				_ = os.Remove(filepath.Join(dir, name))
			}
		}
	}
	return out
}

func playFileName(prefix string, r playRange, ext string) string {
	return fmt.Sprintf("%s%d_%d%s", prefix, r.from, r.to, ext)
}

// nearerUnseenLocked 还有离播放头更近的素材没看完格式：先等一下它，别拿远的开工。网络盘断开时看不完，最多等 playLook。
func (e *Engine) nearerUnseenLocked(j *playJob) bool {
	w, ok := e.play.unseen[j.project]
	return ok && w.rank < j.rank && time.Now().Before(w.until)
}

// SetPlaying 界面在忙（播放、外接工具在剪、用户在动手）或歇下来。agent：外接工具正在剪、又没在播：不做小段，别的也让路，不和落片动画抢。
func (e *Engine) SetPlaying(on, agent bool) {
	e.play.playing.Store(on)
	if was := e.play.agent.Swap(on && agent); was && !(on && agent) {
		e.play.mu.Lock()
		e.pumpPlayLocked()
		e.play.mu.Unlock()
	}
}

type playRange struct{ from, to int64 }

// playWhy 要不要做预览文件。播放器放不了的，关掉预览文件也做，否则只能看着不动的画面。
func playWhy(m *Media, p *playProbe, broken, slow bool, mode string) string {
	if broken {
		return "broken"
	}
	if mode == "off" || !p.ok || !p.hasVideo {
		return ""
	}
	easy := map[string]bool{"h264": true, "vp8": true, "vp9": true, "av1": true}[p.codec]
	eight := p.pix == "yuv420p" || p.pix == "yuvj420p" || p.pix == "nv12"
	box := strings.Contains(p.wrap, "mp4") || strings.Contains(p.wrap, "webm") && !strings.EqualFold(filepath.Ext(m.Path), ".mkv")
	switch {
	case !easy || p.codec == "h264" && !eight || !box:
		return "codec"
	case p.w*p.h > 2_600_000: // 比 1080P 大得多
		return "big"
	case p.bitRate > 40e6 || p.fps > 61:
		return "rate"
	case networkPath(m.Path):
		return "network"
	case p.keyGap > playKeyGap: // 跳到一处、接上下一段都要从关键帧解起，隔太久就要等
		return "keys"
	case slow:
		return "slow"
	case mode == "all":
		return "all"
	}
	return ""
}

// playFilesLocked 盖住 need 的预览文件，没有的排队去做。
func (e *Engine) playFilesLocked(ctx context.Context, projectID, dir string, have []string, m *Media, need []playRange, sound, readable, copyable bool) []PlayFile {
	whole := int64(playWhole)
	ext := ".mp4"
	if sound {
		whole, ext = soundWhole, ".m4a"
	}
	if m.DurationUs <= whole {
		need = []playRange{{0, m.DurationUs}}
	}
	slices.SortFunc(need, func(a, b playRange) int { return int(max(-1, min(1, a.from-b.from))) })
	prefix := playKey(m, sound) + "_"
	var out []PlayFile
	add := func(f PlayFile) {
		if !slices.ContainsFunc(out, func(x PlayFile) bool { return x.FromUs == f.FromUs && x.ToUs == f.ToUs }) {
			out = append(out, f)
		}
	}
	var miss []playRange
	for _, n := range need {
		found := false
		for _, name := range have {
			if a, b, ok := playSpan(name, prefix, ext); ok && a <= n.from+1000 && b >= n.to-1000 {
				now := time.Now()
				_ = os.Chtimes(filepath.Join(dir, name), now, now) // 最近用过，清理时排在后面
				add(PlayFile{Status: "ready", Progress: 1, File: name, FromUs: a, ToUs: b})
				found = true
				break
			}
		}
		for path, j := range e.play.jobs {
			if !found && filepath.Dir(path) == dir && strings.HasPrefix(filepath.Base(path), prefix) && !j.piece && j.FromUs <= n.from+1000 && j.ToUs >= n.to-1000 {
				add(j.PlayFile) // 失败的不反复重试，重新打开草稿再试
				found = true
			}
		}
		if found {
			continue
		}
		n = playRange{max(0, n.from-playMargin), min(m.DurationUs, n.to+playMargin)}
		if k := len(miss); k > 0 && n.from <= miss[k-1].to {
			miss[k-1].to = max(miss[k-1].to, n.to)
		} else {
			miss = append(miss, n)
		}
	}
	if !readable {
		return out
	}
	for _, n := range miss {
		j := &playJob{PlayFile: PlayFile{Status: "working", FromUs: n.from, ToUs: n.to}, project: projectID, media: *m, sound: sound, ctx: ctx, copySound: copyable && n.from == 0 && n.to == m.DurationUs,
			path: filepath.Join(dir, playFileName(prefix, n, ext))}
		e.play.jobs[j.path] = j
		add(j.PlayFile)
	}
	return out
}

func playSpan(name, prefix, ext string) (int64, int64, bool) {
	s, ok := strings.CutPrefix(name, prefix)
	s, ok2 := strings.CutSuffix(s, ext)
	a, b, ok3 := strings.Cut(s, "_")
	x, e1 := strconv.ParseInt(a, 10, 64)
	y, e2 := strconv.ParseInt(b, 10, 64)
	return x, y, ok && ok2 && ok3 && e1 == nil && e2 == nil
}

func (e *Engine) playDone() {
	e.play.mu.Lock()
	e.play.busy--
	e.play.mu.Unlock()
}

func (e *Engine) sayPlay(projectID string) {
	e.Hub.Publish(Event{Type: "play", ProjectID: projectID})
}

func (e *Engine) probePlay(ctx context.Context, projectID string, m Media, pr *playProbe) {
	defer e.playDone()
	v := playProbe{done: true, at: time.Now()}
	if _, err := os.Stat(m.Path); err != nil {
		v.bad = "damaged"
		if errors.Is(err, fs.ErrNotExist) {
			v.bad = "missing"
		}
		if networkPath(m.Path) {
			if _, err := os.Stat(filepath.Dir(m.Path)); err != nil {
				v.bad = "offline"
			}
		}
	} else if err := e.probeFormat(ctx, m.Path, &v); err != nil {
		v.bad = "damaged"
	} else {
		v.ok = true
	}
	e.play.mu.Lock()
	if ctx.Err() != nil { // 切走了，下次打开重新看
		pr.done, pr.ok, pr.at = true, false, time.Time{}
		delete(e.play.probes, playKey(&m, false))
		e.play.mu.Unlock()
		return
	}
	v.at = time.Now()
	*pr = v
	if v.bad != "" { // 不是格式的问题：文件回来以后照常播，之前没做成的也重新做
		delete(e.play.broken, playKey(&m, false))
		for path, j := range e.play.jobs {
			if (j.Status == "failed" || j.waiting) && j.media.ID == m.ID && j.project == projectID {
				delete(e.play.jobs, path)
				delete(e.play.tries, path)
			}
		}
	}
	at := e.play.at[projectID]
	e.play.mu.Unlock()
	_, _ = e.PlayMedia(projectID, at, nil, nil) // 看完就接着排队，不等界面来问
	e.sayPlay(projectID)
}

func (e *Engine) probeFormat(ctx context.Context, path string, v *playProbe) error {
	if e.FFmpeg.FFprobePath == "" {
		return errors.New("未找到 ffprobe")
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, e.FFmpeg.FFprobePath, "-v", "error", "-print_format", "json", "-show_streams", "-show_format", path)
	hideWindow(cmd)
	b, err := cmd.Output()
	if err != nil {
		return err
	}
	var r struct {
		Streams []struct {
			CodecType   string         `json:"codec_type"`
			CodecName   string         `json:"codec_name"`
			PixFmt      string         `json:"pix_fmt"`
			AvgRate     string         `json:"avg_frame_rate"`
			RealRate    string         `json:"r_frame_rate"`
			BitRate     string         `json:"bit_rate"`
			StartTime   string         `json:"start_time"`
			Width       int            `json:"width"`
			Height      int            `json:"height"`
			Disposition map[string]int `json:"disposition"`
			editing.StreamTurn
		} `json:"streams"`
		Format struct {
			Name      string `json:"format_name"`
			StartTime string `json:"start_time"`
			BitRate   string `json:"bit_rate"`
		} `json:"format"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return err
	}
	v.wrap = r.Format.Name
	for _, s := range r.Streams {
		switch {
		case s.CodecType == "audio":
			if !v.hasAudio {
				v.audioCodec = s.CodecName
				v.audioStart, _ = strconv.ParseFloat(s.StartTime, 64)
				start, _ := strconv.ParseFloat(r.Format.StartTime, 64)
				v.audioStart -= start
			}
			v.hasAudio = true
		case s.CodecType == "video" && !v.hasVideo && s.Disposition["attached_pic"] != 1:
			v.hasVideo, v.codec, v.pix = true, s.CodecName, s.PixFmt
			v.w, v.h = editing.DisplaySize(s.Width, s.Height, s.Turn())
			n, d := frameRate(s.AvgRate, s.RealRate)
			v.fps = float64(n) / float64(d)
			if v.bitRate, _ = strconv.ParseFloat(s.BitRate, 64); v.bitRate == 0 {
				v.bitRate, _ = strconv.ParseFloat(r.Format.BitRate, 64)
			}
		}
	}
	if v.hasVideo && !networkPath(path) { // 网络盘上的本来就要做，不多读一遍
		v.keyGap = e.keyGap(ctx, path)
	}
	if !v.hasVideo && !v.hasAudio {
		return errors.New("没有画面和声音")
	}
	return nil
}

// keyGap 看开头 12 秒，关键帧最久隔几秒才有一个。只读包头，不解码；看不出来返回 0。
func (e *Engine) keyGap(ctx context.Context, path string) float64 {
	cmd := exec.CommandContext(ctx, e.FFmpeg.FFprobePath, "-v", "error", "-select_streams", "v:0", "-read_intervals", "%+12", "-show_entries", "packet=pts_time,flags", "-of", "csv=p=0", path)
	hideWindow(cmd)
	b, err := cmd.Output()
	if err != nil {
		return 0
	}
	var gap, key, last float64
	seen := false
	for _, line := range strings.Split(string(b), "\n") {
		at, flags, _ := strings.Cut(strings.TrimSpace(line), ",")
		t, err := strconv.ParseFloat(at, 64)
		if err != nil {
			continue
		}
		last = max(last, t)
		if strings.HasPrefix(flags, "K") {
			if seen {
				gap = max(gap, t-key)
			}
			key, seen = t, true
		}
	}
	return max(gap, last-key)
}

func (e *Engine) makePlayFile(ctx context.Context, j *playJob, lane int) {
	defer func() {
		e.play.mu.Lock()
		e.play.busy--
		e.play.active[lane] = false
		e.pumpPlayLocked()
		e.play.mu.Unlock()
	}()
	set := func(f func()) {
		e.play.mu.Lock()
		f()
		e.play.mu.Unlock()
		if ctx.Err() == nil {
			e.sayPlay(j.project)
		}
	}
	began := time.Now()
	// 开工前和失败后都看一眼原片在不在：只看失败后的，文件刚好回来就会当成「真做不了」
	_, gone := os.Stat(j.media.Path)
	err := gone
	if gone == nil {
		if err = e.encodePlay(ctx, j, func(v float64) { set(func() { j.Progress = v }) }); err != nil && ctx.Err() == nil {
			_, gone = os.Stat(j.media.Path)
		}
	}
	set(func() {
		if e.play.jobs[j.path] != j || ctx.Err() != nil {
			return // 已经不要了，或切走了
		}
		if err != nil && gone == nil {
			e.playFailedLocked(ctx, j)
			return
		}
		delete(e.play.jobs, j.path)
		if err != nil { // 不是做不了，是原片被挪走、网络盘断了：重新看一眼，文件回来再排队
			delete(e.play.probes, playKey(&j.media, false))
			return
		}
		delete(e.play.tries, j.path)
		if j.piece {
			e.play.pace.saw(j.work, time.Since(began))
		}
	})
}

// playAgain 原片在、却没做成：可能是网络盘闪了一下，也可能真坏了，分不清。隔这么久自动再试，都不成才算做不了。
var playAgain = []time.Duration{3 * time.Second, 10 * time.Second, 30 * time.Second}

func (e *Engine) playFailedLocked(ctx context.Context, j *playJob) {
	n := e.play.tries[j.path]
	if n >= len(playAgain) {
		j.Status = "failed"
		return
	}
	e.play.tries[j.path] = n + 1
	j.waiting, j.Progress = true, 0
	time.AfterFunc(playAgain[n], func() {
		e.play.mu.Lock()
		if ctx.Err() != nil || e.play.jobs[j.path] != j {
			e.play.mu.Unlock()
			return
		}
		delete(e.play.jobs, j.path)
		at := e.play.at[j.project]
		e.play.mu.Unlock()
		_, _ = e.PlayMedia(j.project, at, nil, nil)
		e.sayPlay(j.project)
	})
}

func (e *Engine) encodePlay(ctx context.Context, j *playJob, progress func(float64)) error {
	if !e.FFmpeg.Available {
		return errors.New("未找到 FFmpeg")
	}
	if err := os.MkdirAll(filepath.Dir(j.path), 0o755); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, scanTime(20*time.Minute, 8*(j.ToUs-j.FromUs)))
	defer cancel()
	threads := strconv.Itoa(max(1, runtime.NumCPU()-1))
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y", "-progress", "pipe:1", "-threads", threads}
	if j.FromUs > 0 {
		args = append(args, "-ss", ff(float64(j.FromUs)/1e6))
	}
	if j.ToUs < j.media.DurationUs {
		args = append(args, "-t", ff(float64(j.ToUs-j.FromUs)/1e6))
	}
	if j.piece {
		args = append(args, "-skip_loop_filter", "nokey") // 解得快三成，先顶上用，看不出多少差别
	}
	args = append(args, "-i", j.media.Path)
	sound := []string{"-c:a", "aac", "-b:a", "192k", "-ac", "2", "-ar", "48000", "-af", "aresample=async=1:first_pts=0"} // 声音晚开始的补上静音，时刻和原片一样
	if j.sound {
		args = append(args, "-map", "0:a:0", "-vn")
		if j.copySound { // 本来就是 AAC、又从头开始的：原样搬出来，几十毫秒就好
			sound = []string{"-c:a", "copy"}
		}
	} else {
		info, err := e.probeSrc(ctx, j.media.Path)
		if err != nil {
			return err
		}
		if !info.HasVideo {
			return errors.New("素材里没有画面")
		}
		w, h := info.W, info.H
		short := 720
		if j.piece {
			short = 540
		}
		if s := min(w, h); s > short {
			k := float64(short) / float64(s)
			w, h = even(float64(w)*k), even(float64(h)*k)
		}
		fps := float64(info.FPSNum) / float64(max(1, info.FPSDen))
		preset := "superfast"
		if j.piece {
			preset = "ultrafast"
		}
		vf := fmt.Sprintf("scale=%d:%d,setsar=1", even(float64(w)), even(float64(h)))
		if fps > 61 {
			vf, fps = "fps=60,"+vf, 60
		}
		// 关键帧半秒一个，跳到哪里都很快；每帧的时刻保持原样，可变帧率也对得上
		args = append(args, "-map", "0:v:0", "-map", "0:a:0?", "-vf", vf, "-c:v", "libx264", "-preset", preset, "-crf", "23", "-g", strconv.Itoa(max(1, int(math.Round(fps/2)))),
			"-bf", "0", "-pix_fmt", "yuv420p", "-threads", threads)
	}
	args = append(append(args, sound...), "-movflags", "+faststart")
	tmp := j.path + "." + newID("t") + ".tmp"
	defer os.Remove(tmp)
	cmd := exec.CommandContext(ctx, e.FFmpeg.FFmpegPath, append(args, "-f", "mp4", tmp)...)
	hideWindow(cmd)
	var log strings.Builder
	cmd.Stderr = &log
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	start := startQuiet
	if (j.sound || j.piece) && !e.play.agent.Load() { // 马上要用的：声音早做好就不用为了听它去读视频，小段晚了就赶不上
		start = startOwned
	}
	if err := start(cmd); err != nil {
		return err
	}
	done := make(chan struct{})
	defer close(done)
	if j.lane() == laneWhole {
		go e.yieldToPlayer(cmd.Process, done, 60*time.Millisecond, &e.play.playing, e.piecesLeft)
	} else {
		go e.yieldToPlayer(cmd.Process, done, 60*time.Millisecond, &e.play.agent, func() bool { return false })
	}
	last := time.Now()
	for sc := bufio.NewScanner(pipe); sc.Scan(); {
		if v, ok := strings.CutPrefix(sc.Text(), "out_time_us="); ok && time.Since(last) > 700*time.Millisecond {
			if us, err := strconv.ParseFloat(v, 64); err == nil {
				last = time.Now()
				progress(max(0, min(0.99, us/float64(max(1, j.ToUs-j.FromUs)))))
			}
		}
	}
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("%v %s", err, lastLine(log.String()))
	}
	if err := os.Rename(tmp, j.path); err != nil {
		return err
	}
	e.trimPlay(j.project)
	return nil
}

// playFileInfo 磁盘上的一份预览文件。
type playFileInfo struct {
	path, project string
	size          int64
	used          time.Time
}

func (e *Engine) playFiles() (list []playFileInfo, total int64) {
	paths, _ := filepath.Glob(filepath.Join(e.DataDir, "projects", "*", "cache", "play", "*"))
	for _, p := range paths {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			list = append(list, playFileInfo{p, filepath.Base(filepath.Dir(filepath.Dir(filepath.Dir(p)))), st.Size(), st.ModTime()})
			total += st.Size()
		}
	}
	return
}

// trimPlay 超过设置的上限时，从最久没用的删起。正在看的草稿最近一天用过的留着，不然刚做好又删掉、反复重做。
func (e *Engine) trimPlay(active string) {
	list, total := e.playFiles()
	limit := int64(e.GetSettings().PreviewLimitGB) << 30
	slices.SortFunc(list, func(a, b playFileInfo) int { return a.used.Compare(b.used) })
	for _, f := range list {
		if total <= limit {
			return
		}
		if strings.HasSuffix(f.path, ".tmp") || f.project == active && time.Since(f.used) < 24*time.Hour {
			continue
		}
		if os.Remove(f.path) == nil { // 正在播的在 Windows 上删不掉，下次再说
			total -= f.size
		}
	}
}

// ClearPlayFiles 删除所有草稿的预览文件，返回释放的字节数。正开着的草稿会按需要重新做。
func (e *Engine) ClearPlayFiles() (freed int64) {
	e.StopPlayJobs("")
	list, _ := e.playFiles()
	for _, f := range list {
		if os.Remove(f.path) == nil {
			freed += f.size
		}
	}
	e.sayPlay(e.Active())
	return freed
}

// yieldToPlayer busy 时把 CPU 让出来：每 200 毫秒只走 run 这么久，stay 成立时一直停着。歇下来就全速。
func (e *Engine) yieldToPlayer(p *os.Process, done <-chan struct{}, run time.Duration, busy *atomic.Bool, stay func() bool) {
	e.play.quiet.Store(p, true)
	if e.play.leaving.Load() {
		_ = p.Kill()
	}
	defer func() {
		<-done
		e.play.quiet.Delete(p)
	}()
	wait := func(d time.Duration) bool {
		select {
		case <-done:
			return false
		case <-time.After(d):
			return true
		}
	}
	for {
		if !busy.Load() {
			if !wait(100 * time.Millisecond) {
				return
			}
			continue
		}
		if holdProcess(p, true) != nil {
			return // 系统不让暂停：靠低优先级
		}
		ok := wait(200*time.Millisecond - run)
		for ok && busy.Load() && stay() {
			ok = wait(100 * time.Millisecond)
		}
		_ = holdProcess(p, false)
		if !ok || !wait(max(run, time.Millisecond)) {
			return
		}
	}
}

// StopQuiet 引擎要退出了：结束还在跑或正被暂停的后台进程，不留下来。
func (e *Engine) StopQuiet() {
	e.play.leaving.Store(true)
	e.play.quiet.Range(func(p, _ any) bool {
		_ = p.(*os.Process).Kill()
		return true
	})
}

func (e *Engine) piecesLeft() bool {
	e.play.mu.Lock()
	defer e.play.mu.Unlock()
	return e.piecesLeftLocked()
}

// quietOutput 后台慢慢做、不急着要的 FFmpeg：低优先级，播放时停着。返回它打印的全部内容。
func (e *Engine) quietOutput(ctx context.Context, args ...string) (string, error) {
	if !e.FFmpeg.Available {
		return "", errors.New("未找到 FFmpeg")
	}
	if e.play.leaving.Load() {
		return "", errors.New("引擎正在退出")
	}
	cmd := exec.CommandContext(ctx, e.FFmpeg.FFmpegPath, args...)
	hideWindow(cmd)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := startQuiet(cmd); err != nil {
		return "", err
	}
	done := make(chan struct{})
	go e.yieldToPlayer(cmd.Process, done, 0, &e.play.playing, func() bool { return true })
	err := cmd.Wait()
	close(done)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", fmt.Errorf("FFmpeg 分析失败 %w · %.280s", err, out.String())
	}
	return out.String(), nil
}

func (s *Server) playMedia(w http.ResponseWriter, r *http.Request) {
	ids := func(k string) []string {
		return strings.FieldsFunc(r.URL.Query().Get(k), func(c rune) bool { return c == ',' })
	}
	at, _ := strconv.ParseInt(r.URL.Query().Get("at"), 10, 64)
	list, err := s.E.PlayMedia(r.PathValue("id"), at, ids("broken"), ids("slow"))
	if err != nil {
		fail(w, 404, err)
		return
	}
	writeJSON(w, 200, map[string]any{"media": list})
}

func (s *Server) playFile(w http.ResponseWriter, r *http.Request) {
	p, err := s.E.GetProject(r.PathValue("id"))
	name := r.PathValue("name")
	if err != nil || name != filepath.Base(name) || strings.ContainsAny(name, `/\:`) || strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".tmp") {
		fail(w, 404, errors.New("没有这个文件"))
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeFile(w, r, filepath.Join(s.E.playDir(p.ID), name))
}

// ---------- 素材通道 ----------

// 浏览器对同一个地址最多同时开 6 条连接，事件流占一条，每个 <video> 也一直占着一条，排不上的就读不进来。
// 多开几个只读素材的端口，各算各的。令牌、来源检查和主端口一样。

// LaneHandler 只放行预览要读的几个地址。
func (s *Server) LaneHandler() http.Handler {
	main := s.Handler()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rest, ok := strings.CutPrefix(r.URL.Path, "/api/cut/projects/")
		part := strings.Split(rest, "/")
		media := len(part) == 4 && part[1] == "media" && part[3] == "file" || len(part) == 3 && (part[1] == "play" || part[1] == "reversed") || len(part) == 2 && part[1] == "cover"
		if !ok || !media || (r.Method != http.MethodGet && r.Method != http.MethodHead) || !sameOrigin(r) {
			http.NotFound(w, r)
			return
		}
		if o := r.Header.Get("Origin"); o != "" { // 画面要画到画布上，跨端口得写明允许
			w.Header().Set("Access-Control-Allow-Origin", o)
			w.Header().Set("Vary", "Origin")
		}
		main.ServeHTTP(w, r)
	})
}
