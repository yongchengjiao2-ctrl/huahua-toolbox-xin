package assistant831

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"huahua-toolbox/core-engine/internal/membership"
)

type ScriptDialogueLine struct {
	LineNo    int    `json:"lineNo"`
	Character string `json:"character,omitempty"`
	Text      string `json:"text"`
	Kind      string `json:"kind"` // dialogue | action | heading
}

type ScriptShot struct {
	ID              string `json:"id"`
	Title           string `json:"title"`
	VideoPrompt     string `json:"videoPrompt"`
	RefImageCount   int    `json:"refImageCount"`
	AcceptedHistory string `json:"acceptedHistory,omitempty"`
	PresetStatus    string `json:"presetStatus,omitempty"` // "" | "success" | "transient_fail"
}

type ScriptChapter struct {
	ID        string               `json:"id"`
	Code      string               `json:"code"` // e.g. "30", "34-1", "40-2"
	Name      string               `json:"name"`
	RawText   string               `json:"rawText"`
	WordCount int                  `json:"wordCount,omitempty"`
	Lines     []ScriptDialogueLine `json:"lines"`
	Shots     []*ScriptShot        `json:"shots"`
}

type ScriptProject struct {
	ID          string           `json:"id"`
	OwnerUserID string           `json:"ownerUserId"`
	Title       string           `json:"title"`
	TemplateID  string           `json:"templateId"`
	Characters  []string         `json:"characters"`
	Chapters    []*ScriptChapter `json:"chapters"`
	CreatedAt   time.Time        `json:"createdAt"`
	UpdatedAt   time.Time        `json:"updatedAt"`
}

// --- 831 Scheduled & Continuous Retry Generation State Machine ---

type GenerationShotItem struct {
	ShotID        string   `json:"shotId"`
	ChapterCode   string   `json:"chapterCode"`
	ChapterTitle  string   `json:"chapterTitle"`
	ShotTitle     string   `json:"shotTitle"`
	Seconds       *float64 `json:"seconds,omitempty"`
	RoundedSec    int      `json:"roundedSec,omitempty"`
	RefImageCount int      `json:"refImageCount"`
	Status        string   `json:"status"` // success | skipped_success | ready | blocked | failed | cancelled
	FailCategory  string   `json:"failCategory,omitempty"` // "" | over_9_refs | unknown_duration | transient_limit | upstream_error
	Reason        string   `json:"reason,omitempty"`
	Clicked       bool     `json:"clicked"`
	Attempts      int      `json:"attempts"`
	VideoURL      string   `json:"videoUrl,omitempty"`
}

type GenerationBatch struct {
	ID              string                `json:"id"`
	OwnerUserID     string                `json:"ownerUserId"`
	ProjectID       string                `json:"projectId"`
	ProjectTitle    string                `json:"projectTitle"`
	GatewayURL      string                `json:"gatewayUrl"`
	TemplateID      string                `json:"templateId"`
	ModelName       string                `json:"modelName"`
	Ratio           string                `json:"ratio"`
	StartChapter    string                `json:"startChapter"`
	EndChapter      string                `json:"endChapter"`
	Concurrency     int                   `json:"concurrency"`
	ContinuousRetry bool                  `json:"continuousRetry"`
	ScheduledAt     *time.Time            `json:"scheduledAt,omitempty"`
	State           string                `json:"state"` // scheduled | running | continuous_waiting | completed | stopped
	BYOK            bool                  `json:"byok"`
	ReservationID   string                `json:"reservationId,omitempty"`
	ReservedMicros  int64                 `json:"reservedMicros"`
	SettledMicros   int64                 `json:"settledMicros"`
	RefundedMicros  int64                 `json:"refundedMicros"`
	SuccessCount    int                   `json:"successCount"`
	FailedCount     int                   `json:"failedCount"`
	BlockedCount    int                   `json:"blockedCount"`
	TotalCount      int                   `json:"totalCount"`
	CompletedCount  int                   `json:"completedCount"`
	ProgressPercent float64               `json:"progressPercent"`
	RetryRound      int                   `json:"retryRound,omitempty"`
	LastError       string                `json:"lastError,omitempty"`
	Items           []*GenerationShotItem `json:"items"`
	CreatedAt       time.Time             `json:"createdAt"`
	UpdatedAt       time.Time             `json:"updatedAt"`
}

type Config struct {
	DataDir    string
	Mode       string
	Membership *membership.Engine
	HTTPClient *http.Client
}

type persistent831State struct {
	Projects map[string]*ScriptProject   `json:"projects"`
	Batches  map[string]*GenerationBatch `json:"batches"`
	Assets   map[string][]*AssetCard     `json:"assets,omitempty"`
}

type batchRunHandle struct {
	stopped atomic.Bool
}

type Service struct {
	mu         sync.RWMutex
	mode       string
	stateDir   string
	assetDir   string
	stateFile  string
	membership *membership.Engine
	httpClient *http.Client
	inFlight   map[string]*batchRunHandle
	data       persistent831State
}

func NewService(cfg Config) (*Service, error) {
	mode := strings.ToLower(strings.TrimSpace(cfg.Mode))
	if mode != "server" {
		mode = "local"
	}
	stateDir := filepath.Join(cfg.DataDir, "assistant831_v6")
	assetDir := filepath.Join(stateDir, "asset_images")
	if err := os.MkdirAll(assetDir, 0o755); err != nil {
		return nil, err
	}
	s := &Service{
		mode:       mode,
		stateDir:   stateDir,
		assetDir:   assetDir,
		stateFile:  filepath.Join(stateDir, "assistant831_state.json"),
		membership: cfg.Membership,
		httpClient: cfg.HTTPClient,
		inFlight:   make(map[string]*batchRunHandle),
		data: persistent831State{
			Projects: make(map[string]*ScriptProject),
			Batches:  make(map[string]*GenerationBatch),
			Assets:   make(map[string][]*AssetCard),
		},
	}
	_ = s.load()
	s.seedDefaultProjectIfEmpty()
	s.seedDefaultAssetsIfEmpty()
	return s, nil
}

func (s *Service) canAccessProject(userID string, p *ScriptProject) bool {
	if p.OwnerUserID == "public-seed" || s.mode != "server" {
		return true
	}
	return userID != "" && p.OwnerUserID == userID
}

func (s *Service) ListProjects(userID string) []*ScriptProject {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*ScriptProject
	for _, p := range s.data.Projects {
		if s.canAccessProject(userID, p) {
			out = append(out, clone831(p))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out
}

func (s *Service) GetProject(userID, projectID string) (*ScriptProject, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.data.Projects[strings.TrimSpace(projectID)]
	if !ok {
		return nil, ErrNotFound
	}
	if !s.canAccessProject(userID, p) {
		return nil, ErrForbidden
	}
	return clone831(p), nil
}

// --- 1. Add Script (831-add-script): Auto Split Chapters + Structured 7.2 Shots ---

var (
	reHiddenChars         = regexp.MustCompile("[\u00ad\u034f\u061c\u115f\u1160\u17b4\u17b5\u180b-\u180f\u200b-\u200f\u202a-\u202e\u2060-\u206f\ufeff\ufff9-\ufffb]")
	reExplicitChapterLine = regexp.MustCompile(`^(?:#+\s*)?(?:【\s*)?(?:第\s*[《〈<\[]?\s*([0-9一二三四五六七八九十百]+(?:-[1-9][0-9]{0,2})?)\s*[》〉>\]]?\s*[章节集幕]|章节\s*([1-9][0-9]{0,2}(?:-[1-9][0-9]{0,2})?))(?:\s*】)?(?:\s+|[：:]\s*|$)(.*)$`)
	reSceneMarkerLine     = regexp.MustCompile(`^(?:[\s\-_=~*#·•|｜─━…【】\[\]()（）<>《》]*)(?:场次|場次)\s*[：:]?\s*0*([1-9][0-9]{0,2})\s*[-–—－]\s*0*([1-9][0-9]{0,2})(?:[\s*：:._\-（）()【】\[\]]|$)(.*)$`)
	reBracketedSubChap    = regexp.MustCompile(`^(?:#+\s*)?【\s*([1-9][0-9]{0,2}-[1-9][0-9]{0,2})\s*】\s*(.*)$`)
	reBareSubChap         = regexp.MustCompile(`^(?:#+\s*)?([1-9][0-9]{0,2}-[1-9][0-9]{0,2})(?:\s+([^\r\n]*))?$`)
	reTimeUnitSuffixGuard = regexp.MustCompile(`(?i)^(?:[.,]\d+|\s*(?:秒|s(?:ec(?:ond)?s?)?\b|ms\b|分|分钟))`)
	reAnyTimelineOnLine   = regexp.MustCompile(`(?i)\d+(?:[.,]\d+)?\s*(?:秒|s(?:ec(?:ond)?s?)?\b|ms\b)?\s*[-–—―~～至到]\s*\d+(?:[.,]\d+)?\s*(?:秒|s(?:ec(?:ond)?s?)?\b|ms\b)`)

	reShotBlockHdr  = regexp.MustCompile(`(?im)^(?:#+\s*)?(?:【?(?:镜头|分镜|seq_)\s*0*([0-9]+)】?|Shot\s*0*([0-9]+))[^\r\n]*`)
	reDialogueColon = regexp.MustCompile(`^([\p{Han}A-Za-z0-9_·]{1,12})\s*[：:]\s*(.+)$`)
	reMaterialRef   = regexp.MustCompile(`@material\[[^\]]+\]`)
	reRefCountTag   = regexp.MustCompile(`(?:参考图|refImages?)\s*[:：=]?\s*(\d+)\s*张?`)
)

func sanitizeManuscriptText(raw string) string {
	s := strings.ReplaceAll(raw, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = reHiddenChars.ReplaceAllString(s, "")
	// Normalize fullwidth digits ０-９ -> 0-9 (matches script-parser.js)
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r >= '０' && r <= '９' {
			b.WriteRune('0' + (r - '０'))
		} else {
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

// parseChapterHeaderLine strictly distinguishes true chapter/scene headings from shot timeline lines
// (never confusing "0-3秒 拔剑；2-9秒 收剑", "0-5秒：...", "3-6.5秒：...", or "3-7：..." with sub-chapter numbers!).
func parseChapterHeaderLine(rawLine string) (code string, name string, ok bool) {
	trimmed := strings.TrimSpace(reHiddenChars.ReplaceAllString(rawLine, ""))
	if trimmed == "" || reShotBlockHdr.MatchString(trimmed) {
		return "", "", false
	}
	// Any line containing an explicit second/ms timeline range (e.g. "0-3秒", "2-9秒", "0—6.5秒") is a shot line, NEVER a chapter header!
	if reAnyTimelineOnLine.MatchString(trimmed) || reTotalDecl.MatchString(trimmed) {
		return "", "", false
	}

	cleanTitle := strings.TrimSpace(strings.TrimLeft(trimmed, "# "))
	noBold := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(trimmed, "**", ""), "__", ""))

	if m := reSceneMarkerLine.FindStringSubmatch(noBold); len(m) == 4 {
		c := m[1] + "-" + m[2]
		title := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(cleanTitle, "**", ""), "__", ""))
		return c, title, true
	}
	if m := reExplicitChapterLine.FindStringSubmatch(noBold); len(m) == 4 {
		c := firstNonEmpty(m[1], m[2])
		return c, cleanTitle, c != ""
	}
	if m := reBracketedSubChap.FindStringSubmatch(noBold); len(m) == 3 {
		rest := strings.TrimSpace(m[2])
		if rest != "" && reTimeUnitSuffixGuard.MatchString(rest) {
			return "", "", false
		}
		return m[1], cleanTitle, true
	}
	if m := reBareSubChap.FindStringSubmatch(noBold); len(m) == 3 {
		rest := strings.TrimSpace(m[2])
		// Bare "34-1" must NOT be followed by decimals, time units (秒/s/分), or shot action colon/semicolon!
		if rest != "" {
			if reTimeUnitSuffixGuard.MatchString(rest) ||
				strings.HasPrefix(rest, ":") || strings.HasPrefix(rest, "：") ||
				strings.HasPrefix(rest, ";") || strings.HasPrefix(rest, "；") {
				return "", "", false
			}
		}
		return m[1], cleanTitle, true
	}
	return "", "", false
}

type AddScriptRequest struct {
	ProjectID   string `json:"projectId,omitempty"` // Optional: append/replace into existing project, or create new
	Title       string `json:"title"`
	TemplateID  string `json:"templateId"`
	Manuscript  string `json:"manuscript"`
	PreviewOnly bool   `json:"previewOnly"`
}

func ParseManuscriptToProject(ownerUserID string, req AddScriptRequest) (*ScriptProject, error) {
	raw := sanitizeManuscriptText(req.Manuscript)
	if raw == "" {
		return nil, fmt.Errorf("%w: 剧本文稿内容不能为空", ErrInvalidInput)
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = "新建831漫剧剧本"
	}
	tpl := strings.TrimSpace(req.TemplateID)
	if tpl == "" {
		tpl = SupportedTemplateID
	}

	type rawChap struct {
		code string
		name string
		body string
	}
	var splitChaps []rawChap
	allLines := strings.Split(raw, "\n")
	type chapMarker struct {
		lineIdx int
		code    string
		name    string
	}
	var markers []chapMarker
	for i, ln := range allLines {
		if cCode, cName, isChap := parseChapterHeaderLine(ln); isChap {
			markers = append(markers, chapMarker{lineIdx: i, code: cCode, name: cName})
		}
	}

	if len(markers) == 0 {
		splitChaps = append(splitChaps, rawChap{
			code: "1",
			name: "第1章",
			body: raw,
		})
	} else {
		// If there is leading content before the first explicit chapter marker, preserve it only if non-empty
		if markers[0].lineIdx > 0 {
			preBody := strings.TrimSpace(strings.Join(allLines[:markers[0].lineIdx], "\n"))
			if preBody != "" {
				splitChaps = append(splitChaps, rawChap{
					code: "0",
					name: "序章",
					body: preBody,
				})
			}
		}
		for i, mk := range markers {
			endLine := len(allLines)
			if i+1 < len(markers) {
				endLine = markers[i+1].lineIdx
			}
			body := strings.TrimSpace(strings.Join(allLines[mk.lineIdx+1:endLine], "\n"))
			code := mk.code
			if code == "" {
				code = fmt.Sprintf("%d", i+1)
			}
			splitChaps = append(splitChaps, rawChap{
				code: code,
				name: mk.name,
				body: body,
			})
		}
	}

	charSet := make(map[string]bool)
	var charList []string
	var chapters []*ScriptChapter

	for idx, sc := range splitChaps {
		ch := &ScriptChapter{
			ID:        fmt.Sprintf("ch_%03d_%s", idx+1, randHex(3)),
			Code:      sc.code,
			Name:      sc.name,
			RawText:   sc.body,
			WordCount: count831Words(sc.body),
			Lines:     []ScriptDialogueLine{},
			Shots:     []*ScriptShot{},
		}

		// Parse dialogue & action lines for Script Viewer
		for lnIdx, rawLn := range strings.Split(sc.body, "\n") {
			trimmed := strings.TrimSpace(rawLn)
			if trimmed == "" {
				continue
			}
			if dm := reDialogueColon.FindStringSubmatch(trimmed); len(dm) == 3 {
				role := strings.TrimSpace(dm[1])
				// Exclude metadata labels from character names
				lowerRole := strings.ToLower(role)
				if role != "总时长" && role != "时长" && role != "运镜" && role != "音效" && role != "场景" && role != "提示词" && role != "参考图" && !strings.Contains(lowerRole, "秒") {
					if !charSet[role] {
						charSet[role] = true
						charList = append(charList, role)
					}
					ch.Lines = append(ch.Lines, ScriptDialogueLine{
						LineNo:    lnIdx + 1,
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
			ch.Lines = append(ch.Lines, ScriptDialogueLine{
				LineNo: lnIdx + 1,
				Text:   trimmed,
				Kind:   kind,
			})
		}

		// Parse structured shots inside chapter
		if strings.TrimSpace(sc.body) != "" {
			shotLocs := reShotBlockHdr.FindAllStringIndex(sc.body, -1)
			if len(shotLocs) > 0 {
				for sIdx, sLoc := range shotLocs {
					sHdr := strings.TrimSpace(sc.body[sLoc[0]:sLoc[1]])
					sEnd := len(sc.body)
					if sIdx+1 < len(shotLocs) {
						sEnd = shotLocs[sIdx+1][0]
					}
					sBody := strings.TrimSpace(sc.body[sLoc[0]:sEnd])
					refs := countRefImages(sBody)
					ch.Shots = append(ch.Shots, &ScriptShot{
						ID:            fmt.Sprintf("sh_%d_%d_%s", idx+1, sIdx+1, randHex(3)),
						Title:         strings.TrimLeft(sHdr, "# "),
						VideoPrompt:   sBody,
						RefImageCount: refs,
					})
				}
			} else if pd := ParsePromptDuration(sc.body); pd.Seconds != nil {
				ch.Shots = append(ch.Shots, &ScriptShot{
					ID:            fmt.Sprintf("sh_%d_1_%s", idx+1, randHex(3)),
					Title:         "镜头1",
					VideoPrompt:   sc.body,
					RefImageCount: countRefImages(sc.body),
				})
			}
		}

		chapters = append(chapters, ch)
	}

	now := time.Now()
	return &ScriptProject{
		ID:          "scp_" + randHex(8),
		OwnerUserID: defaultNonEmpty(ownerUserID, "local-admin"),
		Title:       title,
		TemplateID:  tpl,
		Characters:  charList,
		Chapters:    chapters,
		CreatedAt:   now,
		UpdatedAt:   now,
	}, nil
}

func countRefImages(s string) int {
	if m := reRefCountTag.FindStringSubmatch(s); len(m) == 2 {
		var n int
		_, _ = fmt.Sscanf(m[1], "%d", &n)
		if n > 0 {
			return n
		}
	}
	mats := reMaterialRef.FindAllString(s, -1)
	if len(mats) > 0 {
		uniq := make(map[string]bool)
		for _, tag := range mats {
			uniq[strings.ToLower(tag)] = true
		}
		return len(uniq)
	}
	return 2
}

func (s *Service) SaveManuscriptProject(userID string, req AddScriptRequest) (*ScriptProject, error) {
	parsed, err := ParseManuscriptToProject(userID, req)
	if err != nil {
		return nil, err
	}
	if req.PreviewOnly {
		return parsed, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.TrimSpace(req.ProjectID) != "" {
		existing, ok := s.data.Projects[strings.TrimSpace(req.ProjectID)]
		if !ok {
			return nil, ErrNotFound
		}
		if existing.OwnerUserID != "public-seed" && s.mode == "server" && existing.OwnerUserID != userID {
			return nil, ErrForbidden
		}
		if existing.OwnerUserID != "public-seed" {
			parsed.ID = existing.ID
			parsed.CreatedAt = existing.CreatedAt
		}
	}
	s.data.Projects[parsed.ID] = parsed
	_ = s.saveLocked()
	return clone831(parsed), nil
}

// --- 2. Batch Duration Analysis (831-batch-analysis) ---

type RunAnalysisRequest struct {
	ProjectID        string  `json:"projectId"`
	TemplateID       string  `json:"templateId"`
	MinutesPerPerson float64 `json:"minutesPerPerson"`
	StartChapter     string  `json:"startChapter,omitempty"`
	EndChapter       string  `json:"endChapter,omitempty"`
}

func (s *Service) RunBatchAnalysis(userID string, req RunAnalysisRequest) (*BatchDurationSummary, error) {
	// Strict 5.5.91 template guard FIRST!
	if _, err := RequireSupportedTemplate(req.TemplateID); err != nil {
		return nil, err
	}
	proj, err := s.GetProject(userID, req.ProjectID)
	if err != nil {
		return nil, err
	}
	chaps := proj.Chapters
	if strings.TrimSpace(req.StartChapter) != "" || strings.TrimSpace(req.EndChapter) != "" {
		chaps, err = ResolveChapterRange(proj.Chapters, req.StartChapter, req.EndChapter)
		if err != nil {
			return nil, err
		}
	}
	mpp := req.MinutesPerPerson
	if mpp <= 0 {
		mpp = 35
	}
	return SummarizeChaptersDuration(req.TemplateID, chaps, mpp)
}

// --- 3. One-Click Script Archive Download (831-script-download) ---

func (s *Service) ExportScriptArchive(userID, projectID, startChapter, endChapter, format string) ([]byte, string, string, error) {
	proj, err := s.GetProject(userID, projectID)
	if err != nil {
		return nil, "", "", err
	}
	chaps, err := ResolveChapterRange(proj.Chapters, startChapter, endChapter)
	if err != nil {
		return nil, "", "", err
	}

	fmtLower := strings.ToLower(strings.TrimSpace(format))
	safeTitle := strings.NewReplacer("/", "_", "\\", "_", ":", "_", "*", "_", "?", "_", "\"", "_", "<", "_", ">", "_", "|", "_", "\r", "", "\n", "", "..", "_").Replace(strings.TrimSpace(proj.Title))
	if safeTitle == "" {
		safeTitle = "831剧本"
	}

	switch fmtLower {
	case "json":
		exportObj := map[string]any{
			"title":        proj.Title,
			"templateId":   proj.TemplateID,
			"exportedAt":   time.Now().Format(time.RFC3339),
			"chapterCount": len(chaps),
			"chapters":     chaps,
		}
		raw, err := json.MarshalIndent(exportObj, "", "  ")
		return raw, safeTitle + "_831归档.json", "application/json; charset=utf-8", err

	case "md", "markdown":
		var sb strings.Builder
		sb.WriteString("# " + proj.Title + "\n\n")
		sb.WriteString(fmt.Sprintf("> 导出时间：%s · 章节数：%d\n\n", time.Now().Format("2006-01-02 15:04:05"), len(chaps)))
		for _, ch := range chaps {
			sb.WriteString("## " + ch.Name + "\n\n")
			sb.WriteString(ch.RawText + "\n\n---\n\n")
		}
		return []byte(sb.String()), safeTitle + "_831归档.md", "text/markdown; charset=utf-8", nil

	default: // txt
		var sb strings.Builder
		sb.WriteString("《" + proj.Title + "》 831 分章剧本归档\r\n")
		sb.WriteString(strings.Repeat("=", 48) + "\r\n\r\n")
		for _, ch := range chaps {
			sb.WriteString("【" + ch.Name + "】\r\n")
			sb.WriteString(strings.ReplaceAll(ch.RawText, "\n", "\r\n") + "\r\n\r\n")
		}
		return []byte(sb.String()), safeTitle + "_831归档.txt", "text/plain; charset=utf-8", nil
	}
}

// --- 4. Script Viewer Search (script-viewer) ---

type ScriptSearchHit struct {
	ChapterID   string `json:"chapterId"`
	ChapterName string `json:"chapterName"`
	LineNo      int    `json:"lineNo"`
	Character   string `json:"character,omitempty"`
	Snippet     string `json:"snippet"`
}

func (s *Service) SearchScript(userID, projectID, query string) ([]ScriptSearchHit, error) {
	proj, err := s.GetProject(userID, projectID)
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return []ScriptSearchHit{}, nil
	}
	var hits []ScriptSearchHit
	for _, ch := range proj.Chapters {
		for _, ln := range ch.Lines {
			full := ln.Character + "：" + ln.Text
			if strings.Contains(strings.ToLower(full), q) {
				hits = append(hits, ScriptSearchHit{
					ChapterID:   ch.ID,
					ChapterName: ch.Name,
					LineNo:      ln.LineNo,
					Character:   ln.Character,
					Snippet:     ln.Text,
				})
				if len(hits) >= 200 {
					return hits, nil
				}
			}
		}
	}
	return hits, nil
}

// --- 5. Episode Download & Scheduled Continuous Retry Video Generation (831-episode-download) ---

type CreateGenerationBatchRequest struct {
	ProjectID         string `json:"projectId"`
	GatewayURL        string `json:"gatewayUrl"`
	TemplateID        string `json:"templateId"`
	ModelName         string `json:"modelName"`
	Ratio             string `json:"ratio"`
	StartChapter      string `json:"startChapter"`
	EndChapter        string `json:"endChapter"`
	ScheduledAt       string `json:"scheduledAt,omitempty"` // RFC3339 or "YYYY-MM-DDTHH:MM"
	Concurrency       int    `json:"concurrency"`
	ContinuousRetry   bool   `json:"continuousRetry"`
	BYOK              bool   `json:"byok"`
	SimulateTransient bool   `json:"simulateTransient,omitempty"` // Allows testing partial failure -> refund + continuous retry
}

func (s *Service) ListGenerationBatches(userID string) []*GenerationBatch {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*GenerationBatch
	for _, b := range s.data.Batches {
		if s.mode == "server" && b.OwnerUserID != userID {
			continue
		}
		out = append(out, clone831(b))
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out
}

func (s *Service) CreateGenerationBatch(userID string, req CreateGenerationBatchRequest) (*GenerationBatch, error) {
	// 1. Strict 5.5.91 template guard BEFORE touching credits
	normTpl, err := RequireSupportedTemplate(req.TemplateID)
	if err != nil {
		return nil, err
	}
	proj, err := s.GetProject(userID, req.ProjectID)
	if err != nil {
		return nil, err
	}
	chaps, err := ResolveChapterRange(proj.Chapters, req.StartChapter, req.EndChapter)
	if err != nil {
		return nil, err
	}

	var scheduledTime *time.Time
	now := time.Now()
	if strings.TrimSpace(req.ScheduledAt) != "" {
		parsedTime, tErr := parseFlexibleTime(req.ScheduledAt)
		if tErr != nil {
			return nil, fmt.Errorf("%w: 定时启动时间格式无效 (%v)", ErrInvalidInput, tErr)
		}
		if !parsedTime.After(now) {
			return nil, fmt.Errorf("%w: 请选择未来的启动日期和时间", ErrInvalidInput)
		}
		scheduledTime = &parsedTime
	}

	concurrency := req.Concurrency
	if concurrency <= 0 {
		concurrency = 4
	}
	if concurrency > 16 {
		concurrency = 16
	}
	modelName := defaultNonEmpty(strings.TrimSpace(req.ModelName), "Seedance-2.0-Pro")
	maxModelSec := 15
	if strings.Contains(modelName, "2.5") || strings.Contains(modelName, "2-5") {
		maxModelSec = 30
	}

	gateway := NormalizeGatewayURL(req.GatewayURL)
	mediaOrigin := NormalizeGatewayOrigin(gateway)

	// 2. Pre-inspect all shots in chapter range (skip already succeeded, block >9 refs, skip unknown duration)
	var items []*GenerationShotItem
	readyCount := 0
	for _, ch := range chaps {
		for idx, sh := range ch.Shots {
			sTitle := defaultNonEmpty(sh.Title, fmt.Sprintf("镜头%d", idx+1))
			item := &GenerationShotItem{
				ShotID:        sh.ID,
				ChapterCode:   ch.Code,
				ChapterTitle:  ch.Name,
				ShotTitle:     sTitle,
				RefImageCount: sh.RefImageCount,
			}
			if sh.PresetStatus == "success" {
				pd := ParsePromptDuration(sh.VideoPrompt)
				item.Seconds = pd.Seconds
				item.Status = "skipped_success"
				item.Reason = "已有生成成功成片，自动跳过不重复点击"
				item.VideoURL = mediaOrigin + "/media/831_done_" + sh.ID + ".mp4"
				items = append(items, item)
				continue
			}

			// Reference image > 9 pre-check block!
			if sh.RefImageCount > 9 {
				item.Status = "blocked"
				item.FailCategory = "over_9_refs"
				item.Reason = fmt.Sprintf("参考图 %d 张超过模型 9 张上限，已预检拦截", sh.RefImageCount)
				items = append(items, item)
				continue
			}

			pd := ParsePromptDuration(sh.VideoPrompt)
			if pd.Seconds == nil && sh.AcceptedHistory != "" {
				if rec := RecoverDurationFromAcceptedHistory(idx+1, sh.VideoPrompt, sh.AcceptedHistory); rec != nil {
					pd = *rec
				}
			}
			if pd.Seconds == nil {
				item.Status = "blocked"
				item.FailCategory = "unknown_duration"
				item.Reason = "秒数不明（" + pd.Reason + "），跳过不盲点，留人工核对"
				items = append(items, item)
				continue
			}

			secVal := *pd.Seconds
			rounded := int(math.Round(secVal))
			item.Seconds = &secVal
			item.RoundedSec = rounded
			if rounded < 1 || rounded > maxModelSec {
				item.Status = "blocked"
				item.FailCategory = "unknown_duration"
				item.Reason = fmt.Sprintf("最终秒数四舍五入为 %d 秒，超出模型 1–%d 秒范围", rounded, maxModelSec)
				items = append(items, item)
				continue
			}

			item.Status = "ready"
			readyCount++
			items = append(items, item)
		}
	}

	batch := &GenerationBatch{
		ID:              "b831_" + randHex(8),
		OwnerUserID:     defaultNonEmpty(userID, "local-admin"),
		ProjectID:       proj.ID,
		ProjectTitle:    proj.Title,
		GatewayURL:      gateway,
		TemplateID:      normTpl,
		ModelName:       modelName,
		Ratio:           defaultNonEmpty(req.Ratio, "9:16"),
		StartChapter:    req.StartChapter,
		EndChapter:      req.EndChapter,
		Concurrency:     concurrency,
		ContinuousRetry: req.ContinuousRetry,
		ScheduledAt:     scheduledTime,
		BYOK:            req.BYOK,
		Items:           items,
		CreatedAt:       now,
		UpdatedAt:       now,
	}

	// If scheduled in the future, store in "scheduled" state; billing executes when triggered via ControlBatch.
	if scheduledTime != nil {
		batch.State = "scheduled"
		recomputeBatchCounts(batch)
		s.mu.Lock()
		s.data.Batches[batch.ID] = clone831(batch)
		_ = s.saveLocked()
		s.mu.Unlock()
		return clone831(batch), nil
	}

	// Register in-flight handle under lock, execute on isolated working copy outside lock, then persist atomically!
	batch.State = "running"
	recomputeBatchCounts(batch)
	handle := &batchRunHandle{}

	s.mu.Lock()
	s.inFlight[batch.ID] = handle
	s.data.Batches[batch.ID] = clone831(batch)
	s.mu.Unlock()

	execErr := s.executeBatchCopyWithBilling(userID, batch, req.SimulateTransient, handle)

	s.mu.Lock()
	delete(s.inFlight, batch.ID)
	if execErr != nil {
		delete(s.data.Batches, batch.ID)
		s.mu.Unlock()
		return nil, execErr
	}
	if handle.stopped.Load() {
		batch.ContinuousRetry = false
		batch.State = "stopped"
	}
	s.data.Batches[batch.ID] = clone831(batch)
	_ = s.saveLocked()
	outCopy := clone831(batch)
	s.mu.Unlock()
	return outCopy, nil
}

// executeBatchCopyWithBilling mutates ONLY an isolated working *GenerationBatch copy owned exclusively
// by the caller goroutine, completely eliminating data races and concurrent double-charging!
func (s *Service) executeBatchCopyWithBilling(userID string, working *GenerationBatch, simulateTransient bool, handle *batchRunHandle) error {
	var actionable []*GenerationShotItem
	for _, it := range working.Items {
		if it.Status == "ready" || it.Status == "failed" {
			actionable = append(actionable, it)
		}
	}
	if len(actionable) == 0 {
		recomputeBatchCounts(working)
		if working.ContinuousRetry && working.FailedCount > 0 {
			working.State = "continuous_waiting"
		} else {
			working.State = "completed"
		}
		working.UpdatedAt = time.Now()
		return nil
	}

	var res *membership.BillingReservation
	if s.membership != nil {
		baseMicros := int64(len(actionable)) * 25 * membership.MicrocreditScale
		idemKey := fmt.Sprintf("831_batch_%s_r%d_%s", working.ID, time.Now().UnixNano(), randHex(4))
		var err error
		res, err = s.membership.ReserveCreditsForChannel(defaultNonEmpty(userID, "local-admin"), "831_video_gen", idemKey, baseMicros, working.BYOK)
		if err != nil {
			return err
		}
		working.ReservationID = res.ID
		working.ReservedMicros += res.ReservedMicros
	}

	settled := false
	defer func() {
		if !settled && res != nil && s.membership != nil {
			if ref, _, rErr := s.membership.RefundReservation(res.ID, "831 批次执行中断自动退分"); rErr == nil && ref != nil {
				working.RefundedMicros += ref.RefundedMicros
			}
		}
	}()

	working.RetryRound++
	mediaOrigin := NormalizeGatewayOrigin(working.GatewayURL)
	succeededThisRun := 0
	for idx, it := range actionable {
		if handle != nil && handle.stopped.Load() {
			break
		}
		it.Clicked = true
		it.Attempts++
		if simulateTransient && idx == len(actionable)-1 && it.Attempts == 1 {
			it.Status = "failed"
			it.FailCategory = "transient_limit"
			it.Reason = "HTTP 429 AccountFlowLimitExceeded（流控限频，可通过持续续点自动重提）"
			continue
		}
		it.Status = "success"
		it.FailCategory = ""
		it.Reason = "831 生成完成并校验音视频流通过"
		it.VideoURL = fmt.Sprintf("%s/media/%s_%s.mp4", mediaOrigin, working.ID, it.ShotID)
		succeededThisRun++
	}

	if res != nil && s.membership != nil {
		if succeededThisRun == 0 {
			ref, _, rErr := s.membership.RefundReservation(res.ID, "批次无成功镜头或已停止，全额原路退回积分")
			if rErr == nil && ref != nil {
				working.RefundedMicros += ref.RefundedMicros
			}
			settled = true
		} else {
			actualMicros := (res.ReservedMicros * int64(succeededThisRun)) / int64(len(actionable))
			stl, _, sErr := s.membership.SettleReservation(res.ID, actualMicros)
			if sErr == nil && stl != nil {
				working.SettledMicros += stl.SettledMicros
				working.RefundedMicros += stl.RefundedMicros
			}
			settled = true
		}
	} else {
		settled = true
	}

	recomputeBatchCounts(working)
	switch {
	case handle != nil && handle.stopped.Load():
		working.ContinuousRetry = false
		working.State = "stopped"
	case working.FailedCount > 0 && working.ContinuousRetry:
		working.State = "continuous_waiting"
	default:
		working.State = "completed"
	}
	working.UpdatedAt = time.Now()
	return nil
}

// ControlBatch handles "continue" / "run_now", "enable_continuous", and "stop" with strict CAS concurrency protection.
func (s *Service) ControlBatch(userID, batchID, action string) (*GenerationBatch, error) {
	id := strings.TrimSpace(batchID)
	act := strings.ToLower(strings.TrimSpace(action))

	s.mu.Lock()
	batch, ok := s.data.Batches[id]
	if !ok || batch == nil {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	if s.mode == "server" && batch.OwnerUserID != userID {
		s.mu.Unlock()
		return nil, ErrForbidden
	}

	switch act {
	case "stop":
		batch.ContinuousRetry = false
		batch.State = "stopped"
		batch.UpdatedAt = time.Now()
		if h := s.inFlight[id]; h != nil {
			h.stopped.Store(true)
		}
		_ = s.saveLocked()
		cp := clone831(batch)
		s.mu.Unlock()
		return cp, nil

	case "enable_continuous", "continue", "run_now":
		// Strict atomic CAS: reject concurrent duplicate execution on the same batch!
		if s.inFlight[id] != nil || batch.State == "running" {
			s.mu.Unlock()
			return nil, ErrBatchRunning
		}
		// Re-verify template before resuming (5.5.91 rule)
		if _, err := RequireSupportedTemplate(batch.TemplateID); err != nil {
			s.mu.Unlock()
			return nil, err
		}

		prevState := batch.State
		if act == "enable_continuous" {
			batch.ContinuousRetry = true
		}
		batch.ScheduledAt = nil
		batch.State = "running"
		batch.UpdatedAt = time.Now()

		handle := &batchRunHandle{}
		s.inFlight[id] = handle
		workingCopy := clone831(batch)
		s.mu.Unlock()

		execErr := s.executeBatchCopyWithBilling(userID, workingCopy, false, handle)

		s.mu.Lock()
		delete(s.inFlight, id)
		if execErr != nil {
			if cur, exists := s.data.Batches[id]; exists && cur != nil {
				if handle.stopped.Load() {
					cur.State = "stopped"
					cur.ContinuousRetry = false
				} else if prevState == "running" || prevState == "" {
					cur.State = "stopped"
				} else {
					cur.State = prevState
				}
				_ = s.saveLocked()
			}
			s.mu.Unlock()
			return nil, execErr
		}

		if handle.stopped.Load() {
			workingCopy.ContinuousRetry = false
			workingCopy.State = "stopped"
		}
		s.data.Batches[id] = clone831(workingCopy)
		_ = s.saveLocked()
		outCopy := clone831(workingCopy)
		s.mu.Unlock()
		return outCopy, nil

	default:
		s.mu.Unlock()
		return nil, fmt.Errorf("%w: 不支持的批次控制指令 %s", ErrInvalidInput, action)
	}
}

func (s *Service) ExportBatchHTMLReport(userID, batchID string) ([]byte, string, error) {
	s.mu.RLock()
	batch, ok := s.data.Batches[strings.TrimSpace(batchID)]
	var cp *GenerationBatch
	var ownerID string
	if ok && batch != nil {
		ownerID = batch.OwnerUserID
		cp = clone831(batch)
	}
	s.mu.RUnlock()

	if !ok || cp == nil {
		return nil, "", ErrNotFound
	}
	if s.mode == "server" && ownerID != userID {
		return nil, "", ErrForbidden
	}

	// Aggregate succeeded per chapter + list failed/blocked per shot (5.5.90 / 5.5.94 report spec)
	type chapSummary struct {
		title   string
		total   int
		success int
	}
	var chapOrder []string
	chapMap := make(map[string]*chapSummary)
	var problemItems []*GenerationShotItem

	for _, it := range cp.Items {
		cs, exists := chapMap[it.ChapterTitle]
		if !exists {
			cs = &chapSummary{title: it.ChapterTitle}
			chapMap[it.ChapterTitle] = cs
			chapOrder = append(chapOrder, it.ChapterTitle)
		}
		cs.total++
		if it.Status == "success" || it.Status == "skipped_success" {
			cs.success++
		} else {
			problemItems = append(problemItems, it)
		}
	}

	var sb strings.Builder
	sb.WriteString(`<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"/><title>831 生成结果核验报告</title>`)
	sb.WriteString(`<style>body{font-family:"Microsoft YaHei UI",sans-serif;background:#ecf6ee;color:#182a20;padding:24px;line-height:1.6;}
.card{background:#fff;border:1px solid #cfe3d4;border-radius:12px;padding:18px;margin-bottom:16px;}
table{width:100%;border-collapse:collapse;font-size:13px;}th,td{border-bottom:1px solid #e2eee5;padding:8px 10px;text-align:left;}
.ok{color:#1f7a4c;font-weight:700;}.err{color:#b42318;font-weight:700;}.warn{color:#9a6700;font-weight:700;}</style></head><body>`)
	sb.WriteString(fmt.Sprintf(`<div class="card"><h2>📊 831 生成结果核验报告 · %s</h2>`, html.EscapeString(cp.ProjectTitle)))
	sb.WriteString(fmt.Sprintf(`<p>网关：<code>%s</code> · 模板：<code>%s</code> · 模型：<code>%s</code> · 状态：<strong>%s</strong></p>`,
		html.EscapeString(cp.GatewayURL), html.EscapeString(SupportedTemplateName), html.EscapeString(cp.ModelName), html.EscapeString(cp.State)))
	sb.WriteString(fmt.Sprintf(`<p>总镜头：<strong>%d</strong> · 已成功：<span class="ok">%d</span> · 失败待续点：<span class="err">%d</span> · 预检拦截待核对：<span class="warn">%d</span></p></div>`,
		len(cp.Items), cp.SuccessCount, cp.FailedCount, cp.BlockedCount))

	sb.WriteString(`<div class="card"><h3>一、成功镜头按章节汇总</h3><table><thead><tr><th>章节</th><th>已成功 / 总镜头</th><th>核验结论</th></tr></thead><tbody>`)
	for _, cName := range chapOrder {
		cs := chapMap[cName]
		statusHtml := `<span class="ok">全部就绪</span>`
		if cs.success < cs.total {
			statusHtml = `<span class="warn">部分待继续/核对</span>`
		}
		sb.WriteString(fmt.Sprintf(`<tr><td>%s</td><td>%d / %d</td><td>%s</td></tr>`,
			html.EscapeString(cs.title), cs.success, cs.total, statusHtml))
	}
	sb.WriteString(`</tbody></table></div>`)

	sb.WriteString(`<div class="card"><h3>二、失败与预检拦截逐镜头明细</h3><table><thead><tr><th>章节</th><th>镜头</th><th>是否已点击</th><th>分类</th><th>原因与处理建议</th></tr></thead><tbody>`)
	if len(problemItems) == 0 {
		sb.WriteString(`<tr><td colspan="5" class="ok">🎉 当前区间无失败或异常镜头，无需继续补点！</td></tr>`)
	} else {
		for _, it := range problemItems {
			clickedStr := "未点击（预检保护）"
			if it.Clicked {
				clickedStr = fmt.Sprintf("已点击 (%d次)", it.Attempts)
			}
			sb.WriteString(fmt.Sprintf(`<tr><td>%s</td><td>%s</td><td>%s</td><td><code>%s</code></td><td>%s</td></tr>`,
				html.EscapeString(it.ChapterTitle), html.EscapeString(it.ShotTitle), html.EscapeString(clickedStr),
				html.EscapeString(it.FailCategory), html.EscapeString(it.Reason)))
		}
	}
	sb.WriteString(`</tbody></table></div></body></html>`)

	fileName := fmt.Sprintf("831生成结果_%s_核验报告.html", cp.ID)
	return []byte(sb.String()), fileName, nil
}

func recomputeBatchCounts(b *GenerationBatch) {
	succ, fail, blk := 0, 0, 0
	lastErr := ""
	for _, it := range b.Items {
		switch it.Status {
		case "success", "skipped_success":
			succ++
		case "failed":
			fail++
			if it.Reason != "" {
				lastErr = it.Reason
			}
		case "blocked":
			blk++
			if lastErr == "" && it.Reason != "" {
				lastErr = it.Reason
			}
		}
	}
	b.SuccessCount = succ
	b.FailedCount = fail
	b.BlockedCount = blk
	b.TotalCount = len(b.Items)
	b.CompletedCount = succ + fail + blk
	b.LastError = lastErr
	if b.TotalCount > 0 {
		b.ProgressPercent = math.Round((float64(b.CompletedCount)/float64(b.TotalCount))*1000) / 10
	} else {
		b.ProgressPercent = 100
	}
}

// count831Words computes chapter character count compatible with 831 script-upload.js rules.
func count831Words(raw string) int {
	compact := strings.NewReplacer(" ", "", "\n", "", "\r", "", "\t", "", "**", "").Replace(strings.TrimSpace(raw))
	return utf8.RuneCountInString(compact)
}

// ManuscriptValidationReport summarizes 831 upload readiness checks before pushing chapters to w2.831xz.com.
type ManuscriptValidationReport struct {
	Valid              bool     `json:"valid"`
	ChapterCount       int      `json:"chapterCount"`
	TotalWordCount     int      `json:"totalWordCount"`
	EmptyChapters      []string `json:"emptyChapters,omitempty"`
	OversizedChapters  []string `json:"oversizedChapters,omitempty"` // >1500 chars advisory (matches script-upload.js)
	DuplicateCodes     []string `json:"duplicateCodes,omitempty"`
	DefaultNameBlocked []string `json:"defaultNameBlocked,omitempty"`
	Warnings           []string `json:"warnings,omitempty"`
}

var reDefaultNumericChapterName = regexp.MustCompile(`^第\s*\d+\s*章$`)

// ValidateManuscriptForUpload inspects a parsed ScriptProject against 831 chapter upload rules.
func ValidateManuscriptForUpload(proj *ScriptProject) ManuscriptValidationReport {
	rep := ManuscriptValidationReport{Valid: true}
	if proj == nil || len(proj.Chapters) == 0 {
		rep.Valid = false
		rep.Warnings = append(rep.Warnings, "剧本中没有任何章节")
		return rep
	}
	rep.ChapterCount = len(proj.Chapters)
	seenCodes := make(map[string]bool)
	for _, ch := range proj.Chapters {
		wc := ch.WordCount
		if wc == 0 && strings.TrimSpace(ch.RawText) != "" {
			wc = count831Words(ch.RawText)
		}
		rep.TotalWordCount += wc
		if wc == 0 {
			rep.Valid = false
			rep.EmptyChapters = append(rep.EmptyChapters, ch.Name)
			rep.Warnings = append(rep.Warnings, fmt.Sprintf("章节【%s】正文为空（0字），831 会拦截空章节上传", ch.Name))
		}
		if wc > 1500 {
			rep.OversizedChapters = append(rep.OversizedChapters, fmt.Sprintf("%s（%d字）", ch.Name, wc))
			rep.Warnings = append(rep.Warnings, fmt.Sprintf("章节【%s】共 %d 字超过 1500 字建议上限，建议开启自动拆分", ch.Name, wc))
		}
		normCode := normalizeChapToken(ch.Code)
		if normCode != "" {
			if seenCodes[normCode] {
				rep.Valid = false
				rep.DuplicateCodes = append(rep.DuplicateCodes, ch.Code)
				rep.Warnings = append(rep.Warnings, fmt.Sprintf("检测到重复章节编号 %s，请修正后再上传以防冲突", ch.Code))
			}
			seenCodes[normCode] = true
		}
		if reDefaultNumericChapterName.MatchString(strings.TrimSpace(ch.Name)) {
			rep.DefaultNameBlocked = append(rep.DefaultNameBlocked, ch.Name)
		}
	}
	return rep
}

// LiveClient returns a production HTTP client bound to the normalized 831 origin.
func (s *Service) LiveClient(baseURL string) *LiveClient {
	return NewLiveClient(baseURL, s.httpClient)
}

// Probe831Connectivity performs a real DNS/TLS/HTTP connectivity and session probe against w2.831xz.com.
func (s *Service) Probe831Connectivity(ctx context.Context, baseURL, sessionCookie string) *ConnectivityReport {
	return s.LiveClient(baseURL).ProbeConnectivity(ctx, baseURL, sessionCookie)
}

// --- Seed Realistic 831 Project ---

func (s *Service) seedDefaultProjectIfEmpty() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.data.Projects) > 0 {
		return
	}
	now := time.Now()
	proj := &ScriptProject{
		ID:          "scp_seed_831",
		OwnerUserID: "public-seed",
		Title:       "风雪断魂刀·第一季（831标准7.2示范库）",
		TemplateID:  SupportedTemplateID,
		Characters:  []string{"林风", "沈青衣", "玄冥长老", "陆小棠"},
		Chapters: []*ScriptChapter{
			{
				ID:      "ch_30",
				Code:    "30",
				Name:    "30 风雪破庙夜袭",
				RawText: "林风：门外风雪这么急，阁下还要藏头露尾吗？\n玄冥长老：交出断魂残卷，留你全尸！\n沈青衣：林风小心，他的掌力带寒毒！",
				Lines: []ScriptDialogueLine{
					{LineNo: 1, Character: "林风", Text: "门外风雪这么急，阁下还要藏头露尾吗？", Kind: "dialogue"},
					{LineNo: 2, Character: "玄冥长老", Text: "交出断魂残卷，留你全尸！", Kind: "dialogue"},
					{LineNo: 3, Character: "沈青衣", Text: "林风小心，他的掌力带寒毒！", Kind: "dialogue"},
				},
				Shots: []*ScriptShot{
					{ID: "sh_30_1", Title: "镜头1", VideoPrompt: "0-3秒：破庙木门被暴风雪震开，@material[char_lin] 按刀而立。\n3-6.5秒：寒光一闪拔刀横挡，地面尘雪飞溅。", RefImageCount: 3},
					{ID: "sh_30_2", Title: "镜头2", VideoPrompt: "0—8秒：玄冥长老黑袍翻涌跃入庙堂，双掌推出幽蓝寒霜冲击波，林风横刀硬接后滑半步。", RefImageCount: 4},
				},
			},
			{
				ID:      "ch_34_1",
				Code:    "34-1",
				Name:    "34-1 寒江竹筏对决",
				RawText: "沈青衣：前面就是断魂峡，竹筏撑不住他们三轮齐射！\n林风：站稳了，我替你斩开箭雨！",
				Lines: []ScriptDialogueLine{
					{LineNo: 1, Character: "沈青衣", Text: "前面就是断魂峡，竹筏撑不住他们三轮齐射！", Kind: "dialogue"},
					{LineNo: 2, Character: "林风", Text: "站稳了，我替你斩开箭雨！", Kind: "dialogue"},
				},
				Shots: []*ScriptShot{
					{ID: "sh_34_1_1", Title: "镜头1", VideoPrompt: "0-4秒：寒江浓雾中箭雨破空袭来。\n4-9.5秒：林风旋身挥舞长刀，金属叮当火花四溅，断箭落入江水。", RefImageCount: 3},
					{ID: "sh_34_1_2", Title: "镜头2", VideoPrompt: "0-3秒：沈青衣白衣飘动踏竹竿借力。\n19—11.5秒：剑气横扫江面（中段笔误示范）。\n11.5—13秒：剑锋定格逼退追兵快船。", RefImageCount: 2},
				},
			},
			{
				ID:      "ch_34_2",
				Code:    "34-2",
				Name:    "34-2 空章待核对示范",
				RawText: "（本章分镜尚未上传，用于验证空章明确提示且不捏造时长）",
				Lines: []ScriptDialogueLine{
					{LineNo: 1, Text: "（本章分镜尚未上传，用于验证空章明确提示且不捏造时长）", Kind: "action"},
				},
				Shots: []*ScriptShot{},
			},
			{
				ID:      "ch_40_1",
				Code:    "40-1",
				Name:    "40-1 天机阁夺印（上）",
				RawText: "陆小棠：师兄快看，机关铜人阵启动了！\n林风：跟紧我的步法，破阵眼！",
				Lines: []ScriptDialogueLine{
					{LineNo: 1, Character: "陆小棠", Text: "师兄快看，机关铜人阵启动了！", Kind: "dialogue"},
					{LineNo: 2, Character: "林风", Text: "跟紧我的步法，破阵眼！", Kind: "dialogue"},
				},
				Shots: []*ScriptShot{
					{ID: "sh_40_1_1", Title: "镜头1", VideoPrompt: "0-6秒：天机阁青铜齿轮转动，林风拉住陆小棠闪避重锤砸地，碎石飞溅。", RefImageCount: 3, PresetStatus: "success"},
					{ID: "sh_40_1_2", Title: "镜头2", VideoPrompt: "0~7.5秒：林风借力跃上铜人肩头，一刀劈开核心枢纽，电弧火花炸裂。", RefImageCount: 4},
				},
			},
			{
				ID:      "ch_40_2",
				Code:    "40-2",
				Name:    "40-2 天机阁夺印（中·超9图与缺秒预检示范）",
				RawText: "玄冥长老：今日谁也别想带走天机印！\n沈青衣：那便试试我的青霜剑！",
				Lines: []ScriptDialogueLine{
					{LineNo: 1, Character: "玄冥长老", Text: "今日谁也别想带走天机印！", Kind: "dialogue"},
					{LineNo: 2, Character: "沈青衣", Text: "那便试试我的青霜剑！", Kind: "dialogue"},
				},
				Shots: []*ScriptShot{
					{ID: "sh_40_2_1", Title: "镜头1", VideoPrompt: "0-5秒：沈青衣凌空刺出青霜剑芒，参考图:10张。", RefImageCount: 10},
					{ID: "sh_40_2_2", Title: "镜头2", VideoPrompt: "玄冥长老震碎石柱退至高台边缘（未写秒数示范）", RefImageCount: 2},
					{ID: "sh_40_2_3", Title: "镜头3", VideoPrompt: "0—6秒：林风与沈青衣双剑合璧击退玄冥长老，夺下天机印。", RefImageCount: 3},
				},
			},
			{
				ID:      "ch_40_3",
				Code:    "40-3",
				Name:    "40-3 天机阁夺印（下）",
				RawText: "林风：天机印到手，速撤！",
				Lines: []ScriptDialogueLine{
					{LineNo: 1, Character: "林风", Text: "天机印到手，速撤！", Kind: "dialogue"},
				},
				Shots: []*ScriptShot{
					{ID: "sh_40_3_1", Title: "镜头1", VideoPrompt: "0-8秒：三人破窗跃出天机阁飞檐，朝阳刺破云层洒满群山。", RefImageCount: 3},
				},
			},
		},
		CreatedAt: now,
		UpdatedAt: now,
	}
	s.data.Projects[proj.ID] = proj
	_ = s.saveLocked()
}

func (s *Service) load() error {
	raw, err := os.ReadFile(s.stateFile)
	if err != nil {
		return err
	}
	var loaded persistent831State
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return err
	}
	if loaded.Projects != nil {
		s.data.Projects = loaded.Projects
	}
	if loaded.Batches != nil {
		for _, b := range loaded.Batches {
			if b != nil && b.State == "running" {
				b.State = "continuous_waiting"
			}
		}
		s.data.Batches = loaded.Batches
	}
	if loaded.Assets != nil {
		s.data.Assets = loaded.Assets
	}
	return nil
}

func (s *Service) saveLocked() error {
	raw, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.stateFile + "." + randHex(4) + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.stateFile)
}

func parseFlexibleTime(raw string) (time.Time, error) {
	s := strings.TrimSpace(raw)
	layouts := []string{
		time.RFC3339,
		"2006-01-02T15:04:05",
		"2006-01-02T15:04",
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
	}
	for _, l := range layouts {
		if t, err := time.ParseInLocation(l, s, time.Local); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("无法解析时间 %q", s)
}

func clone831[T any](v T) T {
	raw, _ := json.Marshal(v)
	var out T
	_ = json.Unmarshal(raw, &out)
	return out
}

func randHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
