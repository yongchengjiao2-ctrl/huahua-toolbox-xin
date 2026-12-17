package main

import (
	"errors"
	"net/http"
	"sort"
	"strings"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cut"
	"huahua-toolbox/core-engine/internal/cutgw"
	"huahua-toolbox/core-engine/internal/usportal"
)

type resourceRef struct {
	AppID     string   `json:"appId"`
	FeatureID string   `json:"featureId"`
	Name      string   `json:"name"`
	EntryIDs  []string `json:"entryIds"`
}
type resource struct {
	ID      string                `json:"resourceId"`
	Kind    string                `json:"kind"`
	Name    string                `json:"name"`
	Origin  string                `json:"origin"`
	Mode    string                `json:"soundMode,omitempty"`
	Billing string                `json:"billing"`
	Refs    []resourceRef         `json:"references"`
	Skills  []cutgw.ResourceSkill `json:"skills,omitempty"`
	Impact  string                `json:"impact"`
}

type resourceGraph struct {
	apps *catalog.Registry
	gw   *cutgw.Gateway
}

// Resolve references from the current feature drafts, registered workspace
// tools, gateway Skill catalog and portal source IDs, without a second media store.
func (g resourceGraph) resolve(sources []usportal.MediaSource, all bool) ([]resource, error) {
	drafts, err := g.apps.Drafts(catalog.FeatureQuery{AppID: "cut"})
	if err != nil {
		return nil, err
	}
	refs := map[string]resourceRef{}
	for _, d := range drafts {
		ref := resourceRef{AppID: d.AppID, FeatureID: d.ID, Name: d.Name}
		for _, e := range d.Entries {
			ref.EntryIDs = append(ref.EntryIDs, e.ID)
		}
		refs[d.ID] = ref
	}
	apps, err := g.apps.List("", false)
	if err != nil {
		return nil, err
	}
	for _, a := range apps {
		if a.ID == a.Entry {
			refs[a.ID] = resourceRef{a.ID, a.Entry, a.Name, []string{a.Entry}}
		}
	}
	skills, err := g.gw.ResourceSkills()
	if err != nil {
		return nil, err
	}
	out := []resource{}
	add := func(id, kind, name, origin, mode, billing string, ids ...string) {
		r := resource{ID: id, Kind: kind, Name: name, Origin: origin, Mode: mode, Billing: billing}
		for _, key := range ids {
			ref, ok := refs[key]
			if !ok {
				err = errors.New("unresolved resource reference")
				return
			}
			r.Refs = append(r.Refs, ref)
		}
		r.Impact = "内置或用户资源，请先处理功能引用。后台不会删除本机文件。"
		if mode == "cloud" {
			r.Impact = "停用前请核对剪辑网关与关联功能。仅在用户选择云端并确认报价后使用。"
		} else if mode == "local" || mode == "lx" {
			r.Impact += " 缺失时保持免费模式，不转云端。"
		}
		out = append(out, r)
	}
	if all {
		add("music.local", "music", "本机音乐与共享盘", "剪辑音乐库 / 用户绑定目录", "local", "free", "cut.music.local", "cut.music.plan", "audio-library")
		add("sfx.local", "sfx", "本机音效", "剪辑音乐库 / 索引与听音打标", "local", "free", "cut.music.local", "cut.music.plan", "cut.music.tags", "audio-library")
		add("music.lx", "music", "洛雪下载目录", "洛雪播放器 / 已下载文件", "lx", "free", "cut.music.lx", "audio-library")
		add("sfx.woosh", "sfx", "本机 Woosh", "本机声音生成器", "local", "free", "cut.sfx.woosh")
		add("media.project", "asset", "项目素材", "项目文件 / 导入目录", "", "free", "cut.media")
		add("media.drafts", "asset", "剪映草稿共享库", "工作台 / 草稿共享", "", "tool", "jianying-draft-library")
		add("media.skills", "asset", "素材与 Skill 库", "工作台 / 素材库", "", "tool", "skill-hub")
		keys := make([]string, 0, len(cut.Templates))
		for key := range cut.Templates {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			name := cut.Templates[key]
			add("template."+key, "template", name, "剪辑新建向导 / 成片类型", "", "free", "cut.copywrite")
			if err != nil {
				return nil, err
			}
			category := strings.Split(name, " / ")[0]
			if key == "free" {
				category = "自由"
			}
			for _, s := range skills {
				if s.Category == category {
					out[len(out)-1].Skills = append(out[len(out)-1].Skills, s)
				}
			}
		}
		for _, id := range []string{"cut.sfx.text", "cut.sfx.video", "cut.sfx.separate", "cut.vision"} {
			add("gateway."+id, "sfx", refs[id].Name, "剪辑网关 / 显式选择并确认报价", "cloud", "gateway", id)
		}
	}
	for _, v := range sources {
		if v.Kind == "film" {
			add(v.ID, v.Kind, v.Name, v.Origin, "", "tool", "entertainment-suite")
		} else {
			add(v.ID, v.Kind, v.Name, v.Origin, "lx", "free", "cut.music.lx", "audio-library")
		}
		if err != nil {
			return nil, err
		}
		r := &out[len(out)-1]
		r.Impact = "移除后播放器将不再从该配置取得此线路。已下载文件保留。"
		if v.Kind == "music" {
			r.Impact += " 洛雪仍为免费模式，不转云端。"
		}
	}
	if err != nil {
		return nil, err
	}
	for i := range out {
		r := &out[i]
		if r.ID != "music.local" && r.ID != "sfx.local" && r.ID != "music.lx" && r.ID != "gateway.cut.vision" {
			continue
		}
		for _, s := range skills {
			if s.SoundMode == "" || s.SoundMode == r.Mode {
				r.Skills = append(r.Skills, s)
			}
		}
	}
	return out, nil
}

func registerResources(mux *http.ServeMux, apps *catalog.Registry, portal *usportal.Service, gw *cutgw.Gateway) {
	graph := resourceGraph{apps, gw}
	portal.MediaImpact = func(removed []usportal.MediaSource) (any, error) { return graph.resolve(removed, false) }
	mux.HandleFunc(adminaccess.Resources, func(w http.ResponseWriter, r *http.Request) {
		if !requireAdmin(w, r) {
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != "GET" {
			writeErr(w, 405, "仅支持查询")
			return
		}
		sources, err := portal.MediaSources(r.Context())
		if err != nil {
			writeErr(w, 503, "读取资源来源失败")
			return
		}
		rows, err := graph.resolve(sources, true)
		if err != nil {
			writeErr(w, 503, "资源引用未解析，暂不可停用")
			return
		}
		q := r.URL.Query()
		id, app, feature := q.Get("resourceId"), q.Get("appId"), q.Get("featureId")
		result := []resource{}
		for _, row := range rows {
			if id != "" && row.ID != id {
				continue
			}
			for _, ref := range row.Refs {
				if (app == "" || ref.AppID == app) && (feature == "" || ref.FeatureID == feature) {
					result = append(result, row)
					break
				}
			}
		}
		if id != "" && len(result) == 0 {
			writeErr(w, 404, "未找到匹配的资源")
			return
		}
		writeJSON(w, 200, map[string]any{"items": result})
	})
}
