package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/runtimehub"
)

// Isolate each run so an existing EP file cannot be reported as a new download.
// The final extension is chosen by yt-dlp after merging or extracting audio.
func saveWithYtDlp(ctx context.Context, exe, link, base string, audio bool) (string, int64, error) {
	if exe == "" {
		return "", 0, fmt.Errorf("未找到 yt-dlp 下载组件，请安装完整客户端")
	}
	dir, err := os.MkdirTemp(filepath.Dir(base), ".video-*")
	if err != nil {
		return "", 0, err
	}
	defer os.RemoveAll(dir)
	cookies, cleanup := ytdlpCookieArgs(detectVideoPlatform(link).Key)
	defer cleanup()
	args := []string{"--ignore-config", "--encoding", "utf-8", "--no-playlist", "--no-progress", "--no-warnings", "--no-simulate", "--print", "after_move:filepath", "-o", strings.ReplaceAll(dir, "%", "%%") + string(os.PathSeparator) + "media.%(ext)s"}
	args = append(args, cookies...)
	args = append(args, proxyArgs(ctx)...)
	args = append(args, domesticArgs(mediaPlatform(ctx, link))...)
	if ff, _, ok := runtimehub.ResolveFFmpegPath(); ok && ff != "" {
		args = append(args, "--ffmpeg-location", ff)
	}
	if audio {
		args = append(args, "-x", "--audio-format", "mp3")
	} else {
		args = append(args, "--merge-output-format", "mp4")
	}
	cctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(cctx, exe, append(args, link)...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if cctx.Err() != nil {
			return "", 0, fmt.Errorf("下载已取消或超时")
		}
		msg := strings.ToLower(stderr.String())
		switch {
		case strings.Contains(msg, "ffmpeg"):
			return "", 0, fmt.Errorf("请检查 FFmpeg 是否已安装并可用")
		case strings.Contains(msg, "unsupported url"):
			return "", 0, fmt.Errorf("下载组件暂不支持此链接，请复制视频播放页链接")
		case strings.Contains(msg, "cookies") || strings.Contains(msg, "sign in"):
			plat := detectVideoPlatform(link).Key
			if _, canLogin := loginPlatforms[plat]; canLogin {
				switch videoLoginState(plat) {
				case loginExpired:
					return "", 0, newVideoFailure(failLoginExpired, plat)
				case loginNone, loginGuest:
					return "", 0, &videoFailure{code: failLoginRequired, platform: plat, msg: "平台要求登录后才能下载，请点「登录」，登录后会自动重试"}
				}
			}
			return "", 0, fmt.Errorf("请检查平台登录状态和视频访问权限")
		}
		return "", 0, fmt.Errorf("下载组件执行失败，请检查网络和视频访问权限（%v）", err)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	path := strings.TrimSpace(lines[len(lines)-1])
	ext := filepath.Ext(path)
	expected, _ := filepath.Abs(filepath.Join(dir, "media"+ext))
	switch strings.ToLower(ext) {
	case ".mp4", ".mov", ".webm", ".mkv", ".flv", ".ts", ".m4v", ".mp3", ".aac", ".ogg", ".opus", ".m4a", ".wav", ".flac":
	default:
		return "", 0, fmt.Errorf("下载组件没有返回支持的音视频格式")
	}
	if path != expected || audio && ext != ".mp3" {
		return "", 0, fmt.Errorf("下载组件未返回预期的媒体文件")
	}
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() == 0 {
		return "", 0, fmt.Errorf("未找到下载的媒体文件")
	}
	dst := availableMediaPath(base + ext)
	if err := os.Rename(path, dst); err != nil {
		return "", 0, err
	}
	return dst, fi.Size(), nil
}

// Keep earlier downloads when a different clip has the same title and episode.
func availableMediaPath(path string) string {
	ext := filepath.Ext(path)
	candidate := path
	for i := 2; ; i++ {
		if _, err := os.Lstat(candidate); err != nil {
			return candidate
		}
		candidate = fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(path, ext), i, ext)
	}
}
