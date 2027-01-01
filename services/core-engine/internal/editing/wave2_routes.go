package editing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"huahua-toolbox/core-engine/internal/timeline"
)

// RegisterWave2EditingRoutes registers all Wave 2 R5 editing endpoints on mux without modifying
// existing Wave 1 routes. Call from cmd/core-engine/main.go as:
//
//	editSvc.RegisterWave2EditingRoutes(mux, authWrap)
func (s *Service) RegisterWave2EditingRoutes(mux *http.ServeMux, authWrap func(http.HandlerFunc) http.HandlerFunc) {
	wrap := authWrap
	if wrap == nil {
		wrap = func(h http.HandlerFunc) http.HandlerFunc { return h }
	}

	// 1. Unified local editing tools & runtime environment discovery
	// (drama-roughcut / overseas-roughcut / speech-vad / jy-draftc.exe / library.py / Photoshop / FFmpeg / NVENC)
	mux.HandleFunc("/api/v1/editing/tools/env", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeEditingJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "GET required"})
			return
		}
		if _, ok := s.resolveHTTPActor(w, r); !ok {
			return
		}
		env := s.DiscoverEditingTools()
		writeEditingJSON(w, http.StatusOK, map[string]any{
			"ok":  true,
			"env": env,
		})
	}))

	// 2. Silero VAD (whisper-vad-speech-segments.exe + silero-v5.1.2.bin) + FFmpeg silencedetect probe
	mux.HandleFunc("/api/v1/editing/vad/detect", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeEditingJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		uid, ok := s.resolveHTTPActor(w, r)
		if !ok {
			return
		}
		var req struct {
			MediaPath string `json:"mediaPath"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
			writeEditingJSON(w, http.StatusBadRequest, map[string]any{"error": "VAD 请求参数无效"})
			return
		}
		absPath, err := s.sandbox.ResolveStrictChildPath(uid, req.MediaPath, "")
		if err != nil {
			writeEditingJSONError(w, err)
			return
		}
		tools := s.DiscoverEditingTools()
		res, err := DetectSpeechSegments(r.Context(), s.Toolchain(), absPath, tools.SpeechVAD)
		if err != nil {
			writeEditingJSONError(w, err)
			return
		}
		writeEditingJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"result": res,
		})
	}))

	// 3. Async Batch Job Lifecycle (start / list / detail / cancel)
	mux.HandleFunc("/api/v1/editing/jobs/start", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeEditingJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		uid, ok := s.resolveHTTPActor(w, r)
		if !ok {
			return
		}
		var envelope struct {
			Kind    string          `json:"kind"` // first_frame | border_scan | workflow | roughcut | smart_mix | flexible_split
			Payload json.RawMessage `json:"payload"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&envelope); err != nil {
			writeEditingJSON(w, http.StatusBadRequest, map[string]any{"error": "异步任务请求参数无效"})
			return
		}
		kind := strings.ToLower(strings.TrimSpace(envelope.Kind))
		switch kind {
		case "first_frame":
			var req FirstFrameExecuteRequest
			if err := json.Unmarshal(envelope.Payload, &req); err != nil {
				writeEditingJSON(w, http.StatusBadRequest, map[string]any{"error": "首帧替换参数无效"})
				return
			}
			job, err := s.StartAsyncJob(uid, kind, "正在启动首帧批量替换…", func(ctx context.Context, update func(int, string, string, int, int, string)) (any, error) {
				return s.ExecuteFirstFrameBatchWithProgress(ctx, uid, req, update)
			})
			if err != nil {
				writeEditingJSONError(w, err)
				return
			}
			writeEditingJSON(w, http.StatusOK, map[string]any{"ok": true, "job": job})

		case "border_scan":
			var req VideoBorderScanRequest
			if err := json.Unmarshal(envelope.Payload, &req); err != nil {
				writeEditingJSON(w, http.StatusBadRequest, map[string]any{"error": "黑边扫描参数无效"})
				return
			}
			job, err := s.StartAsyncJob(uid, kind, "正在启动 6 点位纯黑边检测…", func(ctx context.Context, update func(int, string, string, int, int, string)) (any, error) {
				results, scanErr := s.ScanVideoBordersWithProgress(ctx, uid, req, update)
				if scanErr != nil {
					return nil, scanErr
				}
				return map[string]any{"results": results}, nil
			})
			if err != nil {
				writeEditingJSONError(w, err)
				return
			}
			writeEditingJSON(w, http.StatusOK, map[string]any{"ok": true, "job": job})

		case "workflow":
			var req ProductionWorkflowRequest
			if err := json.Unmarshal(envelope.Payload, &req); err != nil {
				writeEditingJSON(w, http.StatusBadRequest, map[string]any{"error": "制作工作流参数无效"})
				return
			}
			job, err := s.StartAsyncJob(uid, kind, "正在启动成片生产工作流…", func(ctx context.Context, update func(int, string, string, int, int, string)) (any, error) {
				cp, runErr := s.runProductionWorkflowInternal(ctx, uid, req, func(pct int, stage, item string, done, total int) {
					update(pct, stage, item, done, total, stage)
				})
				if runErr != nil {
					return nil, runErr
				}
				return map[string]any{"checkpoint": cp}, nil
			})
			if err != nil {
				writeEditingJSONError(w, err)
				return
			}
			writeEditingJSON(w, http.StatusOK, map[string]any{"ok": true, "job": job})

		case "roughcut":
			var req RoughCutRequest
			if err := json.Unmarshal(envelope.Payload, &req); err != nil {
				writeEditingJSON(w, http.StatusBadRequest, map[string]any{"error": "短剧粗剪参数无效"})
				return
			}
			s.CheckRoughCutRequest(&req)
			job, err := s.StartAsyncJob(uid, kind, "正在启动短剧粗剪引擎…", func(ctx context.Context, update func(int, string, string, int, int, string)) (any, error) {
				return s.runDramaRoughCutInternal(ctx, uid, req, func(pct int, stage, logLine string) {
					update(pct, stage, "", -1, 0, logLine)
				})
			})
			if err != nil {
				writeEditingJSONError(w, err)
				return
			}
			writeEditingJSON(w, http.StatusOK, map[string]any{"ok": true, "job": job})

		case "smart_mix":
			var req SmartMixRequest
			if err := json.Unmarshal(envelope.Payload, &req); err != nil {
				writeEditingJSON(w, http.StatusBadRequest, map[string]any{"error": "智能混剪参数无效"})
				return
			}
			job, err := s.StartAsyncJob(uid, kind, "正在执行智能混剪分析与渲染…", func(ctx context.Context, update func(int, string, string, int, int, string)) (any, error) {
				update(15, "正在执行 FFmpeg 镜头切换与 16kHz PCM 节拍分析…", "", 0, 1, "启动混剪分析")
				res, err := s.PlanSmartMix(ctx, uid, req)
				if err != nil {
					return nil, err
				}
				update(100, "智能混剪完成", "", 1, 1, "混剪方案与成片已输出")
				return res, nil
			})
			if err != nil {
				writeEditingJSONError(w, err)
				return
			}
			writeEditingJSON(w, http.StatusOK, map[string]any{"ok": true, "job": job})

		case "flexible_split":
			var req FlexibleSplitExecuteRequest
			if err := json.Unmarshal(envelope.Payload, &req); err != nil {
				writeEditingJSON(w, http.StatusBadRequest, map[string]any{"error": "自由分集参数无效"})
				return
			}
			job, err := s.StartAsyncJob(uid, kind, "正在执行自由分集切分…", func(ctx context.Context, update func(int, string, string, int, int, string)) (any, error) {
				update(20, "正在执行 VAD 防切嘴校验与分集输出…", "", 0, 1, "开始自由分集")
				res, err := s.ExecuteFlexibleEpisodeSplit(uid, req)
				if err != nil {
					return nil, err
				}
				update(100, "自由分集完成", "", 1, 1, fmt.Sprintf("已输出 %d 集", res.GeneratedCount))
				return map[string]any{"result": res}, nil
			})
			if err != nil {
				writeEditingJSONError(w, err)
				return
			}
			writeEditingJSON(w, http.StatusOK, map[string]any{"ok": true, "job": job})

		default:
			writeEditingJSON(w, http.StatusBadRequest, map[string]any{"error": "不支持的异步任务类型: " + kind})
		}
	}))

	mux.HandleFunc("/api/v1/editing/jobs", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeEditingJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "GET required"})
			return
		}
		uid, ok := s.resolveHTTPActor(w, r)
		if !ok {
			return
		}
		list, err := s.ListAsyncJobs(uid, r.URL.Query().Get("kind"))
		if err != nil {
			writeEditingJSONError(w, err)
			return
		}
		writeEditingJSON(w, http.StatusOK, map[string]any{"ok": true, "jobs": list})
	}))

	mux.HandleFunc("/api/v1/editing/jobs/detail", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeEditingJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "GET required"})
			return
		}
		uid, ok := s.resolveHTTPActor(w, r)
		if !ok {
			return
		}
		job, err := s.GetAsyncJob(uid, r.URL.Query().Get("jobId"))
		if err != nil {
			writeEditingJSONError(w, err)
			return
		}
		writeEditingJSON(w, http.StatusOK, map[string]any{"ok": true, "job": job})
	}))

	mux.HandleFunc("/api/v1/editing/jobs/cancel", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeEditingJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		uid, ok := s.resolveHTTPActor(w, r)
		if !ok {
			return
		}
		var req struct {
			JobID string `json:"jobId"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
			writeEditingJSON(w, http.StatusBadRequest, map[string]any{"error": "取消任务参数无效"})
			return
		}
		job, err := s.CancelAsyncJob(uid, req.JobID)
		if err != nil {
			writeEditingJSONError(w, err)
			return
		}
		writeEditingJSON(w, http.StatusOK, map[string]any{"ok": true, "job": job})
	}))

	// 4. Video Border Detector: Comparison JPG Preview & Downloadable HTML Report
	mux.HandleFunc("/api/v1/editing/border-detector/preview", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeEditingJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "GET required"})
			return
		}
		uid, ok := s.resolveHTTPActor(w, r)
		if !ok {
			return
		}
		absPath, ctype, fileName, err := s.LookupBorderArtifact(uid, r.URL.Query().Get("id"))
		if err != nil {
			writeEditingJSONError(w, err)
			return
		}
		f, err := os.Open(absPath)
		if err != nil {
			writeEditingJSONError(w, err)
			return
		}
		defer f.Close()
		st, _ := f.Stat()
		w.Header().Set("Content-Type", ctype)
		w.Header().Set("Cache-Control", "private, max-age=300")
		http.ServeContent(w, r, fileName, st.ModTime(), f)
	}))

	mux.HandleFunc("/api/v1/editing/border-detector/report", wrap(func(w http.ResponseWriter, r *http.Request) {
		uid, ok := s.resolveHTTPActor(w, r)
		if !ok {
			return
		}
		switch r.Method {
		case http.MethodPost:
			var req struct {
				ScanTarget string                   `json:"scanTarget"`
				Results    []*VideoBorderScanResult `json:"results"`
			}
			if err := json.NewDecoder(io.LimitReader(r.Body, 16<<20)).Decode(&req); err != nil {
				writeEditingJSON(w, http.StatusBadRequest, map[string]any{"error": "黑边报告生成参数无效"})
				return
			}
			repID, repURL, dispPath, err := s.GenerateVideoBorderHTMLReport(uid, req.ScanTarget, req.Results)
			if err != nil {
				writeEditingJSONError(w, err)
				return
			}
			writeEditingJSON(w, http.StatusOK, map[string]any{
				"ok":          true,
				"reportId":    repID,
				"reportUrl":   repURL,
				"displayPath": dispPath,
			})
		case http.MethodGet:
			absPath, ctype, fileName, err := s.LookupBorderArtifact(uid, r.URL.Query().Get("id"))
			if err != nil {
				writeEditingJSONError(w, err)
				return
			}
			data, err := os.ReadFile(absPath)
			if err != nil {
				writeEditingJSONError(w, err)
				return
			}
			w.Header().Set("Content-Type", ctype)
			if r.URL.Query().Get("download") == "1" {
				w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filepath.Base(fileName)))
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data)
		default:
			writeEditingJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "GET or POST required"})
		}
	}))

	// 5. Jianying Lossless Raw Draft Inspect / Codec (jy-draftc.exe) Check
	mux.HandleFunc("/api/v1/editing/jianying/codec", wrap(func(w http.ResponseWriter, r *http.Request) {
		uid, ok := s.resolveHTTPActor(w, r)
		if !ok {
			return
		}
		if r.Method == http.MethodGet {
			tools := s.DiscoverEditingTools()
			writeEditingJSON(w, http.StatusOK, map[string]any{
				"ok":    true,
				"codec": tools.DraftSplit.Codec,
			})
			return
		}
		if r.Method != http.MethodPost {
			writeEditingJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "GET or POST required"})
			return
		}
		var req struct {
			DraftDir string `json:"draftDir"`
			Action   string `json:"action"` // inspect | decrypt
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
			writeEditingJSON(w, http.StatusBadRequest, map[string]any{"error": "参数格式无效"})
			return
		}
		absDraft, err := s.sandbox.ResolveStrictChildPath(uid, req.DraftDir, "")
		if err != nil {
			writeEditingJSONError(w, err)
			return
		}
		rawDraft, err := timeline.LoadRawJianyingDraft(absDraft, collectToolSearchRoots(s.stateDir)...)
		if err != nil {
			writeEditingJSONError(w, err)
			return
		}
		sum := timeline.SummarizeRawDraft(rawDraft)
		if strings.EqualFold(req.Action, "decrypt") && rawDraft.Encrypted {
			rawDraft.Encrypted = false
			if err := timeline.SaveRawJianyingDraft(rawDraft); err != nil {
				writeEditingJSONError(w, err)
				return
			}
		}
		writeEditingJSON(w, http.StatusOK, map[string]any{
			"ok":          true,
			"draftName":   filepath.Base(absDraft),
			"encrypted":   sum.Encrypted,
			"contentFile": sum.ContentFileName,
			"durationUs":  sum.DurationUs,
			"codecReady":  rawDraft.Codec.CanCrypto,
		})
	}))

	// 6. Portable Draft Library Python bridge (local desktop mode direct library.py invoke)
	mux.HandleFunc("/api/v1/editing/draft-library/python", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeEditingJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		if _, ok := s.resolveHTTPActor(w, r); !ok {
			return
		}
		if s.sandbox.IsServerMode() {
			writeEditingJSONError(w, ErrSandboxForbidden)
			return
		}
		var req map[string]any
		if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&req); err != nil {
			writeEditingJSON(w, http.StatusBadRequest, map[string]any{"error": "草稿搬家库请求 JSON 无效"})
			return
		}
		action, _ := req["action"].(string)
		if action == "" {
			writeEditingJSONError(w, errors.New("缺少 action 参数 (scan|search|upload|open|rename|cleanup)"))
			return
		}
		res, err := s.RunPortableLibraryPython(r.Context(), req)
		if err != nil {
			writeEditingJSONError(w, err)
			return
		}
		writeEditingJSON(w, http.StatusOK, map[string]any{"ok": true, "result": res})
	}))
}
