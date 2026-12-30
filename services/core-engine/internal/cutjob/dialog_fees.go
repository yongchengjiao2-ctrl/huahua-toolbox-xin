package cutjob

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode"
)

// These are rate cards, never wallet instructions. A client-supplied quote
// must not become a charge. Test accounts still see the nominal price.
type DialogFees struct {
	Base     float64   `json:"base"`
	Comic    DialogFee `json:"comic"`
	Commerce DialogFee `json:"commerce"`
}
type DialogFee struct {
	Mode        string  `json:"mode"`
	Rate        float64 `json:"rate"`
	Minimum     float64 `json:"minimum,omitempty"`
	Basis       string  `json:"basis"`
	Description string  `json:"description"`
}

func (f DialogFees) Validate() error {
	valid := func(n float64) bool { return n >= 0.000001 && n <= 100000 && math.Abs(math.Round(n*1e6)/1e6-n) < 1e-10 }
	if !valid(f.Base) {
		return errors.New("请填写普通对话改片的基准积分，最多六位小数")
	}
	for _, r := range []DialogFee{f.Comic, f.Commerce} {
		if len([]rune(r.Description)) > 120 || strings.IndexFunc(r.Description, unicode.IsControl) >= 0 {
			return errors.New("每项技能的说明最多 120 个字，不能含控制字符")
		}
		if r.Minimum != 0 && (r.Mode != "minute" && r.Mode != "minuteMultiple" || !valid(r.Minimum) || r.Minimum <= f.Base) {
			return errors.New("仅按分钟时可设最低积分，金额应高于普通对话基准价，最多六位小数")
		}
		if r.Mode == "" && r.Rate == 0 && r.Basis == "" {
			continue
		}
		if r.Mode != "multiple" && r.Mode != "minute" && r.Mode != "minuteMultiple" {
			return errors.New("请选择按次倍率、每分钟单价或每分钟倍率")
		}
		if r.Basis != "input" && r.Basis != "output" || r.Mode == "multiple" && r.Basis != "input" {
			return errors.New("请确认本次计价采用的时长")
		}
		if !valid(r.Rate) || r.Mode != "minute" && r.Rate <= 1 || r.Mode == "minute" && r.Rate <= f.Base {
			return errors.New("倍率须大于 1，每分钟单价须高于基础价，最多六位小数")
		}
		if r.Mode != "minute" && math.Round(r.Rate*f.Base*1e6) <= math.Round(f.Base*1e6) {
			return errors.New("折算单价需高于普通对话基准价")
		}
		if r.Mode != "minute" && r.Rate*f.Base > 100000 {
			return errors.New("折算后的单价不能超过 100000 积分")
		}
	}
	return nil
}
func (f DialogFees) Estimate(key string, inputUs, outputUs int64) (float64, string) {
	if f.Validate() != nil {
		return 0, ""
	}
	fee := f.Comic
	if key == "commerce" {
		fee = f.Commerce
	} else if key != "comic" {
		return 0, ""
	}
	if fee.Mode == "" {
		return 0, ""
	}
	unit := f.Base * fee.Rate
	formula := fmt.Sprintf("%g × %g", f.Base, fee.Rate)
	if fee.Mode == "minute" {
		unit = fee.Rate
		formula = fmt.Sprintf("%g", fee.Rate)
	}
	if fee.Mode != "multiple" {
		basis, us := "素材", inputUs
		if fee.Basis == "output" {
			basis, us = "剪后", outputUs
		}
		if us <= 0 {
			return 0, ""
		}
		secs := float64(us) / 1e6
		formula = fmt.Sprintf("%s × %s %g 秒 ÷ 60", formula, basis, secs)
		unit = unit * secs / 60
	}
	total := math.Round(unit*1e6) / 1e6
	if total < fee.Minimum {
		return fee.Minimum, fmt.Sprintf("Skill 试算 %s = %g 积分，按最低价计 %g 积分，本次不扣积分。", formula, total, fee.Minimum)
	}
	return total, fmt.Sprintf("Skill 试算 %s = %g 积分，本次不扣积分。", formula, total)
}
