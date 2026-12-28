package soundgw

import (
	"cmp"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/adminaccess"
)

func (s *Service) serveAdmin(w http.ResponseWriter, r *http.Request) {
	a, ok := s.opt.User(r)
	if !ok || a.ID == "" {
		replyError(w, errLogin)
		return
	}
	if !a.Admin {
		replyError(w, fail(403, "forbidden", "需要管理员权限"))
		return
	}
	var v any
	var err error
	switch r.Method + " " + strings.TrimPrefix(r.URL.Path, AdminPrefix) {
	case "GET config":
		v = s.adminView(s.conf.Load())
	case "PUT config":
		v, err = s.saveConfig(w, r, a)
	case "POST check":
		v, err = s.check(w, r, a)
	case "GET orders":
		v, err = s.orders(r)
	case "GET usage":
		v, err = s.usage(r)
	case "GET users":
		v, err = s.users(r, a)
	default:
		err = errNoRoute
	}
	if err != nil {
		replyError(w, err)
		return
	}
	reply(w, 200, v)
}

type tester struct {
	ID       string `json:"id"`
	Username string `json:"username"`
}

type adminStorage struct {
	Bucket string `json:"bucket"`
	HasKey bool   `json:"hasKey"` // 两把密钥都已保存
	// External：服务器用环境变量接了旧的暂存服务，不填桶也能用。
	External bool `json:"external"`
}

type adminConfig struct {
	Version     string             `json:"version"`
	Mode        Mode               `json:"mode"`
	Testers     []tester           `json:"testers"`
	Model       string             `json:"model"`
	HasKey      bool               `json:"hasKey"`
	Storage     adminStorage       `json:"storage"`
	BaseMicros  *int64             `json:"baseMicros"`
	SplitMicros *int64             `json:"splitMicros"`
	SplitOpen   bool               `json:"splitOpen"`
	Kinds       map[Kind]KindPrice `json:"kinds"`
	Cost        CostPrice          `json:"cost"`
	Missing     []Missing          `json:"missing"`
	Warnings    []string           `json:"warnings"`
	UpdatedMs   int64              `json:"updatedMs"`
	UpdatedBy   string             `json:"updatedBy"`
}

func (s *Service) name(id string) string {
	if s.opt.FindUser != nil {
		if u, _ := s.opt.FindUser(id); u.Username != "" {
			return u.Username
		}
	}
	return id
}

func (s *Service) adminView(c *snapshot) adminConfig {
	out := adminConfig{
		Version: c.version(), Mode: c.Mode, Testers: []tester{}, Model: c.Model, HasKey: c.APIKey != "",
		Storage:    adminStorage{Bucket: c.Bucket, HasKey: c.AccessKey != "" && c.SecretKey != "", External: s.opt.StorageReady != nil && s.opt.StorageReady()},
		BaseMicros: c.BaseMicros, SplitMicros: c.SplitMicros, SplitOpen: c.SplitOpen, Kinds: c.Kinds, Cost: c.Cost,
		Missing: s.missing(c, ModeOff), Warnings: []string{}, UpdatedMs: c.at,
	}
	if c.actor != "" {
		out.UpdatedBy = s.name(c.actor)
	}
	for _, id := range c.TesterIDs {
		out.Testers = append(out.Testers, tester{id, s.name(id)})
	}
	if c.damaged {
		out.Warnings = append(out.Warnings, "服务器主密钥变了，保存过的密钥解不开，请重新填写")
	}
	if s.opt.Members.PricingAccount("", timeNow()).NoPoints {
		out.Warnings = append(out.Warnings, "服务器现在没有开启积分计费：用户用个人积分时不会扣分，但接口成本照常产生")
	}
	return out
}

// readOnly 是 GET 会返回、PUT 不能改的字段。界面常把整份配置改几项再发回来，这里收下但不理会。
type readOnly struct {
	Testers   json.RawMessage `json:"testers"`
	HasKey    json.RawMessage `json:"hasKey"`
	Missing   json.RawMessage `json:"missing"`
	Warnings  json.RawMessage `json:"warnings"`
	UpdatedMs json.RawMessage `json:"updatedMs"`
	UpdatedBy json.RawMessage `json:"updatedBy"`
}

// configInput 里没写的字段保持不变；密钥留空也是保持不变。
type configInput struct {
	readOnly
	Version     Version            `json:"version"`
	ConfirmLive bool               `json:"confirmLive"`
	Mode        Mode               `json:"mode"`
	TesterIDs   []string           `json:"testerIds"`
	Model       string             `json:"model"`
	APIKey      string             `json:"apiKey"`
	Storage     storageInput       `json:"storage"`
	BaseMicros  *int64             `json:"baseMicros"`
	SplitMicros *int64             `json:"splitMicros"`
	SplitOpen   bool               `json:"splitOpen"`
	Kinds       map[Kind]KindPrice `json:"kinds"`
	Cost        CostPrice          `json:"cost"`
}

type storageInput struct {
	Bucket    string          `json:"bucket"`
	AccessKey string          `json:"accessKey"`
	SecretKey string          `json:"secretKey"`
	HasKey    json.RawMessage `json:"hasKey"`
	External  json.RawMessage `json:"external"`
}

func clonePrice(p *int64) *int64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func (s *Service) saveConfig(w http.ResponseWriter, r *http.Request, a Account) (any, error) {
	if !a.Super {
		return nil, fail(403, "forbidden", "只有超级管理员能改")
	}
	s.gate.Lock()
	defer s.gate.Unlock()
	old := s.conf.Load()
	// 以当前值打底再解码，JSON 里没出现的字段就不会变。指针和列表要先复制，不能写到正在用的那份上。
	in := configInput{
		Mode: old.Mode, TesterIDs: slices.Clone(old.TesterIDs), Model: old.Model, Storage: storageInput{Bucket: old.Bucket},
		BaseMicros: clonePrice(old.BaseMicros), SplitMicros: clonePrice(old.SplitMicros), SplitOpen: old.SplitOpen, Kinds: map[Kind]KindPrice{}, Cost: old.Cost,
	}
	for k, p := range old.Kinds {
		in.Kinds[k] = KindPrice{p.Open, clonePrice(p.Micros)}
	}
	if err := decode(w, r, &in); err != nil {
		return nil, err
	}
	if string(in.Version) != old.version() {
		return nil, fail(409, "version_conflict", "配置已被别人改过，请刷新后再改")
	}
	if in.TesterIDs == nil {
		in.TesterIDs = []string{}
	}
	next := &snapshot{rev: old.rev + 1, at: timeNow().UnixMilli(), actor: a.ID, secrets: old.secrets}
	next.Settings = Settings{Mode: in.Mode, TesterIDs: in.TesterIDs, Model: strings.TrimSpace(in.Model), Bucket: strings.TrimSpace(in.Storage.Bucket), BaseMicros: in.BaseMicros, SplitMicros: in.SplitMicros, SplitOpen: in.SplitOpen, Kinds: in.Kinds, Cost: in.Cost}
	for _, v := range []struct {
		to   *string
		from string
	}{{&next.APIKey, in.APIKey}, {&next.AccessKey, in.Storage.AccessKey}, {&next.SecretKey, in.Storage.SecretKey}} {
		if t := strings.TrimSpace(v.from); t != "" {
			*v.to = t
		}
	}
	if err := next.Settings.validate(); err != nil {
		return nil, fail(400, "invalid_config", err.Error())
	}
	if err := next.secrets.validate(); err != nil {
		return nil, fail(400, "invalid_config", err.Error())
	}
	if s.opt.FindUser != nil {
		for _, id := range next.TesterIDs {
			if _, active := s.opt.FindUser(id); !active && !slices.Contains(old.TesterIDs, id) {
				return nil, fail(400, "invalid_tester", "测试账号不存在或已停用")
			}
		}
	}
	if next.Mode != ModeOff {
		if miss := s.missing(next, next.Mode); len(miss) > 0 {
			return nil, fail(409, "not_ready", "还不能开放："+miss[0].Message)
		}
	}
	if next.Mode == ModeLive && old.Mode != ModeLive && !in.ConfirmLive {
		return nil, fail(400, "confirm_live", "切到正式运营需要再确认一次")
	}
	if err := s.store.saveSettings(old, next); err != nil {
		if errors.Is(err, errVersion) {
			return nil, fail(409, "version_conflict", "配置已被别人改过，请刷新后再改")
		}
		logf("配置保存失败")
		return nil, err
	}
	s.conf.Store(next)
	adminaccess.SoundDiff(r, string(old.Mode), old.rev, string(next.Mode), next.rev)
	return s.adminView(next), nil
}

// CheckResult 如实写明检查了什么、没检查什么。
type CheckResult struct {
	OK      bool     `json:"ok"`
	Message string   `json:"message"`
	Checked []string `json:"checked"`
	Skipped []string `json:"skipped"`
}

func (s *Service) check(w http.ResponseWriter, r *http.Request, a Account) (any, error) {
	if !a.Super {
		return nil, fail(403, "forbidden", "只有超级管理员能检测")
	}
	var in struct {
		Target string `json:"target"`
	}
	if err := decode(w, r, &in); err != nil {
		return nil, err
	}
	c := s.ProviderConfig()
	switch in.Target {
	case "seed":
		out := CheckResult{Checked: []string{"密钥已保存且格式正确", "模型名已填写"}, Skipped: []string{"密钥是否有效", "账号是否开通了这个模型", "余额是否够用"}}
		switch {
		case c.APIKey == "":
			return CheckResult{Message: "还没有填 API 密钥", Checked: []string{}, Skipped: out.Skipped}, nil
		case c.Model == "":
			return CheckResult{Message: "还没有填模型名", Checked: out.Checked[:1], Skipped: out.Skipped}, nil
		}
		out.OK, out.Message = true, "只检查了密钥格式。供应商没有不收费的检测接口，要用测试账号生成一次才能确认"
		return out, nil
	case "storage":
		if c.Bucket == "" || c.AccessKey == "" || c.SecretKey == "" {
			return CheckResult{Message: "存储桶或访问密钥还没有填", Checked: []string{}, Skipped: []string{"能否连接、上传和删除"}}, nil
		}
		if s.opt.CheckStorage == nil {
			return CheckResult{OK: true, Message: "只检查了格式，没有连接存储", Checked: []string{"存储桶名称和密钥格式"}, Skipped: []string{"能否连接、上传和删除"}}, nil
		}
		return s.opt.CheckStorage(r.Context(), c), nil
	}
	return nil, errBadRequest
}

type orderRow struct {
	AdminJob
	RefundedMicros int64 `json:"refundedMicros"`
}

func finished(st Status) bool { return st == Ready || st == Partial || st == Failed }

func (s *Service) orders(r *http.Request) (any, error) {
	q := r.URL.Query()
	limit, before, state := 50, q.Get("before"), q.Get("state")
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 200 {
			return nil, errBadRequest
		}
		limit = n
	}
	if before != "" && !safeID.MatchString(before) || state != "" && state != "failed" && state != "review" {
		return nil, errBadRequest
	}
	items := []orderRow{}
	if s.jobs != nil {
		list, err := s.jobs.Recent(r.Context(), before, state, limit)
		if err != nil {
			return nil, err
		}
		for _, j := range list {
			j.Job, j.Username = tidy(j.Job), s.name(j.UserID)
			row := orderRow{AdminJob: j}
			if finished(j.Status) {
				row.RefundedMicros = j.ReservedMicros - j.ChargedMicros
			}
			items = append(items, row)
		}
	}
	return map[string]any{"items": items}, nil
}

type usageSum struct {
	Days           int   `json:"days"`
	Orders         int   `json:"orders"`
	Ready          int   `json:"ready"`
	Partial        int   `json:"partial"`
	Failed         int   `json:"failed"`
	Review         int   `json:"review"`
	ChargedMicros  int64 `json:"chargedMicros"`
	RefundedMicros int64 `json:"refundedMicros"`
	CostYuanE6     int64 `json:"costYuanE6"`
	// Truncated：单太多，只统计了最近的一部分。
	Truncated bool `json:"truncated,omitempty"`
}

func (u *usageSum) add(j AdminJob) {
	u.Orders++
	switch j.Status {
	case Ready:
		u.Ready++
	case Partial:
		u.Partial++
	case Failed:
		u.Failed++
	}
	if j.NeedsReview {
		u.Review++
	}
	if finished(j.Status) {
		u.ChargedMicros += j.ChargedMicros
		u.RefundedMicros += j.ReservedMicros - j.ChargedMicros
	}
	u.CostYuanE6 += j.CostYuanE6
}

const maxUsageRows = 20_000

var beijing = time.FixedZone("CST", 8*3600)

// usage 汇总最近几个自然日（北京时间，含今天）。成本是估算；不知道积分兑元的比例，所以不算毛利。
func (s *Service) usage(r *http.Request) (any, error) {
	sum := usageSum{Days: 30}
	if v := r.URL.Query().Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 366 {
			return nil, errBadRequest
		}
		sum.Days = n
	}
	y, m, d := timeNow().In(beijing).Date()
	start := time.Date(y, m, d-sum.Days+1, 0, 0, 0, 0, beijing).UnixMilli()
	before, more := "", s.jobs != nil
	for more {
		if sum.Orders >= maxUsageRows {
			sum.Truncated = true
			break
		}
		list, err := s.jobs.Recent(r.Context(), before, "", 200)
		if err != nil {
			return nil, err
		}
		more = len(list) == 200
		for _, j := range list {
			if j.CreatedMs < start {
				more = false
				break
			}
			sum.add(j)
			before = j.ID
		}
	}
	return sum, nil
}

// users 给「选测试账号」用，只列启用的账号，完全匹配的排最前。
func (s *Service) users(r *http.Request, a Account) (any, error) {
	if !a.Super {
		return nil, fail(403, "forbidden", "只有超级管理员能选测试账号")
	}
	items := []User{}
	if s.opt.ListUsers != nil {
		q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
		for _, u := range s.opt.ListUsers() {
			if strings.Contains(strings.ToLower(u.Username+" "+u.ID+" "+u.DisplayName), q) {
				items = append(items, u)
			}
		}
		exact := func(u User) int {
			if strings.EqualFold(u.Username, q) || strings.EqualFold(u.ID, q) {
				return 0
			}
			return 1
		}
		slices.SortFunc(items, func(a, b User) int {
			return cmp.Or(cmp.Compare(exact(a), exact(b)), strings.Compare(a.Username, b.Username), strings.Compare(a.ID, b.ID))
		})
		items = items[:min(30, len(items))]
	}
	return map[string]any{"items": items}, nil
}
