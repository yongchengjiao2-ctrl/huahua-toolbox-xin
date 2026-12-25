package cutgw

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"huahua-toolbox/core-engine/internal/speech"
)

// Recognition runs on the desktop. The operator may only choose where the
// desktop downloads it from; every file is checked against a fixed SHA-256.

type speechSettings struct {
	Mirror string `json:"mirror"`
}

var speechMu sync.Mutex

func (g *Gateway) speechFile() string {
	return filepath.Join(filepath.Dir(g.store.path), "speech.json")
}

func (g *Gateway) speechMirror() string {
	speechMu.Lock()
	defer speechMu.Unlock()
	var v speechSettings
	b, err := os.ReadFile(g.speechFile())
	if err != nil || json.Unmarshal(b, &v) != nil || v.Mirror != "" && speech.ValidMirror(v.Mirror) != nil {
		return ""
	}
	return v.Mirror
}

func (g *Gateway) speechAdmin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	switch r.Method {
	case http.MethodGet:
	case http.MethodPut:
		var in speechSettings
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		d.DisallowUnknownFields()
		if d.Decode(&in) != nil || d.Decode(new(any)) != io.EOF {
			apiError(w, 400, "invalid", "格式错误")
			return
		}
		if in.Mirror = strings.TrimRight(strings.TrimSpace(in.Mirror), "/"); in.Mirror != "" {
			if err := speech.ValidMirror(in.Mirror); err != nil {
				apiError(w, 400, "invalid", err.Error())
				return
			}
		}
		b, _ := json.Marshal(in)
		speechMu.Lock()
		tmp := g.speechFile() + ".tmp"
		err := os.WriteFile(tmp, b, 0o600)
		if err == nil {
			err = os.Rename(tmp, g.speechFile())
		}
		speechMu.Unlock()
		if err != nil {
			apiError(w, 500, "save", "没有保存成功，请检查磁盘空间")
			return
		}
	default:
		apiError(w, 405, "method", "不支持该操作")
		return
	}
	type file struct {
		Path string `json:"path"`
		Size int64  `json:"size"`
		SHA  string `json:"sha256"`
		For  string `json:"for"`
	}
	files := []file{}
	for _, p := range []struct{ platform, label string }{{"windows/amd64", "Windows 识别程序"}, {"darwin/arm64", "macOS 识别程序"}, {"linux/amd64", "Linux 识别程序"}} {
		packs, _ := speech.Packs(p.platform, false)
		files = append(files, file{packs[0].Path, packs[0].Size, packs[0].SHA256, p.label})
	}
	packs, _ := speech.Packs("linux/amd64", true)
	for i, v := range packs[1:] {
		files = append(files, file{v.Path, v.Size, v.SHA256, []string{"识别模型", "断句", "英文增强（可选）"}[i]})
	}
	writeJSON(w, 200, map[string]any{"mirror": g.speechMirror(), "defaultBase": speech.DefaultBase, "files": files, "readOnly": g.MCPOnly()})
}
