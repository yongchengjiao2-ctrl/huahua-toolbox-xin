package cutjob

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
	"unicode"
)

// Film prices are quotes only. The test audience never authorizes a debit.
// A zero rate means "not set", independently for each skill.
type DialogFees struct {
	Comic    DialogFee `json:"comic"`
	Commerce DialogFee `json:"commerce"`
}
type DialogFee struct {
	PointsPerMinute float64 `json:"pointsPerMinute"`
	Description     string  `json:"description"`
}

func (f DialogFees) Validate() error {
	for _, r := range []DialogFee{f.Comic, f.Commerce} {
		if len([]rune(r.Description)) > 120 || strings.IndexFunc(r.Description, unicode.IsControl) >= 0 {
			return errors.New("每项技能的说明最多 120 个字，不能含控制字符")
		}
		v := r.PointsPerMinute
		if v < 0 || v > 100000 || v != math.Round(v*1e6)/1e6 {
			return errors.New("请为每个 Skill 单独填写每分钟积分，最多 100000 积分和六位小数，留空表示未定价")
		}
	}
	return nil
}

// inputUs is the sum of the original timeline durations, excluding gaps.
// Match packages/dialog-skills: prorate once, round to the nearest micropoint.
func (f DialogFees) Estimate(key string, inputUs int64) (float64, string) {
	if inputUs <= 0 || f.Validate() != nil {
		return 0, ""
	}
	var fee DialogFee
	switch key {
	case "commerce":
		fee = f.Commerce
	case "comic":
		fee = f.Comic
	default:
		return 0, ""
	}
	if fee.PointsPerMinute == 0 {
		return 0, ""
	}
	amount := big.NewInt(int64(math.Round(fee.PointsPerMinute * 1e6)))
	amount.Mul(amount, big.NewInt(inputUs))
	amount.Add(amount, big.NewInt(30_000_000))
	amount.Quo(amount, big.NewInt(60_000_000))
	points := new(big.Rat).SetFrac(amount, big.NewInt(1_000_000))
	total, _ := points.Float64()
	value := strings.TrimRight(strings.TrimRight(points.FloatString(6), "0"), ".")
	format := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	return total, fmt.Sprintf("提交前报价 %s 秒 × %s 积分/分钟 ÷ 60 = %s 积分，本次不扣积分。", format(float64(inputUs)/1e6), format(fee.PointsPerMinute), value)
}
