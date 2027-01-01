package cut

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/cutjob"
)

// Only complete names activate a preset. Quoted text, negatives and
// compound requests must still go through the ordinary instruction parser.
func parseDialogSkill(text string) *studioCommand {
	head, fields, hasFields := strings.Cut(strings.TrimSpace(text), "\n")
	name := strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(head), " ", ""), "！!。")
	name = studioPolite.ReplaceAllString(name, "")
	for _, prefix := range []string{"调用", "执行", "做一下", "做", "进行", "使用", "打开"} {
		if strings.HasPrefix(name, prefix) {
			name = strings.TrimPrefix(name, prefix)
			break
		}
	}
	if keep, ok := filmRequest(text); ok {
		s := parseStudio("自动剪辑视频，片型短剧，识别镜头分镜，节奏紧凑，自动调色，分离原声，生成中英双语字幕，从本地库添加背景音乐和音效")
		if s == nil || s.problem != "" || len(s.audio) != 2 {
			return &studioCommand{problem: "无法加载漫剧方案，请更新剪辑客户端"}
		}
		s.filmPreset, s.manualOnly, s.comic, s.keepMain = true, true, true, keep
		return s
	}
	if name == "电商一键成片" || name == "电商成片" || name == "商品一键成片" {
		return commerceSkill(fields)
	}
	if hasFields {
		return nil
	}
	s := &studioCommand{}
	switch name {
	case "自动切点", "自动找切点", "智能切点":
		return parseStudio("自动剪辑视频，片型其他，识别镜头分镜，节奏自然")
	case "字幕制作", "制作字幕":
		s.edit("captions", "speech", "本机听写原声字幕", map[string]any{"language": "original"})
	case "音频整理", "整理音频", "整理声音", "整理音轨":
		s.edit("polish", "", "音频整理", nil)
	case "成片质检", "检查成片", "质检成片", "成片检查":
		s.edit("quality", "", "检查当前草稿与最近一次导出", nil)
	case "漫剧成片·中英双语", "漫剧成片中英双语", "中英双语漫剧成片", "漫剧成片（中英双语）":
		return parseDialogSkill("漫剧一键成片")
	default:
		return nil
	}
	return s
}

func dialogueCaptionCount(p *Project, ids []string) int {
	var windows []dialogSpan
	for _, id := range ids {
		if _, _, c := p.FindClip(id); c != nil {
			windows = append(windows, dialogSpan{c.StartUs, c.EndUs()})
		}
	}
	n := 0
	for _, tr := range p.Tracks {
		if tr.Hidden || tr.Kind != TrackText {
			continue
		}
		for _, c := range tr.Clips {
			if timedLabel(tr, c) && (len(ids) == 0 || slices.ContainsFunc(windows, func(r dialogSpan) bool { return c.StartUs < r.end && c.EndUs() > r.start })) {
				n++
			}
		}
	}
	return n
}

func (e *Engine) dialogPolish(ctx context.Context, d *dialogDraft, t cutjob.DialogTurn, stage func(string)) error {
	// Restrict measurements to the original snapshot. This command does not
	// alter unrelated tracks when a partial selection is active.
	p := d.p
	selected := map[string]bool{}
	for _, id := range t.Selected {
		selected[id] = true
		tr, _, c := p.FindClip(id)
		if c != nil && tr.Main && c.Kind == "video" && !audible(c) {
			_, paired, err := pairedDialogue(p, c)
			if err != nil {
				return err
			}
			if paired != nil {
				selected[paired.ID] = true
			}
		}
	}
	var voice, music []string
	var hasVoice bool
	var keys int
	for _, tr := range p.Tracks {
		for _, c := range tr.Clips {
			if !clipAudible(p, tr, c) {
				continue
			}
			spoken := isVoice(p, tr, c)
			hasVoice = hasVoice || spoken
			if tr.Locked || len(selected) != 0 && !selected[c.ID] {
				continue
			}
			if spoken {
				if hasKeys(c, "volume") {
					keys++
					continue
				}
				voice = append(voice, c.ID)
			} else if c.Kind == "audio" && c.SFXMeta == nil && (tr.AudioRole == "music" || tr.AudioRole == "" && bgmName.MatchString(soundName(p, tr, c))) && c.DuckDB == 0 {
				music = append(music, c.ID)
			}
		}
	}
	if keys > 0 {
		d.notes = append(d.notes, fmt.Sprintf("保留 %d 段已有音量关键帧。", keys))
	}
	if len(voice) > 0 {
		stage(fmt.Sprintf("正在实测 %d 段原声响度与峰值", len(voice)))
		op, err := e.measureLoudness(ctx, p.ID, mustOp("mix_audio", map[string]any{"action": "normalize", "clipIds": voice, "targetDb": loudnessLUFS}))
		if err != nil {
			return err
		}
		measured, err := decodeMix(op.Args)
		if err != nil {
			return err
		}
		if n := len(measured.Gains); n > 0 {
			if err = d.add(op, fmt.Sprintf("统一 %d 段原声响度，目标 %.0f LUFS，限制峰值", n, loudnessLUFS)); err != nil {
				return err
			}
		} else {
			d.notes = append(d.notes, "原声接近静音，未放大。")
		}
	}
	if hasVoice && len(music) > 0 {
		stage("正在分析对白位置，设置配乐避让")
		op, err := e.measureLoudness(ctx, p.ID, mustOp("mix_audio", map[string]any{"action": "duck", "clipIds": music, "amountDb": duckDefaultDB}))
		if err != nil {
			return err
		}
		if err = d.add(op, fmt.Sprintf("%d 段配乐在人声处压低 %.0f dB", len(music), -duckDefaultDB)); err != nil {
			return err
		}
	}
	if len(d.steps) == 0 && len(d.notes) == 0 {
		return errors.New("未找到可整理的原声或配乐。请选中有声片段，或取消选择后整理整条时间线")
	}
	return nil
}

// The first part always describes the current draft. An earlier exported
// file is checked separately and must never be described as this revision.
func (e *Engine) dialogQuality(ctx context.Context, p *Project, stage func(string)) string {
	stage("正在检查素材、主轨空隙、字幕和声音")
	var problems, report []string
	report = append(report, fmt.Sprintf("成片质检 · 当前草稿 %d×%d，%d 帧/秒，%.2f 秒", p.Width, p.Height, p.FPS, float64(p.DurationUs())/float64(Second)))
	var spans []dialogSpan
	var audio, captions, invalid, badSources, outside, loud int
	checked := map[string]bool{}
	frame := Second / int64(max(1, p.FPS))
	for _, tr := range p.Tracks {
		if tr.Hidden && tr.Kind != TrackAudio {
			continue
		}
		var end int64
		for _, c := range tr.Clips {
			if ctx.Err() != nil {
				return ""
			}
			if tr.Main && c.Transform.Opacity > 0 {
				spans = append(spans, dialogSpan{c.StartUs, c.EndUs()})
			}
			if c.MediaID != "" && !checked[c.MediaID] {
				checked[c.MediaID] = true
				m := p.FindMedia(c.MediaID)
				if m == nil {
					badSources++
				} else if st, err := os.Stat(m.Path); err != nil || !st.Mode().IsRegular() || st.Size() == 0 {
					badSources++
				}
			}
			if clipAudible(p, tr, c) {
				audio++
				if c.Volume*dbGain(tr.VolumeDB) > 1.0001 {
					loud++
				}
			}
			if timedLabel(tr, c) {
				captions++
				if strings.TrimSpace(c.Text) == "" || c.DurationUs < frame || c.StartUs < end {
					invalid++
				}
				if math.Abs(c.Transform.Y)+textHalfHeight(c) > 1 {
					outside++
				}
				end = max(end, c.EndUs())
			}
		}
	}
	gaps := 0
	var cursor int64
	for _, r := range mergeDialogSpans(spans) {
		if r.start-cursor >= frame {
			gaps++
		}
		cursor = max(cursor, r.end)
	}
	if len(spans) == 0 {
		problems = append(problems, "主轨没有可见画面")
	} else {
		if p.DurationUs()-cursor >= frame {
			gaps++
		}
		if gaps > 0 {
			problems = append(problems, fmt.Sprintf("主轨含首尾共 %d 处空隙，请核对叠加轨", gaps))
		}
	}
	report = append(report, fmt.Sprintf("检查了 %d 份素材、%d 段主轨画面、%d 条可见字幕和 %d 段可播放声音。", len(checked), len(spans), captions, audio))
	if badSources > 0 {
		problems = append(problems, fmt.Sprintf("%d 份素材离线或文件为空", badSources))
	}
	if audio == 0 {
		problems = append(problems, "没有可播放声音")
	} else if loud > 0 {
		problems = append(problems, fmt.Sprintf("%d 段音量增益高于 0 dB，请试听", loud))
	}
	if captions == 0 {
		problems = append(problems, "没有可见字幕")
	}
	if invalid > 0 || outside > 0 {
		problems = append(problems, fmt.Sprintf("空白、重叠或过短字幕 %d 条，可能超出上下边界 %d 条", invalid, outside))
	}
	if len(problems) == 0 {
		report = append(report, "以上时间线检查未发现异常。")
	} else {
		report = append(report, "请核对 "+strings.Join(problems, "，")+"。")
	}
	if e.Export != nil {
		for _, j := range e.Export.List() {
			if j.ProjectID != p.ID || j.Status != "done" || j.Output == "" || j.Width <= 0 || j.Height <= 0 {
				continue
			}
			stage("正在抽查最近一次导出文件的首尾画面和声音")
			return strings.Join(append(report, e.dialogFileCheck(ctx, j)), "\n")
		}
	}
	return strings.Join(append(report, "暂无已完成的视频导出，只检查了当前草稿。"), "\n")
}

var qcBlack = regexp.MustCompile(`black_duration:[0-9.]`)
var qcQuiet = regexp.MustCompile(`silence_duration: [0-9.]`)

func (e *Engine) dialogFileCheck(ctx context.Context, j *ExportJob) string {
	const title = "最近一次视频导出（可能与当前草稿不同）"
	check, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	info, err := e.probeSrc(check, j.Output)
	if err != nil || !info.HasVideo || info.Dur <= 0 {
		return title + "无法读取视频，请检查文件。"
	}
	var issues []string
	if info.W != j.Width || info.H != j.Height || math.Abs(info.Dur-float64(j.DurationUs)/float64(Second)) > 0.2 {
		issues = append(issues, "分辨率或时长与导出任务不符")
	}
	if !info.HasAudio {
		issues = append(issues, "没有音轨")
	}
	for i, label := range []string{"片头", "片尾"} {
		if i == 1 && info.Dur <= 2 {
			break
		}
		args := []string{"-hide_banner", "-nostats", "-ss", secStr(float64(i) * math.Max(0, info.Dur-2)), "-i", j.Output, "-t", "2", "-vf", "blackdetect=d=0.5:pix_th=0.1"}
		if info.HasAudio {
			args = append(args, "-af", "silencedetect=noise=-55dB:d=1")
		}
		log, err := ffmpegStderr(check, e, append(args, "-f", "null", "-")...)
		if err != nil {
			issues = append(issues, label+"解码检查未完成")
			continue
		}
		if qcBlack.MatchString(log) {
			issues = append(issues, label+"检测到黑场")
		}
		if qcQuiet.MatchString(log) {
			issues = append(issues, label+"检测到长静音")
		}
	}
	verdict := "抽查未发现异常"
	if len(issues) > 0 {
		verdict = strings.Join(issues, "，")
	}
	return fmt.Sprintf("%s %d×%d，%.2f 秒，首尾各抽查最多 2 秒，%s。", title, info.W, info.H, info.Dur, verdict)
}
