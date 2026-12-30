package cutjob

import (
	"math"
	"strings"
	"testing"
)

func TestDialogFees(t *testing.T) {
	f := DialogFees{Comic: DialogFee{PointsPerMinute: 30}, Commerce: DialogFee{PointsPerMinute: 20, Description: "保留商品卖点"}}
	if err := f.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		key  string
		us   int64
		want float64
		show bool
	}{
		{"commerce", 90_000_000, 30, true}, {"comic", 90_000_000, 45, true},
		{"commerce", 59_000_000, 19.666667, true}, {"commerce", 139_400_000, 46.466667, true},
		{"commerce", 1, 0, true}, {"commerce", 2, 0.000001, true},
		{"commerce", 0, 0, false}, {"comic", -1, 0, false}, {"basic", 60_000_000, 0, false},
	} {
		got, note := f.Estimate(tc.key, tc.us)
		if got != tc.want || (note != "") != tc.show || tc.show && !strings.Contains(note, "本次不扣积分") {
			t.Fatalf("%v: %v %s", tc, got, note)
		}
	}
	f.Comic.PointsPerMinute = 0
	if got, s := f.Estimate("comic", 60_000_000); got != 0 || s != "" {
		t.Fatal(s)
	}
	if got, s := f.Estimate("commerce", 90_000_000); got != 30 || !strings.Contains(s, "90 秒 × 20 积分/分钟 ÷ 60 = 30 积分") {
		t.Fatal(s)
	}
	f.Comic.PointsPerMinute = 0.000001
	if got, s := f.Estimate("comic", 30_000_000); got != 0.000001 || !strings.Contains(s, "0.000001 积分") {
		t.Fatal(s)
	}
	f.Comic.PointsPerMinute = 100000
	if got, s := f.Estimate("comic", 86_400_000_000); got != 144_000_000 || !strings.Contains(s, "144000000 积分") {
		t.Fatal(s)
	}
}
func TestDialogFeesRejectInvalid(t *testing.T) {
	for _, price := range []float64{-1, 0.00000001, 12.1234567, 100000.000001, math.Inf(1), math.NaN()} {
		f := DialogFees{Commerce: DialogFee{PointsPerMinute: price}}
		if f.Validate() == nil {
			t.Errorf("invalid %v", price)
		}
	}
	for _, desc := range []string{strings.Repeat("字", 121), "bad\ntext"} {
		if (DialogFees{Comic: DialogFee{Description: desc}}).Validate() == nil {
			t.Error("bad description")
		}
	}
}
