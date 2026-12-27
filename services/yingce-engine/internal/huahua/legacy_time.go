package huahua

import (
	"fmt"
	"log/slog"
	"strings"

	"gorm.io/gorm"
)

// 旧版工具箱（6.9.18 及更早）自带的画布引擎把时间写成 Go 的 time.String() 形式，例如
//
//	2026-12-27 22:13:43.25437 +0800 CST m=+12.3
//
// 现在的引擎按 mattn 的格式写（2026-12-27 22:13:43.25437+08:00）。旧值读得出来，但同一时刻两种写法的文本不同，
// 所有「WHERE updated_at = 读到的值」的并发校验都会对不上：老用户升级后官方模型同步一直失败，画布里没有模型。
// 这里在改表之前把旧写法统一改成新写法，只换写法、不改时刻，时区偏移原样保留。

const (
	legacyTimeMark    = 24 // PRAGMA user_version：已经整理过
	legacyTimePattern = `????-??-?? ??:??:??* [+-][0-9][0-9][0-9][0-9]*`
)

// NormalizeLegacySQLiteTimes 整理一次；整个过程在一个事务里，失败时数据库保持原样。返回改了多少个值。
func NormalizeLegacySQLiteTimes(db *gorm.DB) (int64, error) {
	if db.Dialector.Name() != "sqlite" {
		return 0, nil
	}
	var changed int64
	err := db.Transaction(func(tx *gorm.DB) error {
		var mark int
		if err := tx.Raw("PRAGMA user_version").Scan(&mark).Error; err != nil {
			return err
		}
		if mark == legacyTimeMark {
			// 整理过之后又退回旧版用过一阵：旧引擎每次启动都会重写官方渠道，看这一行就知道。
			back, err := legacyTimeInOfficialChannel(tx)
			if err != nil || !back {
				return err
			}
		}
		var columns []struct{ Tbl, Col string }
		if err := tx.Raw(`SELECT m.name AS tbl, c.name AS col FROM sqlite_master m JOIN pragma_table_info(m.name) c
			WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite\_%' ESCAPE '\' AND lower(c.type) IN ('datetime', 'timestamp', 'date')`).Scan(&columns).Error; err != nil {
			return err
		}
		for _, item := range columns {
			col := quoteSQLiteName(item.Col)
			// 前 19 位是日期和时间，之后到第一个空格是小数秒，再往后是 +0800
			gap := "instr(substr(" + col + ", 12), ' ')"
			value := fmt.Sprintf("substr(%[1]s, 1, 10 + %[2]s) || substr(%[1]s, 12 + %[2]s, 3) || ':' || substr(%[1]s, 15 + %[2]s, 2)", col, gap)
			// OR IGNORE：同一时刻的两种写法已经各有一行且受唯一约束时，保留原样
			res := tx.Exec("UPDATE OR IGNORE "+quoteSQLiteName(item.Tbl)+" SET "+col+" = "+value+" WHERE "+col+" GLOB ?", legacyTimePattern)
			if res.Error != nil {
				return fmt.Errorf("%s.%s：%w", item.Tbl, item.Col, res.Error)
			}
			changed += res.RowsAffected
		}
		return tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", legacyTimeMark)).Error
	})
	if err != nil {
		return 0, fmt.Errorf("整理旧版时间格式：%w", err)
	}
	if changed > 0 {
		slog.Info("huahua legacy time values normalized", "values", changed)
	}
	return changed, nil
}

func legacyTimeInOfficialChannel(tx *gorm.DB) (bool, error) {
	if !tx.Migrator().HasTable("model_channels") {
		return false, nil
	}
	var count int64
	err := tx.Raw("SELECT count(*) FROM model_channels WHERE id = ? AND updated_at GLOB ?", OfficialChannelID, legacyTimePattern).Scan(&count).Error
	return count > 0, err
}

func quoteSQLiteName(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}
