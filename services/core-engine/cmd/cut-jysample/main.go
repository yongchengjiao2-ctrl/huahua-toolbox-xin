// cut-jysample：生成一份「剪映对照测试草稿」，用来在剪映里逐项核对花花剪辑导出的参数。
//
// 用法（Windows，放在 cut-engine.exe 旁边双击或在命令行运行）：
//
//	cut-jysample.exe                 写到自动发现的剪映草稿目录
//	cut-jysample.exe -out D:\草稿     写到指定目录
//
// 需要 FFmpeg（与剪辑引擎相同的查找顺序：tools\ffmpeg、HUAHUA_FFMPEG_DIR、PATH）。
// 草稿里每 3 秒一段，每段测一项，画面上方的标题写着在剪映里应该看到什么。
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/cut"
)

const sec = int64(1_000_000)

// item 一段测试：画面上的标题 + 应用到这一段主轨片段的参数。
type item struct {
	title string // 剪映里应看到的效果
	patch map[string]any
	media string // 主轨素材：vid | pic
}

var items = []item{
	{title: "1 原样（对照）", media: "vid"},
	{title: "2 裁掉左 10%、上 20%，上下翻转", patch: map[string]any{"crop": map[string]any{"l": 0.1, "t": 0.2, "r": 0, "b": 0}, "transform": tf(map[string]any{"flipY": true})}},
	{title: "3 缩小到 60%，背景：模糊（第 2 档）", patch: map[string]any{"transform": tf(map[string]any{"scale": 0.6}), "background": map[string]any{"kind": "blur", "blur": 0.4}}},
	{title: "4 缩小到 60%，背景：粉色 #FF5FA2", media: "pic", patch: map[string]any{"transform": tf(map[string]any{"scale": 0.6}), "background": map[string]any{"kind": "color", "color": "#FF5FA2"}}},
	{title: "5 滤镜「1980」+ 对比度提高", patch: map[string]any{"grade": map[string]any{"look": "film", "intensity": 0.8, "contrast": 0.3}}},
	{title: "6 特效：抖动、故障（作用于片段）", patch: map[string]any{"effects": []string{"shake", "glitch"}}},
	{title: "7 入场：0.8 秒渐显（透明度关键帧）", patch: map[string]any{"anim": map[string]any{"in": "fade_in", "inUs": 800_000}}},
	{title: "8 整段缓慢放大（缩放关键帧，等比）", patch: map[string]any{"anim": map[string]any{"combo": "zoom_slow"}}},
	{title: "9 1.5 倍速", patch: map[string]any{"speed": 1.5}},
	{title: "10 曲线变速「子弹时间」", patch: map[string]any{"ramp": map[string]any{"preset": "bullet"}}},
	{title: "11 和上一段之间：叠化转场 0.5 秒", patch: map[string]any{"transitionIn": map[string]any{"kind": "dissolve", "durationUs": 500_000}}},
	{title: "12 位置右移、旋转 15°、不透明度 70%", patch: map[string]any{"transform": tf(map[string]any{"x": 0.3, "rotation": 15, "opacity": 0.7})}},
}

func tf(over map[string]any) map[string]any {
	t := map[string]any{"x": 0.0, "y": 0.0, "scale": 1.0, "rotation": 0.0, "opacity": 1.0}
	for k, v := range over {
		t[k] = v
	}
	return t
}

func main() {
	out := flag.String("out", "", "草稿写到哪个目录（默认：自动发现的剪映草稿目录）")
	keep := flag.Bool("keep", false, "保留临时数据目录（调试用）")
	flag.Parse()
	if err := run(*out, *keep); err != nil {
		fmt.Println("失败：", err)
		pause()
		os.Exit(1)
	}
	pause()
}

func run(out string, keep bool) error {
	data, err := os.MkdirTemp("", "huahua-jysample-")
	if err != nil {
		return err
	}
	if !keep {
		defer os.RemoveAll(data)
	}
	os.Setenv("HUAHUA_CUT_CLOUD_URL", "http://127.0.0.1:9") // 不连云端
	if os.Getenv("HUAHUA_FFMPEG_DIR") == "" {
		if exe, err := os.Executable(); err == nil {
			if d := filepath.Join(filepath.Dir(exe), "tools", "ffmpeg"); dirExists(d) {
				os.Setenv("HUAHUA_FFMPEG_DIR", d)
			}
		}
	}
	e, err := cut.NewEngine(data, "jysample")
	if err != nil {
		return err
	}
	if !e.FFmpeg.Available {
		return fmt.Errorf("没找到 FFmpeg：把工具箱的 tools\\ffmpeg 复制到本程序旁边，或把 ffmpeg 加到 PATH")
	}

	fmt.Println("生成测试素材…")
	media := filepath.Join(data, "素材")
	_ = os.MkdirAll(media, 0o755)
	vid := filepath.Join(media, "彩条.mp4")
	pic := filepath.Join(media, "色块.png")
	music := filepath.Join(media, "配乐.wav")
	voice := filepath.Join(media, "人声.wav")
	steps := [][]string{
		{"-f", "lavfi", "-i", "testsrc2=s=1080x1920:r=30:d=20", "-f", "lavfi", "-i", "sine=f=330:d=20", "-shortest",
			"-c:v", "libx264", "-preset", "veryfast", "-pix_fmt", "yuv420p", "-c:a", "aac", vid},
		{"-f", "lavfi", "-i", "color=c=0x3B82F6:s=1080x1920", "-frames:v", "1", pic},
		{"-f", "lavfi", "-i", "aevalsrc='0.4*sin(2*PI*220*t)*(0.6+0.4*sin(2*PI*2*t))':s=44100:d=40", music},
		{"-f", "lavfi", "-i", "sine=f=500:d=6", voice},
	}
	for _, a := range steps {
		args := append([]string{"-hide_banner", "-loglevel", "error", "-y"}, a...)
		if b, err := exec.Command(e.FFmpeg.FFmpegPath, args...).CombinedOutput(); err != nil {
			return fmt.Errorf("生成素材失败：%v %s", err, b)
		}
	}

	ui := cut.Actor{Kind: "ui"}
	p, err := e.CreateProject("花花剪辑·剪映对照测试 "+time.Now().Format("0102-1504"), "9:16")
	if err != nil {
		return err
	}
	p, added, _, err := e.ImportPaths(context.Background(), p.ID, ui, []string{vid, pic, music, voice})
	if err != nil {
		return err
	}
	ids := map[string]string{}
	for _, m := range added {
		ids[strings.TrimSuffix(filepath.Base(m.Path), filepath.Ext(m.Path))] = m.ID
	}
	do := func(label string, ops ...cut.Op) ([]*cut.OpResult, error) {
		_, res, err := e.Do(p.ID, ui, label, ops)
		if err != nil {
			return nil, fmt.Errorf("%s：%w", label, err)
		}
		return res, nil
	}
	op := func(typ string, args any) cut.Op { b, _ := json.Marshal(args); return cut.Op{Type: typ, Args: b} }

	// 主轨：每段 3 秒，每段测一项
	mainID := p.MainTrack().ID
	var clipIDs []string
	for i, it := range items {
		mid := ids["彩条"]
		args := map[string]any{"mediaId": mid, "trackId": mainID, "inUs": int64(i%5) * sec, "durationUs": 3 * sec}
		if it.media == "pic" {
			args = map[string]any{"mediaId": ids["色块"], "trackId": mainID, "durationUs": 3 * sec}
		}
		res, err := do("主轨 "+it.title, op("add_clip", args))
		if err != nil {
			return err
		}
		clipIDs = append(clipIDs, res[0].ClipIDs[0])
	}
	for i, it := range items {
		if it.patch == nil {
			continue
		}
		if _, err := do(it.title, op("set_clip", map[string]any{"clipId": clipIDs[i], "patch": it.patch})); err != nil {
			return err
		}
	}
	// 每段开头的标题（文字参数顺便测：描边、字距、行距）
	cur, _ := e.GetProject(p.ID)
	for i, it := range items {
		_, _, c := cur.FindClip(clipIDs[i])
		y := -0.78
		if _, err := do("标题", op("add_text", map[string]any{"text": it.title, "startUs": c.StartUs, "durationUs": c.DurationUs, "y": y,
			"style": map[string]any{"size": 0.035, "color": "#FFFFFF", "stroke": "#000000", "strokeWidth": 0.08, "background": "#00000099"}})); err != nil {
			return err
		}
	}

	// 画中画：混合模式（第 1 段上方叠一个色块，正片叠底）
	r, err := do("画中画轨", op("add_track", map[string]any{"kind": "video", "name": "画中画"}))
	if err != nil {
		return err
	}
	if r, err = do("画中画", op("add_clip", map[string]any{"mediaId": ids["色块"], "trackId": r[0].TrackID, "startUs": 0, "durationUs": 3 * sec})); err != nil {
		return err
	}
	if _, err = do("混合模式", op("set_clip", map[string]any{"clipId": r[0].ClipIDs[0], "patch": map[string]any{
		"blend": "multiply", "transform": tf(map[string]any{"scale": 0.5, "y": 0.2})}})); err != nil {
		return err
	}

	// 文字样式专项：第 2–3 段之间显示
	if _, err = do("文字样式", op("add_text", map[string]any{"text": "斜体 字距加大\n行距 1.6 倍 黑色阴影\n打字机入场", "startUs": 3 * sec, "durationUs": 6 * sec,
		"style": map[string]any{"size": 0.05, "color": "#FFD400", "italic": true, "letterSpacing": 0.15, "lineHeight": 1.6,
			"shadow": "#000000", "shadowBlur": 0.3, "animation": "typewriter"}})); err != nil {
		return err
	}
	for i, a := range []string{"pop", "bounce", "fade", "karaoke"} {
		name := map[string]string{"pop": "弹入", "bounce": "弹簧", "fade": "渐显", "karaoke": "卡拉OK"}[a]
		if _, err = do("文字动画", op("add_text", map[string]any{"text": "入场：" + name, "startUs": int64(9+3*i) * sec, "durationUs": 3 * sec, "y": 0.6,
			"style": map[string]any{"size": 0.045, "color": "#FFFFFF", "animation": a}})); err != nil {
			return err
		}
	}

	// 音频：配乐（淡入淡出 + 音量关键帧），人声片段（回音 / 机器人）
	r, err = do("配乐轨", op("add_track", map[string]any{"kind": "audio", "name": "配乐"}))
	if err != nil {
		return err
	}
	total := cur.DurationUs()
	if r, err = do("配乐", op("add_clip", map[string]any{"mediaId": ids["配乐"], "trackId": r[0].TrackID, "startUs": 0, "durationUs": total})); err != nil {
		return err
	}
	bgm := r[0].ClipIDs[0]
	if _, err = do("配乐参数", op("set_clip", map[string]any{"clipId": bgm, "patch": map[string]any{"volume": 0.6, "fadeInUs": 2 * sec, "fadeOutUs": 3 * sec}}),
		op("add_keyframe", map[string]any{"clipId": bgm, "property": "volume", "atUs": 6 * sec, "value": 0.6}),
		op("add_keyframe", map[string]any{"clipId": bgm, "property": "volume", "atUs": 9 * sec, "value": 0.1}),
		op("add_keyframe", map[string]any{"clipId": bgm, "property": "volume", "atUs": 12 * sec, "value": 0.6})); err != nil {
		return err
	}
	r, err = do("人声轨", op("add_track", map[string]any{"kind": "audio", "name": "人声"}))
	if err != nil {
		return err
	}
	voTrack := r[0].TrackID
	for i, v := range []string{"echo", "robot", "chipmunk", "deep"} {
		rr, err := do("人声", op("add_clip", map[string]any{"mediaId": ids["人声"], "trackId": voTrack, "startUs": int64(i) * 3 * sec, "durationUs": 2 * sec}))
		if err != nil {
			return err
		}
		if _, err = do("变声", op("set_clip", map[string]any{"clipId": rr[0].ClipIDs[0], "patch": map[string]any{"voice": v}})); err != nil {
			return err
		}
	}

	// 导出剪映草稿（素材复制进草稿目录，临时目录删掉也能打开）
	if out == "" {
		out = e.JianyingRoot()
	}
	fmt.Println("写入剪映草稿：", out)
	p, _ = e.GetProject(p.ID)
	job, err := e.Export.Enqueue(p.ID, "ui", cut.ExportOptions{Dir: out, Format: "jianying", CopyMedia: true})
	if err != nil {
		return err
	}
	for {
		j, err := e.Export.Get(job.ID)
		if err != nil {
			return err
		}
		switch j.Status {
		case "done":
			fmt.Println()
			fmt.Println("完成：", j.Output)
			fmt.Println()
			fmt.Println("打开剪映，在草稿列表里找「" + p.Name + "」，逐段核对画面上方的标题。")
			fmt.Println("另外核对：")
			fmt.Println("  · 第 1 段上方叠了一个蓝色色块，混合模式应为「正片叠底」")
			fmt.Println("  · 3–9 秒的黄色文字：斜体、字距加大、行距约 1.6 倍、黑色阴影、打字机入场")
			fmt.Println("  · 9 秒起四段文字依次是 弹入 / 弹簧 / 渐显 / 卡拉OK 入场")
			fmt.Println("  · 配乐：2 秒淡入、3 秒淡出，6–12 秒音量先降后升（关键帧）")
			fmt.Println("  · 人声轨四段变声依次是 回音 / 机器人 / 花栗鼠 / 大叔")
			if len(j.Warnings) > 0 {
				fmt.Println()
				fmt.Println("导出提醒（这些没写进草稿，属于预期）：")
				for _, w := range j.Warnings {
					fmt.Println("  · " + w)
				}
			}
			return nil
		case "failed", "canceled":
			return fmt.Errorf("导出失败：%s", j.Error)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func dirExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// pause：在 Windows 上双击运行时，窗口别一闪就关。
func pause() {
	if runtime.GOOS != "windows" {
		return
	}
	fmt.Print("\n按回车键关闭…")
	_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
}
