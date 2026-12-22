package main

import (
	"net/http"
	"slices"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/configdraft"
	"huahua-toolbox/core-engine/internal/cut"
	"huahua-toolbox/core-engine/internal/pricing"
	"huahua-toolbox/core-engine/internal/siteadmin"
)

type versionReport struct {
	Server, Client, Website, Update, File, SHA256, Notes, Mode string
	Bytes, Config                                              int64
	Plans                                                      int
	Pilot, Legacy                                              bool
	Issues                                                     []string
}

func registerVersionStatus(mux *http.ServeMux, reg *catalog.Registry, site *siteadmin.Service, path string) {
	mux.HandleFunc(adminaccess.VersionStatus, func(w http.ResponseWriter, r *http.Request) {
		if !requireAdmin(w, r) {
			return
		}
		if r.Method != "GET" {
			writeErr(w, 405, "仅支持查询")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		v := versionReport{Server: buildVersion, Issues: []string{}}
		issue := func(s string) { v.Issues = append(v.Issues, s) }
		if _, err := siteadmin.ValidateReleaseVersion(v.Server); err != nil {
			issue("服务端构建版本无效")
		}
		live, err := reg.ReleaseState()
		rev, hashes, readErr := reg.Published("cut")
		if err != nil || readErr != nil || live.Revision != rev || !slices.Equal(live.Stable, hashes) {
			issue("配置发布指针与审核清单不一致，请检查配置发布中心")
		} else {
			v.Config, v.Plans, v.Pilot, v.Legacy = rev, len(hashes), live.Pilot(), live.Legacy
			svc := configdraft.Service{Prices: pricing.Service{Registry: reg}}
			version, features := cut.ClientProfile()
			if v.Pilot {
				hashes = append(hashes, live.Candidate...)
			}
			for _, hash := range hashes {
				snap, err := svc.Load(hash)
				if err != nil {
					issue("配置快照缺失或摘要不一致 · " + hash)
					continue
				}
				view, err := snap.ClientView(configdraft.Client{Schema: configdraft.Schema, Version: version, Features: features})
				if err != nil || view.AppID != "cut" || !slices.Contains(features, view.FeatureID) {
					issue("剪辑配置与内置能力不一致 · " + hash)
				}
			}
		}
		if active, ok := site.GetLatestSoftwareRelease("stable"); ok {
			v.Client, v.File, v.Mode, v.Bytes, v.SHA256, v.Notes = active.Version, active.FileName, active.DownloadMode, active.SizeBytes, active.SHA256, active.ReleaseNotes
		}
		pkg, err := site.VerifiedRelease("stable", path, true)
		if err != nil {
			issue("正式安装包 · " + err.Error())
		} else {
			v.Bytes, v.SHA256 = pkg.SizeBytes, pkg.SHA256
			if v.Bytes <= 0 || v.SHA256 == "" {
				issue("安装包缺少大小或 SHA-256，无法安全更新")
			}
			if v.Notes == "" {
				issue("正式版本缺少变更记录")
			}
		}
		web := site.GetPublicSiteInfo(path).LatestRelease
		if web != nil {
			v.Website = web.Version
		}
		if web == nil || v.Website != v.Client || web.SHA256 != v.SHA256 || web.SizeBytes != v.Bytes || web.FileName != v.File || web.ReleaseNotes != v.Notes {
			issue("官网清单不可用或与正式安装包不一致")
		}
		update, err := site.CheckSoftwareUpdate(v.Client, "stable", path)
		if err == nil {
			v.Update = update.LatestVersion
		}
		if err != nil || v.Update != v.Client || update.HasUpdate || update.FileSizeBytes != v.Bytes || update.SHA256 != v.SHA256 || update.FileName != v.File || update.ReleaseNotes != v.Notes {
			issue("更新检查不可用或与正式安装包不一致")
		}
		writeJSON(w, 200, v)
	})
}
