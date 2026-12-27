package huahua_test

import (
	"testing"

	"yingce/backend/internal/huahua"
	"yingce/backend/internal/model"
)

// 旧版引擎写下的时间（time.String()）整理后，写法与现在一致，时刻和时区偏移不变。
func TestNormalizeLegacySQLiteTimes(t *testing.T) {
	e := newTestEngine(t)
	if err := e.db.Exec("CREATE TABLE hc24 (id TEXT, note TEXT, at DATETIME, day DATETIME, UNIQUE(id, day))").Error; err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"2026-12-27 22:13:43.25437 +0000 UTC":                "2026-12-27 22:13:43.25437+00:00",
		"2026-12-27 22:13:43.254370123 +0800 CST m=+12.3456": "2026-12-27 22:13:43.254370123+08:00",
		"2026-12-27 22:13:43 -0330 -0330":                    "2026-12-27 22:13:43-03:30",
		"2026-12-27 22:13:43.5+08:00":                        "2026-12-27 22:13:43.5+08:00",
		"2026-12-27":                                         "2026-12-27",
	}
	for old := range cases {
		if err := e.db.Exec("INSERT INTO hc24 VALUES (?, ?, ?, NULL)", old, old, old).Error; err != nil {
			t.Fatal(err)
		}
	}
	// 同一天的两种写法已经各有一行：不能因为唯一约束让整个启动失败
	e.db.Exec("INSERT INTO hc24 VALUES ('dup', '', NULL, '2026-12-27 00:00:00 +0000 UTC'), ('dup', '', NULL, '2026-12-27 00:00:00+00:00')")
	if n, err := huahua.NormalizeLegacySQLiteTimes(e.db); err != nil || n != 3 {
		t.Fatalf("changed=%d err=%v", n, err)
	}
	read := func(id, col string) (value string) {
		e.db.Raw("SELECT CAST("+col+" AS TEXT) FROM hc24 WHERE id = ?", id).Scan(&value)
		return
	}
	for old, want := range cases {
		if got := read(old, "at"); got != want {
			t.Errorf("%q → %q，应为 %q", old, got, want)
		}
		if got := read(old, "note"); got != old {
			t.Errorf("普通文本列被改动：%q", got)
		}
	}
	if n, err := huahua.NormalizeLegacySQLiteTimes(e.db); err != nil || n != 0 {
		t.Fatalf("second run changed=%d err=%v", n, err)
	}
}

// 从旧版升级：旧渠道的更新时间是旧写法，官方模型仍要能同步；退回旧版再升级也一样。
func TestSyncAfterUpgradeFromLegacyTimeFormat(t *testing.T) {
	e := newTestEngine(t)
	e.sync(sampleSync())
	for round := 0; round < 2; round++ {
		if err := e.db.Exec("UPDATE model_channels SET base_url = 'http://127.0.0.1:1/v1', updated_at = '2026-12-27 22:13:43.25437 +0800 CST m=+1.5' WHERE id = ?", huahua.OfficialChannelID).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := huahua.NormalizeLegacySQLiteTimes(e.db); err != nil {
			t.Fatal(err)
		}
		if result := e.sync(sampleSync()); !result.ChannelUpdated || len(result.Failed) > 0 {
			t.Fatalf("round %d: %+v", round, result)
		}
	}
	var channel model.ModelChannel
	if err := e.db.First(&channel, "id = ?", huahua.OfficialChannelID).Error; err != nil || channel.BaseURL == "http://127.0.0.1:1/v1" {
		t.Fatalf("channel not updated: %v %s", err, channel.BaseURL)
	}
}
