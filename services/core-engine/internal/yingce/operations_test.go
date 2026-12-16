package yingce

import (
	"strings"
	"testing"
	"time"
)

func TestOperationsCanvas(t *testing.T) {
	now := time.Now()
	tm := TaskManager{tasks: map[string]*GenerationTask{
		"a": {ID: "a", UserID: "u", Status: "failed", SelectedModel: "m", ReservedMicros: 50, RefundedMicros: 50, CompletedAt: &now, Prompt: "private-content", UpstreamAttempt: true},
		"b": {ID: "b", Status: "generating"},
	}}
	rows := tm.OperationsRows()
	if len(rows) != 1 || !strings.Contains(string(rows[0]), `"billingStatus":"refunded"`) || strings.Contains(string(rows[0]), "private-content") {
		t.Fatal("canvas projection")
	}
}
