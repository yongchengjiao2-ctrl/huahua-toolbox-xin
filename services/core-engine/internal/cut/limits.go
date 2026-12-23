package cut

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"strings"
)

// 时间线和一次操作里的任何时间都不超过 100 小时。远大于长素材，又不会让加减溢出。
const maxTimeUs = 100 * 3600 * Second

var errTooLong = errors.New("时间太长了：时间线最长 100 小时，请检查开始时间和时长")

// hugeTimes 查操作参数里键名以 Us 结尾的时间（含数组和嵌套），有一个超出范围就算。
func hugeTimes(raw json.RawMessage) bool {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var x any
	if dec.Decode(&x) != nil {
		return false // 格式错误由各操作自己报
	}
	var walk func(v any, key string) bool
	walk = func(v any, key string) bool {
		switch t := v.(type) {
		case json.Number:
			f, err := t.Float64()
			return strings.HasSuffix(key, "Us") && (err != nil || math.Abs(f) > float64(maxTimeUs))
		case []any:
			for _, item := range t {
				if walk(item, key) {
					return true
				}
			}
		case map[string]any:
			for k, item := range t {
				if walk(item, k) {
					return true
				}
			}
		}
		return false
	}
	return walk(x, "")
}

// timelineEnd 用小数相加，旧草稿里的极大值也不会溢出成负数。
func timelineEnd(p *Project) (end float64) {
	for _, t := range p.Tracks {
		for _, c := range t.Clips {
			end = max(end, float64(c.StartUs)+float64(c.DurationUs))
		}
	}
	return end
}
