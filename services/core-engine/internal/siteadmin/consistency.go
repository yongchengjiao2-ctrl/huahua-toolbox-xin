package siteadmin

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var versionToken = regexp.MustCompile(`(?i)(?:^|[-_/])v?([0-9]+(?:\.[0-9]+){2,3}(?:-(?:alpha|beta|rc)(?:\.[0-9]+)?)?)(?:-x64|\.exe|/|$|-HuahuaToolbox)`)
var releaseVersion = regexp.MustCompile(`^[vV]?[0-9]+(?:\.[0-9]+){2,3}(?:-[0-9a-zA-Z.-]+)?(?:\+[0-9a-zA-Z.-]+)?$`)

func mismatch(message string) error {
	return newSiteError(http.StatusConflict, ErrCodeInvalidRequest, message, nil)
}

func checkBinding(version, name string) error {
	if !releaseVersion.MatchString(version) {
		return mismatch("客户端版本格式无效")
	}
	if m := versionToken.FindStringSubmatch(name); len(m) > 1 && CompareSemver(m[1], version) != 0 {
		return mismatch(fmt.Sprintf("安装包标注版本 %s 与发布版本 %s 不一致", m[1], version))
	}
	return nil
}

func checkDigest(rel *SoftwareRelease, size int64, sha string) error {
	if size <= 0 || rel.SizeBytes != 0 && rel.SizeBytes != size {
		return mismatch(fmt.Sprintf("安装包大小不一致，清单 %d，文件 %d 字节", rel.SizeBytes, size))
	}
	if rel.SHA256 != "" && !strings.EqualFold(rel.SHA256, sha) {
		return mismatch("安装包 SHA-256 与清单不一致")
	}
	return nil
}

// VerifiedRelease checks a copy. Never replace a published digest with changed bytes.
func (s *Service) VerifiedRelease(channel, path string, refresh bool) (*SoftwareRelease, error) {
	r, ok := s.GetLatestSoftwareRelease(channel)
	if !ok {
		return nil, newSiteError(404, ErrCodeDownloadNotFound, "该通道没有生效版本", nil)
	}
	if err := checkBinding(r.Version, r.FileName); err != nil {
		return nil, err
	}
	if r.DownloadMode == DownloadModeCDNRedirect {
		u, err := url.Parse(r.PrimaryDownloadURL)
		if err != nil {
			return nil, mismatch("CDN 地址无效")
		}
		if err = checkBinding(r.Version, u.Path); err != nil {
			return nil, err
		}
		if r.SHA256 != "" {
			if b, err := hex.DecodeString(r.SHA256); err != nil || len(b) != sha256.Size {
				return nil, mismatch("CDN 哈希格式错误")
			}
		}
		return r, nil
	}
	file, err := s.resolveReleaseFilePath(r, path)
	if err != nil {
		return nil, mismatch("本地安装包缺失，请核对托管文件")
	}
	if err = checkBinding(r.Version, filepath.Base(file)); err != nil {
		return nil, err
	}
	digest := s.inspectLocalFileDigestCached
	if refresh {
		digest = inspectLocalFileDigest
	}
	n, sha, err := digest(file)
	if err != nil {
		return nil, mismatch("无法读取安装包")
	}
	if err = checkDigest(r, n, sha); err != nil {
		return nil, err
	}
	r.SizeBytes, r.SHA256 = n, sha
	return r, nil
}

func pinnedDownload(r *SoftwareRelease, surface string) string {
	q := url.Values{"channel": {r.Channel}, "surface": {surface}, "version": {r.Version}, "sha256": {r.SHA256}}
	return "/api/v1/site/download/latest?" + q.Encode()
}

// Hash the same open handle used by ServeContent, including for range requests.
func verifyStream(f *os.File, r *SoftwareRelease) error {
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return mismatch("安装包读取失败")
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return mismatch("安装包无法定位")
	}
	return checkDigest(r, n, hex.EncodeToString(h.Sum(nil)))
}
