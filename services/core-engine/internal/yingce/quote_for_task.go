package yingce

import (
	"strings"
	"time"
)

// HC-06 · 花花画布积分统一：报价与扣费同源。
//
// 画布（yingce-engine）的所有模型请求都经花花官方算力网关，由 TaskManager.Submit 冻结 → 成功结算 / 失败退回。
// 画布前端在生成前显示的报价来自 /api/v1/yingce/pricing/estimate（以及引擎转发的同一接口）。
// 两边都调用 QuoteForTask：同一套模型规则、同一渠道倍率、同一会员/小组折扣，报价里的 PayableMicros
// 就是 membership 实际冻结的积分（membership 用 baseMicros × 折扣 计算冻结额，QuoteForTask 用同一个折扣）。

// VideoBaseDurationSec 仅供尚未切换为按次或按分钟的旧版视频规则使用。
const VideoBaseDurationSec = 5

// VideoResolutionCoefficients 视频分辨率系数（相对 720P 基准）。
// 旧版基准价叠加分辨率系数。显式按次或按分钟定价的模型不再叠加。
// 网关扣费与 /pricing/estimate 报价都只用这张表，站长在模型规则里配置的 resMultipliers 对视频不再生效。
var VideoResolutionCoefficients = map[string]float64{
	"480p":  0.6,
	"720p":  1.0,
	"1080p": 1.6,
	"2k":    2.2,
	"4k":    3.0,
}

// VideoResolutionCoefficient 返回分辨率系数；未识别或未填写的分辨率按 720P 基准（1.0）。
func VideoResolutionCoefficient(resolution string) (string, float64) {
	key := normalizeResKey(resolution)
	if c, ok := VideoResolutionCoefficients[key]; ok {
		return key, c
	}
	return "720p", 1.0
}

// TaskQuotePlan 是一次生成在提交前就确定的渠道与计费方案。
type TaskQuotePlan struct {
	Capability    Capability
	ProviderID    string
	SelectedModel string
	Scene         string
	Channel       *ChannelRecord
	Creds         map[string]string
	Quote         *PriceQuote
	// ChargeMicros 交给 membership.ReserveCreditsWithTeam 的基准积分（折扣前）；membership 按同一折扣算出冻结额。
	ChargeMicros int64
}

// QuoteForTask 解析渠道并计算报价，不冻结积分。Submit 与 /pricing/estimate 共用。
func (tm *TaskManager) QuoteForTask(in SubmitTaskInput) (TaskQuotePlan, error) {
	userID := defaultStr(in.UserID, "local-admin")
	capKind, providerID, selectedModel, scene, baseMicros := tm.resolveProviderAndPricing(in)

	chRec, creds, err := tm.channels.ResolveForTaskWithModel(userID, in.ChannelID, providerID, selectedModel)
	if err != nil {
		return TaskQuotePlan{}, err
	}
	// Critical connectivity fix: when a concrete channel is selected (either explicitly via channelId
	// or auto-routed to a compatible relay channel) and it binds a specific protocol provider (not "*"),
	// use that channel's canonical provider protocol rather than mismatching against another vendor's manifest!
	if chRec.ProviderID != "" && chRec.ProviderID != "*" {
		chCanon := chRec.ProviderID
		if tm.registry != nil {
			chCanon = tm.registry.CanonicalProviderID(chCanon)
		}
		if strings.TrimSpace(in.ChannelID) != "" || strings.TrimSpace(in.ProviderID) == "" {
			providerID = chCanon
		}
	}
	if strings.TrimSpace(in.SelectedModel) == "" && strings.TrimSpace(chRec.DefaultModel) != "" {
		selectedModel = strings.TrimSpace(chRec.DefaultModel)
	}

	if chRec.CanvasA6 {
		providerID, err = canvasA6Provider(selectedModel, capKind, tm.PricingStore())
		if err != nil {
			return TaskQuotePlan{}, err
		}
	}

	plan := TaskQuotePlan{
		Capability:    capKind,
		ProviderID:    providerID,
		SelectedModel: selectedModel,
		Scene:         scene,
		Channel:       chRec,
		Creds:         creds,
		ChargeMicros:  baseMicros,
	}

	tm.mu.Lock()
	ps := tm.pricing
	tm.mu.Unlock()
	if ps == nil {
		return plan, nil
	}

	discBps := int64(10000)
	acctScope := "personal"
	noPoints := false
	if tm.membership != nil {
		if _, mplan, _, _ := tm.membership.GetState(userID); mplan.DiscountBps > 0 {
			discBps = mplan.DiscountBps
		}
		if activeTeam := billingTeamFor(tm.membership, userID, in.TeamID); activeTeam != nil {
			acctScope = "team"
			// membership 的小组扣费取「个人会员折扣」与「小组折扣」中更低的一个
			if activeTeam.DiscountBps > 0 && activeTeam.DiscountBps < discBps {
				discBps = activeTeam.DiscountBps
			}
		}
		noPoints = tm.membership.PricingAccount(userID, time.Now()).NoPoints
	}
	genMode := strings.TrimSpace(in.GenMode)
	if genMode == "" && capKind == CapabilityVideo && len(in.Images) > 0 {
		hasFirst, hasLast := false, false
		for _, im := range in.Images {
			if im.Role == "first_frame" {
				hasFirst = true
			} else if im.Role == "last_frame" {
				hasLast = true
			}
		}
		if hasFirst && hasLast {
			genMode = "flf_control"
		} else if len(in.Images) >= 2 {
			genMode = "multi_ref"
		} else {
			genMode = "i2v_first"
		}
	}
	q := ps.EstimateQuote(QuoteInput{
		canvasChannel:         chRec.CanvasA6,
		NodeKind:              defaultStr(in.NodeKind, string(capKind)),
		SelectedModel:         selectedModel,
		GenMode:               genMode,
		Resolution:            in.Resolution,
		Quality:               in.Quality,
		AspectRatio:           in.AspectRatio,
		ImageCount:            in.ImageCount,
		DurationSec:           in.Duration,
		GenerateAudio:         in.GenerateAudio,
		PromptChars:           len([]rune(in.Prompt)),
		RefImageCount:         len(in.Images),
		ExecutionMode:         chRec.ExecutionMode,
		ChannelRateMultiplier: chRec.RateMultiplier,
		DiscountBps:           discBps,
		AccountScope:          acctScope,
	})
	if q.NeedsDuration {
		return TaskQuotePlan{}, ErrCanvasDuration
	}
	if noPoints && !q.Waived {
		// core-engine 未开启积分计费（站长后台「积分收费」关闭，首月全开放）：membership 冻结 0 积分，报价同样显示免扣。
		waiveQuote(&q, defaultStr(ps.GetConfig().CurrencyUnitName, "积分"))
	}
	plan.Quote = &q
	plan.ChargeMicros = q.FormalMicros
	return plan, nil
}

// waiveQuote 把报价改成首月全开放的免扣报价。
func waiveQuote(q *PriceQuote, unit string) {
	q.Waived = true
	q.WaivedReason = "当前处于首月全开放体验期，本次生成不扣花花积分"
	q.PayableMicros = 0
	q.PayablePoints = 0
	q.RuleSummary = "本次免扣 0 " + unit
}
