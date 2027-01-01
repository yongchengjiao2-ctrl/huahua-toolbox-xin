package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/configdraft"
	"huahua-toolbox/core-engine/internal/cutgw"
	"huahua-toolbox/core-engine/internal/cutjob"
	"huahua-toolbox/core-engine/internal/pricing"
	"huahua-toolbox/core-engine/internal/yingce"
)

// Independent of the retired, paid editor gateway. No historical routing
// configuration, wallet reservation or charge is involved.
type dialogSwitch struct {
	Fees    *cutjob.DialogFees   `json:"fees,omitempty"`
	Film    *cutjob.FilmSettings `json:"film,omitempty"`
	Enabled bool                 `json:"enabled"`
	Rev     int64                `json:"rev"`
}

func persistDialogSwitch(path string, state dialogSwitch) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".dialog-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(state)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func registerCutDialog(mux *http.ServeMux, dir string, prices pricing.Service, channels *yingce.ChannelStore, pricingStore *yingce.PricingStore) {
	path := filepath.Join(dir, "cut-gateway", "dialog.json")
	var mu sync.Mutex
	var state dialogSwitch
	if raw, err := os.ReadFile(path); err == nil {
		if json.Unmarshal(raw, &state) != nil || state.Rev < 1 {
			state = dialogSwitch{}
			// 读不懂的文件留一份，下次保存才不会把站长定过的价格和开关一起盖掉。
			if err := os.Rename(path, path+".bad"); err != nil {
				log.Printf("对话改片设置读不出来，备份也没成功: %v", err)
			} else {
				log.Printf("对话改片设置读不出来，已按关闭处理，原文件留在 %s.bad", path)
			}
		}
	}
	busy := make(map[string]bool)
	svc := configdraft.Service{Prices: prices}
	if prices.Gateway.MCPOnly() {
		prices.Gateway.BindRuntime(svc.DialogAllowed, nil)
	}
	decode := func(w http.ResponseWriter, r *http.Request, size int64, dest any) bool {
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, size))
		d.DisallowUnknownFields()
		return d.Decode(dest) == nil && d.Decode(new(any)) == io.EOF
	}
	availability := func(s dialogSwitch, uid string) (cutgw.RuntimeStamp, string, string) {
		model := channels.CutDialogModel(pricingStore)
		runtime, allowed := prices.Gateway.DialogRuntime(uid)
		switch {
		case !s.Enabled:
			return runtime, model, "站长尚未开启对话改片"
		case model == "":
			return runtime, model, "尚未设置可用的共享文本模型"
		case runtime.Mode == "off":
			return runtime, model, "AI 运行模式已关闭"
		case runtime.Mode == "test" && !allowed:
			return runtime, model, "当前仅限站长和指定账号测试"
		case !allowed:
			return runtime, model, "当前账号没有花花剪辑权限"
		}
		return runtime, model, ""
	}
	status := func(w http.ResponseWriter, s dialogSwitch, uid string, adminView bool) {
		runtime, model, message := availability(s, uid)
		film := s.Film.OrDefault()
		if !adminView && message != "" {
			// Draft rates and model names are for authorized testers only.
			model, s.Fees = "", nil
		}
		out := map[string]any{"fees": s.Fees, "enabled": s.Enabled, "rev": s.Rev, "model": model, "ready": message == "", "mode": runtime.Mode, "message": message, "points": 0, "stream": true}
		if adminView || message == "" {
			out["film"] = film
		}
		writeJSON(w, 200, out)
	}
	mux.HandleFunc(adminaccess.ArchivedChannel, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !requireAdmin(w, r) {
			return
		}
		if who := currentPrincipal(r); who.Role != auth.RoleAdmin || adminaccess.Granted(r, who.ID) {
			writeErr(w, 403, "仅站长可清理历史渠道")
			return
		}
		if r.Method != http.MethodPost {
			writeErr(w, 405, "请使用 POST")
			return
		}
		var req struct {
			ID  string `json:"channelId"`
			Rev int64  `json:"rev"`
		}
		if !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json") || !decode(w, r, 2048, &req) {
			writeErr(w, 400, "请核对历史渠道信息")
			return
		}
		code, result := prices.Gateway.DeleteArchivedChannel(req.ID, req.Rev)
		if code != 200 {
			msg, _ := result.(string)
			writeErr(w, code, msg)
			return
		}
		writeJSON(w, 200, result)
	})
	mux.HandleFunc(adminaccess.CutDialog, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !requireAdmin(w, r) {
			return
		}
		if who := currentPrincipal(r); who.Role != auth.RoleAdmin || adminaccess.Granted(r, who.ID) {
			writeErr(w, 403, "仅站长可操作")
			return
		}
		switch r.Method {
		case http.MethodGet:
			mu.Lock()
			s := state
			mu.Unlock()
			status(w, s, currentPrincipal(r).ID, true)
		case http.MethodPut:
			var req struct {
				Enabled *bool              `json:"enabled"`
				Fees    *cutjob.DialogFees `json:"fees"`
				Film    *cutjob.FilmUpdate `json:"film"`
				Rev     *int64             `json:"rev"`
			}
			parts := 0
			if decode(w, r, 4096, &req) {
				for _, set := range []bool{req.Enabled != nil, req.Fees != nil, req.Film != nil} {
					if set {
						parts++
					}
				}
			}
			if parts != 1 || req.Rev == nil {
				writeErr(w, 400, "请分别保存开关、定价和一键成片设置，并确认配置版本")
				return
			}
			var film cutjob.FilmSettings
			if req.Film != nil {
				var err error
				if film, err = req.Film.Settings(); err != nil {
					writeErr(w, 400, err.Error())
					return
				}
			}
			if req.Fees != nil {
				if err := req.Fees.Validate(); err != nil {
					writeErr(w, 400, err.Error())
					return
				}
			}
			if req.Enabled != nil && *req.Enabled && channels.CutDialogModel(pricingStore) == "" {
				writeErr(w, 409, "请先在「渠道、模型与成本」绑定并上架共享文本模型")
				return
			}
			mu.Lock()
			if *req.Rev != state.Rev {
				mu.Unlock()
				writeErr(w, 409, "对话改片设置已变更，请刷新后再试")
				return
			}
			next := state
			next.Rev++
			switch {
			case req.Enabled != nil:
				next.Enabled = *req.Enabled
			case req.Fees != nil:
				next.Fees = req.Fees
			default:
				next.Film = &film
			}
			if persistDialogSwitch(path, next) != nil {
				mu.Unlock()
				writeErr(w, 503, "保存对话改片设置失败")
				return
			}
			state = next
			mu.Unlock()
			adminaccess.RevisionDiff(r, *req.Rev, next.Rev)
			status(w, next, currentPrincipal(r).ID, true)
		default:
			writeErr(w, 405, "仅支持 GET、PUT")
		}
	})
	mux.HandleFunc("/api/v1/cut/dialog", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		user := currentPrincipal(r)
		if user == nil {
			writeErr(w, 401, "请登录花花工具箱")
			return
		}
		if !svc.DialogAllowed(user.ID) {
			writeErr(w, 403, "当前账号没有花花剪辑权限")
			return
		}
		mu.Lock()
		s := state
		mu.Unlock()
		if r.Method == http.MethodGet {
			status(w, s, user.ID, false)
			return
		}
		if r.Method != http.MethodPost {
			writeErr(w, 405, "仅支持 GET、POST")
			return
		}
		stamp, model, message := availability(s, user.ID)
		if message != "" {
			code := http.StatusServiceUnavailable
			if stamp.Mode == "test" && s.Enabled && model != "" {
				code = http.StatusForbidden
			}
			writeErr(w, code, message)
			return
		}
		var turn cutjob.DialogTurn
		if !decode(w, r, 1<<20, &turn) || !turn.Valid() {
			writeErr(w, 400, "请检查当前时间线、选区和改片指令")
			return
		}
		if err := cutgw.CheckDialogTurn(turn); err != nil {
			writeErr(w, 422, err.Error())
			return
		}
		mu.Lock()
		if busy[user.ID] || !state.Enabled {
			mu.Unlock()
			writeErr(w, 409, "上一轮未完成或服务刚刚变更，请稍后再试")
			return
		}
		busy[user.ID] = true
		mu.Unlock()
		defer func() { mu.Lock(); delete(busy, user.ID); mu.Unlock() }()
		ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
		defer cancel()
		if now, ok := prices.Gateway.DialogRuntime(user.ID); !ok || now != stamp {
			writeErr(w, 409, "AI 运行模式已变更，请刷新")
			return
		}
		system, input := cutgw.DialogMessages(turn)
		if turn.EditVersion == cutjob.DialogV2 {
			valid := func() bool {
				mu.Lock()
				same := state.Enabled
				mu.Unlock()
				now, ok := prices.Gateway.DialogRuntime(user.ID)
				return ok && same && now == stamp
			}
			serveDialogStream(ctx, w, turn, valid, func(preview func(string, func(string) bool) error) (string, error) {
				return channels.StreamCutDialogChecked(ctx, pricingStore, model, system, input, preview, valid)
			})
			return
		}
		raw, err := channels.CompleteCutDialog(ctx, pricingStore, model, system, input)
		if err != nil {
			writeErr(w, 502, err.Error())
			return
		}
		result, err := cutgw.ParseDialogResult(raw, turn)
		if err != nil {
			writeErr(w, 422, err.Error())
			return
		}
		mu.Lock()
		same := state.Enabled // 只看总开关：改价格和一键成片设置不打断正在进行的改片
		mu.Unlock()
		if now, ok := prices.Gateway.DialogRuntime(user.ID); !same || !ok || now != stamp {
			writeErr(w, 409, "对话改片权限已变更，请刷新")
			return
		}
		writeJSON(w, http.StatusOK, result)
	})
}

// New desktop clients consume an ordered event stream. A disconnected editor
// cancels the upstream request. Only complete SSE responses can produce an edit.
func serveDialogStream(ctx context.Context, w http.ResponseWriter, turn cutjob.DialogTurn, valid func() bool, stream func(func(string, func(string) bool) error) (string, error)) {
	ctrl := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	seq := 0
	send := func(ev cutjob.DialogEvent) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		seq++
		ev.Seq = seq
		data, err := json.Marshal(ev)
		if err != nil {
			return err
		}
		if _, err = w.Write(append(append([]byte("data: "), data...), '\n', '\n')); err != nil {
			return err
		}
		return ctrl.Flush()
	}
	if send(cutjob.DialogEvent{Type: "start"}) != nil {
		return
	}
	var preview cutgw.DialogPreview
	changed := errors.New("对话改片权限已变更，请刷新")
	lastCheck := time.Now()
	raw, err := stream(func(prefix string, allow func(string) bool) error {
		if time.Since(lastCheck) >= time.Second {
			if !valid() {
				return changed
			}
			lastCheck = time.Now()
		}
		return preview.Push(prefix, allow, send)
	})
	if err != nil {
		_ = send(cutjob.DialogEvent{Type: "error", Error: err.Error()})
		return
	}
	result, err := cutgw.ParseDialogResult(raw, turn)
	if err != nil {
		if turn.Lines != nil && errors.Is(err, cutgw.ErrAgentFormat) {
			err = errors.New("字幕翻译行数或格式不符，未写入时间线")
		}
		_ = send(cutjob.DialogEvent{Type: "error", Error: err.Error()})
		return
	}
	if !valid() {
		_ = send(cutjob.DialogEvent{Type: "error", Error: changed.Error()})
		return
	}
	_ = send(cutjob.DialogEvent{Type: "done", Result: &result})
}
