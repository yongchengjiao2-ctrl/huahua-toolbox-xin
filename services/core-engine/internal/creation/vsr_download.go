package creation

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const vsrTag = "1.1.1"

var vsrPackages = map[string][]ghAsset{
	"directml": {
		{Size: 1701654444, SHA256: "ef59cc93346000d6382384d446ebc39d4d7ac102ef8a0e5ec3534366385a88b4"},
	},
	"nvidia-cuda-11.8": {
		{Size: 2097152000, SHA256: "c1646d5a1fd291a5807ff8fdd9e86f99ab753f64ada106c6d46af217f7dcb1bf"},
		{Size: 2097152000, SHA256: "f76d44227bb2a1628d24241f4a922beac6ed661d0a8de0b5c4ef887843103574"},
		{Size: 202445934, SHA256: "60b666ff69076a4691b9fd39ebc755aff78e928faf0109cf05a041c6c06ed02c"},
	},
	"nvidia-cuda-12.6": {
		{Size: 2097152000, SHA256: "474a0a038f816344e7f694717fe4a98097754a8048e48c71ffd1a4267df7af7b"},
		{Size: 2097152000, SHA256: "225868e3f71a03ea32b918186d08828737a021fac2eabf0f29392298f9be5681"},
		{Size: 62546571, SHA256: "372eae403149689f90614010cc84183ec2c640ace6fd1fdd001d4f5630ccab9a"},
	},
	"nvidia-cuda-12.8": {
		{Size: 2097152000, SHA256: "b5f6be21697b778a65f70d0ea27f847423dc16e9d5746e3756912c93c14844c4"},
		{Size: 2097152000, SHA256: "b59a74e95e0d9418931b0af3b20d1b624580e3c3cfc42bb16103090ecf635d73"},
		{Size: 630509957, SHA256: "9e29c00174ca3f711f6116325cb9601638653726d64c081d2f576d0b089ef1f5"},
	},
}

func vsrAssets(variant string) []ghAsset {
	if variant == "cpu" {
		variant = "directml"
	}
	parts := append([]ghAsset(nil), vsrPackages[variant]...)
	for index := range parts {
		name := "vsr-v" + vsrTag + "-windows-" + variant + ".7z"
		if len(parts) > 1 {
			name += fmt.Sprintf(".%03d", index+1)
		}
		parts[index].Name = name
		parts[index].URL = "https://github.com/" + vsrUpstreamRepo + "/releases/download/" + vsrTag + "/" + name
	}
	return parts
}

func vsrSources(asset ghAsset) []string {
	var sources []string
	for _, source := range []string{vsrMirror(asset.URL), asset.URL, "https://gh-proxy.com/" + asset.URL, "https://ghfast.top/" + asset.URL} {
		if !slices.Contains(sources, source) {
			sources = append(sources, source)
		}
	}
	return sources
}

func verifyVSR(ctx context.Context, path string, asset ghAsset) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	hash := sha256.New()
	buf := make([]byte, 512<<10)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := file.Read(buf)
		hash.Write(buf[:n])
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	if fmt.Sprintf("%x", hash.Sum(nil)) != asset.SHA256 {
		return errors.New("SHA-256 校验失败")
	}
	return nil
}

func fetchVSRRange(ctx context.Context, client *http.Client, source, path string, have, size int64, chunked bool, progress func(int64)) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "huahua-toolbox")
	req.Header.Set("Accept-Encoding", "identity")
	endOffset := size
	if chunked {
		endOffset = min(size, have+(16<<20))
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", have, endOffset-1))
	} else if have > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", have))
	}
	timer := time.AfterFunc(18*time.Second, cancel)
	defer timer.Stop()
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/") {
		return errors.New("返回了网页而非安装包")
	}
	flag := os.O_CREATE | os.O_WRONLY
	switch resp.StatusCode {
	case http.StatusPartialContent:
		var start, end, total int64
		_, err := fmt.Sscanf(resp.Header.Get("Content-Range"), "bytes %d-%d/%d", &start, &end, &total)
		if err != nil || start != have || end != endOffset-1 || total != size {
			return errors.New("分卷续传位置错误")
		}
		flag |= os.O_APPEND
	case http.StatusOK:
		if have != 0 {
			return errors.New("当前线路不支持续传")
		}
		if resp.ContentLength >= 0 && resp.ContentLength != size {
			return errors.New("安装包大小不符")
		}
		flag |= os.O_TRUNC
		endOffset = size
	default:
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	file, err := os.OpenFile(path, flag, 0644)
	if err != nil {
		return err
	}
	defer file.Close()
	buf := make([]byte, 256<<10)
	for have < endOffset {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			timer.Reset(40 * time.Second)
			if have+int64(n) > endOffset {
				return errors.New("分卷超过预定大小")
			}
			if _, err := file.Write(buf[:n]); err != nil {
				return err
			}
			have += int64(n)
			progress(have)
		}
		if readErr != nil && have < endOffset {
			return readErr
		}
	}
	return file.Sync()
}

func downloadVSR(ctx context.Context, client *http.Client, asset ghAsset, dst string, sources []string, progress func(int64)) error {
	part := dst + ".part"
	if info, err := os.Stat(dst); err == nil && info.Size() == asset.Size && verifyVSR(ctx, dst, asset) == nil {
		progress(asset.Size)
		return nil
	}
	var last error
	failures, source, corrupt := 0, 0, 0
	for failures < len(sources)*3 && corrupt < 3 {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var have int64
		if info, err := os.Stat(part); err == nil {
			have = info.Size()
		}
		if have > asset.Size {
			if err := os.Remove(part); err != nil {
				return err
			}
			have = 0
		}
		if have < asset.Size {
			progress(have)
			last = fetchVSRRange(ctx, client, sources[source%len(sources)], part, have, asset.Size, failures >= len(sources), progress)
			if last != nil {
				if info, err := os.Stat(part); err == nil && info.Size()-have >= 1<<20 {
					failures = 0
				}
				var networkErr *url.Error
				if errors.As(last, &networkErr) {
					last = networkErr.Err
				}
				failures++
				source++
				continue
			}
			failures = 0
			continue
		}
		if last = verifyVSR(ctx, part, asset); last == nil {
			return os.Rename(part, dst)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := os.Remove(part); err != nil {
			return err
		}
		corrupt++
		source++
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return fmt.Errorf("所有下载线路均失败（%v）。可重试续传，或将官方分卷放入 %s 后重试", last, filepath.Dir(dst))
}
