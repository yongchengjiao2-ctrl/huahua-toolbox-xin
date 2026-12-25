package cut

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func (e *Engine) sfxInputMedia(ctx context.Context, p *Project, a sfxInput) ([]byte, string, error) {
	if a.Mode == "text" {
		return nil, "", nil
	}
	dir, err := os.MkdirTemp(e.DataDir, "sfx-proxy-")
	if err != nil {
		return nil, "", err
	}
	defer os.RemoveAll(dir)
	args := []string{"-nostdin", "-v", "error", "-y"}
	path, mime := filepath.Join(dir, "mix.wav"), "audio/wav"
	if a.Mode == "separate" {
		// 分轨只发送所选音频从零开始的指定时长。startUs 是时间线目标。
		m := p.FindMedia(a.MediaID)
		args = append(args, "-i", m.Path, "-map", "0:a:0", "-vn", "-t", ff(float64(a.DurationUs)/1e6), "-ar", "44100", "-ac", "2", "-c:a", "pcm_s16le")
	} else {
		path, mime = filepath.Join(dir, "proxy.mp4"), "video/mp4"
		if !validFPS(p.FPS) || p.Width <= 0 || p.Height <= 0 {
			return nil, "", errors.New("无效项目画幅或帧率")
		}
		// 仅保留选区内完整帧，不向选区外取整。
		fps := int64(p.FPS)
		seg := segment{a: (a.StartUs*fps + Second - 1) / Second, b: (a.StartUs + a.DurationUs) * fps / Second}
		if a.DesignVersion != "" && (seg.b-seg.a < 4*fps || p.FPS < 12 || p.FPS > 60 || float64(p.Width)/float64(p.Height) < 0.4 || float64(p.Width)/float64(p.Height) > 2.5) {
			return nil, "", errors.New("请至少选满 4 秒完整帧，画幅比例 0.4–2.5，帧率 12–60")
		}
		if seg.b <= seg.a {
			return nil, "", errors.New("选区不足一帧")
		}
		for _, t := range p.Tracks {
			if t.Kind == TrackEffect {
				continue
			}
			keep := t.Clips[:0]
			if t.Kind == TrackVideo && !t.Hidden {
				for _, c := range t.Clips {
					if c.EndUs() > a.StartUs && c.StartUs < a.StartUs+a.DurationUs {
						keep = append(keep, c)
					}
				}
			}
			t.Clips = keep
		}
		scale := math.Min(1, 640/math.Max(float64(p.Width), float64(p.Height)))
		if a.DesignVersion != "" {
			scale = math.Max(scale, math.Max(300/math.Min(float64(p.Width), float64(p.Height)), math.Sqrt(173000/(float64(p.Width)*float64(p.Height)))))
		}
		spec := &RenderSpec{Project: p, W: even(float64(p.Width) * scale), H: even(float64(p.Height) * scale), FPS: p.FPS, WorkDir: dir}
		if err := e.flatten(ctx, spec, func(string, float64) {}, func(string) {}); err != nil {
			return nil, "", err
		}
		p = spec.Project
		prep, err := e.prepareRender(ctx, spec, func(string, float64) {})
		if err != nil {
			return nil, "", err
		}
		if len(prep.vis) == 0 {
			return nil, "", errors.New("选区没有可用画面")
		}
		caps := e.caps(ctx, false)
		script := filepath.Join(dir, "proxy.graph")
		graph := segmentGraph(spec, caps, buildLayers(p, prep.vis, nil), seg, nil)
		if err = os.WriteFile(script, []byte(graph), 0600); err != nil {
			return nil, "", err
		}
		args = append(args, scriptArgs(caps, script)...)
		args = append(args, "-map", "[vout]", "-an", "-frames:v", strconv.FormatInt(seg.b-seg.a, 10), "-r", strconv.Itoa(p.FPS), "-c:v", "libx264", "-preset", "veryfast", "-crf", "28", "-maxrate", "1500k", "-bufsize", "3000k", "-threads", "1")
	}
	args = append(args, "-map_metadata", "-1", "-map_chapters", "-1", path)
	if _, err = ffOut(ctx, e, args...); err != nil {
		return nil, "", errors.New("生成音效参考素材失败")
	}
	info, err := e.probeSrc(ctx, path)
	if err != nil || (a.Mode == "video" && (!info.HasVideo || info.HasAudio)) || (a.Mode == "separate" && (!info.HasAudio || info.HasVideo)) {
		return nil, "", errors.New("参考素材流校验失败")
	}
	st, err := os.Stat(path)
	if err != nil || st.Size() <= 0 || st.Size() > 35<<20 {
		return nil, "", errors.New("参考素材大小无效")
	}
	b, err := os.ReadFile(path)
	return b, mime, err
}

// 对云端字节限定解复用器并完整解码，禁止外部播放列表。整组通过后一次登记，不改轨道。
func (e *Engine) sfxImport(ctx context.Context, project, dir, id string, tracks []sfxAudio) ([]sfxOutput, error) {
	work, err := os.MkdirTemp(dir, "decode-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	items := make([]*Media, len(tracks))
	for i, tr := range tracks {
		format := map[string]string{"audio/wav": "wav", "audio/x-wav": "wav", "audio/mpeg": "mp3", "audio/mp3": "mp3", "audio/ogg": "ogg", "audio/flac": "flac", "audio/aac": "aac", "audio/mp4": "mov"}[strings.ToLower(strings.TrimSpace(strings.Split(tr.MIME, ";")[0]))]
		if format == "" || len(tr.Data) == 0 {
			return nil, errors.New("音效文件格式无效")
		}
		src := filepath.Join(work, "input")
		if err = os.WriteFile(src, tr.Data, 0600); err != nil {
			return nil, err
		}
		dst := filepath.Join(work, fmt.Sprintf("%d.wav", i))
		out, err := ffOut(ctx, e, "-nostdin", "-hide_banner", "-nostats", "-xerror", "-protocol_whitelist", "file", "-f", format, "-i", src, "-map", "0:a:0", "-vn", "-map_metadata", "-1", "-t", "62", "-af", "volumedetect", "-ac", "2", "-ar", "44100", "-c:a", "pcm_s16le", dst)
		if err != nil || !strings.Contains(out, "max_volume:") || strings.Contains(out, "max_volume: -91.0 dB") {
			return nil, fmt.Errorf("第 %d 轨无法解码或静音", i+1)
		}
		m, err := e.probe(ctx, dst)
		if err != nil || m.Kind != "audio" || m.DurationUs < 50000 || m.DurationUs > 61*Second {
			return nil, fmt.Errorf("第 %d 轨时长无效", i+1)
		}
		m.Name = strings.TrimSpace(tr.Name)
		if m.Name == "" {
			m.Name = fmt.Sprintf("音效 %d", i+1)
		}
		m.Source = "ai"
		items[i] = m
	}
	for i, m := range items {
		path := filepath.Join(dir, fmt.Sprintf("%s-%d.wav", sfxHash(id), i))
		if err = os.Rename(m.Path, path); err != nil {
			return nil, err
		}
		m.Path = path
	}
	if _, err = e.AddMedia(project, Actor{Kind: "ai"}, items); err != nil {
		return nil, err
	}
	results := make([]sfxOutput, len(items))
	for i, m := range items {
		results[i] = sfxOutput{m.Name, m.ID, m.DurationUs}
	}
	return results, nil
}
