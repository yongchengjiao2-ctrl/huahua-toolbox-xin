package admincontract

import (
	"encoding/json"
	"testing"
	"time"
)

func TestHH03Contract(t *testing.T) {
	at := time.Date(2026, 12, 17, 8, 0, 0, 0, time.FixedZone("UTC+8", 28800))
	links := Links{UserID: "u", AppID: "a", FeatureID: "f", ChannelID: "c", ModelID: "m", SkillID: "s", TaskID: "t", CallID: "x", OrderID: "o", LedgerID: "l", ReleaseID: "r"}
	got, err := json.Marshal(New("task.created", "t", at, "generating", links))
	const want = `{"eventId":"task.created:t","kind":"task.created","occurredAt":"2026-12-17T00:00:00Z","status":"running","links":{"userId":"u","appId":"a","featureId":"f","channelId":"c","modelId":"m","skillId":"s","taskId":"t","callId":"x","orderId":"o","ledgerId":"l","releaseId":"r"}}`
	if err != nil || string(got) != want {
		t.Fatalf("%s %v", got, err)
	}
	events := []Event{New("task.created", "z", time.Time{}, "private", Links{}), New("task.created", "b", at, "credited", Links{}), New("task.created", "a", at, "create_failed", Links{})}
	page := (Pagination{1, 20}).Events(events)
	if page.Items[0].EventID != "task.created:a" || page.Items[0].Status != "failed" || page.Items[1].Status != "succeeded" || page.Items[2].Status != "unknown" {
		t.Fatal("sort/status")
	}
}
