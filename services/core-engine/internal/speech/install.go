package speech

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"compress/bzip2"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const spare = 200 << 20 // 留给识别时的临时声音

// Install 下载并安装。english 为真时连英文增强一起装。立刻返回，进度看 Status。
func (m *Manager) Install(english bool) error {
	if _, ok := engineFor(m.platform); !ok {
		return ErrUnsupported
	}
	ctx, end, err := m.begin("downloading")
	if err != nil {
		return err
	}
	m.push(true)
	go func() { end(m.install(ctx, english)) }()
	return nil
}

// InstallWait 给命令行用：装完才返回。
func (m *Manager) InstallWait(ctx context.Context, english bool) error {
	if _, ok := engineFor(m.platform); !ok {
		return ErrUnsupported
	}
	inner, end, err := m.begin("downloading")
	if err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, m.Cancel)
	defer stop()
	err = m.install(inner, english)
	end(err)
	return err
}

func (m *Manager) install(ctx context.Context, english bool) error {
	packs, _ := Packs(m.platform, english)
	m.mu.Lock()
	need, bytes, _ := m.missingLocked(packs)
	m.mu.Unlock()
	if len(need) == 0 {
		return nil
	}
	if err := os.MkdirAll(filepath.Join(m.root(), "download"), 0o755); err != nil {
		return errors.New("安装位置不能写入，请换一个位置")
	}
	room, total := bytes+spare, int64(0)
	for _, p := range need {
		room += p.Unpacked
		total += p.Size
	}
	if n, ok := m.free(m.root()); ok && n < room {
		return fmt.Errorf("%w：需要 %s，还差 %s。请清理后再试，或者换一个位置", ErrDisk, size(room), size(room-n))
	}
	m.mu.Lock()
	m.total, m.done = total, total-bytes
	m.mu.Unlock()
	for _, p := range need {
		if err := m.download(ctx, p); err != nil {
			return m.friendly(err)
		}
	}
	m.mu.Lock()
	m.phase, m.total, m.done, m.speed = "installing", 0, 0, 0
	for _, p := range need {
		m.total += p.Unpacked
	}
	m.mu.Unlock()
	for _, p := range need {
		if err := m.unpack(ctx, p, m.partFile(p)); err != nil {
			return m.friendly(err)
		}
	}
	return m.tryOut(ctx)
}

func (m *Manager) friendly(err error) error {
	if isDiskFull(err) {
		return fmt.Errorf("%w，没有装完。请清理后再试，或者换一个位置", ErrDisk)
	}
	return err
}

func (m *Manager) setPhase(s string) {
	m.mu.Lock()
	m.phase = s
	m.mu.Unlock()
	m.push(true)
}

var errMissing = errors.New("文件不存在")

// sources 先用站长的地址，再用官方的。站长的地址可以保留目录，也可以把文件平铺在一起。
func (m *Manager) sources(p Pack) []string {
	var out []string
	if base := strings.TrimRight(m.mirror(), "/"); base != "" && ValidMirror(base) == nil {
		out = append(out, base+"/"+p.Path, base+"/"+path.Base(p.Path))
	}
	return append(out, DefaultBase+"/"+p.Path)
}

// ValidMirror 只接受 https 地址；本机地址可以用 http，方便测试。
func ValidMirror(raw string) error {
	u, err := url.Parse(raw)
	bad := errors.New("请填写 https:// 开头的下载地址，不要带账号、参数")
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || len(raw) > 300 {
		return bad
	}
	local := u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback()
	if u.Scheme != "https" && !(u.Scheme == "http" && local) {
		return bad
	}
	return nil
}

func (m *Manager) download(ctx context.Context, p Pack) error {
	var last error
	for _, from := range m.sources(p) {
		high := fileSize(m.partFile(p))
		for try := 0; try < 4; try++ {
			if try > 0 {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(time.Duration(try) * retryUnit):
				}
			}
			err := m.fetch(ctx, p, from)
			if err == nil {
				if err = verify(ctx, m.partFile(p), p); err == nil {
					return nil
				}
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if isDiskFull(err) {
				return err
			}
			last = err
			if errors.Is(err, errMissing) || errors.Is(err, ErrDamaged) {
				break // 换下一个地址
			}
			if have := fileSize(m.partFile(p)); have > high {
				high = have
				try = 0 // 还在前进就接着下
			}
		}
	}
	if errors.Is(last, ErrDamaged) {
		return last
	}
	return errors.New("下载中断了，已经下载的部分会保留。请检查网络后点「继续下载」；一直连不上，可以导入离线包")
}

var (
	retryUnit = 2 * time.Second
	stall     = 60 * time.Second
	client    = &http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, ResponseHeaderTimeout: 60 * time.Second, TLSHandshakeTimeout: 30 * time.Second,
		DialContext: (&net.Dialer{Timeout: 30 * time.Second}).DialContext}}
)

func fileSize(name string) int64 {
	st, err := os.Stat(name)
	if err != nil {
		return 0
	}
	return st.Size()
}

func (m *Manager) fetch(ctx context.Context, p Pack, from string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	part := m.partFile(p)
	have := fileSize(part)
	if have > p.Size {
		_ = os.Remove(part)
		have = 0
	}
	if have == p.Size {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, from, nil)
	if err != nil {
		return errMissing
	}
	req.Header.Set("User-Agent", "huahua-cut")
	req.Header.Set("Accept-Encoding", "identity") // 要原始字节，断点才对得上
	if have > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", have))
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	flags := os.O_CREATE | os.O_WRONLY
	switch {
	case resp.StatusCode == http.StatusPartialContent && strings.HasPrefix(resp.Header.Get("Content-Range"), fmt.Sprintf("bytes %d-", have)):
		flags |= os.O_APPEND
	case resp.StatusCode == http.StatusOK: // 对方不支持断点，从头来
		flags |= os.O_TRUNC
		m.count(-have)
	case resp.StatusCode == http.StatusRequestedRangeNotSatisfiable:
		_ = os.Remove(part)
		m.count(-have)
		return errors.New("断点无效")
	case resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != http.StatusTooManyRequests && resp.StatusCode != http.StatusRequestTimeout:
		return errMissing
	default:
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	f, err := os.OpenFile(part, flags, 0o644)
	if err != nil {
		return err
	}
	// 一分钟没有新数据就当断了，重新连接
	idle := time.AfterFunc(stall, cancel)
	defer idle.Stop()
	buf := make([]byte, 256<<10)
	got := fileSize(part)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			idle.Reset(stall)
			if got += int64(n); got > p.Size {
				f.Close()
				_ = os.Remove(part)
				m.count(-(got - int64(n)))
				return ErrDamaged
			}
			if _, err := f.Write(buf[:n]); err != nil {
				f.Close()
				return err
			}
			m.count(int64(n))
			m.push(false)
		}
		if rerr != nil {
			if err := f.Close(); err != nil {
				return err
			}
			if got == p.Size {
				return nil
			}
			if rerr == io.EOF {
				rerr = io.ErrUnexpectedEOF
			}
			return rerr
		}
	}
}

func (m *Manager) count(n int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.done = max(0, m.done+n)
	m.meter.add(n)
	m.speed = m.meter.rate()
}

// verify 核对大小和 SHA-256，不对就删掉。
func verify(ctx context.Context, name string, p Pack) error {
	sum, n, err := hashFile(ctx, name)
	if err != nil {
		return err
	}
	if n != p.Size || sum != p.SHA256 {
		_ = os.Remove(name)
		return ErrDamaged
	}
	return nil
}

func hashFile(ctx context.Context, name string) (string, int64, error) {
	f, err := os.Open(name)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, reader{ctx, f})
	return hex.EncodeToString(h.Sum(nil)), n, err
}

type reader struct {
	ctx context.Context
	r   io.Reader
}

func (r reader) Read(b []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(b)
}

// counter 把解压、复制的进度报出去。
type counter struct {
	reader
	m *Manager
}

func (c counter) Read(b []byte) (int, error) {
	n, err := c.reader.Read(b)
	c.m.mu.Lock()
	c.m.done += int64(n)
	c.m.mu.Unlock()
	c.m.push(false)
	return n, err
}

// write 写一个文件，长度必须正好。
func (m *Manager) write(ctx context.Context, name string, r io.Reader, want int64) error {
	f, err := os.OpenFile(name, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, io.LimitReader(counter{reader{ctx, r}, m}, want+1))
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if n != want {
		return ErrDamaged
	}
	return nil
}

// unpack 解开一个核对过的下载文件。先解到临时目录，全部对了才换上去。
func (m *Manager) unpack(ctx context.Context, p Pack, file string) error {
	m.setPhase("installing")
	tmp, err := os.MkdirTemp(m.root(), "unpack-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	src, err := os.Open(file)
	if err != nil {
		return err
	}
	defer src.Close()
	if len(p.Files) == 0 {
		err = m.write(ctx, filepath.Join(tmp, path.Base(p.Path)), src, p.Size)
	} else {
		err = m.untar(ctx, tmp, src, p.Files)
	}
	if err != nil {
		return err
	}
	dst := m.packDir(p)
	if err := os.RemoveAll(dst); err != nil {
		return errors.New("旧文件正被占用，换不上新的。请关掉其他花花剪辑窗口再试")
	}
	if err := os.Rename(tmp, dst); err != nil {
		return err
	}
	_ = os.Chmod(dst, 0o755)
	src.Close()
	_ = os.Remove(file)
	return nil
}

// untar 只取清单里的文件，写到清单里的名字，压缩包里的路径一律不用。
// 出现绝对路径或 .. 说明压缩包有问题，整个不装。
func (m *Manager) untar(ctx context.Context, dir string, src io.Reader, want []packFile) error {
	tr := tar.NewReader(bzip2.NewReader(bufio.NewReaderSize(src, 1<<20)))
	left := slices.Clone(want)
	for len(left) > 0 {
		h, err := tr.Next()
		if err == io.EOF {
			return ErrDamaged
		}
		if err != nil {
			return errors.Join(ErrDamaged, ctx.Err())
		}
		if unsafePath(h.Name) {
			return ErrDamaged
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		i := slices.IndexFunc(left, func(f packFile) bool { return f.Base == path.Base(h.Name) && f.Size == h.Size })
		if i < 0 {
			continue
		}
		if err := m.write(ctx, filepath.Join(dir, left[i].Base), tr, left[i].Size); err != nil {
			return err
		}
		left = slices.Delete(left, i, i+1)
	}
	return nil
}

func unsafePath(name string) bool {
	name = strings.ReplaceAll(name, `\`, "/")
	return path.IsAbs(name) || strings.Contains(name, ":") || slices.Contains(strings.Split(name, "/"), "..")
}

// ---------- 离线包 ----------

// Import 安装一个离线包。可以是花花的离线包（zip，里面是各个原始文件），也可以是单个原始文件。
// 靠 SHA-256 认文件，不看文件名。
func (m *Manager) Import(r io.Reader) error {
	if _, ok := engineFor(m.platform); !ok {
		return ErrUnsupported
	}
	ctx, end, err := m.begin("installing")
	if err != nil {
		return err
	}
	m.push(true)
	err = m.friendly(m.importFrom(ctx, r))
	end(err)
	return err
}

func (m *Manager) importFrom(ctx context.Context, r io.Reader) error {
	dir := filepath.Join(m.root(), "download")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return errors.New("安装位置不能写入，请换一个位置")
	}
	tmp, err := os.CreateTemp(dir, "import-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	limit := int64(spare)
	for _, p := range append(slices.Clone(engines), models...) {
		limit += p.Size
	}
	n, err := io.Copy(tmp, io.LimitReader(reader{ctx, r}, limit+1))
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	if n > limit {
		return errNotPack
	}
	if z, err := zip.OpenReader(tmp.Name()); err == nil {
		defer z.Close()
		return m.importZip(ctx, z, dir)
	}
	return m.importOne(ctx, tmp.Name())
}

var errNotPack = errors.New("这不是花花的语音识别离线包，或者文件不完整")

func (m *Manager) importZip(ctx context.Context, z *zip.ReadCloser, dir string) error {
	found, other := 0, false
	for _, f := range z.File {
		if f.FileInfo().IsDir() || !f.Mode().IsRegular() {
			continue
		}
		known := slices.ContainsFunc(importablePacks(), func(p Pack) bool { return int64(f.UncompressedSize64) == p.Size })
		if !known {
			continue
		}
		in, err := f.Open()
		if err != nil {
			return errNotPack
		}
		out, err := os.CreateTemp(dir, "import-*.tmp")
		if err != nil {
			in.Close()
			return err
		}
		_, err = io.Copy(out, io.LimitReader(reader{ctx, in}, int64(f.UncompressedSize64)))
		in.Close()
		err = errors.Join(err, out.Close())
		if err == nil {
			err = m.importOne(ctx, out.Name())
		}
		_ = os.Remove(out.Name())
		switch {
		case errors.Is(err, errOtherSystem):
			other = true
		case errors.Is(err, zip.ErrChecksum):
			return errNotPack
		case err != nil:
			return err
		default:
			found++
		}
	}
	switch {
	case other:
		return errOtherSystem
	case found == 0:
		return errNotPack
	}
	return nil
}

var errOtherSystem = errors.New("这个离线包是给别的系统用的，请换成对应的")

func (m *Manager) importOne(ctx context.Context, name string) error {
	sum, _, err := hashFile(ctx, name)
	if err != nil {
		return err
	}
	p, ok := packBySum(sum)
	if !ok {
		return errNotPack
	}
	if p.ID == packEngine {
		if mine, _ := engineFor(m.platform); mine.SHA256 != sum {
			return errOtherSystem
		}
	}
	if n, ok := m.free(m.root()); ok && n < p.Unpacked+spare {
		return fmt.Errorf("%w：还差 %s", ErrDisk, size(p.Unpacked+spare-n))
	}
	if err := m.unpack(ctx, p, name); err != nil {
		return err
	}
	_ = os.Remove(m.partFile(p)) // 下载到一半的不需要了
	if m.complete() {
		return m.tryOut(ctx)
	}
	return nil
}

func (m *Manager) complete() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	basic, _, _ := m.splitPacks()
	need, _, _ := m.missingLocked(basic)
	return len(need) == 0
}

// WritePack 把一个平台要的文件下载好，打成一个离线包。
func (m *Manager) WritePack(ctx context.Context, platform string, english bool, w io.Writer) error {
	packs, ok := Packs(platform, english)
	if !ok {
		return ErrUnsupported
	}
	if err := os.MkdirAll(filepath.Join(m.root(), "download"), 0o755); err != nil {
		return err
	}
	z := zip.NewWriter(w)
	for _, p := range packs {
		if err := m.download(ctx, p); err != nil {
			return err
		}
		out, err := z.CreateHeader(&zip.FileHeader{Name: path.Base(p.Path), Method: zip.Store}) // 原文件已经压缩过
		if err != nil {
			return err
		}
		in, err := os.Open(m.partFile(p))
		if err != nil {
			return err
		}
		_, err = io.Copy(out, reader{ctx, in})
		in.Close()
		if err != nil {
			return err
		}
	}
	for _, name := range LicenseNames() {
		out, err := z.Create("licenses/" + name)
		if err != nil {
			return err
		}
		if _, err = io.WriteString(out, License(name)); err != nil {
			return err
		}
	}
	return z.Close()
}

type meter struct {
	at    time.Time
	bytes int64
	value float64
}

func (v *meter) add(n int64) {
	now := time.Now()
	if v.at.IsZero() {
		v.at = now
	}
	v.bytes += max(0, n)
	if d := now.Sub(v.at).Seconds(); d >= 1 {
		v.value = float64(v.bytes) / d
		v.at, v.bytes = now, 0
	}
}
func (v *meter) rate() float64 { return v.value }
