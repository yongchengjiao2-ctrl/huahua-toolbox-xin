package main

import (
	"net/http"
	"os"
	"path/filepath"
)

// adminEntryRedirect 决定 /admin/ 打开新版还是旧版站长后台（UI-06）。
//
// 新版构建在 <admin-dir>/next/（apps/webmaster-admin-ui 的产物）。只有当请求正好是 /admin/（目录本身）、
// 没有带 ?legacy=1、且 next/index.html 已构建时，才 302 到 /admin/next/，并原样带上查询参数
// （桌面端 AdminConsole 的 /admin/?token= 与剪辑接口管理页的 /admin/?tab= 都靠它）。
// 其余情况（?legacy=1、/admin/index.html、旧版脚本样式、未构建新版）一律照旧返回旧版文件。
func adminEntryRedirect(r *http.Request, rootDir string) (string, bool) {
	if r.URL.Path != "/admin/" || rootDir == "" || r.URL.Query().Get("legacy") == "1" {
		return "", false
	}
	if info, err := os.Stat(filepath.Join(rootDir, "next", "index.html")); err != nil || info.IsDir() {
		return "", false
	}
	target := "/admin/next/"
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	return target, true
}
