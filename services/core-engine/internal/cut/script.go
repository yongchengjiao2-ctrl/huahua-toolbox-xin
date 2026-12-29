package cut

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
)

// ---------- 剧本导入 ----------

var (
	reSrtTime = regexp.MustCompile(`^\d{1,2}:\d{2}:\d{2}[,.]\d{1,3}\s*-->`)
	reSrtIdx  = regexp.MustCompile(`^\d+$`)
	reBlank3  = regexp.MustCompile(`\n{3,}`)
)

// ExtractScript 把上传的剧本文件转成纯文本：txt / md / srt / vtt / docx；GBK 编码的 txt 自动转码。
func ExtractScript(name string, data []byte) (string, error) {
	if len(data) == 0 {
		return "", errors.New("文件是空的")
	}
	var text string
	switch strings.ToLower(filepath.Ext(name)) {
	case ".docx":
		t, err := docxText(data)
		if err != nil {
			return "", err
		}
		text = t
	case ".doc":
		return "", errors.New("暂不支持旧版 .doc，请另存为 .docx 或 .txt")
	case ".pdf":
		return "", errors.New("暂不支持 PDF，请复制文字粘贴进来")
	default:
		text = decodeText(data)
		if ext := strings.ToLower(filepath.Ext(name)); ext == ".srt" || ext == ".vtt" {
			text = subtitleText(text)
		}
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = reBlank3.ReplaceAllString(strings.TrimSpace(text), "\n\n")
	if text == "" {
		return "", errors.New("没有读到文字")
	}
	if n := utf8.RuneCountInString(text); n > 50000 {
		return "", errors.New("剧本超过 5 万字，请分段导入")
	}
	return text, nil
}

func decodeText(b []byte) string {
	b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
	if utf8.Valid(b) {
		return string(b)
	}
	if out, err := simplifiedchinese.GB18030.NewDecoder().Bytes(b); err == nil {
		return string(out)
	}
	return string(bytes.ToValidUTF8(b, nil))
}

func subtitleText(s string) string {
	var out []string
	for _, line := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		t := strings.TrimSpace(line)
		if t == "" || t == "WEBVTT" || reSrtIdx.MatchString(t) || reSrtTime.MatchString(t) {
			continue
		}
		out = append(out, t)
	}
	return strings.Join(out, "\n")
}

// docxText 读 word/document.xml：每个段落一行，保留制表和换行。
func docxText(data []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", errors.New("不是有效的 .docx 文件")
	}
	var f *zip.File
	for _, x := range zr.File {
		if x.Name == "word/document.xml" {
			f = x
		}
	}
	if f == nil {
		return "", errors.New("docx 里没有正文")
	}
	rc, err := f.Open()
	if err != nil {
		return "", err
	}
	defer rc.Close()
	dec := xml.NewDecoder(io.LimitReader(rc, 64<<20))
	var sb strings.Builder
	inText := false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", errors.New("docx 内容损坏")
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "t":
				inText = true
			case "tab":
				sb.WriteString("\t")
			case "br", "cr":
				sb.WriteString("\n")
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inText = false
			case "p":
				sb.WriteString("\n")
			}
		case xml.CharData:
			if inText {
				sb.Write(t)
			}
		}
	}
	return sb.String(), nil
}

// ---------- AI 帮写剧本 ----------

var templateBrief = map[string]string{
	"talk":  "口播视频：真人对镜头讲述，开头三秒抛出钩子，观点清晰，结尾引导关注。",
	"sell":  "带货视频：痛点 → 产品卖点（3 个以内）→ 使用场景 → 价格与优惠 → 立即下单的号召。",
	"vlog":  "Vlog：第一人称记录，按时间顺序串起场景，语气轻松，有一两个情绪高点。",
	"mix":   "混剪：节奏感强的短句旁白或标语，每句对应一组画面，适合卡点。",
	"drama": "短剧 / 影视解说：用悬念开场，按情节推进讲述，关键反转处停顿，结尾留钩子。",
	"free":  "短视频：结构清楚、口语化、适合配音。",
}

// WriteScript 用云端模型写剧本：按镜头分段，每段一行旁白，可选在方括号里写画面提示。
func (h *AIHub) WriteScript(ctx context.Context, prompt, template string) (string, float64, error) {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return "", 0, errors.New("先写一句视频要讲什么")
	}
	brief := templateBrief[template]
	if brief == "" {
		brief = templateBrief["free"]
	}
	sys := "你是短视频编剧。按下面的成片类型写一份可直接配音的中文剧本。" + brief +
		"格式：每个镜头一段，先写旁白（口语、短句），需要时在行末用【】写画面提示，例如「今天带你逛遍老城区【街景全景】」。不要标题、不要编号、不要解释。总时长控制在 30–90 秒。"
	var cost float64
	text, err := h.cloudChat(ctx, "", sys, prompt, &cost)
	return text, cost, err
}

// ---------- 存储 ----------

type StorageInfo struct {
	DataDir     string `json:"dataDir"`
	Projects    int    `json:"projects"`
	CacheBytes  int64  `json:"cacheBytes"`  // 缩略图、波形，可清理，用到时自动重建
	PlayBytes   int64  `json:"playBytes"`   // 预览文件，已算在 CacheBytes 里
	AIBytes     int64  `json:"aiBytes"`     // AI 生成的配音 / 图片，被草稿引用，不清理
	UploadBytes int64  `json:"uploadBytes"` // 浏览器里选的素材，存在 uploads
	UnusedBytes int64  `json:"unusedBytes"` // 其中没有草稿在用的
}

func dirSize(p string) int64 {
	var n int64
	_ = filepath.WalkDir(p, func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if fi, err := d.Info(); err == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}

func (e *Engine) StorageInfo() StorageInfo {
	st := StorageInfo{DataDir: e.DataDir}
	ents, _ := os.ReadDir(filepath.Join(e.DataDir, "projects"))
	for _, ent := range ents {
		if !ent.IsDir() {
			continue
		}
		st.Projects++
		st.CacheBytes += dirSize(e.cacheDir(ent.Name()))
		st.AIBytes += dirSize(filepath.Join(e.ProjectDir(ent.Name()), "ai"))
	}
	_, st.PlayBytes = e.playFiles()
	st.UploadBytes = dirSize(e.uploadRoot())
	unused, _ := e.unusedUploads()
	for _, f := range unused {
		if fi, err := os.Stat(f); err == nil {
			st.UnusedBytes += fi.Size()
		}
	}
	return st
}

// ClearCache 删除所有草稿的缩略图、波形和预览文件，返回释放的字节数。
func (e *Engine) ClearCache() (int64, error) {
	e.StopPlayJobs("") // 正在写的预览文件先停下，不然删不掉
	var freed int64
	ents, _ := os.ReadDir(filepath.Join(e.DataDir, "projects"))
	for _, ent := range ents {
		if !ent.IsDir() {
			continue
		}
		dir := e.cacheDir(ent.Name())
		n := dirSize(dir)
		if err := os.RemoveAll(dir); err != nil {
			return freed, err
		}
		freed += n
	}
	e.sayPlay(e.Active()) // 预览文件也清掉了，播放器重新来问
	return freed, nil
}
