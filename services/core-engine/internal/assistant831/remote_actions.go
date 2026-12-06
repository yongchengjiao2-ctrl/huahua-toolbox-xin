package assistant831

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

type preferred831OriginKey struct {
	svc    *Service
	userID string
}

var (
	preferred831Origins sync.Map // preferred831OriginKey -> string
	reEpisodeLeadNum    = regexp.MustCompile(`(?:第\s*)?(\d+)`)
)

func is831DomainOrigin(raw string) bool {
	s := strings.TrimSpace(raw)
	if s == "" {
		return false
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return h == "831xz.com" || strings.HasSuffix(h, ".831xz.com")
}

func setPreferred831Origin(s *Service, userID, rawBaseURL string) string {
	key := preferred831OriginKey{svc: s, userID: normalizeVaultUser(userID)}
	trimmed := strings.TrimSpace(rawBaseURL)
	if trimmed == "" {
		preferred831Origins.Store(key, Primary831Origin)
		return Primary831Origin
	}
	if !is831DomainOrigin(trimmed) {
		preferred831Origins.Delete(key)
		return ""
	}
	primary, _ := resolveLiveClientOrigins(trimmed)
	preferred831Origins.Store(key, primary)
	return primary
}

func getPreferred831Origin(s *Service, userID string) string {
	key := preferred831OriginKey{svc: s, userID: normalizeVaultUser(userID)}
	if v, ok := preferred831Origins.Load(key); ok {
		if str, ok := v.(string); ok && str != "" {
			return str
		}
	}
	return ""
}

func clearPreferred831Origin(s *Service, userID string) {
	key := preferred831OriginKey{svc: s, userID: normalizeVaultUser(userID)}
	preferred831Origins.Delete(key)
}

// remoteClientForUser resolves the active LiveClient while honoring the user's synced 831 domain
// (w2.831xz.com or www.831xz.com; defaulting to https://w2.831xz.com with automatic failover).
func (s *Service) remoteClientForUser(userID string) (*LiveClient, string, Session831Info, error) {
	cli, cred, info, err := s.requireRemoteClient(userID, "")
	if err != nil {
		return nil, "", info, err
	}
	if is831DomainOrigin(cli.BaseOrigin) {
		pref := getPreferred831Origin(s, userID)
		if pref == "" {
			pref = Primary831Origin
		}
		if cli.BaseOrigin != pref {
			cli = s.LiveClient(pref)
		}
		info.BaseURL = cli.BaseOrigin
	}
	return cli, cred, info, nil
}

// --- 1. Remote Works / Chapters / Viewer Detail ---

func (s *Service) ListRemoteWorks(ctx context.Context, userID string) ([]RemoteWork, error) {
	cli, cred, _, err := s.remoteClientForUser(userID)
	if err != nil {
		return nil, err
	}
	return cli.FetchWorks(ctx, cred)
}

func (s *Service) ListRemoteChapters(ctx context.Context, userID, creationID string) ([]RemoteChapter, error) {
	cli, cred, _, err := s.remoteClientForUser(userID)
	if err != nil {
		return nil, err
	}
	s.vault.SetCurrentCreation(userID, creationID)
	chaps, err := cli.FetchChapters(ctx, creationID, cred)
	if err != nil {
		return nil, err
	}
	return chaps, nil
}

type RemoteChapterView struct {
	Chapter *RemoteChapter     `json:"chapter"`
	Lines   []ScriptDialogueLine `json:"lines"`
	Shots   []RemoteShotDetail `json:"shots"`
}

func (s *Service) GetRemoteChapterWithShots(ctx context.Context, userID, chapterID string) (*RemoteChapterView, error) {
	cli, cred, _, err := s.remoteClientForUser(userID)
	if err != nil {
		return nil, err
	}
	detail, err := cli.FetchChapterDetail(ctx, chapterID, cred)
	if err != nil {
		return nil, err
	}
	shots, _ := cli.FetchChapterShotsDetailed(ctx, chapterID, cred)
	var lines []ScriptDialogueLine
	for idx, rawLn := range strings.Split(sanitizeManuscriptText(detail.Content), "\n") {
		trimmed := strings.TrimSpace(rawLn)
		if trimmed == "" {
			continue
		}
		if dm := reDialogueColon.FindStringSubmatch(trimmed); len(dm) == 3 {
			role := strings.TrimSpace(dm[1])
			lowerRole := strings.ToLower(role)
			if role != "总时长" && role != "时长" && role != "运镜" && role != "音效" && role != "场景" && role != "提示词" && role != "参考图" && !strings.Contains(lowerRole, "秒") {
				lines = append(lines, ScriptDialogueLine{
					LineNo:    idx + 1,
					Character: role,
					Text:      strings.TrimSpace(dm[2]),
					Kind:      "dialogue",
				})
				continue
			}
		}
		kind := "action"
		if strings.HasPrefix(trimmed, "【") || strings.HasPrefix(trimmed, "#") {
			kind = "heading"
		}
		lines = append(lines, ScriptDialogueLine{LineNo: idx + 1, Text: trimmed, Kind: kind})
	}
	return &RemoteChapterView{
		Chapter: detail,
		Lines:   lines,
		Shots:   shots,
	}, nil
}

// --- 2. Real Episode Video Scan & Concurrent Range-Resumable Download ---

type RemoteEpisodeVideoItem struct {
	ChapterID    string `json:"chapterId"`
	ChapterName  string `json:"chapterName"`
	ShotID       string `json:"shotId"`
	ShotIndex    int    `json:"shotIndex"`
	VideoSeq     int    `json:"videoSeq"`
	VideoURL     string `json:"videoUrl"`
	FileName     string `json:"fileName"`
	DestPath     string `json:"destPath,omitempty"`
	Status       string `json:"status"` // pending | downloading | done | skipped_dup | failed | cancelled
	BytesWritten int64  `json:"bytesWritten,omitempty"`
	SHA256       string `json:"sha256,omitempty"`
	Error        string `json:"error,omitempty"`
}

type RemoteEpisodeDownloadJob struct {
	ID              string                    `json:"id"`
	OwnerUserID     string                    `json:"ownerUserId"`
	CreationID      string                    `json:"creationId"`
	WorkTitle       string                    `json:"workTitle,omitempty"`
	DestDir         string                    `json:"destDir"`
	ReportPath      string                    `json:"reportPath,omitempty"`
	State           string                    `json:"state"` // running | completed | cancelled | failed
	TotalCount      int                       `json:"totalCount"`
	DoneCount       int                       `json:"doneCount"`
	SkippedDupCount int                       `json:"skippedDupCount"`
	FailedCount     int                       `json:"failedCount"`
	ProgressPercent float64                   `json:"progressPercent"`
	Message         string                    `json:"message"`
	Items           []*RemoteEpisodeVideoItem `json:"items"`
	CreatedAt       time.Time                 `json:"createdAt"`
	UpdatedAt       time.Time                 `json:"updatedAt"`
	cancel          context.CancelFunc
}

// RemoteEpisodeChapterSummary aggregates downloadable ready video clips per episode/chapter
// for visual checkbox selection in the 3-step Episode Download UI.
type RemoteEpisodeChapterSummary struct {
	ID                string `json:"id"`
	ChapterID         string `json:"chapterId"`
	Name              string `json:"name"`
	EpisodeNumber     int    `json:"episodeNumber,omitempty"`
	ReadyCount        int    `json:"readyCount"`
	TotalCount        int    `json:"totalCount"`
	TotalSizeEstimate int64  `json:"totalSizeEstimate"`
}

type StartRemoteEpisodeDownloadReq struct {
	CreationID       string   `json:"creationId"`
	WorkTitle        string   `json:"workTitle,omitempty"`
	ChapterIDs       []string `json:"chapterIds,omitempty"`
	SelectedChapters []string `json:"selectedChapters,omitempty"`
	StartChapter     string   `json:"startChapter,omitempty"`
	EndChapter       string   `json:"endChapter,omitempty"`
	DestDir          string   `json:"destDir,omitempty"`
	Concurrency      int      `json:"concurrency,omitempty"`
}

func sanitizeFSName(raw string) string {
	rep := strings.NewReplacer("/", "_", "\\", "_", ":", "_", "*", "_", "?", "_", "\"", "_", "<", "_", ">", "_", "|", "_", "\r", "", "\n", "")
	s := strings.TrimSpace(rep.Replace(raw))
	if s == "" {
		return "untitled"
	}
	if len([]rune(s)) > 64 {
		s = string([]rune(s)[:64])
	}
	return s
}

func extractEpisodeNumber(name string) int {
	m := reEpisodeLeadNum.FindStringSubmatch(strings.TrimSpace(name))
	if len(m) == 2 {
		if n, err := strconv.Atoi(m[1]); err == nil && n > 0 {
			return n
		}
	}
	return 0
}

func (s *Service) ScanRemoteEpisodeVideos(ctx context.Context, userID, creationID, startChap, endChap string, chapterIDs []string) ([]*RemoteEpisodeVideoItem, []RemoteChapter, error) {
	items, chapters, _, err := s.ScanRemoteEpisodeVideosWithSummaries(ctx, userID, creationID, startChap, endChap, chapterIDs, nil)
	return items, chapters, err
}

func (s *Service) ScanRemoteEpisodeVideosWithSummaries(
	ctx context.Context,
	userID, creationID, startChap, endChap string,
	chapterIDs, selectedChapters []string,
) ([]*RemoteEpisodeVideoItem, []RemoteChapter, []RemoteEpisodeChapterSummary, error) {
	cli, cred, _, err := s.remoteClientForUser(userID)
	if err != nil {
		return nil, nil, nil, err
	}
	chapters, err := cli.FetchChapters(ctx, creationID, cred)
	if err != nil {
		return nil, nil, nil, err
	}
	chapters = NaturalSortChapters(chapters)

	selected := filterRemoteChaptersEx(chapters, startChap, endChap, chapterIDs, selectedChapters)
	if len(selected) == 0 {
		return []*RemoteEpisodeVideoItem{}, chapters, []RemoteEpisodeChapterSummary{}, nil
	}

	perChapter := make([][]*RemoteEpisodeVideoItem, len(selected))
	summaries := make([]RemoteEpisodeChapterSummary, len(selected))
	jobs := make(chan int, len(selected))
	for i := range selected {
		jobs <- i
	}
	close(jobs)

	workers := 6
	if len(selected) < workers {
		workers = len(selected)
	}
	var wg sync.WaitGroup
	var firstErr error
	var errOnce sync.Once

	const estimatedBytesPerClip int64 = 4_500_000

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				if ctx.Err() != nil {
					return
				}
				ch := selected[idx]
				shots, sErr := cli.FetchChapterShotsDetailed(ctx, ch.ID, cred)
				if sErr != nil {
					errOnce.Do(func() { firstErr = sErr })
					return
				}
				var items []*RemoteEpisodeVideoItem
				safeChap := sanitizeFSName(ch.Name)
				for sIdx, sh := range shots {
					vids := sh.VideoUrls
					if len(vids) == 0 {
						if det, dErr := cli.FetchShotDetail(ctx, sh.ID, cred); dErr == nil && det != nil {
							vids = det.VideoUrls
						}
					}
					seq := 0
					for _, v := range vids {
						if v.Status != 2 || strings.TrimSpace(v.VideoURL) == "" {
							continue
						}
						seq++
						items = append(items, &RemoteEpisodeVideoItem{
							ChapterID:   ch.ID,
							ChapterName: ch.Name,
							ShotID:      sh.ID,
							ShotIndex:   sIdx + 1,
							VideoSeq:    seq,
							VideoURL:    strings.TrimSpace(v.VideoURL),
							FileName:    fmt.Sprintf("%s-#%d-%d.mp4", safeChap, sIdx+1, seq),
							Status:      "pending",
						})
					}
				}
				perChapter[idx] = items
				readyCnt := len(items)
				totalCnt := len(shots)
				if readyCnt > totalCnt {
					totalCnt = readyCnt
				}
				summaries[idx] = RemoteEpisodeChapterSummary{
					ID:                ch.ID,
					ChapterID:         ch.ID,
					Name:              ch.Name,
					EpisodeNumber:     extractEpisodeNumber(ch.Name),
					ReadyCount:        readyCnt,
					TotalCount:        totalCnt,
					TotalSizeEstimate: int64(readyCnt) * estimatedBytesPerClip,
				}
			}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return nil, chapters, nil, firstErr
	}
	var flat []*RemoteEpisodeVideoItem
	for _, list := range perChapter {
		flat = append(flat, list...)
	}
	return flat, chapters, summaries, nil
}

func (s *Service) StartRemoteEpisodeDownload(ctx context.Context, userID string, req StartRemoteEpisodeDownloadReq) (*RemoteEpisodeDownloadJob, error) {
	cli, cred, _, err := s.remoteClientForUser(userID)
	if err != nil {
		return nil, err
	}
	items, _, _, err := s.ScanRemoteEpisodeVideosWithSummaries(ctx, userID, req.CreationID, req.StartChapter, req.EndChapter, req.ChapterIDs, req.SelectedChapters)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("%w: 所选集数里暂时还没有已生成的成品视频，请先在 831 官网生成视频后再来下载", ErrInvalidInput)
	}

	destDir := strings.TrimSpace(req.DestDir)
	if destDir == "" {
		home, _ := os.UserHomeDir()
		folderName := sanitizeFSName(defaultNonEmpty(req.WorkTitle, "831作品_"+req.CreationID))
		if home != "" {
			destDir = filepath.Join(home, "Downloads", "831剧集下载", folderName)
		} else {
			destDir = filepath.Join(s.stateDir, "episode_downloads", folderName)
		}
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return nil, fmt.Errorf("创建下载目标目录失败: %w", err)
	}

	conc := req.Concurrency
	if conc <= 0 {
		conc = 3
	}
	if conc > 6 {
		conc = 6
	}

	jobCtx, cancel := context.WithCancel(context.Background())
	now := time.Now()
	job := &RemoteEpisodeDownloadJob{
		ID:          "dl831_" + randHex(6),
		OwnerUserID: normalizeVaultUser(userID),
		CreationID:  strings.TrimSpace(req.CreationID),
		WorkTitle:   strings.TrimSpace(req.WorkTitle),
		DestDir:     destDir,
		State:       "running",
		TotalCount:  len(items),
		Message:     fmt.Sprintf("正在下载 %d 段成片视频（%d 路同时下载）…", len(items), conc),
		Items:       items,
		CreatedAt:   now,
		UpdatedAt:   now,
		cancel:      cancel,
	}

	s.remoteMu.Lock()
	s.downloadJobs[job.ID] = job
	s.remoteMu.Unlock()

	go s.runRemoteEpisodeDownload(jobCtx, cli, cred, job, conc)
	return s.GetRemoteEpisodeDownloadJob(userID, job.ID)
}

func (s *Service) runRemoteEpisodeDownload(ctx context.Context, cli *LiveClient, cred string, job *RemoteEpisodeDownloadJob, conc int) {
	ch := make(chan int, len(job.Items))
	for i := range job.Items {
		ch <- i
	}
	close(ch)

	var hashMu sync.Mutex
	seenHashes := make(map[string]string) // sha256 -> first fileName

	var wg sync.WaitGroup
	for w := 0; w < conc; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range ch {
				if ctx.Err() != nil {
					s.remoteMu.Lock()
					if job.Items[idx].Status == "pending" {
						job.Items[idx].Status = "cancelled"
					}
					s.remoteMu.Unlock()
					continue
				}

				s.remoteMu.Lock()
				item := job.Items[idx]
				item.Status = "downloading"
				destPath := filepath.Join(job.DestDir, item.FileName)
				item.DestPath = destPath
				job.UpdatedAt = time.Now()
				s.remoteMu.Unlock()

				dlRes, dlErr := cli.DownloadEpisodeMedia(ctx, item.VideoURL, cred, destPath, nil)

				s.remoteMu.Lock()
				if dlErr != nil {
					if ctx.Err() != nil {
						item.Status = "cancelled"
						item.Error = "用户取消下载"
					} else {
						item.Status = "failed"
						item.Error = dlErr.Error()
						job.FailedCount++
					}
				} else {
					item.BytesWritten = dlRes.BytesWritten
					item.SHA256 = dlRes.SHA256
					hashMu.Lock()
					firstOwner, dup := seenHashes[dlRes.SHA256]
					if !dup {
						seenHashes[dlRes.SHA256] = item.FileName
					}
					hashMu.Unlock()
					if dup {
						_ = os.Remove(destPath)
						item.Status = "skipped_dup"
						item.Error = fmt.Sprintf("跨镜 SHA-256 重复（与 %s 完全相同），已自动去重", firstOwner)
						job.SkippedDupCount++
					} else {
						item.Status = "done"
						job.DoneCount++
					}
				}
				finished := job.DoneCount + job.SkippedDupCount + job.FailedCount
				if job.TotalCount > 0 {
					job.ProgressPercent = math.Round(float64(finished)/float64(job.TotalCount)*1000) / 10
				}
				job.UpdatedAt = time.Now()
				s.remoteMu.Unlock()
			}
		}()
	}
	wg.Wait()

	// Write verification CSV report into DestDir
	reportPath := filepath.Join(job.DestDir, fmt.Sprintf("831下载核验报告_%s.csv", sanitizeFSName(job.CreationID)))
	_ = writeEpisodeDownloadCSVReport(reportPath, job)

	s.remoteMu.Lock()
	job.ReportPath = reportPath
	if ctx.Err() != nil {
		job.State = "cancelled"
		job.Message = fmt.Sprintf("已停止下载：已保存 %d 段视频（自动跳过重复 %d 段，失败 %d 段）", job.DoneCount, job.SkippedDupCount, job.FailedCount)
	} else {
		job.State = "completed"
		job.ProgressPercent = 100
		job.Message = fmt.Sprintf("下载完成！共保存 %d 段视频（自动跳过重复 %d 段，失败 %d 段），已保存到 %s",
			job.DoneCount, job.SkippedDupCount, job.FailedCount, job.DestDir)
	}
	job.UpdatedAt = time.Now()
	s.remoteMu.Unlock()
}

func writeEpisodeDownloadCSVReport(path string, job *RemoteEpisodeDownloadJob) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	// UTF-8 BOM for Excel on Windows
	_, _ = f.Write([]byte{0xEF, 0xBB, 0xBF})
	w := csv.NewWriter(f)
	_ = w.Write([]string{"章节", "镜号", "序号", "文件名", "状态", "大小(字节)", "SHA-256", "源地址", "说明"})
	for _, it := range job.Items {
		_ = w.Write([]string{
			it.ChapterName,
			fmt.Sprintf("#%d", it.ShotIndex),
			fmt.Sprintf("%d", it.VideoSeq),
			it.FileName,
			it.Status,
			fmt.Sprintf("%d", it.BytesWritten),
			it.SHA256,
			it.VideoURL,
			it.Error,
		})
	}
	w.Flush()
	return w.Error()
}

func (s *Service) GetRemoteEpisodeDownloadJob(userID, jobID string) (*RemoteEpisodeDownloadJob, error) {
	s.remoteMu.RLock()
	defer s.remoteMu.RUnlock()
	job, ok := s.downloadJobs[strings.TrimSpace(jobID)]
	if !ok || job == nil {
		return nil, ErrNotFound
	}
	if s.mode == "server" && job.OwnerUserID != normalizeVaultUser(userID) {
		return nil, ErrForbidden
	}
	return clone831(job), nil
}

func (s *Service) ListRemoteEpisodeDownloadJobs(userID string) []*RemoteEpisodeDownloadJob {
	s.remoteMu.RLock()
	defer s.remoteMu.RUnlock()
	uid := normalizeVaultUser(userID)
	var out []*RemoteEpisodeDownloadJob
	for _, j := range s.downloadJobs {
		if s.mode == "server" && j.OwnerUserID != uid {
			continue
		}
		out = append(out, clone831(j))
	}
	return out
}

func (s *Service) CancelRemoteEpisodeDownloadJob(userID, jobID string) (*RemoteEpisodeDownloadJob, error) {
	s.remoteMu.Lock()
	job, ok := s.downloadJobs[strings.TrimSpace(jobID)]
	if !ok || job == nil {
		s.remoteMu.Unlock()
		return nil, ErrNotFound
	}
	if s.mode == "server" && job.OwnerUserID != normalizeVaultUser(userID) {
		s.remoteMu.Unlock()
		return nil, ErrForbidden
	}
	cancel := job.cancel
	s.remoteMu.Unlock()
	if cancel != nil {
		cancel()
	}
	return s.GetRemoteEpisodeDownloadJob(userID, jobID)
}

// --- 3. Real Scheduled & Continuous Retry Video Generation Scheduler (ZERO fake URLs, ZERO fake Huahua credit billing!) ---

type RemoteGenerationOptions struct {
	CreationID  string             `json:"creationId"`
	Chapters    []RemoteChapter    `json:"chapters"`
	VideoModels []RemoteVideoModel `json:"videoModels"`
	Templates   []StoryboardTemplate `json:"templates"`
}

func (s *Service) FetchRemoteGenerationOptions(ctx context.Context, userID, creationID string) (*RemoteGenerationOptions, error) {
	cli, cred, _, err := s.remoteClientForUser(userID)
	if err != nil {
		return nil, err
	}
	s.vault.SetCurrentCreation(userID, creationID)
	chapters, err := cli.FetchChapters(ctx, creationID, cred)
	if err != nil {
		return nil, err
	}
	videoModels, _, err := cli.FetchModelsByType(ctx, cred)
	if err != nil {
		return nil, err
	}
	return &RemoteGenerationOptions{
		CreationID:  strings.TrimSpace(creationID),
		Chapters:    chapters,
		VideoModels: videoModels,
		Templates:   AllTemplates(),
	}, nil
}

type RemoteGenShotState struct {
	ShotID          string    `json:"shotId"`
	ChapterID       string    `json:"chapterId"`
	ChapterTitle    string    `json:"chapterTitle"`
	Title           string    `json:"title"`
	State           string    `json:"state"` // ready | pending | success | blocked | uncertain
	ServerState     string    `json:"serverState"`
	Seconds         *float64  `json:"seconds,omitempty"`
	Duration        int       `json:"duration,omitempty"`
	RefImageCount   int       `json:"refImageCount"`
	Attempts        int       `json:"attempts"`
	Failures        int       `json:"failures"`
	DirectFailures  int       `json:"directFailures"`
	Reason          string    `json:"reason,omitempty"`
	LastError       string    `json:"lastError,omitempty"`
	VideoURL        string    `json:"videoUrl,omitempty"`
	Posted          bool      `json:"posted"`
	BeforeIDs       []string  `json:"beforeIds,omitempty"`
	SubmittedAt     time.Time `json:"submittedAt,omitempty"`
	NextAt          time.Time `json:"nextAt,omitempty"`
	ReconcileChecks int       `json:"reconcileChecks,omitempty"`
}

type RemoteGenerationJob struct {
	ID              string                `json:"id"`
	OwnerUserID     string                `json:"ownerUserId"`
	CreationID      string                `json:"creationId"`
	WorkTitle       string                `json:"workTitle,omitempty"`
	TemplateID      string                `json:"templateId"`
	ModelID         string                `json:"modelId"`
	ModelName       string                `json:"modelName"`
	SupplierID      string                `json:"supplierId"`
	Resolution      string                `json:"resolution"`
	Ratio           string                `json:"ratio"`
	StartChapter    string                `json:"startChapter"`
	EndChapter      string                `json:"endChapter"`
	Concurrency     int                   `json:"concurrency"`
	ContinuousRetry bool                  `json:"continuousRetry"`
	ScheduledAt     *time.Time            `json:"scheduledAt,omitempty"`
	State           string                `json:"state"` // scheduled | running | checking | paused | complete
	Message         string                `json:"message"`
	SuccessCount    int                   `json:"successCount"`
	PendingCount    int                   `json:"pendingCount"`
	FailedCount     int                   `json:"failedCount"`
	BlockedCount    int                   `json:"blockedCount"`
	UncertainCount  int                   `json:"uncertainCount"`
	TotalCount      int                   `json:"totalCount"`
	ProgressPercent float64               `json:"progressPercent"`
	Items           []*RemoteGenShotState `json:"items"`
	CreatedAt       time.Time             `json:"createdAt"`
	UpdatedAt       time.Time             `json:"updatedAt"`
	cancel          context.CancelFunc
}

type StartRemoteGenerationReq struct {
	CreationID      string `json:"creationId"`
	WorkTitle       string `json:"workTitle,omitempty"`
	TemplateID      string `json:"templateId"`
	ModelID         string `json:"modelId"`
	SupplierID      string `json:"supplierId"`
	Resolution      string `json:"resolution"`
	Ratio           string `json:"ratio"`
	StartChapter    string `json:"startChapter"`
	EndChapter      string `json:"endChapter"`
	Concurrency     int    `json:"concurrency"`
	ScheduledAt     string `json:"scheduledAt,omitempty"`
	ContinuousRetry bool   `json:"continuousRetry"`
}

func (s *Service) StartRemoteGenerationJob(ctx context.Context, userID string, req StartRemoteGenerationReq) (*RemoteGenerationJob, error) {
	normTpl, err := RequireSupportedTemplate(req.TemplateID)
	if err != nil {
		return nil, err
	}
	cli, cred, _, err := s.remoteClientForUser(userID)
	if err != nil {
		return nil, err
	}

	conc := req.Concurrency
	if conc <= 0 {
		conc = 4
	}
	if conc > 16 {
		conc = 16
	}
	ratio := defaultNonEmpty(strings.TrimSpace(req.Ratio), "9:16")
	validRatios := map[string]bool{"16:9": true, "9:16": true, "1:1": true, "4:3": true, "3:4": true, "21:9": true}
	if !validRatios[ratio] {
		return nil, fmt.Errorf("%w: 不支持的画面比例 %q", ErrInvalidInput, ratio)
	}

	// Validate real model / supplier / resolution against /api/model/queryByType
	videoModels, _, err := cli.FetchModelsByType(ctx, cred)
	if err != nil {
		return nil, err
	}
	var chosenModel *RemoteVideoModel
	var chosenSupplier *VideoModelSupplierPrice
	for i := range videoModels {
		if videoModels[i].ID == strings.TrimSpace(req.ModelID) {
			chosenModel = &videoModels[i]
			break
		}
	}
	if chosenModel == nil {
		return nil, fmt.Errorf("%w: 所选视频模型在 831 不存在或已下线，请重新读取模型列表", ErrInvalidInput)
	}
	for i := range chosenModel.Prices {
		if chosenModel.Prices[i].SupplierID == strings.TrimSpace(req.SupplierID) {
			chosenSupplier = &chosenModel.Prices[i]
			break
		}
	}
	if chosenSupplier == nil {
		return nil, fmt.Errorf("%w: 所选供应商在当前模型下不可用，请重新读取", ErrInvalidInput)
	}
	resValid := false
	for _, r := range chosenSupplier.Resolutions {
		if strings.EqualFold(r, strings.TrimSpace(req.Resolution)) {
			req.Resolution = r
			resValid = true
			break
		}
	}
	if !resValid {
		return nil, fmt.Errorf("%w: 所选分辨率 %q 不在供应商支持列表 %v 中", ErrInvalidInput, req.Resolution, chosenSupplier.Resolutions)
	}

	chapters, err := cli.FetchChapters(ctx, req.CreationID, cred)
	if err != nil {
		return nil, err
	}
	selectedChaps := filterRemoteChapters(chapters, req.StartChapter, req.EndChapter, nil)
	if len(selectedChaps) == 0 {
		return nil, fmt.Errorf("%w: 所选章节区间在 831 作品中未匹配到章节", ErrInvalidInput)
	}

	var scheduledTime *time.Time
	now := time.Now()
	if strings.TrimSpace(req.ScheduledAt) != "" {
		parsed, tErr := parseFlexibleTime(req.ScheduledAt)
		if tErr != nil {
			return nil, fmt.Errorf("%w: 定时启动时间格式无效 (%v)", ErrInvalidInput, tErr)
		}
		if !parsed.After(now) {
			return nil, fmt.Errorf("%w: 请选择未来的启动日期和时间", ErrInvalidInput)
		}
		scheduledTime = &parsed
	}

	// Fetch shots per selected chapter (6-way concurrent)
	perChap := make([][]*RemoteGenShotState, len(selectedChaps))
	chIdx := make(chan int, len(selectedChaps))
	for i := range selectedChaps {
		chIdx <- i
	}
	close(chIdx)
	workers := 6
	if len(selectedChaps) < workers {
		workers = len(selectedChaps)
	}
	var wg sync.WaitGroup
	var firstErr error
	var errOnce sync.Once
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range chIdx {
				c := selectedChaps[i]
				shots, sErr := cli.FetchChapterShotsDetailed(ctx, c.ID, cred)
				if sErr != nil {
					errOnce.Do(func() { firstErr = sErr })
					return
				}
				var list []*RemoteGenShotState
				for j, sh := range shots {
					list = append(list, &RemoteGenShotState{
						ShotID:       sh.ID,
						ChapterID:    c.ID,
						ChapterTitle: c.Name,
						Title:        fmt.Sprintf("%s / 镜头%d", c.Name, j+1),
						State:        "ready",
					})
				}
				perChap[i] = list
			}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}

	var items []*RemoteGenShotState
	for _, list := range perChap {
		items = append(items, list...)
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("%w: 所选章节区间没有任何分镜", ErrInvalidInput)
	}

	jobCtx, cancel := context.WithCancel(context.Background())
	state := "running"
	msg := "正在连接 831 真实队列并批量提交生视频任务…"
	if scheduledTime != nil {
		state = "scheduled"
		msg = fmt.Sprintf("定时任务已就绪，将于 %s 自动向 w2.831xz.com 启动提交", scheduledTime.Format("2006-01-02 15:04:05"))
	}

	job := &RemoteGenerationJob{
		ID:              "rgen_" + randHex(6),
		OwnerUserID:     normalizeVaultUser(userID),
		CreationID:      strings.TrimSpace(req.CreationID),
		WorkTitle:       strings.TrimSpace(req.WorkTitle),
		TemplateID:      normTpl,
		ModelID:         chosenModel.ID,
		ModelName:       chosenModel.Name,
		SupplierID:      chosenSupplier.SupplierID,
		Resolution:      req.Resolution,
		Ratio:           ratio,
		StartChapter:    selectedChaps[0].Name,
		EndChapter:      selectedChaps[len(selectedChaps)-1].Name,
		Concurrency:     conc,
		ContinuousRetry: req.ContinuousRetry,
		ScheduledAt:     scheduledTime,
		State:           state,
		Message:         msg,
		TotalCount:      len(items),
		Items:           items,
		CreatedAt:       now,
		UpdatedAt:       now,
		cancel:          cancel,
	}
	recomputeRemoteGenCounts(job)

	s.remoteMu.Lock()
	s.remoteGenJobs[job.ID] = job
	s.remoteMu.Unlock()

	go s.runRemoteGenerationLoop(jobCtx, cli, cred, job)
	return s.GetRemoteGenerationJob(userID, job.ID)
}

func (s *Service) genPollInterval() time.Duration {
	if s.testPollInterval > 0 {
		return s.testPollInterval
	}
	return 3 * time.Second
}

func (s *Service) genReconcileWindow() time.Duration {
	if s.testReconcileWindow > 0 {
		return s.testReconcileWindow
	}
	return 5 * time.Minute
}

func (s *Service) genBackoffBase() time.Duration {
	if s.testBackoffBase > 0 {
		return s.testBackoffBase
	}
	return 5 * time.Second
}

func (s *Service) runRemoteGenerationLoop(ctx context.Context, cli *LiveClient, cred string, job *RemoteGenerationJob) {
	// 1. Wait for ScheduledAt if scheduled in the future
	s.remoteMu.RLock()
	sched := job.ScheduledAt
	s.remoteMu.RUnlock()
	if sched != nil {
		waitDur := time.Until(*sched)
		if waitDur > 0 {
			timer := time.NewTimer(waitDur)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
		s.remoteMu.Lock()
		if job.State == "scheduled" {
			job.State = "running"
			job.Message = "定时时间已到，正在自动批量提交 831 生视频任务…"
			job.UpdatedAt = time.Now()
		}
		s.remoteMu.Unlock()
	}

	maxModelSec := 15
	if strings.Contains(job.ModelName, "2.5") || strings.Contains(job.ModelName, "2-5") {
		maxModelSec = 30
	}

	// Cache shotRecordList per chapter for duration truncation recovery
	var histMu sync.Mutex
	historyCache := make(map[string][]RemoteShotRecord)
	getHistory := func(chapterID string) []RemoteShotRecord {
		histMu.Lock()
		if h, ok := historyCache[chapterID]; ok {
			histMu.Unlock()
			return h
		}
		histMu.Unlock()
		recs, err := cli.FetchShotRecordList(ctx, chapterID, cred)
		if err != nil {
			return nil
		}
		histMu.Lock()
		historyCache[chapterID] = recs
		histMu.Unlock()
		return recs
	}

	for {
		if ctx.Err() != nil {
			return
		}
		s.remoteMu.RLock()
		curState := job.State
		conc := job.Concurrency
		contRetry := job.ContinuousRetry
		var activeIndices []int
		now := time.Now()
		for i, it := range job.Items {
			if (it.State == "ready" || it.State == "pending" || it.State == "uncertain") && !now.Before(it.NextAt) {
				activeIndices = append(activeIndices, i)
			}
		}
		hasUnfinished := false
		hasUncertainOnly := true
		for _, it := range job.Items {
			if it.State == "ready" || it.State == "pending" {
				hasUnfinished = true
				hasUncertainOnly = false
			} else if it.State == "uncertain" {
				hasUnfinished = true
			}
		}
		s.remoteMu.RUnlock()

		if curState != "running" {
			return
		}
		if !hasUnfinished {
			s.remoteMu.Lock()
			if job.State == "running" {
				job.State = "complete"
				recomputeRemoteGenCounts(job)
				job.Message = fmt.Sprintf("批量处理完成：成功 %d 镜，预检拦截/失败 %d 镜", job.SuccessCount, job.BlockedCount+job.FailedCount)
				job.UpdatedAt = time.Now()
			}
			s.remoteMu.Unlock()
			return
		}

		if len(activeIndices) > 0 {
			workCh := make(chan int, len(activeIndices))
			for _, idx := range activeIndices {
				workCh <- idx
			}
			close(workCh)

			workers := conc
			if len(activeIndices) < workers {
				workers = len(activeIndices)
			}
			var wg sync.WaitGroup
			for w := 0; w < workers; w++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for idx := range workCh {
						if ctx.Err() != nil {
							return
						}
						s.processSingleRemoteShot(ctx, cli, cred, job, idx, maxModelSec, contRetry, getHistory)
					}
				}()
			}
			wg.Wait()
		}

		s.remoteMu.Lock()
		recomputeRemoteGenCounts(job)
		if job.State == "running" {
			stillActive := false
			for _, it := range job.Items {
				if it.State == "ready" || it.State == "pending" || it.State == "uncertain" {
					stillActive = true
					break
				}
			}
			if !stillActive {
				job.State = "complete"
				job.Message = fmt.Sprintf("处理结束：成功 %d 镜，拦截/失败 %d 镜", job.SuccessCount, job.BlockedCount+job.FailedCount)
				job.UpdatedAt = time.Now()
				s.remoteMu.Unlock()
				return
			}
			if hasUncertainOnly && len(activeIndices) == 0 {
				job.Message = "等待 5 分钟 reconcile 丢包复查窗口…"
			}
			job.UpdatedAt = time.Now()
		}
		s.remoteMu.Unlock()

		poll := s.genPollInterval()
		timer := time.NewTimer(poll)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (s *Service) processSingleRemoteShot(
	ctx context.Context,
	cli *LiveClient,
	cred string,
	job *RemoteGenerationJob,
	idx int,
	maxModelSec int,
	contRetry bool,
	getHistory func(chapterID string) []RemoteShotRecord,
) {
	s.remoteMu.RLock()
	if job.State != "running" {
		s.remoteMu.RUnlock()
		return
	}
	itSnap := *job.Items[idx]
	s.remoteMu.RUnlock()

	shot, err := cli.FetchShotDetail(ctx, itSnap.ShotID, cred)
	if err != nil {
		if errors.Is(err, ErrSessionExpired) {
			s.remoteMu.Lock()
			job.State = "paused"
			job.Message = "831 登录态已失效，任务已自动暂停，请重新登录后恢复"
			job.UpdatedAt = time.Now()
			s.remoteMu.Unlock()
		}
		return
	}

	// Inspect current remote videoUrls state
	var successURL string
	hasPending := false
	nonTransientFails := 0
	lastFailReason := ""
	currentIDs := make([]string, 0, len(shot.VideoUrls))
	beforeSet := make(map[string]bool, len(itSnap.BeforeIDs))
	for _, b := range itSnap.BeforeIDs {
		beforeSet[b] = true
	}
	hasNewerTask := false

	for _, v := range shot.VideoUrls {
		currentIDs = append(currentIDs, v.ID)
		if !beforeSet[v.ID] && v.ID != "" {
			hasNewerTask = true
		}
		switch v.Status {
		case 2:
			if strings.TrimSpace(v.VideoURL) != "" {
				successURL = strings.TrimSpace(v.VideoURL)
			}
		case 1:
			hasPending = true
		case 3:
			if v.FailReason != "" {
				lastFailReason = v.FailReason
			}
			if !IsTransient831VideoError(v.FailReason) {
				nonTransientFails++
			}
		}
	}

	// 1. Already succeeded on 831 -> skip submission, store REAL URL!
	if successURL != "" {
		s.remoteMu.Lock()
		it := job.Items[idx]
		it.State = "success"
		it.ServerState = "success"
		it.VideoURL = successURL
		it.LastError = ""
		it.Reason = "831 已生成成功（真实成片地址已回读）"
		it.RefImageCount = shot.RefImageCount
		s.remoteMu.Unlock()
		return
	}

	// 2. Currently running on 831 -> wait, NEVER double-submit!
	if hasPending {
		s.remoteMu.Lock()
		it := job.Items[idx]
		it.State = "pending"
		it.ServerState = "pending"
		it.Reason = "831 正在生成中，不重复提交"
		it.NextAt = time.Now().Add(s.genPollInterval())
		it.RefImageCount = shot.RefImageCount
		s.remoteMu.Unlock()
		return
	}

	// 3. Reconcile lost-response (uncertain) or posted-awaiting-enqueue
	if itSnap.State == "uncertain" || itSnap.Posted {
		if hasNewerTask {
			// Previous submission definitely entered 831 and failed -> safe to move to ready/blocked
			s.remoteMu.Lock()
			it := job.Items[idx]
			it.Posted = false
			it.State = "ready"
			it.ServerState = "failed"
			it.ReconcileChecks = 0
			it.Reason = "已查到上次提交任务返回失败，按规则继续处理"
			it.LastError = lastFailReason
			s.remoteMu.Unlock()
			itSnap.Posted = false
			itSnap.State = "ready"
		} else {
			elapsed := time.Since(itSnap.SubmittedAt)
			if elapsed < s.genReconcileWindow() {
				s.remoteMu.Lock()
				it := job.Items[idx]
				it.State = "uncertain"
				it.Reason = "上次提交响应未确认且距提交不足 5 分钟，等待 831 入库（绝不盲目重提）"
				it.NextAt = time.Now().Add(s.genPollInterval())
				s.remoteMu.Unlock()
				return
			}
			// Past 5-minute reconcile window: require 2 spaced checks confirming no new task before retrying
			if itSnap.ReconcileChecks < 1 {
				s.remoteMu.Lock()
				it := job.Items[idx]
				it.State = "uncertain"
				it.ReconcileChecks++
				it.Reason = "已满 5 分钟 reconcile 窗口，正在执行二次间隔复查确认无遗漏任务"
				it.NextAt = time.Now().Add(s.genPollInterval())
				s.remoteMu.Unlock()
				return
			}
			s.remoteMu.Lock()
			it := job.Items[idx]
			it.Posted = false
			it.State = "ready"
			it.ReconcileChecks = 0
			it.Reason = "已间隔复查两次确认无新增任务，安全重新提交"
			s.remoteMu.Unlock()
		}
	}

	// 4. Pre-submission guards (reference images, >9 refs, 7.2 final-second duration)
	if shot.RefImageBusy {
		s.remoteMu.Lock()
		it := job.Items[idx]
		it.State = "blocked"
		it.Reason = "参考图片正在生成，已拦截"
		it.RefImageCount = shot.RefImageCount
		s.remoteMu.Unlock()
		return
	}
	if shot.RefImageCount > 9 {
		s.remoteMu.Lock()
		it := job.Items[idx]
		it.State = "blocked"
		it.Reason = fmt.Sprintf("参考图 %d 张超过模型 9 张上限，已预检拦截", shot.RefImageCount)
		it.RefImageCount = shot.RefImageCount
		s.remoteMu.Unlock()
		return
	}

	parsed := ParsePromptDuration(shot.EffectivePrompt())
	if parsed.Seconds == nil && shot.SeqID > 0 {
		recs := getHistory(shot.ChapterID)
		for _, rec := range recs {
			if rec.AcceptedFlag {
				if recDur := RecoverDurationFromAcceptedHistory(shot.SeqID, shot.EffectivePrompt(), rec.Content); recDur != nil {
					parsed = *recDur
					break
				}
			}
		}
	}
	if parsed.Seconds == nil {
		s.remoteMu.Lock()
		it := job.Items[idx]
		it.State = "blocked"
		it.Reason = "时长待人工核对：" + parsed.Reason + "，未点击生成"
		it.RefImageCount = shot.RefImageCount
		s.remoteMu.Unlock()
		return
	}
	secVal := *parsed.Seconds
	rounded := int(math.Round(secVal))
	if rounded < 1 || rounded > maxModelSec {
		s.remoteMu.Lock()
		it := job.Items[idx]
		it.State = "blocked"
		it.Seconds = &secVal
		it.Duration = rounded
		it.Reason = fmt.Sprintf("最终秒数 %d 秒超出模型 1–%d 秒范围，已拦截", rounded, maxModelSec)
		s.remoteMu.Unlock()
		return
	}

	totalFails := itSnap.DirectFailures + nonTransientFails
	if totalFails >= 2 && !contRetry {
		s.remoteMu.Lock()
		it := job.Items[idx]
		it.State = "blocked"
		it.Failures = totalFails
		it.LastError = lastFailReason
		it.Reason = "非流控失败已达 2 次，停止自动重试"
		s.remoteMu.Unlock()
		return
	}

	// 5. Record pre-submit baseline & submit REAL POST /api/ai/video/createVideoTask!
	s.remoteMu.Lock()
	if job.State != "running" {
		s.remoteMu.Unlock()
		return
	}
	it := job.Items[idx]
	it.Seconds = &secVal
	it.Duration = rounded
	it.RefImageCount = shot.RefImageCount
	it.Attempts++
	attemptNum := it.Attempts
	it.BeforeIDs = currentIDs
	it.SubmittedAt = time.Now()
	it.State = "uncertain"
	it.Reason = fmt.Sprintf("正在提交 %d 秒生视频任务…", rounded)
	s.remoteMu.Unlock()

	_, submitErr := cli.CreateVideoTask(ctx, CreateVideoTaskPayload{
		SenceID:       numericOrString(shot.ID),
		ChapterID:     numericOrString(shot.ChapterID),
		CreationID:    numericOrString(job.CreationID),
		ModelID:       numericOrString(job.ModelID),
		SupplierID:    numericOrString(job.SupplierID),
		Ratio:         job.Ratio,
		Resolution:    job.Resolution,
		Duration:      rounded,
		TotalDuration: shot.TotalDuration,
	}, cred)

	s.remoteMu.Lock()
	defer s.remoteMu.Unlock()
	it = job.Items[idx]
	if submitErr == nil {
		it.State = "pending"
		it.ServerState = "pending"
		it.Posted = true
		it.LastError = ""
		it.Reason = fmt.Sprintf("已真实提交 %d 秒任务，等待 831 返回成片", rounded)
		it.NextAt = time.Now().Add(s.genPollInterval())
		return
	}

	var vErr *VideoTaskError
	if errors.As(submitErr, &vErr) {
		it.LastError = vErr.Message
		if vErr.Fatal {
			it.Posted = false
			it.State = "ready"
			it.Reason = "831 明确拒绝：" + vErr.Message
			job.State = "paused"
			job.Message = "任务因账号/余额限制已自动暂停：" + vErr.Message
			return
		}
		if !vErr.Explicit {
			// Lost network response -> stay uncertain until reconcile confirms!
			it.State = "uncertain"
			it.Reason = "提交响应未确认（进入 5 分钟 reconcile 防重保护）：" + vErr.Message
			it.NextAt = time.Now().Add(s.genPollInterval())
			return
		}
		it.Posted = false
		it.ServerState = "failed"
		if vErr.Transient {
			// 429 / AccountFlowLimitExceeded -> exponential backoff, does NOT count as permanent fail!
			shift := attemptNum - 1
			if shift < 0 {
				shift = 0
			}
			if shift > 4 {
				shift = 4
			}
			backoff := s.genBackoffBase() << uint(shift)
			if backoff > 60*time.Second {
				backoff = 60 * time.Second
			}
			it.State = "ready"
			it.Reason = fmt.Sprintf("831 触发流控限频（429），已指数退避 %v 后自动重提", backoff)
			it.NextAt = time.Now().Add(backoff)
			return
		}
		it.DirectFailures++
		it.Failures = it.DirectFailures + nonTransientFails
		if it.Failures >= 2 && !contRetry {
			it.State = "blocked"
			it.Reason = fmt.Sprintf("失败 %d/2，停止自动重试：%s", it.Failures, vErr.Message)
		} else {
			it.State = "ready"
			it.Reason = fmt.Sprintf("失败 %d 次，持续续点重试中：%s", it.Failures, vErr.Message)
			it.NextAt = time.Now().Add(s.genBackoffBase())
		}
		return
	}

	it.State = "uncertain"
	it.LastError = submitErr.Error()
	it.Reason = "提交结果未确认：" + submitErr.Error()
	it.NextAt = time.Now().Add(s.genPollInterval())
}

func recomputeRemoteGenCounts(j *RemoteGenerationJob) {
	succ, pend, blk, unc, fail := 0, 0, 0, 0, 0
	for _, it := range j.Items {
		switch it.State {
		case "success":
			succ++
		case "pending":
			pend++
		case "blocked":
			blk++
			if it.ServerState == "failed" {
				fail++
			}
		case "uncertain":
			unc++
		}
	}
	j.SuccessCount = succ
	j.PendingCount = pend
	j.BlockedCount = blk
	j.FailedCount = fail
	j.UncertainCount = unc
	j.TotalCount = len(j.Items)
	done := succ + blk
	if j.TotalCount > 0 {
		j.ProgressPercent = math.Round(float64(done)/float64(j.TotalCount)*1000) / 10
	} else {
		j.ProgressPercent = 100
	}
}

func (s *Service) ListRemoteGenerationJobs(userID string) []*RemoteGenerationJob {
	s.remoteMu.RLock()
	defer s.remoteMu.RUnlock()
	uid := normalizeVaultUser(userID)
	var out []*RemoteGenerationJob
	for _, j := range s.remoteGenJobs {
		if s.mode == "server" && j.OwnerUserID != uid {
			continue
		}
		out = append(out, clone831(j))
	}
	return out
}

func (s *Service) GetRemoteGenerationJob(userID, jobID string) (*RemoteGenerationJob, error) {
	s.remoteMu.RLock()
	defer s.remoteMu.RUnlock()
	job, ok := s.remoteGenJobs[strings.TrimSpace(jobID)]
	if !ok || job == nil {
		return nil, ErrNotFound
	}
	if s.mode == "server" && job.OwnerUserID != normalizeVaultUser(userID) {
		return nil, ErrForbidden
	}
	return clone831(job), nil
}

func (s *Service) ControlRemoteGenerationJob(ctx context.Context, userID, jobID, action string) (*RemoteGenerationJob, error) {
	act := strings.ToLower(strings.TrimSpace(action))
	s.remoteMu.Lock()
	job, ok := s.remoteGenJobs[strings.TrimSpace(jobID)]
	if !ok || job == nil {
		s.remoteMu.Unlock()
		return nil, ErrNotFound
	}
	if s.mode == "server" && job.OwnerUserID != normalizeVaultUser(userID) {
		s.remoteMu.Unlock()
		return nil, ErrForbidden
	}

	switch act {
	case "stop":
		cancel := job.cancel
		job.State = "paused"
		job.ContinuousRetry = false
		job.Message = "已停止后续提交，已提交至 831 的任务会继续在官网生成"
		job.UpdatedAt = time.Now()
		s.remoteMu.Unlock()
		if cancel != nil {
			cancel()
		}
		return s.GetRemoteGenerationJob(userID, jobID)

	case "resume", "retry_failed":
		if job.State == "running" {
			s.remoteMu.Unlock()
			return nil, ErrBatchRunning
		}
		cli, cred, _, err := s.remoteClientForUser(userID)
		if err != nil {
			s.remoteMu.Unlock()
			return nil, err
		}
		if act == "retry_failed" {
			job.ContinuousRetry = true
			for _, it := range job.Items {
				if it.State == "blocked" && it.ServerState == "failed" {
					it.State = "ready"
					it.DirectFailures = 0
					it.Failures = 0
					it.Posted = false
					it.NextAt = time.Time{}
					it.Reason = "手动开启失败分镜持续续点"
				}
			}
		}
		jobCtx, cancel := context.WithCancel(context.Background())
		job.cancel = cancel
		job.ScheduledAt = nil
		job.State = "running"
		job.Message = "已恢复实时调度并核查 831 最新状态…"
		job.UpdatedAt = time.Now()
		s.remoteMu.Unlock()
		go s.runRemoteGenerationLoop(jobCtx, cli, cred, job)
		return s.GetRemoteGenerationJob(userID, jobID)

	default:
		s.remoteMu.Unlock()
		return nil, fmt.Errorf("%w: 不支持的远端任务操作 %q", ErrInvalidInput, action)
	}
}

func (s *Service) ExportRemoteGenerationHTMLReport(userID, jobID string) ([]byte, string, error) {
	job, err := s.GetRemoteGenerationJob(userID, jobID)
	if err != nil {
		return nil, "", err
	}
	var sb strings.Builder
	sb.WriteString(`<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"/><title>831 真实生视频核验报告</title>`)
	sb.WriteString(`<style>body{font-family:"Microsoft YaHei UI",sans-serif;background:#ecf6ee;color:#182a20;padding:24px;}table{width:100%;border-collapse:collapse;background:#fff;border-radius:8px;overflow:hidden;}th,td{border-bottom:1px solid #e2eee5;padding:8px 10px;text-align:left;font-size:13px;}.ok{color:#15803d;font-weight:700;}.warn{color:#b45309;font-weight:700;}.err{color:#b91c1c;font-weight:700;}</style></head><body>`)
	sb.WriteString(fmt.Sprintf(`<h2>📊 831 真实生视频核验报告 · 作品 %s</h2>`, html.EscapeString(defaultNonEmpty(job.WorkTitle, job.CreationID))))
	sb.WriteString(fmt.Sprintf(`<p>模型：<code>%s</code> · 供应商：<code>%s</code> · 分辨率：<code>%s</code> · 比例：<code>%s</code> · 状态：<strong>%s</strong></p>`,
		html.EscapeString(job.ModelName), html.EscapeString(job.SupplierID), html.EscapeString(job.Resolution), html.EscapeString(job.Ratio), html.EscapeString(job.State)))
	sb.WriteString(fmt.Sprintf(`<p>总镜数：%d · 成功：<span class="ok">%d</span> · 生成中：%d · 拦截/失败：<span class="err">%d</span> · 未确认：<span class="warn">%d</span></p>`,
		job.TotalCount, job.SuccessCount, job.PendingCount, job.BlockedCount, job.UncertainCount))
	sb.WriteString(`<table><thead><tr><th>章节</th><th>镜头</th><th>时长</th><th>状态</th><th>尝试次数</th><th>说明 / 真实成片地址</th></tr></thead><tbody>`)
	for _, it := range job.Items {
		secStr := "—"
		if it.Seconds != nil {
			secStr = fmt.Sprintf("%.1fs", *it.Seconds)
		}
		detail := html.EscapeString(it.Reason)
		if it.VideoURL != "" {
			detail += fmt.Sprintf(` <a href="%s" target="_blank">打开视频</a>`, html.EscapeString(it.VideoURL))
		}
		sb.WriteString(fmt.Sprintf(`<tr><td>%s</td><td>%s</td><td>%s</td><td>%s</td><td>%d</td><td>%s</td></tr>`,
			html.EscapeString(it.ChapterTitle), html.EscapeString(it.Title), secStr, html.EscapeString(it.State), it.Attempts, detail))
	}
	sb.WriteString(`</tbody></table></body></html>`)
	return []byte(sb.String()), fmt.Sprintf("831真实生视频核验_%s.html", job.CreationID), nil
}

// --- 4. Real 3-in-1 Batch Analysis ---

type RemoteDurationAnalysisReq struct {
	CreationID       string  `json:"creationId"`
	TemplateID       string  `json:"templateId"`
	MinutesPerPerson float64 `json:"minutesPerPerson"`
	StartChapter     string  `json:"startChapter,omitempty"`
	EndChapter       string  `json:"endChapter,omitempty"`
}

// RunRemoteDurationAnalysis fetches real chapters + 6-concurrent shots from 831, recovers truncated durations
// from /api/chapterSence/queryById + /api/ai/chapter/shotRecordList, and summarizes 120/150/180 min + 30min groups!
func (s *Service) RunRemoteDurationAnalysis(ctx context.Context, userID string, req RemoteDurationAnalysisReq) (*BatchDurationSummary, error) {
	if _, err := RequireSupportedTemplate(req.TemplateID); err != nil {
		return nil, err
	}
	cli, cred, _, err := s.remoteClientForUser(userID)
	if err != nil {
		return nil, err
	}
	chapters, err := cli.FetchChapters(ctx, req.CreationID, cred)
	if err != nil {
		return nil, err
	}
	selected := filterRemoteChapters(chapters, req.StartChapter, req.EndChapter, nil)
	if len(selected) == 0 {
		return nil, fmt.Errorf("%w: 所选作品或章节区间无章节可统计", ErrInvalidInput)
	}

	built := make([]*ScriptChapter, len(selected))
	jobs := make(chan int, len(selected))
	for i := range selected {
		jobs <- i
	}
	close(jobs)

	workers := 6
	if len(selected) < workers {
		workers = len(selected)
	}
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				c := selected[idx]
				sc := &ScriptChapter{
					ID:    c.ID,
					Code:  c.Name,
					Name:  c.Name,
					Shots: []*ScriptShot{},
				}
				shots, sErr := cli.FetchChapterShotsDetailed(ctx, c.ID, cred)
				if sErr == nil {
					var history []RemoteShotRecord
					historyFetched := false
					for j, sh := range shots {
						prompt := sh.EffectivePrompt()
						parsed := ParsePromptDuration(prompt)
						acceptedHist := ""
						if parsed.Seconds == nil {
							if det, dErr := cli.FetchShotDetail(ctx, sh.ID, cred); dErr == nil && det != nil {
								sh = *det
								prompt = sh.EffectivePrompt()
								parsed = ParsePromptDuration(prompt)
							}
							if parsed.Seconds == nil {
								if !historyFetched {
									history, _ = cli.FetchShotRecordList(ctx, c.ID, cred)
									historyFetched = true
								}
								for _, rec := range history {
									if rec.AcceptedFlag {
										acceptedHist = rec.Content
										break
									}
								}
							}
						}
						sc.Shots = append(sc.Shots, &ScriptShot{
							ID:              sh.ID,
							Title:           fmt.Sprintf("镜头%d", j+1),
							VideoPrompt:     prompt,
							RefImageCount:   sh.RefImageCount,
							AcceptedHistory: acceptedHist,
						})
					}
				}
				built[idx] = sc
			}
		}()
	}
	wg.Wait()

	mpp := req.MinutesPerPerson
	if mpp <= 0 {
		mpp = 30
	}
	return SummarizeChaptersDuration(req.TemplateID, built, mpp)
}

// 4B. Segment Storyboard Analysis (/api/ai/chapter/shotRecord)
type SegmentChapterRow struct {
	ID             string `json:"id"`
	Title          string `json:"title"`
	WordCount      int    `json:"wordCount"`
	State          string `json:"state"` // waiting | running | success | failed | blocked | unknown
	Status         string `json:"status"`
	AnalysisStatus int    `json:"analysisStatus"`
}

type RemoteSegmentOptions struct {
	CreationID string                 `json:"creationId"`
	Chapters   []SegmentChapterRow    `json:"chapters"`
	Prompts    []RemotePromptTemplate `json:"prompts"`
	Models     []RemoteTextModel      `json:"models"`
	Suppliers  []RemoteSupplierPrice  `json:"suppliers"`
}

func classifySegmentChapter(c RemoteChapter) SegmentChapterRow {
	state := "unknown"
	status := "状态未知，未提交"
	if c.ShotAnalysisStatus == 1 || c.ShotAnalysisStatus == 4 || c.AIRunStatus == 1 {
		state = "running"
		status = "排队 / 分镜分析中"
	} else if c.ShotAnalysisStatus == 2 {
		state = "success"
		status = "分镜分析完成"
	} else if c.AnalysisStatus != 2 {
		state = "blocked"
		status = "剧本信息尚未分析完成"
	} else if c.WordCount <= 0 || c.WordCount > 4000 {
		state = "blocked"
		if c.WordCount <= 0 {
			status = "正文为空"
		} else {
			status = "超过网站 4000 字限制"
		}
	} else if c.ShotAnalysisStatus == 0 {
		state = "waiting"
		status = "待分析分镜"
	} else if c.ShotAnalysisStatus == 3 {
		state = "failed"
		status = "分镜分析失败"
	}
	return SegmentChapterRow{
		ID:             c.ID,
		Title:          defaultNonEmpty(c.Name, c.ID),
		WordCount:      c.WordCount,
		State:          state,
		Status:         status,
		AnalysisStatus: c.AnalysisStatus,
	}
}

func (s *Service) ScanRemoteSegmentOptions(ctx context.Context, userID, creationID string) (*RemoteSegmentOptions, error) {
	cli, cred, _, err := s.remoteClientForUser(userID)
	if err != nil {
		return nil, err
	}
	chapters, err := cli.FetchChapters(ctx, creationID, cred)
	if err != nil {
		return nil, err
	}
	prompts, err := cli.FetchModelDetailsByType(ctx, 3, cred)
	if err != nil {
		return nil, err
	}
	_, textModels, err := cli.FetchModelsByType(ctx, cred)
	if err != nil {
		return nil, err
	}
	suppliers, err := cli.FetchSupplierModelPrices(ctx, 3, cred)
	if err != nil {
		return nil, err
	}
	rows := make([]SegmentChapterRow, 0, len(chapters))
	for _, c := range chapters {
		rows = append(rows, classifySegmentChapter(c))
	}
	return &RemoteSegmentOptions{
		CreationID: strings.TrimSpace(creationID),
		Chapters:   rows,
		Prompts:    prompts,
		Models:     textModels,
		Suppliers:  suppliers,
	}, nil
}

func (s *Service) FetchRemotePromptFields(ctx context.Context, userID, promptID string) ([]RemoteModelField, error) {
	cli, cred, _, err := s.remoteClientForUser(userID)
	if err != nil {
		return nil, err
	}
	return cli.FetchModelDetailFields(ctx, promptID, cred)
}

type StartRemoteSegmentJobReq struct {
	CreationID  string             `json:"creationId"`
	PromptID    string             `json:"promptId"`
	ModelID     string             `json:"modelId"`
	SupplierID  string             `json:"supplierId"`
	ModelFields []RemoteModelField `json:"modelFields"`
	Force       bool               `json:"force"`
}

type RemoteSegmentJob struct {
	ID          string              `json:"id"`
	OwnerUserID string              `json:"ownerUserId"`
	CreationID  string              `json:"creationId"`
	State       string              `json:"state"` // running | completed | cancelled | failed
	Submitted   int                 `json:"submitted"`
	Completed   int                 `json:"completed"`
	Failures    []string            `json:"failures"`
	Message     string              `json:"message"`
	Chapters    []SegmentChapterRow `json:"chapters"`
	UpdatedAt   time.Time           `json:"updatedAt"`
	cancel      context.CancelFunc
}

func (s *Service) StartRemoteSegmentJob(ctx context.Context, userID string, req StartRemoteSegmentJobReq) (*RemoteSegmentJob, error) {
	if strings.TrimSpace(req.PromptID) == "" || strings.TrimSpace(req.ModelID) == "" || strings.TrimSpace(req.SupplierID) == "" {
		return nil, fmt.Errorf("%w: 请先选择分镜提示词、模型和供应商", ErrInvalidInput)
	}
	cli, cred, _, err := s.remoteClientForUser(userID)
	if err != nil {
		return nil, err
	}
	chapters, err := cli.FetchChapters(ctx, req.CreationID, cred)
	if err != nil {
		return nil, err
	}
	rows := make([]SegmentChapterRow, 0, len(chapters))
	for _, c := range chapters {
		rows = append(rows, classifySegmentChapter(c))
	}

	jobCtx, cancel := context.WithCancel(context.Background())
	job := &RemoteSegmentJob{
		ID:          "seg831_" + randHex(6),
		OwnerUserID: normalizeVaultUser(userID),
		CreationID:  strings.TrimSpace(req.CreationID),
		State:       "running",
		Message:     "正在逐章执行 831 片段分镜分析…",
		Chapters:    rows,
		Failures:    []string{},
		UpdatedAt:   time.Now(),
		cancel:      cancel,
	}

	s.remoteMu.Lock()
	s.segmentJobs[job.ID] = job
	s.remoteMu.Unlock()

	go s.runRemoteSegmentJob(jobCtx, cli, cred, job, req)
	return s.GetRemoteSegmentJob(userID, job.ID)
}

func (s *Service) runRemoteSegmentJob(ctx context.Context, cli *LiveClient, cred string, job *RemoteSegmentJob, req StartRemoteSegmentJobReq) {
	refresh := func() ([]SegmentChapterRow, error) {
		chs, err := cli.FetchChapters(ctx, job.CreationID, cred)
		if err != nil {
			return nil, err
		}
		rows := make([]SegmentChapterRow, 0, len(chs))
		for _, c := range chs {
			rows = append(rows, classifySegmentChapter(c))
		}
		s.remoteMu.Lock()
		job.Chapters = rows
		job.UpdatedAt = time.Now()
		s.remoteMu.Unlock()
		return rows, nil
	}

	settle := func(chapID string, reqID string, requireTransition bool) (SegmentChapterRow, error) {
		seenRunning := false
		deadline := time.Now().Add(30 * time.Minute)
		for time.Now().Before(deadline) {
			if ctx.Err() != nil {
				return SegmentChapterRow{}, ctx.Err()
			}
			rows, err := refresh()
			if err != nil {
				return SegmentChapterRow{}, err
			}
			var cur *SegmentChapterRow
			for i := range rows {
				if rows[i].ID == chapID {
					cur = &rows[i]
					break
				}
			}
			if cur == nil {
				return SegmentChapterRow{}, errors.New("章节已删除，停止批量分镜分析")
			}
			if cur.State == "running" {
				seenRunning = true
			}
			if cur.State == "success" {
				if !requireTransition || seenRunning {
					return *cur, nil
				}
				if reqID != "" {
					if recs, rErr := cli.FetchShotRecordList(ctx, chapID, cred); rErr == nil {
						for _, rc := range recs {
							if rc.RequestID == reqID && strings.TrimSpace(rc.Content) != "" {
								return *cur, nil
							}
						}
					}
				}
			}
			if (cur.State == "failed" || cur.State == "blocked" || cur.State == "unknown") && (!requireTransition || seenRunning) {
				return *cur, nil
			}
			timer := time.NewTimer(s.genPollInterval())
			select {
			case <-ctx.Done():
				timer.Stop()
				return SegmentChapterRow{}, ctx.Err()
			case <-timer.C:
			}
		}
		return SegmentChapterRow{}, errors.New("等待分镜分析结果超时，未重复提交")
	}

	rows, err := refresh()
	if err != nil {
		s.remoteMu.Lock()
		job.State = "failed"
		job.Message = err.Error()
		job.UpdatedAt = time.Now()
		s.remoteMu.Unlock()
		return
	}

	// First settle any already running chapters
	for _, r := range rows {
		if r.State == "running" {
			term, sErr := settle(r.ID, "", false)
			if sErr != nil {
				s.remoteMu.Lock()
				job.State = "failed"
				job.Message = sErr.Error()
				s.remoteMu.Unlock()
				return
			}
			s.remoteMu.Lock()
			if term.State == "success" {
				job.Completed++
			} else {
				job.Failures = append(job.Failures, term.Title+"："+term.Status)
			}
			s.remoteMu.Unlock()
		}
	}

	for _, r := range rows {
		if ctx.Err() != nil {
			break
		}
		if r.State == "running" || r.State == "blocked" || r.State == "unknown" {
			continue
		}
		if r.State == "success" && !req.Force {
			continue
		}
		reqID := "seg-" + randHex(8)
		s.remoteMu.Lock()
		job.Message = fmt.Sprintf("正在提交章节【%s】分镜分析…", r.Title)
		s.remoteMu.Unlock()

		subErr := cli.TriggerSegmentShotRecord(ctx, ShotRecordPayload{
			RequestID:     reqID,
			ChapterID:     numericOrString(r.ID),
			SupplierID:    numericOrString(req.SupplierID),
			ModelID:       numericOrString(req.ModelID),
			ModelDetailID: numericOrString(req.PromptID),
			ModelFields:   req.ModelFields,
		}, cred)
		if subErr != nil {
			s.remoteMu.Lock()
			job.Failures = append(job.Failures, r.Title+"："+subErr.Error())
			job.State = "failed"
			job.Message = "提交分镜分析失败：" + subErr.Error()
			job.UpdatedAt = time.Now()
			s.remoteMu.Unlock()
			return
		}
		s.remoteMu.Lock()
		job.Submitted++
		s.remoteMu.Unlock()

		term, sErr := settle(r.ID, reqID, r.State == "success" || r.State == "failed")
		if sErr != nil {
			s.remoteMu.Lock()
			if ctx.Err() != nil {
				job.State = "cancelled"
				job.Message = "已取消分镜分析"
			} else {
				job.State = "failed"
				job.Message = sErr.Error()
			}
			job.UpdatedAt = time.Now()
			s.remoteMu.Unlock()
			return
		}
		s.remoteMu.Lock()
		if term.State == "success" {
			job.Completed++
		} else {
			job.Failures = append(job.Failures, term.Title+"："+term.Status)
		}
		s.remoteMu.Unlock()
	}

	s.remoteMu.Lock()
	if ctx.Err() != nil {
		job.State = "cancelled"
		job.Message = fmt.Sprintf("已停止：提交 %d 章，完成 %d 章", job.Submitted, job.Completed)
	} else {
		job.State = "completed"
		job.Message = fmt.Sprintf("片段分镜分析完成：提交 %d 章，成功 %d 章，失败 %d 章", job.Submitted, job.Completed, len(job.Failures))
	}
	job.UpdatedAt = time.Now()
	s.remoteMu.Unlock()
}

func (s *Service) GetRemoteSegmentJob(userID, jobID string) (*RemoteSegmentJob, error) {
	s.remoteMu.RLock()
	defer s.remoteMu.RUnlock()
	j, ok := s.segmentJobs[strings.TrimSpace(jobID)]
	if !ok || j == nil {
		return nil, ErrNotFound
	}
	if s.mode == "server" && j.OwnerUserID != normalizeVaultUser(userID) {
		return nil, ErrForbidden
	}
	return clone831(j), nil
}

func (s *Service) StopRemoteSegmentJob(userID, jobID string) (*RemoteSegmentJob, error) {
	s.remoteMu.Lock()
	j, ok := s.segmentJobs[strings.TrimSpace(jobID)]
	if !ok || j == nil {
		s.remoteMu.Unlock()
		return nil, ErrNotFound
	}
	if s.mode == "server" && j.OwnerUserID != normalizeVaultUser(userID) {
		s.remoteMu.Unlock()
		return nil, ErrForbidden
	}
	cancel := j.cancel
	s.remoteMu.Unlock()
	if cancel != nil {
		cancel()
	}
	return s.GetRemoteSegmentJob(userID, jobID)
}

// 4C. Batch Material Extraction / 提取人设 (<= 5 chapters/batch, POST /api/ai/chapter/batchExtractMaterial)
type MaterialChapterRow struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	WordCount int    `json:"wordCount"`
	State     string `json:"state"` // waiting | running | queued | success | failed | unknown
	Status    string `json:"status"`
}

type RemoteMaterialOptions struct {
	CreationID string                 `json:"creationId"`
	Chapters   []MaterialChapterRow   `json:"chapters"`
	Prompts    []RemotePromptTemplate `json:"prompts"`
	Models     []RemoteTextModel      `json:"models"`
	Suppliers  []RemoteSupplierPrice  `json:"suppliers"`
}

func classifyMaterialChapter(c RemoteChapter) MaterialChapterRow {
	switch c.AnalysisStatus {
	case 0:
		return MaterialChapterRow{ID: c.ID, Title: defaultNonEmpty(c.Name, c.ID), WordCount: c.WordCount, State: "waiting", Status: "等待分析"}
	case 1:
		return MaterialChapterRow{ID: c.ID, Title: defaultNonEmpty(c.Name, c.ID), WordCount: c.WordCount, State: "running", Status: "分析中"}
	case 2:
		return MaterialChapterRow{ID: c.ID, Title: defaultNonEmpty(c.Name, c.ID), WordCount: c.WordCount, State: "success", Status: "分析成功"}
	case 3:
		return MaterialChapterRow{ID: c.ID, Title: defaultNonEmpty(c.Name, c.ID), WordCount: c.WordCount, State: "failed", Status: "分析失败"}
	case 4:
		return MaterialChapterRow{ID: c.ID, Title: defaultNonEmpty(c.Name, c.ID), WordCount: c.WordCount, State: "queued", Status: "排队中"}
	default:
		return MaterialChapterRow{ID: c.ID, Title: defaultNonEmpty(c.Name, c.ID), WordCount: c.WordCount, State: "unknown", Status: "状态未知"}
	}
}

func (s *Service) ScanRemoteMaterialOptions(ctx context.Context, userID, creationID string) (*RemoteMaterialOptions, error) {
	cli, cred, _, err := s.remoteClientForUser(userID)
	if err != nil {
		return nil, err
	}
	chapters, err := cli.FetchChapters(ctx, creationID, cred)
	if err != nil {
		return nil, err
	}
	prompts, err := cli.FetchModelDetailsByType(ctx, 4, cred)
	if err != nil {
		return nil, err
	}
	_, textModels, err := cli.FetchModelsByType(ctx, cred)
	if err != nil {
		return nil, err
	}
	suppliers, err := cli.FetchSupplierModelPrices(ctx, 3, cred)
	if err != nil {
		return nil, err
	}
	rows := make([]MaterialChapterRow, 0, len(chapters))
	for _, c := range chapters {
		rows = append(rows, classifyMaterialChapter(c))
	}
	return &RemoteMaterialOptions{
		CreationID: strings.TrimSpace(creationID),
		Chapters:   rows,
		Prompts:    prompts,
		Models:     textModels,
		Suppliers:  suppliers,
	}, nil
}

type StartRemoteMaterialJobReq struct {
	CreationID string `json:"creationId"`
	PromptID   string `json:"promptId"`
	ModelID    string `json:"modelId"`
	SupplierID string `json:"supplierId"`
	Mode       string `json:"mode"` // "next-five" | "all"
}

type RemoteMaterialJob struct {
	ID          string               `json:"id"`
	OwnerUserID string               `json:"ownerUserId"`
	CreationID  string               `json:"creationId"`
	Mode        string               `json:"mode"`
	State       string               `json:"state"` // running | completed | cancelled | failed
	Submitted   int                  `json:"submitted"`
	Completed   int                  `json:"completed"`
	Failures    []string             `json:"failures"`
	Message     string               `json:"message"`
	Chapters    []MaterialChapterRow `json:"chapters"`
	UpdatedAt   time.Time            `json:"updatedAt"`
	cancel      context.CancelFunc
}

func (s *Service) StartRemoteMaterialJob(ctx context.Context, userID string, req StartRemoteMaterialJobReq) (*RemoteMaterialJob, error) {
	if strings.TrimSpace(req.PromptID) == "" || strings.TrimSpace(req.ModelID) == "" || strings.TrimSpace(req.SupplierID) == "" {
		return nil, fmt.Errorf("%w: 请先选择剧本分析提示词、文本模型和供应商", ErrInvalidInput)
	}
	cli, cred, _, err := s.remoteClientForUser(userID)
	if err != nil {
		return nil, err
	}
	chapters, err := cli.FetchChapters(ctx, req.CreationID, cred)
	if err != nil {
		return nil, err
	}
	rows := make([]MaterialChapterRow, 0, len(chapters))
	for _, c := range chapters {
		rows = append(rows, classifyMaterialChapter(c))
	}
	mode := strings.TrimSpace(req.Mode)
	if mode != "next-five" {
		mode = "all"
	}

	jobCtx, cancel := context.WithCancel(context.Background())
	job := &RemoteMaterialJob{
		ID:          "mat831_" + randHex(6),
		OwnerUserID: normalizeVaultUser(userID),
		CreationID:  strings.TrimSpace(req.CreationID),
		Mode:        mode,
		State:       "running",
		Message:     "正在按每批最多 5 章提交提取人设任务…",
		Chapters:    rows,
		Failures:    []string{},
		UpdatedAt:   time.Now(),
		cancel:      cancel,
	}

	s.remoteMu.Lock()
	s.materialJobs[job.ID] = job
	s.remoteMu.Unlock()

	go s.runRemoteMaterialJob(jobCtx, cli, cred, job, req)
	return s.GetRemoteMaterialJob(userID, job.ID)
}

func (s *Service) runRemoteMaterialJob(ctx context.Context, cli *LiveClient, cred string, job *RemoteMaterialJob, req StartRemoteMaterialJobReq) {
	refresh := func() ([]MaterialChapterRow, error) {
		chs, err := cli.FetchChapters(ctx, job.CreationID, cred)
		if err != nil {
			return nil, err
		}
		rows := make([]MaterialChapterRow, 0, len(chs))
		for _, c := range chs {
			rows = append(rows, classifyMaterialChapter(c))
		}
		s.remoteMu.Lock()
		job.Chapters = rows
		job.UpdatedAt = time.Now()
		s.remoteMu.Unlock()
		return rows, nil
	}

	rows, err := refresh()
	if err != nil {
		s.remoteMu.Lock()
		job.State = "failed"
		job.Message = err.Error()
		s.remoteMu.Unlock()
		return
	}

	var targets []MaterialChapterRow
	for _, r := range rows {
		if r.State != "success" && r.WordCount > 0 {
			targets = append(targets, r)
		}
	}
	if job.Mode == "next-five" && len(targets) > 5 {
		targets = targets[:5]
	}

	for offset := 0; offset < len(targets); offset += 5 {
		if ctx.Err() != nil {
			break
		}
		end := offset + 5
		if end > len(targets) {
			end = len(targets)
		}
		batch := targets[offset:end]

		// Wait until NO chapter on 831 is running/queued before submitting a new <=5 batch
		for {
			curRows, rErr := refresh()
			if rErr != nil {
				s.remoteMu.Lock()
				job.State = "failed"
				job.Message = rErr.Error()
				s.remoteMu.Unlock()
				return
			}
			anyActive := false
			for _, cr := range curRows {
				if cr.State == "running" || cr.State == "queued" {
					anyActive = true
					break
				}
			}
			if !anyActive {
				rows = curRows
				break
			}
			timer := time.NewTimer(s.genPollInterval())
			select {
			case <-ctx.Done():
				timer.Stop()
				s.remoteMu.Lock()
				job.State = "cancelled"
				job.Message = fmt.Sprintf("已停止：已提交 %d 章", job.Submitted)
				s.remoteMu.Unlock()
				return
			case <-timer.C:
			}
		}

		// Filter batch against fresh status
		var batchIDs []string
		for _, b := range batch {
			for _, cr := range rows {
				if cr.ID == b.ID && (cr.State == "waiting" || cr.State == "failed") && cr.WordCount > 0 {
					batchIDs = append(batchIDs, cr.ID)
					break
				}
			}
		}
		if len(batchIDs) == 0 {
			continue
		}

		if err := cli.TriggerBatchAnalysis(ctx, batchIDs, req.PromptID, req.ModelID, req.SupplierID, cred); err != nil {
			s.remoteMu.Lock()
			job.State = "failed"
			job.Message = "提交人设提取失败：" + err.Error()
			s.remoteMu.Unlock()
			return
		}
		s.remoteMu.Lock()
		job.Submitted += len(batchIDs)
		job.Message = fmt.Sprintf("已提交本批 %d 章（累计 %d 章），正在轮询 831 分析状态…", len(batchIDs), job.Submitted)
		s.remoteMu.Unlock()

		pending := make(map[string]bool, len(batchIDs))
		for _, id := range batchIDs {
			pending[id] = true
		}
		observedActive := make(map[string]bool)
		submittedAt := time.Now()
		for len(pending) > 0 {
			if ctx.Err() != nil {
				break
			}
			timer := time.NewTimer(s.genPollInterval())
			select {
			case <-ctx.Done():
				timer.Stop()
				break
			case <-timer.C:
			}
			curRows, rErr := refresh()
			if rErr != nil {
				s.remoteMu.Lock()
				job.State = "failed"
				job.Message = rErr.Error()
				s.remoteMu.Unlock()
				return
			}
			for id := range pending {
				for _, cr := range curRows {
					if cr.ID != id {
						continue
					}
					if cr.State == "running" || cr.State == "queued" {
						observedActive[id] = true
					}
					if cr.State == "success" {
						delete(pending, id)
						s.remoteMu.Lock()
						job.Completed++
						s.remoteMu.Unlock()
					} else if cr.State == "failed" && (observedActive[id] || time.Since(submittedAt) > 10*time.Second) {
						delete(pending, id)
						s.remoteMu.Lock()
						job.Failures = append(job.Failures, cr.Title)
						s.remoteMu.Unlock()
					}
				}
			}
		}
	}

	s.remoteMu.Lock()
	if ctx.Err() != nil {
		job.State = "cancelled"
		job.Message = fmt.Sprintf("已停止：提交 %d 章，完成 %d 章", job.Submitted, job.Completed)
	} else {
		job.State = "completed"
		job.Message = fmt.Sprintf("批量提取人设完成：提交 %d 章，成功 %d 章，失败 %d 章", job.Submitted, job.Completed, len(job.Failures))
	}
	job.UpdatedAt = time.Now()
	s.remoteMu.Unlock()
}

func (s *Service) GetRemoteMaterialJob(userID, jobID string) (*RemoteMaterialJob, error) {
	s.remoteMu.RLock()
	defer s.remoteMu.RUnlock()
	j, ok := s.materialJobs[strings.TrimSpace(jobID)]
	if !ok || j == nil {
		return nil, ErrNotFound
	}
	if s.mode == "server" && j.OwnerUserID != normalizeVaultUser(userID) {
		return nil, ErrForbidden
	}
	return clone831(j), nil
}

func (s *Service) StopRemoteMaterialJob(userID, jobID string) (*RemoteMaterialJob, error) {
	s.remoteMu.Lock()
	j, ok := s.materialJobs[strings.TrimSpace(jobID)]
	if !ok || j == nil {
		s.remoteMu.Unlock()
		return nil, ErrNotFound
	}
	if s.mode == "server" && j.OwnerUserID != normalizeVaultUser(userID) {
		s.remoteMu.Unlock()
		return nil, ErrForbidden
	}
	cancel := j.cancel
	s.remoteMu.Unlock()
	if cancel != nil {
		cancel()
	}
	return s.GetRemoteMaterialJob(userID, jobID)
}

// --- 5. Real Script Parse & Upload to w2.831xz.com (Blank Audit + Continue Mode + 10-Chap Read-Back Verify + Update Fallback) ---

type ParseRemoteScriptReq struct {
	FileName         string `json:"fileName,omitempty"`
	FileBase64       string `json:"fileBase64,omitempty"`
	RawText          string `json:"rawText,omitempty"`
	PreserveChapters bool   `json:"preserveChapters"`
	MaximumCount     int    `json:"maximumCount,omitempty"`
}

func (s *Service) ParseRemoteScript(req ParseRemoteScriptReq) (*ParsedUploadScript, string, error) {
	text := req.RawText
	if strings.TrimSpace(req.FileBase64) != "" {
		rawBytes, err := decodeAssetBase64(req.FileBase64)
		if err != nil {
			return nil, "", fmt.Errorf("%w: 文件 Base64 解码失败: %v", ErrInvalidInput, err)
		}
		decoded, err := DecodeScriptFileBytes(req.FileName, rawBytes)
		if err != nil {
			return nil, "", err
		}
		text = decoded
	}
	parsed, err := Parse831ScriptForUpload(text, ScriptParseOptions{
		PreserveChapters: req.PreserveChapters,
		MaximumCount:     req.MaximumCount,
	})
	if err != nil {
		return nil, text, err
	}
	return parsed, text, nil
}

type UploadRemoteScriptReq struct {
	CreationID       string                `json:"creationId"`
	FileName         string                `json:"fileName,omitempty"`
	FileBase64       string                `json:"fileBase64,omitempty"`
	RawText          string                `json:"rawText,omitempty"`
	Chapters         []ParsedUploadChapter `json:"chapters,omitempty"`
	PreserveChapters bool                  `json:"preserveChapters"`
	ContinueMode     bool                  `json:"continueMode"`
}

type UploadRemoteScriptChapterOutcome struct {
	Title     string `json:"title"`
	ChapterID string `json:"chapterId,omitempty"`
	WordCount int    `json:"wordCount"`
	State     string `json:"state"` // uploaded | updated_fallback | skipped | failed
	Verified  bool   `json:"verified"`
	Message   string `json:"message,omitempty"`
}

type UploadRemoteScriptResult struct {
	CreationID     string                             `json:"creationId"`
	ContinueMode   bool                               `json:"continueMode"`
	LatestExisting string                             `json:"latestExisting,omitempty"`
	SkippedCount   int                                `json:"skippedCount"`
	UploadedCount  int                                `json:"uploadedCount"`
	VerifiedCount  int                                `json:"verifiedCount"`
	FallbackCount  int                                `json:"fallbackCount"`
	Outcomes       []UploadRemoteScriptChapterOutcome `json:"outcomes"`
	Message        string                             `json:"message"`
}

func normalizeBlankAuditName(name string) string {
	return strings.ReplaceAll(strings.TrimSpace(name), " ", "")
}

func (s *Service) UploadScriptToRemote831(ctx context.Context, userID string, req UploadRemoteScriptReq) (*UploadRemoteScriptResult, error) {
	cli, cred, _, err := s.remoteClientForUser(userID)
	if err != nil {
		return nil, err
	}
	cid := strings.TrimSpace(req.CreationID)
	if cid == "" {
		return nil, fmt.Errorf("%w: 请先选择要上传的目标 831 作品", ErrInvalidInput)
	}

	chapters := req.Chapters
	if len(chapters) == 0 {
		parsed, _, pErr := s.ParseRemoteScript(ParseRemoteScriptReq{
			FileName:         req.FileName,
			FileBase64:       req.FileBase64,
			RawText:          req.RawText,
			PreserveChapters: req.PreserveChapters,
		})
		if pErr != nil {
			return nil, pErr
		}
		chapters = parsed.Chapters
	}
	if len(chapters) == 0 {
		return nil, fmt.Errorf("%w: 没有可上传的章节", ErrInvalidInput)
	}

	existing, err := cli.FetchChapters(ctx, cid, cred)
	if err != nil {
		return nil, err
	}

	res := &UploadRemoteScriptResult{
		CreationID:   cid,
		ContinueMode: req.ContinueMode,
		Outcomes:     make([]UploadRemoteScriptChapterOutcome, 0, len(chapters)),
	}

	var toUpload []ParsedUploadChapter
	if !req.ContinueMode {
		// STRICT blank-first-chapter audit matching script-upload.js:337!
		validOnlyFirst := len(existing) == 1 && normalizeBlankAuditName(existing[0].Name) == "第1章"
		if !validOnlyFirst {
			var names []string
			for i, ex := range existing {
				if i >= 8 {
					break
				}
				names = append(names, defaultNonEmpty(ex.Name, "未命名章节"))
			}
			return nil, fmt.Errorf("%w: 已阻止添加：目标作品必须恰好仅有“第1章”。当前共 %d 章（%s），请清空或切换为「继续添加模式」",
				ErrInvalidInput, len(existing), defaultNonEmpty(strings.Join(names, "、"), "无章节"))
		}
		toUpload = chapters
	} else {
		plan := PlanScriptContinuation(chapters, existing)
		res.LatestExisting = plan.LatestTitle
		res.SkippedCount = len(plan.Skipped)
		for _, sk := range plan.Skipped {
			res.Outcomes = append(res.Outcomes, UploadRemoteScriptChapterOutcome{
				Title:     sk.Title,
				WordCount: sk.WordCount,
				State:     "skipped",
				Verified:  true,
				Message:   "已跳过：不晚于网页已有最大场次 " + plan.LatestTitle,
			})
		}
		toUpload = plan.Pending
		if len(toUpload) == 0 {
			res.Message = fmt.Sprintf("无需上传：网页已有最大场次 %s，本地 %d 章均已跳过", plan.LatestTitle, res.SkippedCount)
			return res, nil
		}
	}

	type submittedItem struct {
		outcomeIdx int
		chapterID  string
		chapter    ParsedUploadChapter
	}
	const verifyBatchSize = 10
	var pendingVerify []submittedItem

	verifyBatch := func(batch []submittedItem) error {
		if len(batch) == 0 {
			return nil
		}
		allList, gErr := cli.FetchChapters(ctx, cid, cred)
		if gErr != nil {
			return fmt.Errorf("批量回读章节列表失败: %w", gErr)
		}
		byID := make(map[string]RemoteChapter, len(allList))
		byName := make(map[string]RemoteChapter, len(allList))
		for _, r := range allList {
			byID[r.ID] = r
			byName[strings.TrimSpace(r.Name)] = r
		}

		for _, item := range batch {
			row, found := byID[item.chapterID]
			if !found {
				row, found = byName[strings.TrimSpace(item.chapter.Title)]
			}
			if !found {
				return fmt.Errorf("%w: 回读校验失败：章节【%s】未出现在 831 章节列表中", ErrUpstreamError, item.chapter.Title)
			}
			chapID := row.ID
			detail, dErr := cli.FetchChapterDetail(ctx, chapID, cred)
			if dErr != nil {
				return fmt.Errorf("回读章节【%s】详情失败: %w", item.chapter.Title, dErr)
			}
			wantTitle := strings.TrimSpace(item.chapter.Title)
			wantContent := sanitizeManuscriptText(item.chapter.Content)
			gotTitle := strings.TrimSpace(detail.Name)
			gotContent := sanitizeManuscriptText(detail.Content)

			usedFallback := false
			if gotTitle != wantTitle || gotContent != wantContent {
				// Automatic POST /api/chapter/update fallback!
				if uErr := cli.UpdateScriptChapter(ctx, chapID, cid, wantTitle, wantContent, cred); uErr != nil {
					return fmt.Errorf("章节【%s】回读不一致且 /chapter/update 修正失败: %w", wantTitle, uErr)
				}
				detail2, dErr2 := cli.FetchChapterDetail(ctx, chapID, cred)
				if dErr2 != nil || strings.TrimSpace(detail2.Name) != wantTitle || sanitizeManuscriptText(detail2.Content) != wantContent {
					return fmt.Errorf("%w: 章节【%s】经 /chapter/update 修正后回读仍不一致，已安全停止", ErrUpstreamError, wantTitle)
				}
				usedFallback = true
			}

			res.Outcomes[item.outcomeIdx].ChapterID = chapID
			res.Outcomes[item.outcomeIdx].Verified = true
			if usedFallback {
				res.Outcomes[item.outcomeIdx].State = "updated_fallback"
				res.Outcomes[item.outcomeIdx].Message = "经 /chapter/update 兜底修正并回读校验通过"
				res.FallbackCount++
			} else {
				res.Outcomes[item.outcomeIdx].Message = "上传并回读校验通过"
			}
			res.VerifiedCount++
		}
		return nil
	}

	for i, ch := range toUpload {
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		wc := Count831PageWords(ch.Content)
		if strings.TrimSpace(ch.Title) == "" || reDefaultNumericChapterName.MatchString(strings.TrimSpace(ch.Title)) || wc <= 0 || (!req.PreserveChapters && wc > 1500) {
			return res, fmt.Errorf("%w: 章节【%s】校验未通过（%d 字）", ErrInvalidInput, ch.Title, wc)
		}
		createdID, addErr := cli.AddScriptChapterFast(ctx, cid, ch.Title, ch.Content, cred)
		if addErr != nil {
			res.Outcomes = append(res.Outcomes, UploadRemoteScriptChapterOutcome{
				Title:     ch.Title,
				WordCount: wc,
				State:     "failed",
				Message:   addErr.Error(),
			})
			return res, fmt.Errorf("上传章节【%s】失败: %w", ch.Title, addErr)
		}
		outIdx := len(res.Outcomes)
		res.Outcomes = append(res.Outcomes, UploadRemoteScriptChapterOutcome{
			Title:     ch.Title,
			ChapterID: createdID,
			WordCount: wc,
			State:     "uploaded",
		})
		res.UploadedCount++
		pendingVerify = append(pendingVerify, submittedItem{outcomeIdx: outIdx, chapterID: createdID, chapter: ch})

		if len(pendingVerify) >= verifyBatchSize || i == len(toUpload)-1 {
			if vErr := verifyBatch(pendingVerify); vErr != nil {
				return res, vErr
			}
			pendingVerify = nil
		}
	}

	res.Message = fmt.Sprintf("上传并回读校验完成：跳过 %d 章，新上传 %d 章，回读核验通过 %d 章（update 兜底修正 %d 章）",
		res.SkippedCount, res.UploadedCount, res.VerifiedCount, res.FallbackCount)
	return res, nil
}

// --- 6. Real One-Click Script Download & Native Word .docx Export ---

type RemoteScriptExportReq struct {
	CreationID   string `json:"creationId"`
	WorkTitle    string `json:"workTitle,omitempty"`
	StartChapter string `json:"startChapter,omitempty"`
	EndChapter   string `json:"endChapter,omitempty"`
	Format       string `json:"format,omitempty"` // docx (default) | txt | md | json
}

// ExportRemoteScript fetches chapters concurrently (5 workers, 8s timeout, 3 retries, 50-word tolerance check)
// and builds a real Microsoft Word .docx (default) or .txt / .md / .json archive.
func (s *Service) ExportRemoteScript(ctx context.Context, userID string, req RemoteScriptExportReq) ([]byte, string, string, error) {
	cli, cred, _, err := s.remoteClientForUser(userID)
	if err != nil {
		return nil, "", "", err
	}
	chapters, err := cli.FetchChapters(ctx, req.CreationID, cred)
	if err != nil {
		return nil, "", "", err
	}
	chapters = NaturalSortChapters(chapters)
	selected := filterRemoteChapters(chapters, req.StartChapter, req.EndChapter, nil)
	if len(selected) == 0 {
		return nil, "", "", fmt.Errorf("%w: 所选作品或章节范围没有任何章节", ErrInvalidInput)
	}

	detailed := make([]RemoteChapter, len(selected))
	jobs := make(chan int, len(selected))
	for i := range selected {
		jobs <- i
	}
	close(jobs)

	workers := 5
	if len(selected) < workers {
		workers = len(selected)
	}
	var wg sync.WaitGroup
	var firstErr error
	var errOnce sync.Once

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				if ctx.Err() != nil {
					return
				}
				base := selected[idx]
				var best *RemoteChapter
				var lastErr error
				// Up to 3 retries including 50-word tolerance verification against list wordCount!
				for attempt := 1; attempt <= 3; attempt++ {
					det, dErr := cli.FetchChapterDetail(ctx, base.ID, cred)
					if dErr != nil {
						lastErr = dErr
						if errors.Is(dErr, ErrSessionExpired) {
							break
						}
						continue
					}
					best = det
					if base.WordCount > 0 {
						gotRunes := utf8.RuneCountInString(strings.TrimSpace(det.Content))
						got831 := Count831PageWords(det.Content)
						diffRunes := absInt(gotRunes - base.WordCount)
						diff831 := absInt(got831 - base.WordCount)
						if diffRunes > 50 && diff831 > 50 {
							lastErr = fmt.Errorf("章节【%s】正文拉取不完整（预期约 %d 字，实得 %d 字）", base.Name, base.WordCount, got831)
							if attempt < 3 {
								continue
							}
						} else {
							lastErr = nil
							break
						}
					} else {
						lastErr = nil
						break
					}
				}
				if lastErr != nil {
					errOnce.Do(func() { firstErr = lastErr })
					return
				}
				if best != nil {
					if strings.TrimSpace(best.Name) == "" {
						best.Name = base.Name
					}
					detailed[idx] = *best
				}
			}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return nil, "", "", firstErr
	}

	title := defaultNonEmpty(strings.TrimSpace(req.WorkTitle), "831作品_"+strings.TrimSpace(req.CreationID))
	safeTitle := sanitizeFSName(title)
	fmtLower := strings.ToLower(strings.TrimSpace(req.Format))
	if fmtLower == "" {
		fmtLower = "docx"
	}

	switch fmtLower {
	case "docx":
		docxChaps := make([]DocxChapter, 0, len(detailed))
		for _, ch := range detailed {
			docxChaps = append(docxChaps, DocxChapter{Title: ch.Name, Content: ch.Content})
		}
		raw, err := BuildScriptDocx(title, docxChaps)
		return raw, safeTitle + ".docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document", err

	case "md", "markdown":
		var sb strings.Builder
		sb.WriteString("# " + title + "\n\n")
		for _, ch := range detailed {
			sb.WriteString("## " + ch.Name + "\n\n")
			sb.WriteString(strings.TrimSpace(ch.Content) + "\n\n---\n\n")
		}
		return []byte(sb.String()), safeTitle + ".md", "text/markdown; charset=utf-8", nil

	case "json":
		return mustMarshalJSONIndent(map[string]any{
			"creationId":   req.CreationID,
			"title":        title,
			"exportedAt":   time.Now().Format(time.RFC3339),
			"chapterCount": len(detailed),
			"chapters":     detailed,
		}), safeTitle + ".json", "application/json; charset=utf-8", nil

	default:
		var sb strings.Builder
		sb.WriteString("《" + title + "》 831 剧本导出\r\n")
		sb.WriteString(strings.Repeat("=", 48) + "\r\n\r\n")
		for _, ch := range detailed {
			sb.WriteString("【" + ch.Name + "】\r\n")
			sb.WriteString(strings.ReplaceAll(strings.TrimSpace(ch.Content), "\n", "\r\n") + "\r\n\r\n")
		}
		return []byte(sb.String()), safeTitle + ".txt", "text/plain; charset=utf-8", nil
	}
}

// --- 7. Remote Asset Scan, Match, Append-Safe Upload & Process Summary ---

func (s *Service) ScanRemoteAssets(ctx context.Context, userID, creationID, category string) ([]RemoteAssetCard, error) {
	cli, cred, _, err := s.remoteClientForUser(userID)
	if err != nil {
		return nil, err
	}
	s.vault.SetCurrentCreation(userID, creationID)
	return cli.FetchRemoteAssets(ctx, creationID, category, cred)
}

func (s *Service) MatchRemoteAssets(ctx context.Context, userID, creationID, category string, files []AssetFileInput) ([]AssetMatchRow, []RemoteAssetCard, error) {
	remoteCards, err := s.ScanRemoteAssets(ctx, userID, creationID, category)
	if err != nil {
		return nil, nil, err
	}
	adapted := make([]*AssetCard, 0, len(remoteCards))
	for _, rc := range remoteCards {
		adapted = append(adapted, &AssetCard{
			ID:            rc.ID,
			ProjectID:     rc.CreationID,
			Category:      rc.Category,
			CategoryLabel: rc.CategoryLabel,
			Name:          rc.Name,
			HasImage:      rc.HasImage,
			Busy:          rc.Busy,
			ImageURL:      rc.SelectedImg,
		})
	}
	return MatchAssetPlan(adapted, files, category), remoteCards, nil
}

type RemoteAssetUploadQueueItem struct {
	CardID       string `json:"cardId"`
	GroupID      string `json:"groupId,omitempty"`
	CardName     string `json:"cardName"`
	Category     string `json:"category"`
	FileName     string `json:"fileName"`
	Base64       string `json:"base64"`
	SkipExisting bool   `json:"skipExisting"`
}

func (s *Service) UploadRemoteAssets(ctx context.Context, userID, creationID, category string, queue []RemoteAssetUploadQueueItem) ([]RemoteAssetUploadOutcome, error) {
	cli, cred, _, err := s.remoteClientForUser(userID)
	if err != nil {
		return nil, err
	}
	if len(queue) == 0 {
		return nil, fmt.Errorf("%w: 上传队列不能为空", ErrInvalidInput)
	}
	results := make([]RemoteAssetUploadOutcome, 0, len(queue))
	for _, item := range queue {
		if ctx.Err() != nil {
			break
		}
		imgBytes, decErr := decodeAssetBase64(item.Base64)
		if decErr != nil || len(imgBytes) == 0 {
			results = append(results, RemoteAssetUploadOutcome{
				CardID:   item.CardID,
				CardName: item.CardName,
				FileName: item.FileName,
				State:    "failed",
				Reason:   "图片 Base64 解码失败",
			})
			continue
		}
		cat := defaultNonEmpty(strings.TrimSpace(item.Category), category)
		outcome, upErr := cli.UploadAssetImagePreserveExisting(ctx, RemoteAssetUploadOpts{
			CreationID:   creationID,
			Category:     cat,
			GroupID:      item.GroupID,
			CardID:       item.CardID,
			CardName:     item.CardName,
			FileName:     item.FileName,
			ImgBytes:     imgBytes,
			SkipExisting: item.SkipExisting,
		}, cred)
		if upErr != nil {
			results = append(results, RemoteAssetUploadOutcome{
				CardID:   item.CardID,
				CardName: item.CardName,
				FileName: item.FileName,
				State:    "failed",
				Reason:   upErr.Error(),
			})
			continue
		}
		results = append(results, *outcome)
	}
	return results, nil
}

func (s *Service) GetRemoteAssetProcessSummary(ctx context.Context, userID, creationID, style, scriptRef string, withPrompt bool) (*AssetProcessSummary, error) {
	cli, cred, _, err := s.remoteClientForUser(userID)
	if err != nil {
		return nil, err
	}
	return cli.FetchAssetProcessSummary(ctx, creationID, style, scriptRef, withPrompt, cred)
}

// --- Shared helpers ---

func filterRemoteChapters(chapters []RemoteChapter, startChap, endChap string, chapterIDs []string) []RemoteChapter {
	return filterRemoteChaptersEx(chapters, startChap, endChap, chapterIDs, nil)
}

func filterRemoteChaptersEx(chapters []RemoteChapter, startChap, endChap string, chapterIDs, selectedChapters []string) []RemoteChapter {
	if len(chapterIDs) > 0 || len(selectedChapters) > 0 {
		allowID := make(map[string]bool, len(chapterIDs)+len(selectedChapters))
		allowName := make(map[string]bool, len(selectedChapters))
		allowNorm := make(map[string]bool, len(selectedChapters))
		for _, id := range chapterIDs {
			if t := strings.TrimSpace(id); t != "" {
				allowID[t] = true
			}
		}
		for _, sel := range selectedChapters {
			t := strings.TrimSpace(sel)
			if t == "" {
				continue
			}
			allowID[t] = true
			allowName[t] = true
			allowNorm[normalizeChapToken(t)] = true
		}
		var out []RemoteChapter
		for _, c := range chapters {
			if allowID[c.ID] || allowName[strings.TrimSpace(c.Name)] || allowNorm[normalizeChapToken(c.Name)] {
				out = append(out, c)
			}
		}
		return out
	}
	if strings.TrimSpace(startChap) == "" && strings.TrimSpace(endChap) == "" {
		return chapters
	}
	adapted := make([]*ScriptChapter, len(chapters))
	for i, c := range chapters {
		adapted[i] = &ScriptChapter{ID: c.ID, Code: c.Name, Name: c.Name}
	}
	matched, err := ResolveChapterRange(adapted, startChap, endChap)
	if err != nil || len(matched) == 0 {
		return nil
	}
	allow := make(map[string]bool, len(matched))
	for _, m := range matched {
		allow[m.ID] = true
	}
	var out []RemoteChapter
	for _, c := range chapters {
		if allow[c.ID] {
			out = append(out, c)
		}
	}
	return out
}

func absInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func mustMarshalJSONIndent(v any) []byte {
	b, _ := json.MarshalIndent(v, "", "  ")
	return b
}
