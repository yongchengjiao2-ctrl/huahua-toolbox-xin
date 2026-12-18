package catalog

import "errors"

// Nil pointers retain the pricing and form behavior of old snapshots.
type PlanPricing struct {
	SecondMicros   int64  `json:"secondMicros,omitempty"`
	TTSExtraPoints int64  `json:"ttsExtraPoints,omitempty"`
	SFXExtraPoints int64  `json:"sfxExtraPoints,omitempty"`
	Unit           string `json:"unit"`
	Points         int64  `json:"points"`
	Basis          string `json:"basis"`
	Rounding       string `json:"rounding"`
}

type PlanInputs struct {
	Script     string `json:"script,omitempty"`
	Suggestion string `json:"suggestion,omitempty"`
	Duration   string `json:"duration,omitempty"`
	Voice      string `json:"voice,omitempty"`
	Sound      string `json:"sound,omitempty"`
	Subtitle   string `json:"subtitle,omitempty"`
}

func (p *PlanPricing) Validate() error {
	if p == nil {
		return nil
	}
	if p.TTSExtraPoints < 0 || p.TTSExtraPoints > 1000000 || p.SFXExtraPoints < 0 || p.SFXExtraPoints > 1000000 {
		return errors.New("加价项须为 0 至 1000000 整数积分")
	}
	if p.Unit == "second" {
		if p.Points != 0 || p.SecondMicros < 1 || p.SecondMicros > 1000000000000 || p.Basis != "output" || p.Rounding != "exact" || p.TTSExtraPoints != 0 || p.SFXExtraPoints != 0 {
			return errors.New("按秒须按实际音频时长计费，单价范围 0.000001 至 1000000 积分")
		}
		return nil
	}
	if p.SecondMicros != 0 {
		return errors.New("非按秒价格不可配置每秒单价")
	}
	if p.Unit != "free" && p.Unit != "call" && p.Unit != "minute" || p.Points < 0 || p.Points > 1000000 || (p.Unit == "free") != (p.Points == 0) ||
		p.Basis != "input" && p.Basis != "output" || p.Rounding != "ceil" && p.Rounding != "exact" {
		return errors.New("请核对方案计价方式、积分、时长来源与取整方式")
	}
	return nil
}
func (p *PlanInputs) Validate() error {
	if p == nil {
		return nil
	}
	for _, v := range []string{p.Script, p.Suggestion, p.Duration, p.Voice, p.Sound, p.Subtitle} {
		switch v {
		case "required", "hidden", "optional", "":
		default:
			return errors.New("输入项仅支持必填、可选或隐藏")
		}
	}
	return nil
}
