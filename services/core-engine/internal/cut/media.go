package cut

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func (e *Engine) cacheDir(projectID string) string {
	return filepath.Join(e.ProjectDir(projectID), "cache")
}

func (e *Engine) mediaFor(projectID, mediaID string) (*Media, error) {
	p, err := e.GetProject(projectID)
	if err != nil {
		return nil, err
	}
	m := p.FindMedia(mediaID)
	if m == nil {
		return nil, errors.New("素材不存在")
	}
	return m, nil
}

// cacheID 是缓存里认这份素材用的名字；同一路径的文件换了内容就换一个。
func (m *Media) cacheID() string {
	if m.Edition == 0 {
		return m.Path
	}
	return fmt.Sprintf("%s#%d", m.Path, m.Edition)
}

func cacheKey(parts ...string) string {
	h := sha1.Sum([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(h[:8])
}

// Thumbnail 抽取 atUs 处的画面（jpg，按高度缩放），带磁盘缓存。
func (e *Engine) Thumbnail(ctx context.Context, projectID, mediaID string, atUs int64, height int) (string, error) {
	m, err := e.mediaFor(projectID, mediaID)
	if err != nil {
		return "", err
	}
	if m.Kind == "image" {
		return m.Path, nil
	}
	if m.Kind != "video" {
		return "", errors.New("音频没有画面")
	}
	if height <= 0 || height > 1080 {
		height = 180
	}
	atUs = max(0, min(atUs, m.DurationUs-1)) // 超出片尾的取最后一刻，不能取成开头
	// 量化到 0.25 秒，提高缓存命中
	atUs = atUs / (Second / 4) * (Second / 4)
	out := filepath.Join(e.cacheDir(projectID), "thumb", cacheKey(m.cacheID(), fmt.Sprint(atUs), fmt.Sprint(height))+".jpg")
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, seekTime(20*time.Second, m.DurationUs))
	defer cancel()
	tmp := strings.TrimSuffix(out, ".jpg") + "." + newID("t") + ".jpg" // 写完再改名：中途取消不会留下半张图
	defer os.Remove(tmp)
	for _, back := range []int64{0, Second / 2, 2 * Second} { // 声音比画面长时，片尾可能没有画面，往前找一点
		cmd := exec.CommandContext(ctx, e.FFmpeg.FFmpegPath, "-hide_banner", "-loglevel", "error", "-ss", fmt.Sprintf("%.3f", float64(max(0, atUs-back))/1e6), "-i", m.Path,
			"-frames:v", "1", "-vf", fmt.Sprintf("scale=-2:%d:out_range=pc,format=yuvj420p", height), "-q:v", "4", "-y", tmp)
		hideWindow(cmd)
		var log bytes.Buffer
		cmd.Stdout, cmd.Stderr = &log, &log
		start := startQuiet
		if height >= 720 { // 播放器等着垫的画面
			start = startOwned
		}
		err := start(cmd)
		if err == nil {
			err = cmd.Wait()
		}
		if b := log.Bytes(); err != nil {
			return "", fmt.Errorf("抽帧失败: %s", strings.TrimSpace(string(b)))
		}
		if _, err := os.Stat(tmp); err == nil {
			break
		}
	}
	if err := os.Rename(tmp, out); err != nil {
		if _, had := os.Stat(out); had != nil { // Windows 上别的请求可能刚写好并正在读
			return "", errors.New("抽帧失败，这一刻没有画面")
		}
	}
	return out, nil
}

func f32ToBytes(v []float32) []byte {
	b := make([]byte, len(v)*4)
	for i, f := range v {
		binary.LittleEndian.PutUint32(b[i*4:], math.Float32bits(f))
	}
	return b
}

func bytesToF32(b []byte) []float32 {
	v := make([]float32, len(b)/4)
	for i := range v {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return v
}

// mediaExts 是扫描文件夹时会认作素材的后缀。其中 gif、heic、tiff 还不能用，会说明原因。
var mediaExts = map[string]bool{
	".mp4": true, ".mov": true, ".mkv": true, ".avi": true, ".webm": true, ".m4v": true, ".flv": true, ".wmv": true, ".mts": true, ".m2ts": true, ".ts": true, ".3gp": true, ".mpg": true, ".mpeg": true,
	".mp3": true, ".wav": true, ".m4a": true, ".aac": true, ".flac": true, ".ogg": true, ".opus": true, ".wma": true,
	".jpg": true, ".jpeg": true, ".png": true, ".webp": true, ".bmp": true, ".gif": true, ".heic": true, ".tif": true, ".tiff": true,
}

// networkPath：网络共享或映射的网络盘。
func networkPath(p string) bool {
	return strings.HasPrefix(p, `\\`) || strings.HasPrefix(p, "//") || mappedDrive(p)
}
