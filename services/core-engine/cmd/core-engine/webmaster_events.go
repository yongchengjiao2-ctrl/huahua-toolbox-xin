package main

import (
	"net/http"
	"net/url"
	"strings"

	ac "huahua-toolbox/core-engine/internal/admincontract"
	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/siteadmin"
	"huahua-toolbox/core-engine/internal/soundgw"
	"huahua-toolbox/core-engine/internal/yingce"
)

const adminEventsPath = "/api/v1/webmaster/events"

func eventError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]ac.Problem{"error": {Code: code, Message: message}})
}

func eventQuery(q url.Values) (string, string, bool) {
	var key, id string
	for k, values := range q {
		switch k {
		case "page", "pageSize":
			continue
		case "userId", "taskId", "orderId", "ledgerId", "releaseId":
			if key != "" || len(values) != 1 || strings.TrimSpace(values[0]) == "" || len(values[0]) > 256 {
				return "", "", false
			}
			key, id = k, values[0]
		default:
			return "", "", false
		}
	}
	return key, id, key != ""
}

func registerAdminEvents(mux *http.ServeMux, requireAdmin func(http.ResponseWriter, *http.Request) (string, string, bool), users *auth.Service, members *membership.Engine, site *siteadmin.Service, tasks *yingce.TaskManager) {
	mux.HandleFunc(adminEventsPath, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if _, _, ok := requireAdmin(w, r); !ok {
			return
		}
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			eventError(w, 405, "method_not_allowed", "仅支持 GET")
			return
		}
		q, err := url.ParseQuery(r.URL.RawQuery)
		key, id, ok := eventQuery(q)
		page, valid := ac.ParsePagination(q)
		if err != nil || !ok || !valid {
			eventError(w, 400, "invalid_query", "请指定一个关联 ID 和有效分页")
			return
		}
		var events []ac.Event
		switch key {
		case "userId":
			if u, found := users.FindUser(id); found && u.ID == id {
				events = append(events, ac.New("user.created", id, u.CreatedAt, string(u.Status), ac.Links{UserID: ac.ID(id)}))
			}
			events = append(events, members.AdminEvents(id, "", "")...)
			events = append(events, site.DownloadEvents(id, "")...)
			events = append(events, tasks.TaskEvents(id, "")...)
		case "orderId":
			events = members.AdminEvents("", id, "")
		case "ledgerId":
			events = members.AdminEvents("", "", id)
		case "taskId":
			events = tasks.TaskEvents("", id)
		case "releaseId":
			for _, rel := range site.ListSoftwareReleases("") {
				if rel.ID == id {
					events = append(events, ac.New("release.published", id, rel.PublishedAt, "succeeded", ac.Links{ReleaseID: ac.ID(id)}))
					break
				}
			}
			events = append(events, site.DownloadEvents("", id)...)
		}
		if len(events) == 0 {
			eventError(w, 404, "not_found", "未找到关联记录")
			return
		}
		writeJSON(w, 200, page.Events(events))
	})
}
func adminAuthError(w http.ResponseWriter, r *http.Request, status int, legacy string) {
	if strings.HasPrefix(r.URL.Path, soundgw.UserPrefix) || strings.HasPrefix(r.URL.Path, soundgw.AdminPrefix) {
		eventError(w, status, map[int]string{401: "unauthorized", 403: "forbidden"}[status], legacy)
		return
	}
	if r.URL.Path != adminEventsPath && r.URL.Path != workspacePath {
		writeErr(w, status, legacy)
		return
	}
	if status == http.StatusUnauthorized {
		eventError(w, status, "unauthorized", "请先登录")
		return
	}
	eventError(w, status, "forbidden", "需要管理员权限")
}
