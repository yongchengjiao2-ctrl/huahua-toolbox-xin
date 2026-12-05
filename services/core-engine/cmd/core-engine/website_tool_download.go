package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/entitlement"
	"huahua-toolbox/core-engine/internal/membership"
)

var safeToolIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

func registerWebsiteToolDownloadRoutes(
	mux *http.ServeMux,
	mode string,
	publicURL string,
	entSvc *entitlement.Service,
	memberEngine *membership.Engine,
	optionalIdentity func(r *http.Request) (userID, username, role string, loggedIn bool),
) {
	toolMap := make(map[string]catalog.ToolItem)
	for _, it := range catalog.AllTools() {
		toolMap[it.ID] = it
	}

	mux.HandleFunc("/api/v1/site/download/tool", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeErr(w, http.StatusMethodNotAllowed, "GET or HEAD required")
			return
		}
		toolID := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("id")))
		if !safeToolIDPattern.MatchString(toolID) {
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"ok":    false,
				"code":  "INVALID_TOOL_ID",
				"error": "请提供有效的独立软件标识 id",
			})
			return
		}
		tool, exists := toolMap[toolID]
		if !exists {
			writeJSON(w, http.StatusNotFound, map[string]any{
				"ok":    false,
				"code":  "TOOL_NOT_FOUND",
				"error": "未找到对应的软件模块",
			})
			return
		}

		// Check live entitlement rule (reflects real-time admin policy changes immediately!)
		rule, hasRule := entSvc.GetFeatureRule(toolID)
		if !hasRule || !rule.StandaloneDownloadable {
			writeJSON(w, http.StatusNotFound, map[string]any{
				"ok":    false,
				"code":  "STANDALONE_DISABLED",
				"error": "该模块当前未开启独立下载，请在完整套件中使用或联系管理员在策略后台上架",
			})
			return
		}

		// Enforce paid_only gate strictly on server side
		if rule.UnlockTier == entitlement.TierPaidOnly {
			uid, _, role, loggedIn := optionalIdentity(r)
			if !loggedIn {
				writeJSON(w, http.StatusPaymentRequired, map[string]any{
					"ok":    false,
					"code":  "FEATURE_LOCKED_PAID_ONLY",
					"error": "该独立软件属于「付费专享」功能，请先登录已开通会员的统一账号后下载",
				})
				return
			}
			isAdmin := mode == "server" && strings.EqualFold(strings.TrimSpace(role), string(auth.RoleAdmin))
			hasPaid := false
			if memberEngine != nil {
				hasPaid, _ = memberEngine.HasPaidEntitlement(uid)
			}
			if !isAdmin && !hasPaid {
				writeJSON(w, http.StatusPaymentRequired, map[string]any{
					"ok":    false,
					"code":  "FEATURE_LOCKED_PAID_ONLY",
					"error": "当前账号尚未开通会员权益，请开通个人专业版或团队旗舰版后下载此独立软件",
				})
				return
			}
		}

		origin := strings.TrimRight(strings.TrimSpace(publicURL), "/")
		if origin == "" {
			scheme := "http"
			if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
				scheme = "https"
			}
			origin = scheme + "://" + r.Host
		}

		zipBytes, shaHex, err := buildStandaloneToolZip(tool, rule, origin)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "打包独立软件启动包失败: "+err.Error())
			return
		}

		fileName := fmt.Sprintf("Huahua-%s-portable-win64.zip", sanitizePascalToolID(tool.ID))
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fileName))
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(zipBytes)))
		w.Header().Set("X-Huahua-Package-SHA256", shaHex)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "private, no-store")
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodHead {
			return
		}
		_, _ = w.Write(zipBytes)
	})
}

func sanitizePascalToolID(id string) string {
	parts := strings.Split(id, "-")
	var b strings.Builder
	for _, p := range parts {
		if p == "" {
			continue
		}
		b.WriteString(strings.ToUpper(p[:1]))
		if len(p) > 1 {
			b.WriteString(p[1:])
		}
	}
	return b.String()
}

func tierDisplayName(t entitlement.UnlockTier) string {
	switch t {
	case entitlement.TierFreeForever:
		return "永久免费"
	case entitlement.TierTrialThenPaid:
		return "试后付费（每机免费试用）"
	case entitlement.TierPaidOnly:
		return "付费专享（已验证会员授权）"
	default:
		return string(t)
	}
}

func buildStandaloneToolZip(tool catalog.ToolItem, rule entitlement.FeatureRule, origin string) ([]byte, string, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	pascal := sanitizePascalToolID(tool.ID)

	manifest := map[string]any{
		"schema":                 "huahua.standalone.launcher/v1",
		"toolId":                 tool.ID,
		"name":                   tool.Name,
		"group":                  tool.Group,
		"description":            tool.Description,
		"unlockTier":             string(rule.UnlockTier),
		"unlockTierLabel":        tierDisplayName(rule.UnlockTier),
		"standaloneDownloadable": rule.StandaloneDownloadable,
		"cloudCoreProtected":     rule.CloudCoreProtected,
		"serverOrigin":           origin,
		"launchHash":             "#tool=" + tool.ID,
		"installerDownloadUrl":   origin + "/api/v1/site/download/latest",
		"generatedAt":            now,
	}
	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, "", err
	}

	ps1Script := fmt.Sprintf(`# 花花工具箱 · 独立模块便携启动器
# 模块：%s (%s)
# 授权模式：%s
$ErrorActionPreference = "SilentlyContinue"
$ToolId = "%s"
$Origin = "%s"

Write-Host "===============================================" -ForegroundColor Yellow
Write-Host "  花花工具箱 · 独立软件启动器" -ForegroundColor Yellow
Write-Host "  模块：%s" -ForegroundColor Cyan
Write-Host "===============================================" -ForegroundColor Yellow

$candidates = @(
  "$env:LOCALAPPDATA\HuahuaToolboxV6\HuahuaToolbox.exe",
  "D:\HuahuaToolboxV6\HuahuaToolbox.exe",
  "C:\Program Files\HuahuaToolboxV6\HuahuaToolbox.exe"
)
$exe = $candidates | Where-Object { Test-Path $_ } | Select-Object -First 1
if ($exe) {
  Write-Host "已检测到本机花花运行库，正在直达模块 [$ToolId] ..." -ForegroundColor Green
  Start-Process -FilePath $exe -ArgumentList "--open-tool=$ToolId"
  exit 0
}

Write-Host "未检测到本机桌面壳，正在通过浏览器打开花花官网模块详情与运行库下载页..." -ForegroundColor Yellow
Start-Process "$Origin/website/#tool/$ToolId"
`, tool.Name, tool.ID, tierDisplayName(rule.UnlockTier), tool.ID, origin, tool.Name)

	batScript := fmt.Sprintf("@echo off\r\nchcp 65001 >nul\r\npowershell -NoProfile -ExecutionPolicy Bypass -File \"%%~dp0Launch-%s.ps1\"\r\n", pascal)

	readme := fmt.Sprintf(`花花工具箱 · 独立软件便携启动包
================================================
软件名称：%s
模块标识：%s
所属分组：%s
授权政策：%s
打包时间：%s

一、功能简介
%s

二、使用方法（Windows 10 / 11 x64）
1. 解压本压缩包到任意文件夹。
2. 双击运行 Launch-%s.bat（或右键使用 PowerShell 运行 Launch-%s.ps1）。
3. 若本机已安装花花运行库，将自动直达「%s」工作区；
   若尚未安装运行库，将自动引导下载统一运行库（仅约 7.7 MB，SHA-256 校验，卸载不删个人数据）。

三、官方入口
- 官网首页：%s/website/
- 模块详情：%s/website/#tool/%s
`, tool.Name, tool.ID, tool.Group, tierDisplayName(rule.UnlockTier), now, tool.Description, pascal, pascal, tool.Name, origin, origin, tool.ID)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	files := []struct {
		name string
		data []byte
	}{
		{"README.txt", []byte(readme)},
		{"manifest.json", manifestBytes},
		{fmt.Sprintf("Launch-%s.bat", pascal), []byte(batScript)},
		{fmt.Sprintf("Launch-%s.ps1", pascal), []byte(ps1Script)},
	}
	for _, f := range files {
		hdr := &zip.FileHeader{
			Name:     f.name,
			Method:   zip.Deflate,
			Modified: time.Now(),
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			_ = zw.Close()
			return nil, "", err
		}
		if _, err := w.Write(f.data); err != nil {
			_ = zw.Close()
			return nil, "", err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, "", err
	}
	out := buf.Bytes()
	sum := sha256.Sum256(out)
	return out, hex.EncodeToString(sum[:]), nil
}
