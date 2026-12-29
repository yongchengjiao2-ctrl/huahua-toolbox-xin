package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const workerEpisode = "huahua310:"

type videoWorker struct {
	cmd    *exec.Cmd
	input  io.WriteCloser
	output *json.Decoder
}

type workerReply struct {
	Title    string           `json:"title"`
	Episodes []scannedEpisode `json:"episodes"`
	File     string           `json:"file"`
	Error    string           `json:"error"`
	Code     string           `json:"code"`
}

var downloaderWorker videoWorker
var workerBusy = make(chan struct{}, 1)
var invokeVideoWorker = runVideoWorker
var errWorkerMissing = errors.New("下载组件不可用，请重新扫描")

var workerExecutable = func() string {
	exe, err := os.Executable()
	if err != nil || videoDataDir == "" {
		return ""
	}
	path := filepath.Join(filepath.Dir(exe), "tools", "tiktok-drama-downloader", "TikTokDramaDownloader.exe")
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
		return path
	}
	return ""
}

func (worker *videoWorker) start(exe string) error {
	profile, err := filepath.Abs(filepath.Join(videoDataDir, "video-worker"))
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, "--toolbox-worker", "--data-dir", profile)
	cmd.Dir = filepath.Dir(exe)
	input, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		input.Close()
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	worker.cmd, worker.input, worker.output = cmd, input, json.NewDecoder(output)
	return nil
}

func runVideoWorker(ctx context.Context, link string, episode int, dir string, audio bool) (workerReply, error) {
	var reply workerReply
	exe := workerExecutable()
	platform := detectVideoPlatform(link).Key
	if exe == "" || platform == "other" || !isHTTPURL(link) {
		return reply, errWorkerMissing
	}
	limit := 2 * time.Minute
	if episode > 0 {
		limit = 12 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	select {
	case workerBusy <- struct{}{}:
		defer func() { <-workerBusy }()
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return reply, newVideoFailure(failTimeout, platform)
		}
		return reply, ctx.Err()
	}
	worker := &downloaderWorker
	if worker.cmd == nil {
		if err := worker.start(exe); err != nil {
			return reply, err
		}
	}
	request := map[string]any{"url": link, "platform": platform, "episode": episode, "directory": dir, "audioOnly": audio, "domains": loginPlatforms[platform]}
	if proxy, ok := ctx.Value(videoProxyKey{}).(*url.URL); ok {
		request["proxy"] = proxy.String()
	}
	var cookies []videoCookie
	for _, cookie := range loadVideoCookies(platform) {
		if cookieDomainAllowed(platform, cookie.Domain) && (cookie.Expires <= 0 || cookie.Expires > float64(time.Now().Unix())) {
			cookies = append(cookies, cookie)
		}
	}
	request["cookies"] = cookies
	cmd := worker.cmd
	stopped := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { _ = cmd.Process.Kill(); close(stopped) })
	err := json.NewEncoder(worker.input).Encode(request)
	if err == nil {
		err = worker.output.Decode(&reply)
	}
	if !stop() {
		<-stopped
		err = ctx.Err()
	}
	if err != nil {
		// 只在等到超时时提示超时；用户主动停止时保持原样
		timedOut := errors.Is(err, context.DeadlineExceeded)
		worker.input.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		*worker = videoWorker{}
		if timedOut {
			return reply, newVideoFailure(failTimeout, platform)
		}
		return reply, fmt.Errorf("下载引擎中断: %w", err)
	}
	if reply.Error != "" || reply.Code != "" {
		return reply, workerFailure(platform, reply, cookies)
	}
	return reply, nil
}

func scanWithWorker(ctx context.Context, mode, ytDlp, link string) (string, []scannedEpisode, error) {
	platform := detectVideoPlatform(link).Key
	// Native short-drama scans preserve the signed media URL and original
	// episode identity. A generic worker token discards both.
	if platform == "tiktok" {
		if u, err := url.Parse(link); err == nil && dramaPath.MatchString(u.Path) {
			return scanVideoLink(ctx, ytDlp, link)
		}
	}
	if mode == "server" || platform == "other" || (platform == "tiktok" && reTikTokVideo.MatchString(link)) || strings.HasSuffix(strings.ToLower(strings.SplitN(link, "?", 2)[0]), ".mp4") {
		return scanVideoLink(ctx, ytDlp, link)
	}
	reply, err := invokeVideoWorker(ctx, link, 0, "", false)
	if err != nil || len(reply.Episodes) == 0 {
		if ctx.Err() != nil {
			return "", nil, ctx.Err()
		}
		title, episodes, fallbackErr := scanVideoLink(ctx, ytDlp, link)
		if fallbackErr != nil && err != nil && !errors.Is(err, errWorkerMissing) {
			fallbackErr = fmt.Errorf("%w；%w", err, fallbackErr)
		}
		return title, episodes, fallbackErr
	}
	for index := range reply.Episodes {
		ep := &reply.Episodes[index]
		ep.URL = link
		ep.PlayURL = workerEpisode + strconv.Itoa(ep.Index)
		ep.MediaPlatform = platform
	}
	return reply.Title, reply.Episodes, nil
}

func saveWorkerEpisode(ctx context.Context, link, token, base string, audio bool) (string, int64, error) {
	number, err := strconv.Atoi(strings.TrimPrefix(token, workerEpisode))
	if err != nil || number < 1 {
		return "", 0, errors.New("分集编号无效，请重新扫描")
	}
	root, err := filepath.Abs(filepath.Dir(base))
	if err != nil {
		return "", 0, err
	}
	dir, err := os.MkdirTemp(root, ".video-*")
	if err != nil {
		return "", 0, err
	}
	defer os.RemoveAll(dir)
	reply, err := invokeVideoWorker(ctx, link, number, dir, audio)
	if err != nil {
		return "", 0, err
	}
	ext := ".mp4"
	if audio {
		ext = ".mp3"
	}
	rel, err := filepath.Rel(dir, reply.File)
	if err != nil || !filepath.IsLocal(rel) || !strings.EqualFold(filepath.Ext(rel), ext) {
		return "", 0, errors.New("下载结果路径无效")
	}
	info, err := os.Lstat(reply.File)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return "", 0, errors.New("下载结果为空")
	}
	dst := availableMediaPath(base + ext)
	if err := os.Rename(reply.File, dst); err != nil {
		return "", 0, err
	}
	return dst, info.Size(), nil
}
