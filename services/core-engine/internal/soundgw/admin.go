package soundgw

import (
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
	default:
		err = errNoRoute
	}
	if err != nil {
		replyError(w, err)
		return
	}
	reply(w, 200, v)
}

type person struct {
	ID   string `json:"id"`
	Name string `json:"name"`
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
	TesterIDs   []string           `json:"testerIds"`
	Testers     []person           `json:"testers"`
	Model       string             `json:"model"`
	HasKey      bool               `json:"hasKey"`
	Storage     adminStorage       `json:"storage"`
	BaseMicros  *int64             `json:"baseMicros"`
	SplitMicros *int64             `json:"splitMicros"`
	SplitOpen   bool               `json:"splitOpen"`
	Kinds       map[Kind]KindPrice `json:"kinds"`
	Cost        Cost               `json:"cost"`
	MissingTest []Missing          `json:"missingTest"`
	MissingLive []Missing          `json:"missingLive"`
	Warnings    []string           `json:"warnings"`
	UpdatedMs   int64              `json:"updatedMs"`
	UpdatedBy   string             `json:"updatedBy"`
}

func (s *Service) name(id string) string {
	if s.opt.FindUser != nil {
		if name, _ := s.opt.FindUser(id); name != "" {
			return name
		}
	}
	return id
}

func (s *Service) adminView(c *snapshot) adminConfig {
	out := adminConfig{
		Version: c.version(), Mode: c.Mode, TesterIDs: c.TesterIDs, Testers: []person{}, Model: c.Model, HasKey: c.APIKey != "",
		Storage:    adminStorage{Bucket: c.Bucket, HasKey: c.AccessKey != "" && c.SecretKey != "", External: s.opt.StorageReady != nil && s.opt.StorageReady()},
		BaseMicros: c.BaseMicros, SplitMicros: c.SplitMicros, SplitOpen: c.SplitOpen, Kinds: c.Kinds, Cost: c.Cost,
		MissingTest: s.missing(c, ModeTest), MissingLive: s.missing(c, ModeLive), Warnings: []string{}, UpdatedMs: c.at,
	}
	if c.actor != "" {
		out.UpdatedBy = s.name(c.actor)
	}
	for _, id := range c.TesterIDs {
		out.Testers = append(out.Testers, person{id, s.name(id)})
	}
	if c.damaged {
		out.Warnings = append(out.Warnings, "服务器主密钥变了，保存过的密钥解不开，请重新填写")
	}
	if s.opt.Members.PricingAccount("", timeNow()).NoPoints {
		out.Warnings = append(out.Warnings, "服务器现在没有开启积分计费：用户用个人积分时不会扣分，但接口成本照常产生")
	}
	return out
}

// configInput 里没写的字段保持不变；密钥留空也是保持不变。
type configInput struct {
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
	Cost        Cost               `json:"cost"`
}

type storageInput struct {
	Bucket    string `json:"bucket"`
	AccessKey string `json:"accessKey"`
	SecretKey string `json:"secretKey"`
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
	OK         bool     `json:"ok"`
	Message    string   `json:"message"`
	Checked    []string `json:"checked"`
	NotChecked []string `json:"notChecked"`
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
		out := CheckResult{Checked: []string{"密钥已保存且格式正确", "模型名已填写"}, NotChecked: []string{"密钥是否有效", "账号是否开通了这个模型", "余额是否够用"}}
		switch {
		case c.APIKey == "":
			return CheckResult{Message: "还没有填 API 密钥", Checked: []string{}, NotChecked: out.NotChecked}, nil
		case c.Model == "":
			return CheckResult{Message: "还没有填模型名", Checked: out.Checked[:1], NotChecked: out.NotChecked}, nil
		}
		out.OK, out.Message = true, "只检查了密钥格式。供应商没有不收费的检测接口，要用测试账号生成一次才能确认"
		return out, nil
	case "storage":
		if c.Bucket == "" || c.AccessKey == "" || c.SecretKey == "" {
			return CheckResult{Message: "存储桶或访问密钥还没有填", Checked: []string{}, NotChecked: []string{"能否连接、上传和删除"}}, nil
		}
		if s.opt.CheckStorage == nil {
			return CheckResult{OK: true, Message: "只检查了格式，没有连接存储", Checked: []string{"存储桶名称和密钥格式"}, NotChecked: []string{"能否连接、上传和删除"}}, nil
		}
		return s.opt.CheckStorage(r.Context(), c), nil
	}
	return nil, errBadRequest
}

type orderRow struct {
	AdminJob
	Account        string `json:"account"`
	RefundedMicros int64  `json:"refundedMicros"`
}

func finished(st Status) bool { return st == Ready || st == Partial || st == Failed }

func (s *Service) orders(r *http.Request) (any, error) {
	q := r.URL.Query()
	limit, before := 50, q.Get("before")
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 200 {
			return nil, errBadRequest
		}
		limit = n
	}
	if before != "" && !safeID.MatchString(before) {
		return nil, errBadRequest
	}
	items, next := []orderRow{}, ""
	if s.jobs != nil {
		// 多取一条，用来判断还有没有下一页。
		list, err := s.jobs.Recent(r.Context(), before, limit+1)
		if err != nil {
			return nil, err
		}
		if len(list) > limit {
			list = list[:limit]
			next = list[limit-1].ID
		}
		for _, j := range list {
			j.Job = tidy(j.Job)
			row := orderRow{AdminJob: j, Account: s.name(j.UserID)}
			if finished(j.Status) {
				row.RefundedMicros = j.ReservedMicros - j.ChargedMicros
			}
			items = append(items, row)
		}
	}
	return map[string]any{"items": items, "next": next}, nil
}

type usageSum struct {
	Orders         int   `json:"orders"`
	Ready          int   `json:"ready"`
	Partial        int   `json:"partial"`
	Failed         int   `json:"failed"`
	NeedsReview    int   `json:"needsReview"`
	ChargedMicros  int64 `json:"chargedMicros"`
	RefundedMicros int64 `json:"refundedMicros"`
	CostYuanE6     int64 `json:"costYuanE6"`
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
		u.NeedsReview++
	}
	if finished(j.Status) {
		u.ChargedMicros += j.ChargedMicros
		u.RefundedMicros += j.ReservedMicros - j.ChargedMicros
	}
	u.CostYuanE6 += j.CostYuanE6
}

type usageDay struct {
	Day string `json:"day"`
	usageSum
}

const maxUsageRows = 20_000

var beijing = time.FixedZone("CST", 8*3600)

// usage 按北京时间的自然日汇总最近几天，含今天。成本是估算；不知道积分兑元的比例，所以不算毛利。
func (s *Service) usage(r *http.Request) (any, error) {
	days := 30
	if v := r.URL.Query().Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 366 {
			return nil, errBadRequest
		}
		days = n
	}
	y, m, d := timeNow().In(beijing).Date()
	start := time.Date(y, m, d-days+1, 0, 0, 0, 0, beijing)
	byDay := make([]usageDay, days)
	index := map[string]*usageDay{}
	for i := range byDay {
		byDay[i].Day = start.AddDate(0, 0, i).Format(time.DateOnly)
		index[byDay[i].Day] = &byDay[i]
	}
	var total usageSum
	rows, before, more := 0, "", s.jobs != nil
	for more && rows < maxUsageRows {
		list, err := s.jobs.Recent(r.Context(), before, 200)
		if err != nil {
			return nil, err
		}
		more = len(list) == 200
		for _, j := range list {
			rows++
			if j.CreatedMs < start.UnixMilli() {
				more = false
				break
			}
			total.add(j)
			if day := index[time.UnixMilli(j.CreatedMs).In(beijing).Format(time.DateOnly)]; day != nil {
				day.add(j)
			}
		}
		if len(list) > 0 {
			before = list[len(list)-1].ID
		}
	}
	return map[string]any{"days": days, "total": total, "byDay": byDay, "truncated": more}, nil
}
