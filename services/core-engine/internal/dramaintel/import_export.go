package dramaintel

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// SanitizeCSVCell neutralizes spreadsheet formula injection (=, +, -, @, \t, \r)
// including payloads padded with leading spaces.
func SanitizeCSVCell(raw string) string {
	if raw == "" {
		return ""
	}
	if isFormulaPrefix(raw[0]) {
		return "'" + raw
	}
	trimmed := strings.TrimLeft(raw, " \t\r\n")
	if trimmed != "" && isFormulaPrefix(trimmed[0]) {
		return "'" + raw
	}
	return raw
}

func isFormulaPrefix(b byte) bool {
	return b == '=' || b == '+' || b == '-' || b == '@' || b == '\t' || b == '\r'
}

func formatRankDeltaForCSV(delta int, isNew bool) string {
	if isNew {
		return "新上榜"
	}
	if delta > 0 {
		return fmt.Sprintf("上升%d", delta)
	}
	if delta < 0 {
		return fmt.Sprintf("下降%d", -delta)
	}
	return "持平"
}

// ExportDramasCSV exports drama items to UTF-8 BOM CSV with formula injection protection.
func ExportDramasCSV(items []DramaItem, period Period) ([]byte, error) {
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF}) // UTF-8 BOM for Excel

	w := csv.NewWriter(&buf)
	header := []string{
		"报表来源", "统计周期", "排名", "排名变化", "中文剧名", "海外原名",
		"市场", "地区", "语种", "归属榜单", "发布平台", "商业模式", "制作类型",
		"总集数", "单集时长(秒)", "单集时长", "整剧总时长(分钟)", "卡点付费集",
		"主题材", "子题材", "承制方", "出品方",
		"热力值(万)", "热力展示", "环比涨幅(%)", "播放增量", "持续投放天数",
		"上线日期", "快照日期", "数据来源", "来源链接",
	}
	if err := w.Write(header); err != nil {
		return nil, err
	}

	pLabel := PeriodLabel(period)
	for _, d := range items {
		chartNames := make([]string, 0, len(d.ChartTypes))
		for _, ct := range d.ChartTypes {
			chartNames = append(chartNames, ChartName(ct))
		}
		row := []string{
			BrandName + "·短剧情报中心",
			pLabel,
			strconv.Itoa(d.Rank),
			formatRankDeltaForCSV(d.RankDelta, d.IsNew),
			d.Title,
			d.OriginalTitle,
			MarketLabel(d.Market),
			d.Region,
			d.Language,
			strings.Join(chartNames, "/"),
			d.Platform,
			d.BusinessModel,
			d.ProductionType,
			strconv.Itoa(d.Episodes),
			strconv.Itoa(d.AvgEpisodeSec),
			d.AvgEpisodeLabel,
			fmt.Sprintf("%.1f", d.TotalDurationMin),
			strconv.Itoa(d.PaywallEpisode),
			d.Theme,
			strings.Join(d.SubThemes, "/"),
			d.Producer,
			d.Publisher,
			fmt.Sprintf("%.1f", d.HeatScore),
			d.HeatDisplay,
			fmt.Sprintf("%.1f", d.GrowthPct),
			strconv.FormatInt(d.ViewsDelta, 10),
			strconv.Itoa(d.RunningDays),
			d.ReleaseDate,
			d.SnapshotDate,
			d.SourceName,
			d.SourceURL,
		}
		for i := range row {
			row[i] = SanitizeCSVCell(row[i])
		}
		if err := w.Write(row); err != nil {
			return nil, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ExportMusicCSV exports viral short drama music items to UTF-8 BOM CSV with formula neutralization.
func ExportMusicCSV(items []MusicItem, period Period) ([]byte, error) {
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF})

	w := csv.NewWriter(&buf)
	header := []string{
		"报表来源", "统计周期", "排名", "排名变化", "歌曲名", "歌手/制作方",
		"市场", "语种", "来源平台", "情绪分类", "适用剧情场景", "卡点剪辑建议",
		"BPM", "时长(秒)", "商用免版权", "热力值(万)", "热力展示", "环比涨幅(%)",
		"关联爆款短剧", "试听链接", "快照日期", "数据来源",
	}
	if err := w.Write(header); err != nil {
		return nil, err
	}

	pLabel := PeriodLabel(period)
	for _, m := range items {
		commText := "需版权授权"
		if m.CommercialSafe {
			commText = "商用免版权/CML合规"
		}
		row := []string{
			BrandName + "·爆款音乐情报",
			pLabel,
			strconv.Itoa(m.Rank),
			formatRankDeltaForCSV(m.RankDelta, m.IsNew),
			m.Title,
			m.Artist,
			MarketLabel(m.Market),
			m.Language,
			m.SourcePlatform,
			m.MoodLabel,
			strings.Join(m.PlotScenes, "/"),
			m.DropHookHint,
			strconv.Itoa(m.BPM),
			strconv.Itoa(m.DurationSec),
			commText,
			fmt.Sprintf("%.1f", m.HeatScore),
			m.HeatDisplay,
			fmt.Sprintf("%.1f", m.GrowthPct),
			strings.Join(m.LinkedDramas, "/"),
			m.PreviewURL,
			m.SnapshotDate,
			m.SourceName,
		}
		for i := range row {
			row[i] = SanitizeCSVCell(row[i])
		}
		if err := w.Write(row); err != nil {
			return nil, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ExportJSON wraps exported drama or music items with BrandName metadata.
func ExportJSON(kind string, period Period, market string, items any, total int) ([]byte, error) {
	payload := map[string]any{
		"ok":          true,
		"brand":       BrandName,
		"kind":        kind,
		"period":      period,
		"periodLabel": PeriodLabel(period),
		"market":      market,
		"exportedAt":  time.Now().Format(time.RFC3339),
		"total":       total,
		"items":       items,
	}
	return json.MarshalIndent(payload, "", "  ")
}

// ParseDramasCSV parses Chinese or English CSV headers into DramaItem records.
func ParseDramasCSV(raw string, defaultSource string, defaultDate string) ([]DramaItem, []string, error) {
	cleaned := strings.TrimPrefix(strings.TrimSpace(raw), "\uFEFF")
	if cleaned == "" {
		return nil, nil, fmt.Errorf("%w: CSV 内容为空", ErrInvalidInput)
	}
	r := csv.NewReader(strings.NewReader(cleaned))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true

	headers, err := r.Read()
	if err != nil {
		return nil, nil, fmt.Errorf("%w: 无法解析 CSV 表头: %v", ErrInvalidInput, err)
	}
	colIdx := buildColumnIndex(headers)

	var out []DramaItem
	var rowErrs []string
	rowNum := 1
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		rowNum++
		if err != nil {
			rowErrs = append(rowErrs, fmt.Sprintf("第 %d 行解析失败: %v", rowNum, err))
			continue
		}
		title := pickCol(rec, colIdx, "title", "剧名", "中文剧名", "短剧名", "名称", "name")
		origTitle := pickCol(rec, colIdx, "originaltitle", "original_title", "海外原名", "原名", "英文名")
		if title == "" && origTitle == "" {
			rowErrs = append(rowErrs, fmt.Sprintf("第 %d 行缺少剧名，已跳过", rowNum))
			continue
		}
		if title == "" {
			title = origTitle
		}

		item := DramaItem{
			ID:             pickCol(rec, colIdx, "id", "剧目id"),
			Title:          title,
			OriginalTitle:  origTitle,
			Market:         pickCol(rec, colIdx, "market", "市场"),
			Region:         pickCol(rec, colIdx, "region", "地区", "国家地区"),
			Language:       pickCol(rec, colIdx, "language", "语种", "语言"),
			Platform:       pickCol(rec, colIdx, "platform", "发布平台", "平台", "渠道"),
			BusinessModel:  pickCol(rec, colIdx, "businessmodel", "business_model", "商业模式", "变现模式"),
			ProductionType: pickCol(rec, colIdx, "productiontype", "production_type", "制作类型", "剧目类型"),
			Theme:          pickCol(rec, colIdx, "theme", "题材", "主题材", "类型"),
			Producer:       pickCol(rec, colIdx, "producer", "承制方", "制作方"),
			Publisher:      pickCol(rec, colIdx, "publisher", "出品方", "版权方", "关联方"),
			ReleaseDate:    pickCol(rec, colIdx, "releasedate", "release_date", "上线日期", "首发日期"),
			SnapshotDate:   pickCol(rec, colIdx, "snapshotdate", "snapshot_date", "快照日期", "日期"),
			SourceName:     pickCol(rec, colIdx, "sourcename", "source_name", "数据来源", "来源"),
			SourceURL:      pickCol(rec, colIdx, "sourceurl", "source_url", "来源链接", "链接"),
		}
		item.Episodes = parseIntLoose(pickCol(rec, colIdx, "episodes", "总集数", "集数"))
		item.AvgEpisodeSec = parseIntLoose(pickCol(rec, colIdx, "avgepisodesec", "avg_episode_sec", "单集时长(秒)", "单集时长秒", "单集时长"))
		item.PaywallEpisode = parseIntLoose(pickCol(rec, colIdx, "paywallepisode", "paywall_episode", "卡点付费集", "付费集"))
		item.HeatScore = parseFloatLoose(pickCol(rec, colIdx, "heatscore", "heat_score", "热力值(万)", "热力值", "热度"))
		item.GrowthPct = parseFloatLoose(pickCol(rec, colIdx, "growthpct", "growth_pct", "环比涨幅(%)", "环比涨幅", "涨幅"))
		item.ViewsDelta = int64(parseIntLoose(pickCol(rec, colIdx, "viewsdelta", "views_delta", "播放增量", "播放量")))
		item.RunningDays = parseIntLoose(pickCol(rec, colIdx, "runningdays", "running_days", "持续投放天数", "投放天数"))

		if rawCharts := pickCol(rec, colIdx, "charttypes", "chart_types", "chart", "归属榜单", "榜单"); rawCharts != "" {
			for _, part := range splitMultiValues(rawCharts) {
				if ct := NormalizeChartType(part); ct != ChartAll {
					item.ChartTypes = append(item.ChartTypes, ct)
				}
			}
		}
		if rawSubs := pickCol(rec, colIdx, "subthemes", "sub_themes", "子题材", "标签"); rawSubs != "" {
			item.SubThemes = splitMultiValues(rawSubs)
		}
		if item.SourceName == "" {
			item.SourceName = defaultSource
		}
		if item.SnapshotDate == "" {
			item.SnapshotDate = defaultDate
		}
		if item.ReleaseDate == "" {
			item.ReleaseDate = item.SnapshotDate
		}
		NormalizeDramaItem(&item)
		out = append(out, item)
	}
	return out, rowErrs, nil
}

// ParseMusicCSV parses Chinese or English CSV headers into MusicItem records.
func ParseMusicCSV(raw string, defaultSource string, defaultDate string) ([]MusicItem, []string, error) {
	cleaned := strings.TrimPrefix(strings.TrimSpace(raw), "\uFEFF")
	if cleaned == "" {
		return nil, nil, fmt.Errorf("%w: CSV 内容为空", ErrInvalidInput)
	}
	r := csv.NewReader(strings.NewReader(cleaned))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true

	headers, err := r.Read()
	if err != nil {
		return nil, nil, fmt.Errorf("%w: 无法解析 CSV 表头: %v", ErrInvalidInput, err)
	}
	colIdx := buildColumnIndex(headers)

	var out []MusicItem
	var rowErrs []string
	rowNum := 1
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		rowNum++
		if err != nil {
			rowErrs = append(rowErrs, fmt.Sprintf("第 %d 行解析失败: %v", rowNum, err))
			continue
		}
		title := pickCol(rec, colIdx, "title", "歌曲名", "歌名", "音乐名", "名称", "name")
		if title == "" {
			rowErrs = append(rowErrs, fmt.Sprintf("第 %d 行缺少歌曲名，已跳过", rowNum))
			continue
		}
		item := MusicItem{
			ID:             pickCol(rec, colIdx, "id", "音乐id"),
			Title:          title,
			Artist:         pickCol(rec, colIdx, "artist", "歌手", "歌手/制作方", "作者"),
			Market:         pickCol(rec, colIdx, "market", "市场"),
			Language:       pickCol(rec, colIdx, "language", "语种", "语言"),
			SourcePlatform: pickCol(rec, colIdx, "sourceplatform", "source_platform", "platform", "来源平台", "平台"),
			MoodCategory:   MoodCategory(pickCol(rec, colIdx, "moodcategory", "mood_category", "mood", "情绪分类", "分类")),
			DropHookHint:   pickCol(rec, colIdx, "drophookhint", "drop_hook_hint", "卡点剪辑建议", "卡点建议"),
			PreviewURL:     pickCol(rec, colIdx, "previewurl", "preview_url", "试听链接", "链接"),
			SnapshotDate:   pickCol(rec, colIdx, "snapshotdate", "snapshot_date", "快照日期", "日期"),
			SourceName:     pickCol(rec, colIdx, "sourcename", "source_name", "数据来源", "来源"),
		}
		item.BPM = parseIntLoose(pickCol(rec, colIdx, "bpm", "节拍"))
		item.DurationSec = parseIntLoose(pickCol(rec, colIdx, "durationsec", "duration_sec", "时长(秒)", "时长"))
		item.HeatScore = parseFloatLoose(pickCol(rec, colIdx, "heatscore", "heat_score", "热力值(万)", "热力值", "热度"))
		item.GrowthPct = parseFloatLoose(pickCol(rec, colIdx, "growthpct", "growth_pct", "环比涨幅(%)", "环比涨幅", "涨幅"))
		item.CommercialSafe = parseBoolLoose(pickCol(rec, colIdx, "commercialsafe", "commercial_safe", "商用免版权", "免版权"))
		if rawScenes := pickCol(rec, colIdx, "plotscenes", "plot_scenes", "适用剧情场景", "剧情场景", "场景"); rawScenes != "" {
			item.PlotScenes = splitMultiValues(rawScenes)
		}
		if rawLinked := pickCol(rec, colIdx, "linkeddramas", "linked_dramas", "关联爆款短剧", "关联短剧"); rawLinked != "" {
			item.LinkedDramas = splitMultiValues(rawLinked)
		}
		if item.SourceName == "" {
			item.SourceName = defaultSource
		}
		if item.SnapshotDate == "" {
			item.SnapshotDate = defaultDate
		}
		NormalizeMusicItem(&item)
		out = append(out, item)
	}
	return out, rowErrs, nil
}

func buildColumnIndex(headers []string) map[string]int {
	idx := make(map[string]int, len(headers))
	for i, h := range headers {
		key := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\uFEFF")))
		if key != "" {
			idx[key] = i
		}
	}
	return idx
}

func pickCol(rec []string, idx map[string]int, keys ...string) string {
	for _, k := range keys {
		if pos, ok := idx[strings.ToLower(k)]; ok && pos >= 0 && pos < len(rec) {
			val := strings.TrimSpace(rec[pos])
			if val != "" {
				return val
			}
		}
	}
	return ""
}

func splitMultiValues(raw string) []string {
	replacer := strings.NewReplacer("、", ",", "；", ",", ";", ",", "|", ",", "/", ",")
	parts := strings.Split(replacer.Replace(raw), ",")
	out := make([]string, 0, len(parts))
	seen := make(map[string]bool)
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

func parseIntLoose(raw string) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	raw = strings.NewReplacer(",", "", "集", "", "秒", "", "天", "").Replace(raw)
	if v, err := strconv.Atoi(raw); err == nil {
		return v
	}
	if f, err := strconv.ParseFloat(raw, 64); err == nil {
		return int(f)
	}
	return 0
}

func parseFloatLoose(raw string) float64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	raw = strings.NewReplacer(",", "", "%", "", "W", "", "w", "", "万", "").Replace(raw)
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0
	}
	return v
}

func parseBoolLoose(raw string) bool {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case s == "true" || s == "1" || s == "yes" || s == "y" || strings.Contains(s, "免版权") || strings.Contains(s, "合规") || s == "是":
		return true
	default:
		return false
	}
}
