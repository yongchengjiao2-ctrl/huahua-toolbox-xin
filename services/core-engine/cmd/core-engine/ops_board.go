package main

import (
	"fmt"
	"net/http"
	"sort"
	"time"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/configdraft"
	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/siteadmin"
	"huahua-toolbox/core-engine/internal/webmaster"
)

// Project only the fields displayed in the filtered list. Counts and money
// always come from that same list, including when a source changes mid-refresh.
type opsItem struct {
	ID, Title, Detail, Action string
	At                        time.Time
	Fen                       int64
}
type opsCard struct {
	Key, Title, Period string
	Todo               bool
	Rows               []opsItem
	Total              int
	Fen                int64
}

func registerOpsBoard(mux *http.ServeMux, reg *catalog.Registry, users *auth.Service, wallet *membership.Engine, site *siteadmin.Service, wm *webmaster.Service) {
	mux.HandleFunc(adminaccess.OpsBoard, func(w http.ResponseWriter, r *http.Request) {
		if !requireAdmin(w, r) {
			return
		}
		if r.Method != "GET" {
			writeErr(w, 405, "仅支持查询")
			return
		}
		now := time.Now().In(time.FixedZone("CST", 8*3600))
		start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		today := func(t time.Time) bool { return !t.Before(start) && !t.After(now) }
		cards := []*opsCard{}
		card := func(key, title, period string, todo bool) *opsCard {
			c := &opsCard{Key: key, Title: title, Period: period, Todo: todo, Rows: []opsItem{}}
			cards = append(cards, c)
			return c
		}
		allowed := func(path string) bool { return adminaccess.BoardRead(r, path) }
		if allowed("/api/v1/webmaster/users/board") {
			all := card("users", "用户", "全部非站长账号", false)
			members := card("members", "有效会员", "当前会员权益", false)
			active := card("active", "活跃用户", "今日登录去重", false)
			for _, u := range buildUserBoard(users, wallet, site, wm) {
				if u.Tier == "admin" {
					continue
				}
				item := opsItem{ID: u.ID, Title: u.DisplayName + " @" + u.Username, Detail: u.TierName, Action: "user", At: u.CreatedAt}
				all.Rows = append(all.Rows, item)
				switch membership.PlanTier(u.Tier) {
				case membership.TierProMonth, membership.TierProYear, membership.TierStudioPro:
					m := item
					if u.RenewAt != nil {
						m.Detail += " · 到期 " + u.RenewAt.In(now.Location()).Format(time.DateOnly)
					}
					members.Rows = append(members.Rows, m)
				}
				if u.LastLoginAt != nil && today(*u.LastLoginAt) {
					item.At = *u.LastLoginAt
					active.Rows = append(active.Rows, item)
				}
			}
		}
		if allowed("/api/v1/site-admin/download-logs") {
			downloads := card("downloads", "客户端下载", "今日下载记录", false)
			for _, d := range site.DownloadsSince(start) {
				if today(d.CreatedAt) {
					downloads.Rows = append(downloads.Rows, opsItem{ID: d.ID, Title: d.FileName, Detail: d.Version + " · " + d.ClientSurface, At: d.CreatedAt, Action: "website"})
				}
			}
		}
		if allowed(adminaccess.CutProgress) {
			tasks := card("tasks", "剪辑任务", "今日有进度 · 按任务", false)
			failed := card("failed", "异常任务", "今日失败或中断", true)
			events, err := reg.LatestCutEvents()
			if err != nil {
				writeErr(w, 503, "无法读取任务进度")
				return
			}
			for _, e := range events {
				at := time.UnixMilli(e.At)
				if !today(at) {
					continue
				}
				item := opsItem{ID: e.Task, Title: e.Feature, Detail: e.State + " · " + e.Phase, At: at, Action: "cutProgress"}
				tasks.Rows = append(tasks.Rows, item)
				switch e.State {
				case "failed", "interrupted", "expired", "timed_out":
					failed.Rows = append(failed.Rows, item)
				}
			}
		}
		if allowed(adminaccess.Finance) {
			cash := card("cash", "充值实收", "今日到账 · 不含退款", false)
			issues := card("issues", "财务异常", "未核销及异常收款", true)
			for _, l := range wallet.ReportEntries("") {
				if l.Issue != "" {
					issues.Rows = append(issues.Rows, opsItem{ID: l.Ledger, Title: l.User, Detail: l.Issue + " " + l.Order, Action: "businessReport", At: l.At})
				}
				if l.ReceivedFen > 0 && today(l.At) {
					cash.Rows = append(cash.Rows, opsItem{ID: l.Order, Title: l.User, Detail: l.Ledger, Fen: l.ReceivedFen, At: l.At, Action: "cash"})
				}
			}
			reviews, err := reg.CutReviews()
			if err != nil {
				writeErr(w, 503, "无法读取对账待办")
				return
			}
			for _, t := range wallet.CutBindings() {
				if configdraft.CutIssue(t, reviews[t.TaskID]) != configdraft.CutIssueAnomaly {
					continue // 只剩模型费用的不算财务异常，在「任务与成本」里看
				}
				item := opsItem{ID: t.TaskID, Title: "剪辑结算", Detail: "冻结、扣除和退回的数目对不上", Action: "cutBilling", At: t.Settlement.At}
				for _, v := range reviews[t.TaskID] {
					if v.Handled == 0 {
						item.Detail, item.At = v.Reason, time.UnixMilli(v.Opened)
						break
					}
				}
				issues.Rows = append(issues.Rows, item)
			}
		}
		if allowed(adminaccess.ManualReviews) {
			pending := card("pending", "待核实充值", "全部待核实订单", true)
			for _, row := range wallet.ReviewQueue() {
				if row.Review != nil {
					continue
				}
				o := row.Order
				at := o.CreatedAt
				if o.ReportedAt != nil {
					at = *o.ReportedAt
				}
				pending.Rows = append(pending.Rows, opsItem{ID: o.ID, Title: o.ProductName, Detail: o.MerchantOrderNo + " · " + o.UserID, Fen: o.AmountFen, At: at, Action: "review"})
			}
		}
		if allowed("/api/v1/webmaster/announcements") {
			news := card("news", "已发布公告", "当前已发布", false)
			for _, a := range wm.ListAnnouncements(true) {
				news.Rows = append(news.Rows, opsItem{ID: a.ID, Title: a.Title, Detail: fmt.Sprintf("第 %d 版", a.Version), At: a.UpdatedAt, Action: "announcements"})
			}
		}
		if allowed("/api/v1/webmaster/support/sessions") {
			chats := card("support", "客服待回复", "全部等待客服会话", true)
			for _, s := range wm.ListSupportSessions("waiting_admin", "") {
				chats.Rows = append(chats.Rows, opsItem{ID: s.ID, Title: s.DisplayName, Detail: s.ClientSurface, At: s.LastMessageAt, Action: "support"})
			}
		}
		if allowed(adminaccess.ConfigRelease) && allowed("/api/v1/site-admin/releases") {
			releases := card("releases", "发布动态", "客户端与配置 · 最近 30 条", false)
			for _, v := range site.ListSoftwareReleases("") {
				releases.Rows = append(releases.Rows, opsItem{ID: v.ID, Title: "客户端 " + v.Version, Detail: v.Channel, Action: "website", At: v.PublishedAt})
			}
			history, err := reg.ReleaseHistory()
			if err != nil {
				writeErr(w, 503, "无法读取配置发布历史")
				return
			}
			for _, e := range history {
				releases.Rows = append(releases.Rows, opsItem{ID: fmt.Sprint(e.Seq), Title: fmt.Sprintf("剪辑配置 #%d", e.Revision), Detail: e.Action, At: e.At, Action: "configRelease"})
			}
		}
		for _, c := range cards {
			sort.Slice(c.Rows, func(i, j int) bool {
				a, b := c.Rows[i], c.Rows[j]
				if a.At.Equal(b.At) {
					return a.ID < b.ID
				}
				return a.At.After(b.At)
			})
			if c.Key == "releases" && len(c.Rows) > 30 {
				c.Rows = c.Rows[:30]
			}
			c.Total = len(c.Rows)
			for _, item := range c.Rows {
				c.Fen += item.Fen
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, 200, map[string]any{"at": now, "cards": cards})
	})
}
