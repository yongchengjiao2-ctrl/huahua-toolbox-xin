package cut

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// MediaDetail 是检查器「素材信息」页的内容：文件、编码、画面与声音参数，以及在时间线上用了几次。
type MediaDetail struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Path       string  `json:"path"`
	Kind       string  `json:"kind"`
	Exists     bool    `json:"exists"`
	SizeBytes  int64   `json:"sizeBytes"`
	ModTime    string  `json:"modTime,omitempty"`
	DurationUs int64   `json:"durationUs"`
	Width      int     `json:"width,omitempty"`
	Height     int     `json:"height,omitempty"`
	FPS        float64 `json:"fps,omitempty"`
	Container  string  `json:"container,omitempty"`
	VCodec     string  `json:"vcodec,omitempty"`
	PixFmt     string  `json:"pixFmt,omitempty"`
	Rotate     int     `json:"rotate,omitempty"`
	ACodec     string  `json:"acodec,omitempty"`
	SampleRate int     `json:"sampleRate,omitempty"`
	Channels   int     `json:"channels,omitempty"`
	BitRate    int64   `json:"bitRate,omitempty"` // bit/s
	Source     string  `json:"source,omitempty"`
	Uses       int     `json:"uses"`
}

func parseRate(r string) float64 {
	a, b, ok := strings.Cut(r, "/")
	n, _ := strconv.ParseFloat(a, 64)
	if !ok {
		return n
	}
	d, _ := strconv.ParseFloat(b, 64)
	if d == 0 {
		return 0
	}
	return n / d
}

func (e *Engine) MediaDetail(ctx context.Context, projectID, mediaID string) (*MediaDetail, error) {
	p, err := e.GetProject(projectID)
	if err != nil {
		return nil, err
	}
	m := p.FindMedia(mediaID)
	if m == nil {
		return nil, os.ErrNotExist
	}
	d := &MediaDetail{ID: m.ID, Name: m.Name, Path: m.Path, Kind: m.Kind, DurationUs: m.DurationUs, Width: m.Width, Height: m.Height, Source: m.Source}
	for _, t := range p.Tracks {
		for _, c := range t.Clips {
			if c.MediaID == m.ID {
				d.Uses++
			}
		}
	}
	st, err := os.Stat(m.Path)
	if err != nil {
		return d, nil
	}
	d.Exists, d.SizeBytes, d.ModTime = true, st.Size(), st.ModTime().Format("2006-01-02 15:04")
	fp := e.FFmpeg.FFprobePath
	if fp == "" {
		return d, nil
	}
	cmd := exec.CommandContext(ctx, fp, "-v", "error", "-print_format", "json", "-show_streams", "-show_format", m.Path)
	hideWindow(cmd)
	b, err := cmd.Output()
	if err != nil {
		return d, nil
	}
	var r struct {
		Streams []struct {
			CodecType    string `json:"codec_type"`
			CodecName    string `json:"codec_name"`
			PixFmt       string `json:"pix_fmt"`
			AvgFrameRate string `json:"avg_frame_rate"`
			RFrameRate   string `json:"r_frame_rate"`
			SampleRate   string `json:"sample_rate"`
			Channels     int    `json:"channels"`
		} `json:"streams"`
		Format struct {
			FormatName string `json:"format_name"`
			BitRate    string `json:"bit_rate"`
		} `json:"format"`
	}
	if json.Unmarshal(b, &r) != nil {
		return d, nil
	}
	// ffprobe 给的是一串别名（mov,mp4,m4a,3gp,…），优先取和扩展名一致的那个
	names := strings.Split(r.Format.FormatName, ",")
	d.Container = names[0]
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(d.Path)), ".")
	for _, n := range names {
		if n == ext {
			d.Container = n
		}
	}
	d.BitRate, _ = strconv.ParseInt(r.Format.BitRate, 10, 64)
	for _, s := range r.Streams {
		switch s.CodecType {
		case "video":
			if d.VCodec != "" {
				continue
			}
			d.VCodec, d.PixFmt = s.CodecName, s.PixFmt
			if m.Kind == "video" {
				d.FPS = parseRate(s.AvgFrameRate)
				if d.FPS <= 0 {
					d.FPS = parseRate(s.RFrameRate)
				}
			}
		case "audio":
			if d.ACodec != "" {
				continue
			}
			d.ACodec, d.Channels = s.CodecName, s.Channels
			d.SampleRate, _ = strconv.Atoi(s.SampleRate)
		}
	}
	if info, err := e.probeSrc(ctx, m.Path); err == nil {
		d.Rotate = info.Rotate
		if m.Kind == "video" && info.W > 0 && info.H > 0 {
			d.Width, d.Height = info.W, info.H
		}
	}
	return d, nil
}
