//go:build !windows

package speech

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/bzip2"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// 用小文件代替真的程序和模型：两个 shell 脚本按真程序的格式输出。真的模型见 real_test.go。
const (
	fakeVAD = "#!/bin/sh\necho 'Started' >&2\necho '0.500 -- 1.500' >&2\n"
	fakeASR = `#!/bin/sh
sleep "${FAKE_ASR_SLEEP:-0}"
for a in "$@"; do case "$a" in *.wav)
echo '{"lang": "<|zh|>", "event": "<|Speech|>", "text": "你好。", "timestamps": [0.10, 0.40, 0.70], "durations": [], "tokens":["你", "好", "。"]}'
;; esac; done
`
)

type fixture struct {
	m     *Manager
	files map[string][]byte // 下载路径 → 内容
}

// bz 用系统的 bzip2 压缩：标准库只会解压。
func bz(t *testing.T, raw []byte) []byte {
	t.Helper()
	cmd := exec.Command("bzip2", "-c")
	cmd.Stdin = bytes.NewReader(raw)
	out, err := cmd.Output()
	if err != nil {
		t.Skip("这台机器没有 bzip2 命令")
	}
	if back, err := io.ReadAll(bzip2.NewReader(bytes.NewReader(out))); err != nil || !bytes.Equal(back, raw) {
		t.Fatal("压缩不对")
	}
	return out
}

func tarOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	for name, body := range files {
		if err := w.WriteHeader(&tar.Header{Name: name, Size: int64(len(body)), Mode: 0o755, Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(body))
	}
	_ = w.Close()
	return b.Bytes()
}

func setup(t *testing.T) *fixture {
	t.Helper()
	oldModels, oldEngines, oldUnit := models, engines, retryUnit
	t.Cleanup(func() { models, engines, retryUnit = oldModels, oldEngines, oldUnit })
	retryUnit = time.Millisecond
	f := &fixture{files: map[string][]byte{}}
	pack := func(id, name, platform string, content map[string]string, raw []byte) Pack {
		p := Pack{ID: id, Path: "x/" + name, Platform: platform}
		if raw == nil {
			in := map[string]string{"top/README.md": "说明"}
			for k, v := range content {
				in["top/bin/"+k] = v
				p.Files = append(p.Files, packFile{k, int64(len(v))})
				p.Unpacked += int64(len(v))
			}
			raw = bz(t, tarOf(t, in))
		} else {
			p.Unpacked = int64(len(raw))
		}
		sum := sha256.Sum256(raw)
		p.Size, p.SHA256 = int64(len(raw)), hex.EncodeToString(sum[:])
		f.files[p.Path] = raw
		return p
	}
	noise := make([]byte, 200000)
	_, _ = rand.Read(noise)
	big := string(noise)
	engines = []Pack{
		pack(packEngine, "engine.tar.bz2", "test/one", map[string]string{"sherpa-onnx-vad": fakeVAD, "sherpa-onnx-offline": fakeASR}, nil),
		pack(packEngine, "other.tar.bz2", "test/two", map[string]string{"sherpa-onnx-vad": "别的系统"}, nil),
	}
	models = []Pack{
		pack(packModel, "model.tar.bz2", "", map[string]string{"model.int8.onnx": big, "tokens.txt": "a 1"}, nil),
		pack(packVAD, "silero_vad.onnx", "", nil, []byte("断句模型")),
		pack(packEnglish, "english.tar.bz2", "", map[string]string{"encoder.int8.onnx": "e", "decoder.int8.onnx": "dd", "joiner.int8.onnx": "jjj", "tokens.txt": "tttt"}, nil),
	}
	f.m = New(filepath.Join(t.TempDir(), "用户 目录", "speech"))
	f.m.platform = "test/one"
	return f
}

func (f *fixture) serve(t *testing.T, h http.HandlerFunc) {
	t.Helper()
	if h == nil {
		h = f.file
	}
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	f.m.Mirror = func() string { return s.URL }
}

func (f *fixture) file(w http.ResponseWriter, r *http.Request) {
	b, ok := f.files[strings.TrimPrefix(r.URL.Path, "/")]
	if !ok {
		http.NotFound(w, r)
		return
	}
	http.ServeContent(w, r, path.Base(r.URL.Path), time.Time{}, bytes.NewReader(b))
}

func wait(t *testing.T, m *Manager) Status {
	t.Helper()
	for range 2000 {
		if s := m.Status(); s.State != StateDownloading && s.State != StateInstalling && s.English != StateDownloading && s.English != StateInstalling {
			return s
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("一直没有装完")
	return Status{}
}

func TestInstallAndRecognize(t *testing.T) {
	f := setup(t)
	if s := f.m.Status(); s.State != StateNone || s.Need == 0 || f.m.Ready() {
		t.Fatalf("%+v", s)
	}
	if _, err := f.m.Recognize(context.Background(), Input{}); err != ErrNotInstalled {
		t.Fatal(err)
	}
	f.serve(t, nil)
	if err := f.m.Install(false); err != nil {
		t.Fatal(err)
	}
	if s := wait(t, f.m); s.State != StateReady || s.Error != "" || !f.m.Ready() || !s.Mirror || s.English != StateNone {
		t.Fatalf("%+v", s)
	}
	if err := f.m.Use(EngineEnglish); err == nil {
		t.Fatal("没装英文增强却切过去了")
	}
	wav := filepath.Join(t.TempDir(), "声音 a.wav")
	pcm := make([]int16, rate*2)
	for i := rate / 2; i < rate*3/2; i++ {
		pcm[i] = int16(8000 * math.Sin(float64(i)/8))
	}
	if err := writeWAV(wav, pcm); err != nil {
		t.Fatal(err)
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("没有 ffmpeg")
	}
	got, err := f.m.Recognize(context.Background(), Input{FFmpeg: ffmpeg, Path: wav, DurationUs: 2000000})
	if err != nil || len(got.Lines) != 1 || got.Lines[0].Text() != "你好。" || got.AtUs != 2000000 {
		t.Fatalf("%+v %v", got, err)
	}
	if l := got.Lines[0]; abs(float64(l.S-500000)) > 30000 || abs(float64(l.E-1500000)) > 60000 {
		t.Fatalf("起止不对 %+v", l)
	}
	if left, _ := os.ReadDir(filepath.Join(f.m.root(), "work")); len(left) != 0 {
		t.Fatal("临时声音没有删掉")
	}

	// 识别时不能删、不能搬；停止后立刻可以
	t.Setenv("FAKE_ASR_SLEEP", "20")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := f.m.Recognize(ctx, Input{FFmpeg: ffmpeg, Path: wav, DurationUs: 2000000})
		done <- err
	}()
	for range 400 {
		if f.m.Status().Running {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := f.m.Remove(""); err != ErrInUse {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	begin := time.Now()
	cancel()
	if err := <-done; err != context.Canceled || time.Since(begin) > 5*time.Second {
		t.Fatal(err, time.Since(begin))
	}
	t.Setenv("FAKE_ASR_SLEEP", "0")

	// 换位置：搬过去还能用，原来的删掉；再删除
	old, to := f.m.root(), t.TempDir()
	if err := f.m.Move(to); err != nil || !f.m.Ready() || f.m.root() != filepath.Join(to, Folder) {
		t.Fatal(err, f.m.root())
	}
	if _, err := os.Stat(filepath.Join(old, packModel)); err == nil {
		t.Fatal("旧位置没有清理")
	}
	if again := New(f.m.base); again.root() != f.m.root() {
		t.Fatal("位置没有记住")
	}
	keep := filepath.Join(to, "我的文件.txt")
	_ = os.WriteFile(keep, []byte("x"), 0o600)
	if err := f.m.Remove(""); err != nil || f.m.Status().State != StateNone {
		t.Fatal(err, f.m.Status())
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatal("删到了用户自己的文件")
	}
}

// 传到一半断线会自动接着下；取消以后再点，从断点继续，不从头来。
func TestDownloadResumes(t *testing.T) {
	f := setup(t)
	var ranges, cuts atomic.Int64
	f.serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "" {
			ranges.Add(1)
		}
		if strings.Contains(r.URL.Path, "model.tar") && cuts.Add(1) <= 2 {
			b := f.files["x/model.tar.bz2"]
			from := 0
			if r.Header.Get("Range") != "" {
				from = len(b) / 3
			}
			w.Header().Set("Content-Length", "999999")
			if from > 0 {
				w.Header().Set("Content-Range", "bytes "+strconv.Itoa(from)+"-/*")
				w.WriteHeader(206)
			}
			_, _ = w.Write(b[from : from+len(b)/3])
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler) // 断线
		}
		f.file(w, r)
	})
	if err := f.m.InstallWait(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if !f.m.Ready() || ranges.Load() < 2 {
		t.Fatal("没有断点续传", ranges.Load())
	}

	f = setup(t)
	gate, first := make(chan struct{}), true
	f.serve(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "model.tar") && first {
			first = false
			b := f.files["x/model.tar.bz2"]
			w.Header().Set("Content-Length", strconv.Itoa(len(b)))
			_, _ = w.Write(b[:len(b)/2])
			w.(http.Flusher).Flush()
			close(gate)
			<-r.Context().Done()
			return
		}
		f.file(w, r)
	})
	if err := f.m.Install(false); err != nil {
		t.Fatal(err)
	}
	if err := f.m.Install(false); err != ErrBusy {
		t.Fatal(err)
	}
	<-gate
	time.Sleep(50 * time.Millisecond)
	f.m.Cancel()
	s := f.m.Status()
	if s.State != StatePartial || s.Error != "" || s.Need >= int64(len(f.files["x/model.tar.bz2"])) {
		t.Fatalf("%+v", s)
	}
	if again := New(f.m.base); func() bool { again.platform = "test/one"; return again.Status().State != StatePartial }() {
		t.Fatal("关掉重开后不认得下载到一半的文件")
	}
	if err := f.m.InstallWait(context.Background(), false); err != nil || !f.m.Ready() {
		t.Fatal(err)
	}
}

func TestInstallRefusesBadFiles(t *testing.T) {
	f := setup(t)
	good := f.files["x/model.tar.bz2"]
	bad := bytes.Clone(good)
	bad[len(bad)/2] ^= 1
	f.files["x/model.tar.bz2"] = bad
	f.serve(t, nil)
	// 站长的地址给了坏文件；官方地址在测试里连不上
	client.Transport.(*http.Transport).Proxy = func(r *http.Request) (*url.URL, error) {
		if r.URL.Hostname() == "127.0.0.1" {
			return nil, nil
		}
		return url.Parse("http://127.0.0.1:9")
	}
	defer func() { client.Transport.(*http.Transport).Proxy = http.ProxyFromEnvironment }()
	err := f.m.InstallWait(context.Background(), false)
	if err == nil || f.m.Ready() || f.m.Status().Error == "" {
		t.Fatal(err)
	}
	if _, err := os.Stat(f.m.partFile(models[0])); err == nil {
		t.Fatal("坏文件没有删掉")
	}
	f.files["x/model.tar.bz2"] = good
	if err := f.m.InstallWait(context.Background(), false); err != nil || !f.m.Ready() {
		t.Fatal(err)
	}

	// 装坏了：文件少一截，看得出来，也能重装
	name := filepath.Join(f.m.packDir(models[0]), "model.int8.onnx")
	if err := os.Truncate(name, 10); err != nil {
		t.Fatal(err)
	}
	if s := f.m.Status(); s.State != StateBroken || f.m.Ready() {
		t.Fatalf("%+v", s)
	}
	if err := f.m.InstallWait(context.Background(), false); err != nil || !f.m.Ready() {
		t.Fatal(err)
	}
}

func TestDiskSpace(t *testing.T) {
	f := setup(t)
	f.serve(t, nil)
	f.m.free = func(string) (int64, bool) { return 100 << 20, true }
	if err := f.m.InstallWait(context.Background(), false); !errors.Is(err, ErrDisk) || !strings.Contains(err.Error(), "还差") {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(filepath.Join(f.m.root(), "download")); len(left) != 0 {
		t.Fatal("空间不够还下载了")
	}
	f.m.free = freeSpace
	if err := f.m.InstallWait(context.Background(), false); err != nil {
		t.Fatal(err)
	}
}

func TestOfflinePack(t *testing.T) {
	maker := setup(t)
	maker.serve(t, nil)
	var pack, other bytes.Buffer
	if err := maker.m.WritePack(context.Background(), "test/one", false, &pack); err != nil {
		t.Fatal(err)
	}
	if err := maker.m.WritePack(context.Background(), "test/two", false, &other); err != nil {
		t.Fatal(err)
	}
	fresh := func() *Manager {
		m := New(filepath.Join(t.TempDir(), "speech"))
		m.platform = "test/one"
		return m
	}
	m := fresh()
	if err := m.Import(bytes.NewReader(pack.Bytes())); err != nil || !m.Ready() {
		t.Fatal(err, m.Status())
	}
	if err := fresh().Import(bytes.NewReader(other.Bytes())); err != errOtherSystem {
		t.Fatal(err)
	}
	for _, junk := range [][]byte{[]byte("不是离线包"), pack.Bytes()[:pack.Len()/2], {}} {
		if m := fresh(); m.Import(bytes.NewReader(junk)) == nil || m.Ready() {
			t.Fatal("坏的离线包装上了")
		}
	}
	// 一个一个原始文件导入也行
	m = fresh()
	for _, p := range []Pack{engines[0], models[0], models[1]} {
		if err := m.Import(bytes.NewReader(maker.files[p.Path])); err != nil {
			t.Fatal(err)
		}
	}
	if !m.Ready() {
		t.Fatal(m.Status())
	}
	if left, _ := os.ReadDir(filepath.Join(m.root(), "download")); len(left) != 0 {
		t.Fatal("临时文件没有清理", left)
	}
}

// 压缩包里的路径不可信：往外写的整个不装，名字也不拿来当路径。
func TestNoPathTraversal(t *testing.T) {
	for _, evil := range []string{"../../evil", "/tmp/evil", `..\..\evil`, `C:\evil`, "top/../../evil"} {
		f := setup(t)
		raw := bz(t, append(tarOf(t, map[string]string{evil: "x"})[:1024], tarOf(t, map[string]string{"top/model.int8.onnx": "m", "top/tokens.txt": "t"})...))
		sum := sha256.Sum256(raw)
		p := Pack{ID: packModel, Path: "x/evil.tar.bz2", Size: int64(len(raw)), SHA256: hex.EncodeToString(sum[:]), Files: []packFile{{"model.int8.onnx", 1}, {"tokens.txt", 1}}, Unpacked: 2}
		models[0] = p
		if err := f.m.Import(bytes.NewReader(raw)); err != ErrDamaged {
			t.Fatal(evil, err)
		}
		if check(f.m.root(), p) == StateReady {
			t.Fatal(evil, "装上了")
		}
	}
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	f := setup(t)
	w, _ := z.Create("../../../silero_vad.onnx")
	_, _ = w.Write(f.files["x/silero_vad.onnx"])
	_ = z.Close()
	if err := f.m.Import(bytes.NewReader(b.Bytes())); err != nil {
		t.Fatal(err)
	}
	if check(f.m.root(), models[1]) != StateReady {
		t.Fatal("内容对的文件应该装到固定位置")
	}
}

func TestValidMirror(t *testing.T) {
	for v, ok := range map[string]bool{"https://cdn.example.com/speech": true, "http://127.0.0.1:8080": true, "http://cdn.example.com": false, "https://u:p@x.com": false, "https://x.com/?a=1": false, "file:///etc": false, "": false} {
		if (ValidMirror(v) == nil) != ok {
			t.Fatal(v)
		}
	}
}

func TestLicenses(t *testing.T) {
	for _, want := range []string{"sherpa-onnx", "SenseVoice", "parakeet", "silero", "pypinyin", "onnxruntime"} {
		found := false
		for _, n := range LicenseNames() {
			found = found || strings.Contains(n, want) && len(License(n)) > 500
		}
		if !found {
			t.Fatal(want)
		}
	}
}
