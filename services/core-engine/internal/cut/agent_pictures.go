package cut

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"strings"

	"huahua-toolbox/core-engine/internal/cutjob"
)

// 各家模型对图片张数和大小的限制不一样，也查不到。先照常发；被拒了就逐级收紧再发，同一轮不会重复扣费。

// 每一级：最多几张图，长边最多多少像素。
var pictureSteps = []struct{ sheets, edge int }{{0, 0}, {4, 1440}, {1, 1440}, {1, 1024}, {1, 640}, {1, 384}}

func (s *agentSession) squeeze() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Squeeze+1 >= len(pictureSteps) {
		return false
	}
	s.Squeeze++
	return true
}

// squeezePictures 把请求里的图拼成几张。每一格左上角标序号，说明文字写清每一格是什么。
func squeezePictures(req *cutjob.AgentRequest, level int) {
	if level <= 0 {
		return
	}
	step := pictureSteps[min(level, len(pictureSteps)-1)]
	var from []*cutjob.AgentResult
	if req.Overview != nil {
		from = append(from, req.Overview)
	}
	for i := range req.Rounds {
		for j := range req.Rounds[i].Results {
			from = append(from, &req.Rounds[i].Results[j])
		}
	}
	type tile struct {
		img   image.Image
		owner *cutjob.AgentResult
	}
	var tiles []tile
	for _, r := range from {
		for _, v := range r.Images {
			if img, _, err := image.Decode(bytes.NewReader(v.Data)); err == nil {
				tiles = append(tiles, tile{img, r})
			}
		}
		r.Images = nil
	}
	per := (len(tiles) + step.sheets - 1) / step.sheets
	for at := 0; at < len(tiles); at += per {
		group := tiles[at:min(at+per, len(tiles))]
		holder := group[len(group)-1].owner
		edge := step.edge
		if len(group) > 1 {
			edge /= 2
		}
		if len(group) > 4 {
			edge = step.edge / 3
		}
		imgs, labels := make([]image.Image, len(group)), make([]string, len(group))
		for i, t := range group {
			labels[i] = fmt.Sprint(i + 1)
			imgs[i] = shrink(t.img, max(edge, 160))
			if len(group) > 1 {
				where := "后面那张拼图"
				if t.owner == holder {
					where = "这张拼图"
				}
				t.owner.Text = noted(t.owner.Text, fmt.Sprintf("画面在%s左上角标着 %d 的那一格", where, i+1))
			}
		}
		sheet := imgs[0]
		if len(imgs) > 1 {
			sheet = sheetOf(imgs, labels, 2+len(imgs)/5)
		}
		if b, err := encodeJPEG(shrink(sheet, step.edge)); err == nil {
			holder.Images = []cutjob.AgentImage{{MIME: "image/jpeg", Data: b}}
		}
	}
}

// noted 在工具结果里补一句说明。结果是 JSON 时加成一个字段，仍然能解析。
func noted(text, note string) string {
	if body, ok := strings.CutSuffix(strings.TrimSpace(text), "}"); ok && json.Valid([]byte(text)) {
		raw, _ := json.Marshal(note)
		sep := ","
		if strings.TrimSpace(body) == "{" {
			sep = ""
		}
		return body + sep + `"pictureNote":` + string(raw) + "}"
	}
	return text + "（" + note + "）"
}

// shrink 缩到长边不超过 edge，按面积平均，文字和角标不会断线。
func shrink(src image.Image, edge int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if max(w, h) <= edge || w == 0 || h == 0 {
		return src
	}
	nw, nh := max(1, w*edge/max(w, h)), max(1, h*edge/max(w, h))
	out := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := range nh {
		y0, y1 := y*h/nh, max(y*h/nh+1, (y+1)*h/nh)
		for x := range nw {
			x0, x1 := x*w/nw, max(x*w/nw+1, (x+1)*w/nw)
			var r, g, bl, n uint32
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					cr, cg, cb, _ := src.At(b.Min.X+sx, b.Min.Y+sy).RGBA()
					r, g, bl, n = r+cr>>8, g+cg>>8, bl+cb>>8, n+1
				}
			}
			i := out.PixOffset(x, y)
			out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3] = uint8(r/n), uint8(g/n), uint8(bl/n), 255
		}
	}
	return out
}
