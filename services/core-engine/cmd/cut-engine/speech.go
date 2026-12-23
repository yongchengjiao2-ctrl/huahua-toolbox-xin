package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"time"

	"huahua-toolbox/core-engine/internal/speech"
)

// 本机语音识别的命令行：
//
//	cut-engine speech install [--data DIR] [--english] [--mirror URL]            提前装好
//	cut-engine speech pack --out FILE [--platform windows/amd64] [--english]     做离线包
//	cut-engine speech import FILE                                               安装离线包
//	cut-engine speech status
//	cut-engine speech recognize FILE                                            识别一个文件，输出 JSON
func runSpeech(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "用法：cut-engine speech install | pack | import | status | recognize")
		return 2
	}
	set := flag.NewFlagSet("speech", flag.ExitOnError)
	data := set.String("data", defaultDataDir(), "数据目录")
	english := set.Bool("english", false, "包含可选的英文增强（再下载 482 MB）")
	mirror := set.String("mirror", os.Getenv("HUAHUA_SPEECH_MIRROR"), "下载地址，默认从 GitHub 下载")
	out := set.String("out", "", "离线包文件名")
	platform := set.String("platform", speech.ThisPlatform(), "离线包给哪个系统用：windows/amd64、darwin/arm64、linux/amd64")
	action, rest := args[0], args[1:]
	file := ""
	if (action == "import" || action == "recognize") && len(rest) > 0 {
		file, rest = rest[0], rest[1:]
	}
	_ = set.Parse(rest)
	fail := func(err error) int { fmt.Fprintln(os.Stderr, "\n没有成功："+err.Error()); return 1 }
	if *mirror != "" {
		if err := speech.ValidMirror(*mirror); err != nil {
			return fail(err)
		}
	}
	m := speech.New(filepath.Join(*data, "speech"))
	m.Mirror = func() string { return *mirror }
	m.Changed = func(s speech.Status) {
		if s.Total > 0 && s.Done < s.Total {
			fmt.Fprintf(os.Stderr, "\r正在下载 %d / %d MB   ", s.Done/1000000, s.Total/1000000)
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	switch action {
	case "install":
		if err := m.InstallWait(ctx, *english); err != nil {
			return fail(err)
		}
		if *english {
			if err := m.Use(speech.EngineEnglish); err != nil {
				return fail(err)
			}
		}
		fmt.Fprintln(os.Stderr, "\n本机语音识别装好了："+m.Status().Dir)
	case "pack":
		if *out == "" {
			return fail(fmt.Errorf("请用 --out 指定文件名"))
		}
		f, err := os.Create(*out)
		if err != nil {
			return fail(err)
		}
		err = m.WritePack(ctx, *platform, *english, f)
		if e := f.Close(); err == nil {
			err = e
		}
		if err != nil {
			_ = os.Remove(*out)
			return fail(err)
		}
		fmt.Fprintln(os.Stderr, "\n离线包做好了："+*out)
	case "import":
		f, err := os.Open(file)
		if err != nil {
			return fail(err)
		}
		defer f.Close()
		if err := m.Import(f); err != nil {
			return fail(err)
		}
		fmt.Fprintln(os.Stderr, "离线包装好了")
	case "status":
		b, _ := json.MarshalIndent(m.Status(), "", "  ")
		fmt.Println(string(b))
	case "recognize":
		ffmpeg, err := exec.LookPath("ffmpeg")
		if err != nil {
			return fail(err)
		}
		begin := time.Now()
		got, err := m.Recognize(ctx, speech.Input{FFmpeg: ffmpeg, Path: file})
		if err != nil {
			return fail(err)
		}
		b, _ := json.Marshal(got)
		fmt.Println(string(b))
		fmt.Fprintf(os.Stderr, "用了 %.1f 秒\n", time.Since(begin).Seconds())
	default:
		return fail(fmt.Errorf("没有这个命令：%s", action))
	}
	return 0
}
