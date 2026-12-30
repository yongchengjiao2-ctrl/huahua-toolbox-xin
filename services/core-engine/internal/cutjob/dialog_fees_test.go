package cutjob

import (
	"testing"
)

func TestDialogFees(t *testing.T) {
	r := DialogFees{Base: 10, Comic: DialogFee{Mode: "multiple", Rate: 2.5, Basis: "input"}, Commerce: DialogFee{Mode: "minute", Rate: 20, Basis: "input"}}
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	if q, _ := r.Estimate("comic", 90e6, 55e6); q != 25 {
		t.Fatal(q)
	}
	if q, _ := r.Estimate("commerce", 90e6, 55e6); q != 30 {
		t.Fatal(q)
	}
	if q, _ := r.Estimate("commerce", 1e6, 55e6); q != .333333 {
		t.Fatal(q)
	}
	r.Commerce = DialogFee{Mode: "minuteMultiple", Rate: 2.2, Basis: "output"}
	if q, _ := r.Estimate("commerce", 90e6, 45e6); q != 16.5 {
		t.Fatal(q)
	}
	if q, _ := r.Estimate("commerce", 90e6, 45.5e6); q != 16.683333 {
		t.Fatal(q)
	}
	for _, invalid := range []DialogFee{{Mode: "minute", Rate: 1, Basis: "input"}, {Mode: "multiple", Rate: 1, Basis: "input"}, {Mode: "minuteMultiple", Rate: 2, Basis: "wrong"}, {Mode: "flat", Rate: 3, Basis: "input"}, {Mode: "multiple", Rate: 2, Basis: "output"}} {
		r.Comic = invalid
		if r.Validate() == nil {
			t.Fatal(invalid)
		}
	}
}

func TestDialogFeesMinimum(t *testing.T) {
	f := DialogFees{Base: 10, Commerce: DialogFee{Mode: "minute", Rate: 20, Minimum: 12, Basis: "output"}}
	for _, tt := range []struct {
		sec  int64
		want float64
	}{{10, 12}, {36, 12}, {90, 30}} {
		got, msg := f.Estimate("commerce", 120e6, tt.sec*1e6)
		if got != tt.want || msg == "" {
			t.Fatalf("%d seconds: %s, %v", tt.sec, msg, got)
		}
	}
	if v, _ := f.Estimate("commerce", 1e6, 0); v != 0 {
		t.Fatal("no output duration")
	}
	for _, fee := range []DialogFee{
		{Mode: "minute", Rate: 20, Basis: "input", Minimum: 10},
		{Mode: "multiple", Rate: 2, Basis: "input", Minimum: 15},
		{Mode: "minuteMultiple", Rate: 3, Basis: "output", Minimum: -1},
		{Minimum: 12},
	} {
		f.Commerce = fee
		if f.Validate() == nil {
			t.Fatalf("accepted invalid minimum: %v", fee)
		}
	}
}
