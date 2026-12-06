package studio

import (
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ============================================================================
// Wave 2: Real Local Episode Directory ffprobe Batch Scanner & 831 Importer
// ============================================================================

type CostFolderEpisodeItem struct {
	EpisodeLabel string  `json:"episodeLabel"`
	FileName     string  `json:"fileName"`
	RelPath      string  `json:"relPath"`
	FullPath     string  `json:"fullPath"`
	SizeBytes    int64   `json:"sizeBytes"`
	DurationSec  float64 `json:"durationSec"`
	Amount       float64 `json:"amount"`
	ProbeOK      bool    `json:"probeOk"`
	ProbeError   string  `json:"probeError,omitempty"`
}

type CostFolderScanRequest struct {
	FolderPath  string  `json:"folderPath"`
	GroupName   string  `json:"groupName"`
	ProjectName string  `json:"projectName"`
	UnitRate    float64 `json:"unitRate"` // CNY per second (default 0.28)
	Date        string  `json:"date"`
	Commit      bool    `json:"commit"` // true => write entries into cost ledger
}

type CostFolderScanResult struct {
	FolderPath    string                  `json:"folderPath"`
	FFprobePath   string                  `json:"ffprobePath"`
	EpisodeCount  int                     `json:"episodeCount"`
	ProbedOKCount int                     `json:"probedOkCount"`
	FailedCount   int                     `json:"failedCount"`
	TotalSeconds  float64                 `json:"totalSeconds"`
	TotalMinutes  float64                 `json:"totalMinutes"`
	UnitRate      float64                 `json:"unitRate"`
	TotalAmount   float64                 `json:"totalAmount"`
	Committed     bool                    `json:"committed"`
	CommittedIDs  []string                `json:"committedIds,omitempty"`
	Episodes      []CostFolderEpisodeItem `json:"episodes"`
}

var reEpisodeNum = regexp.MustCompile(`(?i)(?:第\s*0*([0-9]+)\s*[集话回]|(?:ep|e|集)[\s._-]*0*([0-9]+)|^0*([0-9]{1,4})(?:[\s._-]|$))`)

func extractEpisodeLabelFromFilename(name string, fallbackIdx int) string {
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	if m := reEpisodeNum.FindStringSubmatch(stem); len(m) >= 4 {
		for _, g := range m[1:] {
			if g != "" {
				if n, err := strconv.Atoi(g); err == nil && n > 0 {
					return fmt.Sprintf("%02d", n)
				}
			}
		}
	}
	return fmt.Sprintf("%02d", fallbackIdx)
}

func probeVideoDurationSeconds(ctx context.Context, ffprobeExe, filePath string) (float64, error) {
	if ffprobeExe == "" {
		return 0, fmt.Errorf("未检测到 ffprobe 可执行文件")
	}
	runCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	cmd := exec.CommandContext(runCtx, ffprobeExe,
		"-v", "error",
		"-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1:nokey=1",
		filePath,
	)
	out, err := cmd.Output()
	if err != nil {
		return 0, fmt.Errorf("ffprobe 解析失败: %w", err)
	}
	raw := strings.TrimSpace(string(out))
	if raw == "" || strings.EqualFold(raw, "N/A") {
		return 0, fmt.Errorf("ffprobe 未返回有效时长")
	}
	sec, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(sec) || math.IsInf(sec, 0) || sec < 0 {
		return 0, fmt.Errorf("无效时长输出: %q", raw)
	}
	return math.Round(sec*100) / 100, nil
}

// ScanLocalCostFolder runs real ffprobe over every video episode inside folderPath,
// computes accurate per-episode durations, total minutes, and cost by unitRate,
// and optionally commits idempotent entries to the project cost ledger.
func (s *Service) ScanLocalCostFolder(ctx context.Context, actor Actor, req CostFolderScanRequest) (*CostFolderScanResult, error) {
	if s.mode == "server" && strings.TrimSpace(actor.UserID) == "" {
		return nil, ErrStudioForbidden
	}
	rawDir := strings.TrimSpace(req.FolderPath)
	if rawDir == "" {
		return nil, fmt.Errorf("%w: 请先选择本地成片目录", ErrStudioBadInput)
	}

	var absDir string
	if s.mode == "server" {
		resolved, err := s.sandbox.ResolveStrictChildPath(actor.UserID, rawDir, "")
		if err != nil {
			return nil, fmt.Errorf("%w: 云端模式仅允许扫描所属沙箱目录", ErrStudioForbidden)
		}
		absDir = resolved
	} else {
		absDir = s.ResolveDualActivePath(rawDir)
		if absDir == "" {
			absDir = filepath.Clean(rawDir)
		}
	}

	fi, err := os.Stat(absDir)
	if err != nil || !fi.IsDir() {
		return nil, fmt.Errorf("%w: 成片目录不存在或不可访问 (%s)", ErrStudioNotFound, absDir)
	}

	ffprobeExe := findFFmpegBinary("ffprobe")
	if ffprobeExe == "" {
		return nil, fmt.Errorf("%w: 本机未找到 ffprobe.exe，请在「运行库管理中心」配置 FFmpeg 或将 ffprobe 加入 PATH", ErrStudioNotFound)
	}

	rate := req.UnitRate
	if rate <= 0 {
		rate = DefaultVideoUnitRate
	}

	type videoFile struct {
		rel  string
		full string
		name string
		size int64
	}
	var files []videoFile
	_ = filepath.WalkDir(absDir, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		if _, ok := isAllowedReviewVideoExt(ext); !ok {
			return nil
		}
		info, iErr := d.Info()
		if iErr != nil {
			return nil
		}
		rel, _ := filepath.Rel(absDir, p)
		files = append(files, videoFile{
			rel:  filepath.ToSlash(rel),
			full: p,
			name: d.Name(),
			size: info.Size(),
		})
		return nil
	})

	sort.Slice(files, func(i, j int) bool {
		return naturalSortKey(files[i].rel) < naturalSortKey(files[j].rel)
	})

	res := &CostFolderScanResult{
		FolderPath:   absDir,
		FFprobePath:  ffprobeExe,
		EpisodeCount: len(files),
		UnitRate:     rate,
		Episodes:     make([]CostFolderEpisodeItem, 0, len(files)),
	}

	for idx, vf := range files {
		epLabel := extractEpisodeLabelFromFilename(vf.name, idx+1)
		sec, pErr := probeVideoDurationSeconds(ctx, ffprobeExe, vf.full)
		item := CostFolderEpisodeItem{
			EpisodeLabel: epLabel,
			FileName:     vf.name,
			RelPath:      vf.rel,
			FullPath:     vf.full,
			SizeBytes:    vf.size,
		}
		if pErr != nil {
			item.ProbeOK = false
			item.ProbeError = pErr.Error()
			res.FailedCount++
		} else {
			item.ProbeOK = true
			item.DurationSec = sec
			item.Amount = roundMoney(sec * rate)
			res.ProbedOKCount++
			res.TotalSeconds = roundMoney(res.TotalSeconds + sec)
			res.TotalAmount = roundMoney(res.TotalAmount + item.Amount)
		}
		res.Episodes = append(res.Episodes, item)
	}
	res.TotalMinutes = math.Round((res.TotalSeconds/60.0)*100) / 100

	if req.Commit && len(res.Episodes) > 0 {
		grp := defaultStr(req.GroupName, "1组")
		if grp == "all" || grp == "默认项目" {
			grp = "1组"
		}
		projName := defaultStr(req.ProjectName, filepath.Base(absDir))
		dateStr := defaultStr(req.Date, time.Now().Format("2006-01-02"))
		for idx, ep := range res.Episodes {
			st := "ok"
			errNote := ""
			if !ep.ProbeOK {
				st = "retry_pending"
				errNote = ep.ProbeError
			}
			entry, uErr := s.UpsertCostEntry(actor, CostLedgerEntry{
				GroupName:     grp,
				ProjectID:     "LOCAL_" + strings.ToUpper(randHex(3)),
				ProjectName:   projName,
				Chapter:       ep.EpisodeLabel,
				SceneOrder:    fmt.Sprintf("%02d", idx+1),
				Category:      "video",
				VideoID:       "ffprobe_" + ep.FileName,
				Description:   fmt.Sprintf("本地成片 ffprobe 实测 (%s · %.2fs)", ep.FileName, ep.DurationSec),
				DurationSec:   ep.DurationSec,
				UnitRate:      rate,
				Amount:        ep.Amount,
				Status:        st,
				ErrorNote:     errNote,
				GeneratedDate: dateStr,
			})
			if uErr == nil && entry != nil {
				res.CommittedIDs = append(res.CommittedIDs, entry.ID)
			}
		}
		res.Committed = true
	}

	return res, nil
}

type Import831DurationItem struct {
	ProjectID   string  `json:"projectId"`
	ProjectName string  `json:"projectName"`
	Chapter     string  `json:"chapter"`
	SceneOrder  string  `json:"sceneOrder"`
	VideoID     string  `json:"videoId"`
	Description string  `json:"description"`
	DurationSec float64 `json:"durationSec"`
	Date        string  `json:"date"`
	Failed      bool    `json:"failed"`
	FailReason  string  `json:"failReason"`
}

// Import831DurationItems imports remote 831 work duration rows directly into the cost ledger using RunCostScan.
func (s *Service) Import831DurationItems(actor Actor, groupName string, items []Import831DurationItem) (*CostScanSummary, error) {
	if s.mode == "server" && strings.TrimSpace(actor.UserID) == "" {
		return nil, ErrStudioForbidden
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("%w: 导入的 831 作品时长数据不能为空", ErrStudioBadInput)
	}
	ext := make([]External831CostItem, 0, len(items))
	for i, it := range items {
		vid := strings.TrimSpace(it.VideoID)
		if vid == "" {
			vid = fmt.Sprintf("831_imp_%s_%s_%02d", defaultStr(it.ProjectID, "p"), defaultStr(it.Chapter, "01"), i+1)
		}
		ext = append(ext, External831CostItem{
			ProjectID:   it.ProjectID,
			ProjectName: it.ProjectName,
			Chapter:     it.Chapter,
			SceneOrder:  it.SceneOrder,
			VideoID:     vid,
			Description: it.Description,
			DurationSec: it.DurationSec,
			Date:        it.Date,
			Failed:      it.Failed,
			FailReason:  it.FailReason,
		})
	}
	return s.RunCostScan(actor, groupName, true, ext)
}
