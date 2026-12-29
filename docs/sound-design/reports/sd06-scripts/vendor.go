//go:build ignore

// SD-06 用的假供应商和假存储桶。正式的 core-engine 一行不改，只在隔离的挂载空间里把
// 供应商和存储的域名指到 127.0.0.1（见 rig.sh），所以假密钥、提示词、画面都真的走一遍正式代码。
// 声音由仓库里的 soundmock 合成。每个收到的请求都逐条写进日志，供核对重复提交、隐私和泄露。
//
// 单笔的结果写在提示词里：[[id=x g=ok|reject|uncertain|cut|echo|silent s=ok|reject|once|uncertain|cut|echo q=voice,music d=300]]
// 拆分任务没有提示词，先 POST /fault {"sha":…, "s":…} 登记。
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/soundgw"
	"huahua-toolbox/core-engine/internal/soundgw/soundmock"
)

type fault struct {
	ID    string `json:"id"`
	G     string `json:"g"`
	S     string `json:"s"`
	Quiet string `json:"q"`
	Delay int64  `json:"d"`
	dur   int64
	full  []byte // 加记号之前的声音
}

var (
	mu      sync.Mutex
	base    = fault{G: "ok", S: "ok", Delay: 200}
	objects = map[string][]byte{} // 假桶
	audios  = map[string][]byte{}
	bySHA   = map[string]fault{}
	once    = map[string]bool{}
	seq     int
	out     *os.File
	keep    string
	mock    = soundmock.NewProvider(soundmock.Faults{Generate: "ok", Split: "ok"})
	names   = map[string]soundgw.Kind{"特殊音效": soundgw.FX, "拟音": soundgw.Foley, "音乐": soundgw.Music, "人声": soundgw.Voice, "环境声": soundgw.Ambience}
	marker  = regexp.MustCompile(`\[\[([^\]]*)\]\]`)
	seconds = regexp.MustCompile(`为这段 ([0-9.]+) 秒`)
	nth     = regexp.MustCompile(`第 \d+ 条：([^（]+)（`)
)

func note(v map[string]any) {
	v["at"] = time.Now().UnixMilli()
	b, _ := json.Marshal(v)
	mu.Lock()
	out.Write(append(b, '\n'))
	mu.Unlock()
}
func sum(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func say(w http.ResponseWriter, code int, s string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	io.WriteString(w, s)
}

func bucket(w http.ResponseWriter, r *http.Request) {
	q, k := r.URL.Query(), strings.TrimPrefix(r.URL.Path, "/")
	switch {
	case q.Has("versioning"):
		say(w, 200, `{}`)
	case q.Has("acl"):
		say(w, 200, `{"Owner":{"ID":"o"},"Grants":[{"Grantee":{"Type":"CanonicalUser","ID":"o"},"Permission":"FULL_CONTROL"}]}`)
	case q.Has("policy"):
		say(w, 404, `{"Code":"NoSuchBucketPolicy"}`)
	case r.Method == "PUT":
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		objects[k] = b
		mu.Unlock()
		if keep != "" {
			_ = os.WriteFile(filepath.Join(keep, sum(b)[:16]+".mp4"), b, 0o600)
		}
		note(map[string]any{"kind": "put", "host": r.Host, "key": k, "sha": sum(b), "bytes": len(b), "headers": r.Header})
		w.WriteHeader(200)
	case r.Method == "DELETE":
		mu.Lock()
		delete(objects, k)
		mu.Unlock()
		note(map[string]any{"kind": "delete", "key": k})
		w.WriteHeader(204)
	default:
		mu.Lock()
		var list []map[string]string
		for k := range objects {
			list = append(list, map[string]string{"Key": k})
		}
		mu.Unlock()
		b, _ := json.Marshal(map[string]any{"Contents": list})
		say(w, 200, string(b))
	}
}

func parse(s string) fault {
	mu.Lock()
	f := base
	mu.Unlock()
	if m := marker.FindStringSubmatch(s); m != nil {
		for _, p := range strings.Fields(m[1]) {
			k, v, _ := strings.Cut(p, "=")
			switch k {
			case "id":
				f.ID = v
			case "g":
				f.G = v
			case "s":
				f.S = v
			case "q":
				f.Quiet = v
			case "d":
				f.Delay, _ = strconv.ParseInt(v, 10, 64)
			}
		}
	}
	return f
}

func generate(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	var in struct {
		Model   string
		Content []struct {
			Type, Text string
			Video      struct{ URL string } `json:"video_url"`
			Audio      struct{ URL string } `json:"audio_url"`
		}
	}
	_ = json.Unmarshal(raw, &in)
	prompt, video, wav := "", "", []byte(nil)
	for _, c := range in.Content {
		if c.Type == "text" {
			prompt = c.Text
		}
		if c.Video.URL != "" {
			video = c.Video.URL
		}
		if c.Audio.URL != "" {
			_, b64, _ := strings.Cut(c.Audio.URL, ",")
			wav, _ = base64.StdEncoding.DecodeString(b64)
		}
	}
	ctx, step, how := context.Background(), "generate", ""
	var f fault
	var list []soundgw.Audio
	var kinds []soundgw.Kind
	sha := ""
	if wav == nil {
		f = parse(prompt)
		how = f.G
		s, _ := strconv.ParseFloat(seconds.FindStringSubmatch(prompt)[1], 64)
		f.dur = int64(s*1e6 + 0.5)
		_, rest, _ := strings.Cut(prompt, "只包含：")
		rest, _, _ = strings.Cut(rest, "。\n")
		for _, p := range strings.Split(rest, "；") {
			n, _, _ := strings.Cut(p, "（")
			kinds = append(kinds, names[n])
		}
		a, _ := mock.Generate(ctx, soundgw.GenerateInput{Kinds: kinds, DurationUs: f.dur})
		if how == "silent" {
			clear(a.Data[44:])
		}
		f.full = bytes.Clone(a.Data)
		for i, c := range sum([]byte(f.ID))[:16] { // 开头是静音，写进听不见的记号，让每一单的声音都不同
			if how != "silent" {
				a.Data[44+i*2] ^= byte(c) & 3
			}
		}
		sha = sum(a.Data)
		mu.Lock()
		bySHA[sha] = f
		mu.Unlock()
		list = []soundgw.Audio{a}
	} else {
		step, sha = "split", sum(wav)
		mu.Lock()
		var ok bool
		if f, ok = bySHA[sha]; !ok {
			f = base
		}
		how = f.S
		if how == "once" {
			how = "ok"
			if !once[sha+f.ID] {
				how, once[sha+f.ID] = "reject", true
			}
		}
		mu.Unlock()
		for _, m := range nth.FindAllStringSubmatch(prompt, -1) {
			kinds = append(kinds, names[m[1]])
		}
		d := f.dur
		if d == 0 {
			d = int64(binary.LittleEndian.Uint32(wav[40:])) * 1_000_000 / int64(binary.LittleEndian.Uint32(wav[28:]))
		}
		if f.full != nil {
			wav = f.full
		}
		list, _ = mock.Separate(ctx, soundgw.SeparateInput{Kinds: kinds, WAV: wav, DurationUs: d})
		for _, a := range list {
			if strings.Contains(","+f.Quiet+",", ","+string(a.Kind)+",") || f.Quiet == "all" {
				clear(a.Data[44:])
			}
		}
	}
	mu.Lock()
	seq++
	n := seq
	mu.Unlock()
	// 画面和音频只记摘要，其余原样记下来
	note(map[string]any{"kind": step, "n": n, "id": f.ID, "how": how, "sha": sha, "kinds": kinds, "host": r.Host, "headers": r.Header, "model": in.Model, "prompt": prompt, "video": video})
	select {
	case <-time.After(time.Duration(f.Delay) * time.Millisecond):
	case <-r.Context().Done():
		note(map[string]any{"kind": step + "-gone", "n": n, "id": f.ID})
		return
	}
	switch how {
	case "reject":
		say(w, 400, `{"error":{"code":"InvalidParameter","message":"rejected"}}`)
	case "echo": // 供应商把密钥、提示词、地址原样写进报错
		b, _ := json.Marshal(map[string]any{"error": map[string]string{"code": "InvalidApiKey", "message": r.Header.Get("Authorization") + " " + in.Model + " " + video + " " + prompt}})
		say(w, 401, string(b))
	case "uncertain":
		say(w, 500, `{"error":{"message":"`+r.Header.Get("Authorization")+`"}}`)
	case "cut":
		h, _, _ := w.(http.Hijacker).Hijack()
		h.Close()
	default:
		var urls []map[string]string
		mu.Lock()
		for i, a := range list {
			p := fmt.Sprintf("/o/%d-%d.wav", n, i)
			audios[p] = a.Data
			urls = append(urls, map[string]string{"url": "https://ark-acg-cn-beijing.tos-cn-beijing.volces.com" + p + "?X-Tos-Signature=sd06sig"})
		}
		mu.Unlock()
		b, _ := json.Marshal(map[string]any{"id": fmt.Sprintf("cgt-%d", n), "status": "succeeded", "output_format": "wav", "usage": map[string]int64{"duration_ms": max(1, f.dur/1000)}, "content": map[string]any{"audios": urls}})
		say(w, 200, string(b))
	}
}

func main() {
	addr := flag.String("tls", "127.0.0.1:443", "")
	ctl := flag.String("ctl", "127.0.0.1:18670", "")
	cert := flag.String("cert", "", "")
	key := flag.String("key", "", "")
	path := flag.String("log", "", "")
	flag.StringVar(&keep, "keep", "", "保存收到的画面")
	flag.Parse()
	var err error
	if out, err = os.OpenFile(*path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err != nil {
		log.Fatal(err)
	}
	go func() {
		m := http.NewServeMux()
		m.HandleFunc("/base", func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			_ = json.NewDecoder(r.Body).Decode(&base)
			_ = json.NewEncoder(w).Encode(base)
		})
		m.HandleFunc("/fault", func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			var v struct {
				SHA string `json:"sha"`
				fault
			}
			v.fault = base
			_ = json.NewDecoder(r.Body).Decode(&v)
			bySHA[v.SHA] = v.fault
		})
		m.HandleFunc("/objects", func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			fmt.Fprint(w, len(objects))
		})
		log.Fatal(http.ListenAndServe(*ctl, m))
	}()
	s := &http.Server{Addr: *addr, ErrorLog: log.New(io.Discard, "", 0), TLSConfig: &tls.Config{NextProtos: []string{"http/1.1"}}, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Host == "ark.cn-beijing.volces.com":
			generate(w, r)
		case strings.HasPrefix(r.Host, "ark-acg-"):
			mu.Lock()
			b := audios[r.URL.Path]
			mu.Unlock()
			http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b))
		default:
			bucket(w, r)
		}
	})}
	log.Fatal(s.ListenAndServeTLS(*cert, *key))
}
