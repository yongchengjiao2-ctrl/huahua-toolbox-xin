package main

import (
	"testing"
	"time"
)

func TestDramaDailySchedule(t *testing.T) {
	loc := dramaDailyLocation()
	at := func(s string) time.Time {
		v, err := time.ParseInLocation("2006-01-02 15:04", s, loc)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if got := nextDramaDailyRun(at("2026-12-12 05:59"), loc); !got.Equal(at("2026-12-12 06:00")) {
		t.Fatalf("before 6: %v", got)
	}
	if got := nextDramaDailyRun(at("2026-12-12 06:00"), loc); !got.Equal(at("2026-12-13 06:00")) {
		t.Fatalf("at 6: %v", got)
	}
	if dramaDailyDue(at("2026-12-12 05:30"), loc, "") {
		t.Fatal("not due before 6")
	}
	if !dramaDailyDue(at("2026-12-12 09:00"), loc, "2026-12-11") {
		t.Fatal("missed run should be due")
	}
	if dramaDailyDue(at("2026-12-12 09:00"), loc, "2026-12-12") {
		t.Fatal("already ran today")
	}
}
