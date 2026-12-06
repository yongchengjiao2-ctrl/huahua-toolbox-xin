package assistant831

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/membership"
)

// fake831Server simulates ALL 18 real w2.831xz.com API routes + CDN Range downloads + 429 flow control +
// 2 preserved existing asset images + 50-word retry + /chapter/update fallback.
type fake831Server struct {
	srv *httptest.Server
	mu  sync.Mutex

	validToken  string
	validCookie string

	chapters        map[string]*RemoteChapter
	chapterOrder    []string
	nextChapterID   int
	truncatedOnce   map[string]bool
	corruptAddOnce  bool
	updateCalled    int
	detailReadCount map[string]int

	shotsByChap   map[string][]map[string]any
	shotsByID     map[string]map[string]any
	shotRecords   map[string][]map[string]any
	video429Left  int32
	videoTaskHits int32

	assetsByID    map[string]map[string]any
	assetSaveHits int

	segmentPolls  map[string]int
	materialPolls map[string]int
	materialBatches [][]string

	mp4VideoA      []byte
	mp4VideoB      []byte
	rangeHits      int32
	dropFirstMedia int32
}

func newFake831Server(t *testing.T) *fake831Server {
	t.Helper()
	f := &fake831Server{
		validToken:      "tok_real_831_jwt",
		validCookie:     "SID=real831cookie",
		chapters:        make(map[string]*RemoteChapter),
		truncatedOnce:   make(map[string]bool),
		detailReadCount: make(map[string]int),
		shotsByChap:     make(map[string][]map[string]any),
		shotsByID:       make(map[string]map[string]any),
		shotRecords:     make(map[string][]map[string]any),
		assetsByID:      make(map[string]map[string]any),
		segmentPolls:    make(map[string]int),
		materialPolls:   make(map[string]int),
		nextChapterID:   5000,
		video429Left:    1,
		dropFirstMedia:  1,
	}

	// Build two valid MP4 payloads with ftyp header
	f.mp4VideoA = append([]byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'm', 'p', '4', '2', 0, 0, 0, 0, 'm', 'p', '4', '2', 'i', 's', 'o', 'm'}, bytes.Repeat([]byte("REAL_MP4_FRAME_A_"), 2048)...)
	f.mp4VideoB = append([]byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'm', 'p', '4', '2', 0, 0, 0, 0, 'm', 'p', '4', '2', 'i', 's', 'o', 'm'}, bytes.Repeat([]byte("REAL_MP4_FRAME_B_"), 1024)...)

	// Seed chapters for creation 1539
	longText := strings.Repeat("风雪夜归人刀光如练寒江孤舟。", 20) // ~260 Chinese chars
	c1 := &RemoteChapter{ID: "c1", CreationID: "1539", Name: "1-1", Content: longText, WordCount: Count831PageWords(longText), AnalysisStatus: 2, ShotAnalysisStatus: 0}
	c2 := &RemoteChapter{ID: "c2", CreationID: "1539", Name: "1-2", Content: longText + "第二场决战开始。", WordCount: Count831PageWords(longText + "第二场决战开始。"), AnalysisStatus: 0, ShotAnalysisStatus: 0}
	c3 := &RemoteChapter{ID: "c3", CreationID: "1539", Name: "1-10", Content: "第十场收尾正文完整。", WordCount: Count831PageWords("第十场收尾正文完整。"), AnalysisStatus: 0, ShotAnalysisStatus: 0}
	f.chapters["c1"] = c1
	f.chapters["c2"] = c2
	f.chapters["c3"] = c3
	f.chapterOrder = []string{"c3", "c1", "c2"} // Intentionally unsorted to verify natural sort!
	f.truncatedOnce["c2"] = true

	// Seed 6 more chapters for creation 2001 to verify <=5 chapter batching
	for i := 1; i <= 7; i++ {
		id := fmt.Sprintf("m%d", i)
		f.chapters[id] = &RemoteChapter{
			ID:             id,
			CreationID:     "2001",
			Name:           fmt.Sprintf("1-%d", i),
			Content:        fmt.Sprintf("场次：1-%02d\n林风：第%d场台词测试正文。", i, i),
			WordCount:      20,
			AnalysisStatus: 0,
		}
		f.chapterOrder = append(f.chapterOrder, id)
	}

	// Blank work 3001 with ONLY "第1章"
	f.chapters["blank_1"] = &RemoteChapter{ID: "blank_1", CreationID: "3001", Name: "第1章", Content: "", WordCount: 0}
	f.chapterOrder = append(f.chapterOrder, "blank_1")

	// Non-blank work 3002 with "第1章" + "1-1"
	f.chapters["nb_1"] = &RemoteChapter{ID: "nb_1", CreationID: "3002", Name: "第1章", Content: "", WordCount: 0}
	f.chapters["nb_2"] = &RemoteChapter{ID: "nb_2", CreationID: "3002", Name: "1-1", Content: "旧场次", WordCount: 3}
	f.chapterOrder = append(f.chapterOrder, "nb_1", "nb_2")

	// Seed asset card with 2 EXISTING historical images + 1 sub-style (zero images)
	existingImgs := []map[string]any{
		{"id": "orig-img-1", "url": "https://cdn.831xz.com/old_1.png", "thumbnail": "https://cdn.831xz.com/old_1.png", "status": 2},
		{"id": "orig-img-2", "url": "https://cdn.831xz.com/old_2.png", "thumbnail": "https://cdn.831xz.com/old_2.png", "status": 2},
	}
	existingImgsJSON, _ := json.Marshal(existingImgs)
	f.assetsByID["mat_1"] = map[string]any{
		"id":          "mat_1",
		"creationId":  "1539",
		"type":        "character",
		"name":        "林风",
		"imgs":        string(existingImgsJSON),
		"selectedImg": "https://cdn.831xz.com/old_2.png",
		"status":      2,
	}
	f.assetsByID["mat_1_style"] = map[string]any{
		"id":          "mat_1_style",
		"creationId":  "1539",
		"type":        "character",
		"name":        "林风（战损造型）",
		"imgs":        "[]",
		"selectedImg": "",
		"status":      0,
	}
	f.assetsByID["mat_bg_1"] = map[string]any{
		"id":          "mat_bg_1",
		"creationId":  "1539",
		"type":        "background",
		"name":        "风雪古庙",
		"imgs":        "[]",
		"selectedImg": "",
		"status":      0,
	}

	f.srv = httptest.NewServer(http.HandlerFunc(f.handle))

	// Now populate shots using f.srv.URL for real CDN links!
	sh1 := map[string]any{
		"id":           "sh_1",
		"chapterId":    "c1",
		"title":        "镜头1",
		"content":      "0-6秒：林风拔刀横斩寒风。",
		"analysisJson": `[{"_seqId":1,"video_prompt":"0-6秒：林风拔刀横斩寒风。","selectedImgs":[{"status":2},{"status":2}],"resource":[]}]`,
		"videoUrls":    `[]`,
	}
	// Shot 2 has truncated prompt (missing seconds), recoverable via shotRecordList!
	sh2 := map[string]any{
		"id":           "sh_2",
		"chapterId":    "c1",
		"title":        "镜头2",
		"content":      "沈青衣踏雪掠过屋檐，剑锋直指黑衣人咽喉，雪花飞舞……",
		"analysisJson": `[{"_seqId":2,"video_prompt":"沈青衣踏雪掠过屋檐，剑锋直指黑衣人咽喉，雪花飞舞……","selectedImgs":[{"status":2}],"resource":[]}]`,
		"videoUrls":    fmt.Sprintf(`[{"id":"vid_done_1","status":2,"videoUrl":"%s/cdn/v1.mp4"}]`, f.srv.URL),
	}
	// Shot 3 has 10 reference images (>9 -> must be blocked!) and NO existing video
	sh3 := map[string]any{
		"id":           "sh_3",
		"chapterId":    "c1",
		"title":        "镜头3",
		"content":      "0-5秒：超九图测试镜头。",
		"analysisJson": `[{"_seqId":3,"video_prompt":"0-5秒：超九图测试镜头。","selectedImgs":[{"status":2},{"status":2},{"status":2},{"status":2},{"status":2},{"status":2},{"status":2},{"status":2},{"status":2},{"status":2}],"resource":[]}]`,
		"videoUrls":    `[]`,
	}
	// Shot 4 in c2 already has completed video B + a duplicate of video A for SHA-256 cross-shot dedup test
	sh4 := map[string]any{
		"id":           "sh_4",
		"chapterId":    "c2",
		"title":        "镜头1",
		"content":      "0—8.5秒：寒江冰面炸裂。",
		"analysisJson": `[{"_seqId":1,"video_prompt":"0—8.5秒：寒江冰面炸裂。","selectedImgs":[{"status":2}],"resource":[]}]`,
		"videoUrls":    fmt.Sprintf(`[{"id":"vid_done_2","status":2,"videoUrl":"%s/cdn/v2.mp4"},{"id":"vid_dup_1","status":2,"videoUrl":"%s/cdn/v1_dup.mp4"}]`, f.srv.URL, f.srv.URL),
	}

	f.shotsByChap["c1"] = []map[string]any{sh1, sh2, sh3}
	f.shotsByChap["c2"] = []map[string]any{sh4}
	f.shotsByID["sh_1"] = sh1
	f.shotsByID["sh_2"] = sh2
	f.shotsByID["sh_3"] = sh3
	f.shotsByID["sh_4"] = sh4

	// Accepted history record for c1 to recover sh_2 duration (7.5秒)!
	f.shotRecords["c1"] = []map[string]any{
		{
			"id":           "sr_1",
			"chapterId":    "c1",
			"acceptedFlag": true,
			"content":      "【seq_1】独立时间轴：0-6秒\n0-6秒：林风拔刀。\n【seq_2】独立时间轴：0-7.5秒\n沈青衣踏雪掠过屋檐，剑锋直指黑衣人咽喉，雪花飞舞……",
		},
	}

	return f
}

func (f *fake831Server) Close() {
	f.srv.Close()
}

func (f *fake831Server) checkAuth(r *http.Request) bool {
	return r.Header.Get("Authorization") == "Bearer "+f.validToken
}

func (f *fake831Server) handle(w http.ResponseWriter, r *http.Request) {
	// CDN media routes (support Range 206 resume & first-drop simulation!)
	if strings.HasPrefix(r.URL.Path, "/cdn/") {
		var payload []byte
		switch r.URL.Path {
		case "/cdn/v1.mp4", "/cdn/v1_dup.mp4":
			payload = f.mp4VideoA
		case "/cdn/v2.mp4":
			payload = f.mp4VideoB
		default:
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/cdn/v1.mp4" && atomic.AddInt32(&f.dropFirstMedia, -1) == 0 {
			// Simulate mid-stream cut after sending first 4096 bytes so Range resume is exercised!
			w.Header().Set("Content-Type", "video/mp4")
			w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(payload[:4096])
			if fl, ok := w.(http.Flusher); ok {
				fl.Flush()
			}
			// Hijack & drop TCP connection abruptly to trigger real io.ErrUnexpectedEOF!
			if hj, ok := w.(http.Hijacker); ok {
				if conn, _, err := hj.Hijack(); err == nil {
					_ = conn.Close()
				}
			}
			return
		}
		rangeHdr := r.Header.Get("Range")
		if strings.HasPrefix(rangeHdr, "bytes=") {
			atomic.AddInt32(&f.rangeHits, 1)
			startStr := strings.TrimSuffix(strings.TrimPrefix(rangeHdr, "bytes="), "-")
			offset, _ := strconv.Atoi(startStr)
			if offset >= 0 && offset < len(payload) {
				part := payload[offset:]
				w.Header().Set("Content-Type", "video/mp4")
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", offset, len(payload)-1, len(payload)))
				w.Header().Set("Content-Length", strconv.Itoa(len(part)))
				w.WriteHeader(http.StatusPartialContent)
				_, _ = w.Write(part)
				return
			}
		}
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
		return
	}

	if !f.checkAuth(r) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"code":30007,"msg":"未登录或登录态已失效"}`))
		return
	}

	w.Header().Set("Content-Type", "application/json")
	f.mu.Lock()
	defer f.mu.Unlock()

	switch r.URL.Path {
	case "/api/getLoginUserInfo":
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{"id": "u_831_999", "nickName": "花花测试编剧", "phone": "13800138000", "balance": "128.50"},
		})

	case "/api/creation/queryByPage":
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{
				"list": []map[string]any{
					{"id": "1539", "creationName": "风雪断魂刀·真实在线库", "chapterCount": 3},
					{"id": "2001", "creationName": "七章提取人设测试剧", "chapterCount": 7},
					{"id": "3001", "creationName": "空白新剧（仅有第1章）", "chapterCount": 1},
					{"id": "3002", "creationName": "续传测试剧（已有1-1）", "chapterCount": 2},
				},
			},
		})

	case "/api/chapter/getAll":
		cid := r.URL.Query().Get("creationId")
		var list []*RemoteChapter
		for _, id := range f.chapterOrder {
			ch := f.chapters[id]
			if ch != nil && ch.CreationID == cid {
				// Simulate async transition for segment/material analysis polls
				if f.segmentPolls[id] > 0 {
					f.segmentPolls[id]++
					if f.segmentPolls[id] >= 2 {
						ch.ShotAnalysisStatus = 2
					}
				}
				if f.materialPolls[id] > 0 {
					f.materialPolls[id]++
					if f.materialPolls[id] >= 2 {
						ch.AnalysisStatus = 2
					}
				}
				cp := *ch
				cp.Content = "" // getAll returns metadata only, like real 831
				list = append(list, &cp)
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": list})

	case "/api/chapter/getDetail":
		id := r.URL.Query().Get("id")
		ch, ok := f.chapters[id]
		if !ok {
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 404, "msg": "chapter not found"})
			return
		}
		f.detailReadCount[id]++
		cp := *ch
		// Simulate truncated content on first read of c2 to test 50-word tolerance retry!
		if f.truncatedOnce[id] {
			f.truncatedOnce[id] = false
			cp.Content = "被截断的极短内容"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": cp})

	case "/api/chapter/add":
		var body struct {
			CreationID string `json:"creationId"`
			Name       string `json:"name"`
			Content    string `json:"content"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.nextChapterID++
		id := strconv.Itoa(f.nextChapterID)
		savedContent := body.Content
		if f.corruptAddOnce {
			f.corruptAddOnce = false
			savedContent = body.Content + "（模拟服务端落库截断触发update兜底）"
		}
		f.chapters[id] = &RemoteChapter{
			ID:         id,
			CreationID: body.CreationID,
			Name:       body.Name,
			Content:    savedContent,
			WordCount:  Count831PageWords(body.Content),
		}
		f.chapterOrder = append(f.chapterOrder, id)
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"id": id}})

	case "/api/chapter/update":
		var body struct {
			ID         string `json:"id"`
			CreationID string `json:"creationId"`
			Name       string `json:"name"`
			Content    string `json:"content"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.updateCalled++
		if ch, ok := f.chapters[body.ID]; ok {
			ch.Name = body.Name
			ch.Content = body.Content
			ch.WordCount = Count831PageWords(body.Content)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": true})

	case "/api/chapterSence/queryByChapterId":
		chid := r.URL.Query().Get("chapterId")
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": f.shotsByChap[chid]})

	case "/api/chapterSence/queryById":
		sid := r.URL.Query().Get("id")
		sh, ok := f.shotsByID[sid]
		if !ok {
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 404, "msg": "shot not found"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": sh})

	case "/api/ai/chapter/shotRecordList":
		chid := r.URL.Query().Get("chapterId")
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": f.shotRecords[chid]})

	case "/api/model/queryByType":
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{
				"2": []map[string]any{
					{
						"id":   "201",
						"name": "Seedance-2.0-Pro",
						"prices": []map[string]any{
							{
								"supplierId":   "10",
								"supplierName": "火山引擎官方",
								"defaultFlag":  true,
								"priceList":    []map[string]any{{"name": "720p"}, {"name": "1080p"}},
							},
						},
					},
				},
				"3": []map[string]any{
					{"id": "301", "name": "DeepSeek-V3-831"},
				},
			},
		})

	case "/api/modelDetail/getAll":
		typ := r.URL.Query().Get("type")
		if typ == "3" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": []map[string]any{{"id": "pt_seg_72", "title": "通用831专用分镜7.2版"}},
			})
		} else {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": []map[string]any{{"id": "pt_mat_v1", "title": "古风漫剧人设提取模板"}},
			})
		}

	case "/api/modelDetail/getDetail":
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{
				"id": r.URL.Query().Get("id"),
				"modelFields": []map[string]any{
					{"id": "f1", "sign": "style", "label": "画风", "content": "国漫电影级"},
				},
			},
		})

	case "/api/supplierModelPrice/queryByType":
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": []map[string]any{
				{"id": "sp1", "modelId": "301", "supplierId": "88", "supplierName": "831直连文本通道", "priceList": `[{"name":"提取人设","price":"0.15"}]`},
			},
		})

	case "/api/ai/video/createVideoTask":
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		atomic.AddInt32(&f.videoTaskHits, 1)
		// First call triggers HTTP 429 AccountFlowLimitExceeded!
		if atomic.AddInt32(&f.video429Left, -1) >= 0 {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"code":429,"msg":"AccountFlowLimitExceeded: flow control limit"}`))
			return
		}
		sid := anyToString(body["senceId"])
		if sh, ok := f.shotsByID[sid]; ok {
			sh["videoUrls"] = fmt.Sprintf(`[{"id":"vid_gen_%s","status":2,"videoUrl":"%s/cdn/v2.mp4"}]`, sid, f.srv.URL)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"taskId": "vt_ok_" + sid}})

	case "/api/ai/chapter/shotRecord":
		var body struct {
			RequestID string `json:"requestId"`
			ChapterID any    `json:"chapterId"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		cid := anyToString(body.ChapterID)
		if ch, ok := f.chapters[cid]; ok {
			ch.ShotAnalysisStatus = 1
			f.segmentPolls[cid] = 1
			f.shotRecords[cid] = append(f.shotRecords[cid], map[string]any{
				"id":           "sr_new_" + cid,
				"chapterId":    cid,
				"requestId":    body.RequestID,
				"acceptedFlag": true,
				"content":      "【seq_1】独立时间轴：0-6秒\n新分镜分析结果",
			})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": true})

	case "/api/ai/chapter/batchExtractMaterial":
		var body struct {
			ChapterIDs []string `json:"chapterIds"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if len(body.ChapterIDs) > 5 {
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 400, "msg": "每批最多5章"})
			return
		}
		f.materialBatches = append(f.materialBatches, body.ChapterIDs)
		for _, id := range body.ChapterIDs {
			if ch, ok := f.chapters[id]; ok {
				ch.AnalysisStatus = 1
				f.materialPolls[id] = 1
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": true})

	case "/api/chapterMaterial/queryByType":
		typ := r.URL.Query().Get("type")
		var rows []map[string]any
		if typ == "background" {
			rows = []map[string]any{f.assetsByID["mat_bg_1"]}
		} else {
			rows = []map[string]any{f.assetsByID["mat_1"]}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"total": len(rows), "list": rows}})

	case "/api/chapterMaterial/getDetail":
		id := r.URL.Query().Get("id")
		if id == "mat_1" {
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": []map[string]any{f.assetsByID["mat_1"], f.assetsByID["mat_1_style"]}})
		} else if row, ok := f.assetsByID[id]; ok {
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": []map[string]any{row}})
		} else {
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 404, "msg": "material not found"})
		}

	case "/api/support/file/upload":
		_ = r.ParseMultipartForm(4 << 20)
		file, _, err := r.FormFile("file")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = io.ReadAll(file)
		_ = file.Close()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{"fileUrl": "https://oss.831xz.com/assets/linfeng_new_3rd.png"},
		})

	case "/api/chapterMaterial/saveOrUpdate":
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.assetSaveHits++
		id := anyToString(body["id"])
		if row, ok := f.assetsByID[id]; ok {
			row["imgs"] = body["imgs"]
			row["selectedImg"] = body["selectedImg"]
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": true})

	case "/api/chapterMaterial/queryByCreationId":
		typ := r.URL.Query().Get("type")
		if typ == "character" {
			parent := map[string]any{}
			for k, v := range f.assetsByID["mat_1"] {
				parent[k] = v
			}
			parent["styles"] = []map[string]any{f.assetsByID["mat_1_style"]}
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"total": 1, "list": []map[string]any{parent}}})
		} else {
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"total": 1, "list": []map[string]any{f.assetsByID["mat_bg_1"]}}})
		}

	default:
		http.NotFound(w, r)
	}
}

func newTestServiceWithFake831(t *testing.T, fake *fake831Server) (*Service, *membership.Engine) {
	t.Helper()
	dir := t.TempDir()
	mem, err := membership.NewEngine(dir)
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	svc, err := NewService(Config{
		DataDir:    dir,
		Mode:       "local",
		Membership: mem,
		HTTPClient: fake.srv.Client(),
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	svc.testPollInterval = 25 * time.Millisecond
	svc.testReconcileWindow = 100 * time.Millisecond
	svc.testBackoffBase = 20 * time.Millisecond
	return svc, mem
}

func TestFake831_SessionVault_PreserveExisting2AssetImages_AndAssetProcessSummary(t *testing.T) {
	fake := newFake831Server(t)
	defer fake.Close()
	svc, _ := newTestServiceWithFake831(t, fake)
	ctx := context.Background()

	// 1. Sync session -> real /api/getLoginUserInfo verification
	info, err := svc.SyncSession(ctx, "local-admin", SyncSessionRequest{
		BaseURL: fake.srv.URL,
		Token:   fake.validToken,
		Cookie:  fake.validCookie,
		Source:  "webview2_auto",
	})
	if err != nil || !info.Verified || info.AccountName != "花花测试编剧" || info.Balance != "128.50" {
		t.Fatalf("SyncSession failed: info=%+v err=%v", info, err)
	}

	// Verify session status JSON NEVER leaks raw token or cookie
	rawStatus, _ := json.Marshal(svc.GetSessionStatus(ctx, "local-admin", false))
	if strings.Contains(string(rawStatus), fake.validToken) || strings.Contains(string(rawStatus), fake.validCookie) {
		t.Fatalf("session status leaked sensitive token/cookie: %s", string(rawStatus))
	}

	// 2. Scan remote assets -> expands main card (2 existing imgs) + sub-style (0 imgs)
	cards, err := svc.ScanRemoteAssets(ctx, "local-admin", "1539", "character")
	if err != nil || len(cards) != 2 {
		t.Fatalf("ScanRemoteAssets expected 2 expanded cards (parent+style), got %d err=%v", len(cards), err)
	}
	if cards[0].ImageCount != 2 || !cards[1].IsStyle {
		t.Fatalf("unexpected remote asset cards: %+v", cards)
	}

	// 3. Upload 3rd image to mat_1 -> MUST preserve the 2 original images (total=3) AND set selectedImg == newUrl!
	pngBytes := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 0xde, 0xad, 0xbe, 0xef}
	outcomes, err := svc.UploadRemoteAssets(ctx, "local-admin", "1539", "character", []RemoteAssetUploadQueueItem{
		{
			CardID:   "mat_1",
			GroupID:  "mat_1",
			CardName: "林风",
			Category: "character",
			FileName: "角色_林风_高清.png",
			Base64:   base64.StdEncoding.EncodeToString(pngBytes),
		},
	})
	if err != nil || len(outcomes) != 1 || outcomes[0].State != "success" || !outcomes[0].Verified {
		t.Fatalf("UploadRemoteAssets failed: outcomes=%+v err=%v", outcomes, err)
	}
	if outcomes[0].TotalImageCount != 3 {
		t.Fatalf("CRITICAL BUG REGRESSION: expected 3 preserved images (2 existing + 1 appended), got %d!", outcomes[0].TotalImageCount)
	}

	// Verify on Fake 831 Server directly that old_1.png, old_2.png, AND linfeng_new_3rd.png are ALL present!
	savedImgs, err := parseAssetImgs(fake.assetsByID["mat_1"])
	if err != nil || len(savedImgs) != 3 {
		t.Fatalf("fake server asset imgs expected 3, got %d err=%v", len(savedImgs), err)
	}
	if anyToString(fake.assetsByID["mat_1"]["selectedImg"]) != "https://oss.831xz.com/assets/linfeng_new_3rd.png" {
		t.Fatalf("selectedImg mismatch: %v", fake.assetsByID["mat_1"]["selectedImg"])
	}

	// 4. Re-uploading identical image triggers SHA-256 remote dedup ("already") without calling saveOrUpdate again!
	beforeSaveHits := fake.assetSaveHits
	outcomes2, err := svc.UploadRemoteAssets(ctx, "local-admin", "1539", "character", []RemoteAssetUploadQueueItem{
		{
			CardID:   "mat_1",
			GroupID:  "mat_1",
			CardName: "林风",
			Category: "character",
			FileName: "林风.png",
			Base64:   base64.StdEncoding.EncodeToString(pngBytes),
		},
	})
	if err != nil || outcomes2[0].State != "already" || fake.assetSaveHits != beforeSaveHits {
		t.Fatalf("expected SHA-256 remote dedup skip, got %+v saveHits=%d", outcomes2, fake.assetSaveHits)
	}

	// 5. Asset process summary (/api/chapterMaterial/queryByCreationId)
	procSum, err := svc.GetRemoteAssetProcessSummary(ctx, "local-admin", "1539", "国漫写实风", "", true)
	if err != nil {
		t.Fatalf("GetRemoteAssetProcessSummary failed: %v", err)
	}
	if procSum.Characters.Parents != 1 || procSum.Characters.Styles != 1 || procSum.Characters.Ready != 1 || procSum.Characters.Missing != 1 {
		t.Fatalf("unexpected character asset process summary: %+v", procSum.Characters)
	}
	if !strings.Contains(procSum.FormattedText, "【待生图片】林风（战损造型）") {
		t.Fatalf("expected missing style in checklist, got:\n%s", procSum.FormattedText)
	}
}

func TestFake831_RealScheduledVideoGen_429Backoff_ZeroHuahuaCharge_AndRangeResumeDownload(t *testing.T) {
	fake := newFake831Server(t)
	defer fake.Close()
	svc, mem := newTestServiceWithFake831(t, fake)
	ctx := context.Background()

	_, err := svc.SyncSession(ctx, "local-admin", SyncSessionRequest{BaseURL: fake.srv.URL, Token: fake.validToken})
	if err != nil {
		t.Fatalf("SyncSession: %v", err)
	}
	uBefore, _, _, _ := mem.GetState("local-admin")
	availBefore := uBefore.TotalAvailableMicros()

	// 1. Fetch real options (/api/chapter/getAll + /api/model/queryByType)
	opts, err := svc.FetchRemoteGenerationOptions(ctx, "local-admin", "1539")
	if err != nil || len(opts.VideoModels) != 1 || opts.VideoModels[0].Name != "Seedance-2.0-Pro" {
		t.Fatalf("FetchRemoteGenerationOptions failed: opts=%+v err=%v", opts, err)
	}

	// 2. Start SCHEDULED real video generation job (120ms in the future) -> auto-starts -> hits 429 -> backs off -> succeeds!
	schedTime := time.Now().Add(120 * time.Millisecond).Format(time.RFC3339Nano)
	job, err := svc.StartRemoteGenerationJob(ctx, "local-admin", StartRemoteGenerationReq{
		CreationID:      "1539",
		WorkTitle:       "风雪断魂刀",
		TemplateID:      SupportedTemplateID,
		ModelID:         "201",
		SupplierID:      "10",
		Resolution:      "1080p",
		Ratio:           "9:16",
		StartChapter:    "1-1",
		EndChapter:      "1-1",
		Concurrency:     2,
		ScheduledAt:     schedTime,
		ContinuousRetry: true,
	})
	if err != nil {
		t.Fatalf("StartRemoteGenerationJob failed: %v", err)
	}
	if job.State != "scheduled" {
		t.Fatalf("expected initial state scheduled, got %s", job.State)
	}

	// Wait for scheduled goroutine to wake up, retry past HTTP 429, and finish!
	deadline := time.Now().Add(5 * time.Second)
	var finalJob *RemoteGenerationJob
	for time.Now().Before(deadline) {
		finalJob, _ = svc.GetRemoteGenerationJob("local-admin", job.ID)
		if finalJob != nil && finalJob.State == "complete" {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	if finalJob == nil || finalJob.State != "complete" {
		t.Fatalf("scheduled video generation job did not complete in time: %+v", finalJob)
	}
	// c1 has 3 shots: sh_1 (generated after 429 retry -> success), sh_2 (already status=2 -> skipped/success), sh_3 (10 refs -> blocked!)
	if finalJob.SuccessCount != 2 || finalJob.BlockedCount != 1 {
		t.Fatalf("expected 2 success + 1 blocked (>9 refs), got %+v", finalJob)
	}
	if atomic.LoadInt32(&fake.videoTaskHits) < 2 {
		t.Fatalf("expected >=2 real POST /api/ai/video/createVideoTask calls (1st 429 + 2nd ok), got %d", fake.videoTaskHits)
	}
	// Verify ZERO Huahua credits were deducted!
	uAfter, _, _, _ := mem.GetState("local-admin")
	if uAfter.TotalAvailableMicros() != availBefore {
		t.Fatalf("real 831 video gen must deduct 0 Huahua credits, got %d deducted", availBefore-uAfter.TotalAvailableMicros())
	}

	// 3. Real Episode Video Download: Range 206 resume after drop + MP4 header check + cross-shot SHA-256 dedup + CSV report!
	dlDir := filepath.Join(t.TempDir(), "ep_downloads")
	dlJob, err := svc.StartRemoteEpisodeDownload(ctx, "local-admin", StartRemoteEpisodeDownloadReq{
		CreationID:   "1539",
		WorkTitle:    "风雪断魂刀",
		StartChapter: "1-1",
		EndChapter:   "1-2",
		DestDir:      dlDir,
		Concurrency:  2,
	})
	if err != nil {
		t.Fatalf("StartRemoteEpisodeDownload: %v", err)
	}

	deadline = time.Now().Add(5 * time.Second)
	var finalDL *RemoteEpisodeDownloadJob
	for time.Now().Before(deadline) {
		finalDL, _ = svc.GetRemoteEpisodeDownloadJob("local-admin", dlJob.ID)
		if finalDL != nil && finalDL.State == "completed" {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if finalDL == nil || finalDL.State != "completed" {
		t.Fatalf("episode download did not complete: %+v", finalDL)
	}
	// 4 completed videos total across c1 (sh_1=v2, sh_2=v1, sh_3=v1_dup) + c2 (sh_4=v2) -> 2 unique files + 2 cross-shot SHA-256 dedup skips!
	if finalDL.DoneCount != 2 || finalDL.SkippedDupCount != 2 || finalDL.FailedCount != 0 {
		t.Fatalf("expected 2 unique MP4s + 2 SHA-256 dedup skips, got done=%d dup=%d fail=%d items=%+v",
			finalDL.DoneCount, finalDL.SkippedDupCount, finalDL.FailedCount, finalDL.Items)
	}
	if atomic.LoadInt32(&fake.rangeHits) < 1 {
		t.Fatalf("expected HTTP Range 206 resume after simulated TCP drop, got rangeHits=%d", fake.rangeHits)
	}
	if _, err := os.Stat(finalDL.ReportPath); err != nil {
		t.Fatalf("expected CSV download verification report at %s: %v", finalDL.ReportPath, err)
	}
}

func TestFake831_3in1BatchAnalysis_DurationRecovery_SegmentShotRecord_And5ChapterMaterial(t *testing.T) {
	fake := newFake831Server(t)
	defer fake.Close()
	svc, _ := newTestServiceWithFake831(t, fake)
	ctx := context.Background()

	_, _ = svc.SyncSession(ctx, "local-admin", SyncSessionRequest{BaseURL: fake.srv.URL, Token: fake.validToken})

	// 1. Duration analysis with 6-way concurrent fetch + shotRecordList truncation recovery (sh_2 -> 7.5s!)
	sum, err := svc.RunRemoteDurationAnalysis(ctx, "local-admin", RemoteDurationAnalysisReq{
		CreationID:       "1539",
		TemplateID:       SupportedTemplateID,
		MinutesPerPerson: 30,
		StartChapter:     "1-1",
		EndChapter:       "1-2",
	})
	if err != nil {
		t.Fatalf("RunRemoteDurationAnalysis: %v", err)
	}
	// c1: 6 + 7.5 (recovered!) + 5 = 18.5s; c2: 8.5s -> total = 27.0s, 0 missing!
	if sum.TotalSeconds != 27.0 || sum.MissingShots != 0 {
		t.Fatalf("expected 27.0s total (including recovered 7.5s) and 0 missing, got total=%v missing=%d notes=%v",
			sum.TotalSeconds, sum.MissingShots, sum.PendingReviewNotes)
	}

	// 2. Segment storyboard analysis (/api/modelDetail/getAll?type=3 + getDetail + POST /api/ai/chapter/shotRecord)
	segOpts, err := svc.ScanRemoteSegmentOptions(ctx, "local-admin", "1539")
	if err != nil || len(segOpts.Prompts) != 1 {
		t.Fatalf("ScanRemoteSegmentOptions failed: %+v err=%v", segOpts, err)
	}
	fields, err := svc.FetchRemotePromptFields(ctx, "local-admin", segOpts.Prompts[0].ID)
	if err != nil || len(fields) != 1 || fields[0].Sign != "style" {
		t.Fatalf("FetchRemotePromptFields failed: %+v err=%v", fields, err)
	}
	segJob, err := svc.StartRemoteSegmentJob(ctx, "local-admin", StartRemoteSegmentJobReq{
		CreationID:  "1539",
		PromptID:    segOpts.Prompts[0].ID,
		ModelID:     segOpts.Models[0].ID,
		SupplierID:  segOpts.Suppliers[0].SupplierID,
		ModelFields: fields,
	})
	if err != nil {
		t.Fatalf("StartRemoteSegmentJob: %v", err)
	}
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		segJob, _ = svc.GetRemoteSegmentJob("local-admin", segJob.ID)
		if segJob != nil && segJob.State == "completed" {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if segJob.State != "completed" || segJob.Submitted != 1 || segJob.Completed != 1 {
		t.Fatalf("expected 1 eligible chapter (c1 with analysisStatus=2) submitted & completed, got %+v", segJob)
	}

	// 3. Batch extract material (7 chapters in creation 2001 -> MUST split into 2 batches: 5 + 2!)
	matOpts, err := svc.ScanRemoteMaterialOptions(ctx, "local-admin", "2001")
	if err != nil || len(matOpts.Chapters) != 7 {
		t.Fatalf("ScanRemoteMaterialOptions failed: %+v err=%v", matOpts, err)
	}
	matJob, err := svc.StartRemoteMaterialJob(ctx, "local-admin", StartRemoteMaterialJobReq{
		CreationID: "2001",
		PromptID:   matOpts.Prompts[0].ID,
		ModelID:    matOpts.Models[0].ID,
		SupplierID: matOpts.Suppliers[0].SupplierID,
		Mode:       "all",
	})
	if err != nil {
		t.Fatalf("StartRemoteMaterialJob: %v", err)
	}
	deadline = time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		matJob, _ = svc.GetRemoteMaterialJob("local-admin", matJob.ID)
		if matJob != nil && matJob.State == "completed" {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if matJob.State != "completed" || matJob.Submitted != 7 || matJob.Completed != 7 {
		t.Fatalf("expected 7 chapters extracted in <=5 batches, got %+v", matJob)
	}
	if len(fake.materialBatches) != 2 || len(fake.materialBatches[0]) != 5 || len(fake.materialBatches[1]) != 2 {
		t.Fatalf("expected strictly [5, 2] batch sizes, got %v", fake.materialBatches)
	}
}

func TestFake831_DocxGhostSceneSkip_ExactWordCount_BlankAudit_ContinueMode_UpdateFallback_AndWordExport50WordRetry(t *testing.T) {
	fake := newFake831Server(t)
	defer fake.Close()
	svc, _ := newTestServiceWithFake831(t, fake)
	ctx := context.Background()
	_, _ = svc.SyncSession(ctx, "local-admin", SyncSessionRequest{BaseURL: fake.srv.URL, Token: fake.validToken})

	// 1. Build a .docx containing ghost scenes inside <w:vanish/>, <w:del>, and <w:moveFrom> — all MUST be skipped!
	var ghostDocx bytes.Buffer
	zw := zip.NewWriter(&ghostDocx)
	wDoc, _ := zw.Create("word/document.xml")
	_, _ = io.WriteString(wDoc, `<?xml version="1.0" encoding="UTF-8"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>
  <w:p><w:r><w:t>场次：1-01</w:t></w:r></w:p>
  <w:p><w:r><w:t>林风：真实可见正文第一场。</w:t></w:r><w:r><w:rPr><w:vanish/></w:rPr><w:t>场次：1-01 隐藏幽灵场次</w:t></w:r></w:p>
  <w:p><w:del><w:r><w:delText>场次：1-01 修订删除幽灵场次</w:delText></w:r></w:del></w:p>
  <w:p><w:moveFrom><w:r><w:t>场次：1-01 移动原位幽灵场次</w:t></w:r></w:moveFrom></w:p>
  <w:p><w:r><w:t>场次：1-02</w:t></w:r></w:p>
  <w:p><w:r><w:t>`+strings.Repeat("风雪破庙拔刀相向，刀锋寒光四射。", 120)+`</w:t></w:r></w:p>
</w:body></w:document>`)
	_ = zw.Close()

	parsed, decoded, err := svc.ParseRemoteScript(ParseRemoteScriptReq{
		FileName:   "ghost_test.docx",
		FileBase64: base64.StdEncoding.EncodeToString(ghostDocx.Bytes()),
	})
	if err != nil {
		t.Fatalf("ParseRemoteScript(.docx with vanish/del/moveFrom) failed: %v", err)
	}
	if strings.Contains(decoded, "幽灵场次") {
		t.Fatalf("ghost scene text leaked out of vanish/del/moveFrom: %s", decoded)
	}
	// 1-2 has ~1920 Chinese chars (>1500) -> MUST auto-split into 1-2-1 and 1-2-2 each <=1500!
	if parsed.Stats.SourceUnits != 2 || parsed.Stats.OutputChapters != 3 || parsed.Stats.SplitUnits != 1 {
		t.Fatalf("expected 2 units -> 3 output chapters (1-1, 1-2-1, 1-2-2), got stats=%+v", parsed.Stats)
	}
	for _, ch := range parsed.Chapters {
		if ch.WordCount > 1500 || ch.WordCount <= 0 {
			t.Fatalf("balanced split violated 1500-word limit: %+v", ch)
		}
	}

	// Duplicate scene marker MUST be rejected!
	if _, _, err := svc.ParseRemoteScript(ParseRemoteScriptReq{
		RawText: "场次：1-01\n正文一。\n场次：1-01\n重复场次。",
	}); err == nil || !strings.Contains(err.Error(), "重复场次") {
		t.Fatalf("expected duplicate scene marker error, got %v", err)
	}

	// 2. Normal upload to non-blank work 3002 (has 第1章 + 1-1) MUST be blocked by blank-first-chapter audit!
	if _, err := svc.UploadScriptToRemote831(ctx, "local-admin", UploadRemoteScriptReq{
		CreationID:   "3002",
		Chapters:     parsed.Chapters,
		ContinueMode: false,
	}); err == nil || !strings.Contains(err.Error(), "必须恰好仅有“第1章”") {
		t.Fatalf("expected blank-first-chapter audit rejection on work 3002, got %v", err)
	}

	// 3. Continue mode on work 3002 (already has 1-1) -> skips 1-1, uploads ONLY 1-2-1 & 1-2-2!
	contRes, err := svc.UploadScriptToRemote831(ctx, "local-admin", UploadRemoteScriptReq{
		CreationID:   "3002",
		Chapters:     parsed.Chapters,
		ContinueMode: true,
	})
	if err != nil || contRes.SkippedCount != 1 || contRes.UploadedCount != 2 || contRes.VerifiedCount != 2 {
		t.Fatalf("continue mode upload failed: res=%+v err=%v", contRes, err)
	}

	// 4. Normal upload to blank work 3001 (ONLY 第1章) with simulated corrupt add -> triggers /api/chapter/update fallback!
	fake.corruptAddOnce = true
	blankRes, err := svc.UploadScriptToRemote831(ctx, "local-admin", UploadRemoteScriptReq{
		CreationID:   "3001",
		Chapters:     parsed.Chapters,
		ContinueMode: false,
	})
	if err != nil || blankRes.UploadedCount != 3 || blankRes.VerifiedCount != 3 || blankRes.FallbackCount != 1 || fake.updateCalled != 1 {
		t.Fatalf("blank upload with /chapter/update fallback failed: res=%+v updateCalled=%d err=%v", blankRes, fake.updateCalled, err)
	}

	// 5. One-click remote script download -> 50-word tolerance retry on c2 + natural sort (1-1, 1-2, 1-10) + valid Word .docx!
	docxBytes, fname, ctype, err := svc.ExportRemoteScript(ctx, "local-admin", RemoteScriptExportReq{
		CreationID: "1539",
		WorkTitle:  "风雪断魂刀",
		Format:     "docx",
	})
	if err != nil {
		t.Fatalf("ExportRemoteScript(docx) failed: %v", err)
	}
	if !strings.HasSuffix(fname, ".docx") || !strings.Contains(ctype, "wordprocessingml") {
		t.Fatalf("unexpected docx metadata: fname=%q ctype=%q", fname, ctype)
	}
	if fake.detailReadCount["c2"] < 2 {
		t.Fatalf("expected 50-word tolerance retry to re-fetch truncated c2, got %d reads", fake.detailReadCount["c2"])
	}
	// Unzip and verify Heading1 + SimHei + A4 page margins + natural order (1-1 before 1-2 before 1-10)!
	zr, err := zip.NewReader(bytes.NewReader(docxBytes), int64(len(docxBytes)))
	if err != nil {
		t.Fatalf("exported .docx is not valid zip: %v", err)
	}
	var docXML, stylesXML string
	for _, zf := range zr.File {
		rc, _ := zf.Open()
		b, _ := io.ReadAll(rc)
		_ = rc.Close()
		if zf.Name == "word/document.xml" {
			docXML = string(b)
		} else if zf.Name == "word/styles.xml" {
			stylesXML = string(b)
		}
	}
	if !strings.Contains(docXML, `w:val="Heading1"`) || !strings.Contains(docXML, `SimHei`) || !strings.Contains(docXML, `w:w="11906"`) || !strings.Contains(stylesXML, `Heading1`) {
		t.Fatalf("exported Word .docx missing Heading1/SimHei/A4 layout")
	}
	idx1 := strings.Index(docXML, ">1-1<")
	idx2 := strings.Index(docXML, ">1-2<")
	idx10 := strings.Index(docXML, ">1-10<")
	if !(idx1 >= 0 && idx2 > idx1 && idx10 > idx2) {
		t.Fatalf("expected natural chapter order 1-1 < 1-2 < 1-10 inside docx, got indices %d %d %d", idx1, idx2, idx10)
	}
	if !strings.Contains(docXML, "第二场决战开始") {
		t.Fatalf("expected full retried c2 body inside exported Word .docx")
	}
}

func TestFake831_RegisterRemote831Routes_HTTPIntegration(t *testing.T) {
	fake := newFake831Server(t)
	defer fake.Close()
	svc, _ := newTestServiceWithFake831(t, fake)

	mux := http.NewServeMux()
	authCalls := 0
	svc.RegisterRemote831Routes(mux, func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			authCalls++
			next(w, r)
		}
	})
	apiSrv := httptest.NewServer(mux)
	defer apiSrv.Close()

	// 1. POST /api/v1/831/session/sync
	syncBody, _ := json.Marshal(map[string]any{
		"baseUrl": fake.srv.URL,
		"token":   fake.validToken,
		"cookie":  fake.validCookie,
		"source":  "webview2_auto",
	})
	resp, err := http.Post(apiSrv.URL+"/api/v1/831/session/sync", "application/json", bytes.NewReader(syncBody))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/v1/831/session/sync failed: resp=%+v err=%v", resp, err)
	}
	_ = resp.Body.Close()

	// 2. GET /api/v1/831/remote/works
	resp2, err := http.Get(apiSrv.URL + "/api/v1/831/remote/works")
	if err != nil || resp2.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/831/remote/works failed: resp=%+v err=%v", resp2, err)
	}
	rawWorks, _ := io.ReadAll(resp2.Body)
	_ = resp2.Body.Close()
	if !strings.Contains(string(rawWorks), "风雪断魂刀·真实在线库") {
		t.Fatalf("unexpected remote works response: %s", string(rawWorks))
	}

	// 3. GET /api/v1/831/remote/scripts/export?creationId=1539&format=docx
	resp3, err := http.Get(apiSrv.URL + "/api/v1/831/remote/scripts/export?creationId=1539&format=docx")
	if err != nil || resp3.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/831/remote/scripts/export failed: resp=%+v err=%v", resp3, err)
	}
	rawDocx, _ := io.ReadAll(resp3.Body)
	_ = resp3.Body.Close()
	if len(rawDocx) < 100 || rawDocx[0] != 'P' || rawDocx[1] != 'K' {
		t.Fatalf("expected valid ZIP .docx bytes from HTTP export route, got %d bytes", len(rawDocx))
	}
	if authCalls != 3 {
		t.Fatalf("expected authWrap invoked on all 3 requests, got %d", authCalls)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

func TestFake831_EpisodeChaptersSummary_AndSelectedChaptersDownload(t *testing.T) {
	fake := newFake831Server(t)
	defer fake.Close()
	svc, _ := newTestServiceWithFake831(t, fake)

	mux := http.NewServeMux()
	svc.RegisterRemote831Routes(mux, nil)
	apiSrv := httptest.NewServer(mux)
	defer apiSrv.Close()

	// 1. Sync session to fake 831 server
	syncBody, _ := json.Marshal(map[string]any{
		"baseUrl": fake.srv.URL,
		"token":   fake.validToken,
		"cookie":  fake.validCookie,
		"source":  "webview2_auto",
	})
	resp, err := http.Post(apiSrv.URL+"/api/v1/831/session/sync", "application/json", bytes.NewReader(syncBody))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("session sync failed: resp=%+v err=%v", resp, err)
	}
	_ = resp.Body.Close()

	// 2. POST /api/v1/831/remote/episodes/chapters -> returns naturally sorted per-episode summaries
	chapReq, _ := json.Marshal(map[string]any{"creationId": "1539"})
	chapResp, err := http.Post(apiSrv.URL+"/api/v1/831/remote/episodes/chapters", "application/json", bytes.NewReader(chapReq))
	if err != nil || chapResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /episodes/chapters failed: resp=%+v err=%v", chapResp, err)
	}
	var chapPayload struct {
		OK              bool                          `json:"ok"`
		Chapters        []RemoteEpisodeChapterSummary `json:"chapters"`
		TotalReadyCount int                           `json:"totalReadyCount"`
		TotalShotCount  int                           `json:"totalShotCount"`
	}
	if err := json.NewDecoder(chapResp.Body).Decode(&chapPayload); err != nil {
		t.Fatalf("decode chapters summary: %v", err)
	}
	_ = chapResp.Body.Close()

	if !chapPayload.OK || len(chapPayload.Chapters) != 3 {
		t.Fatalf("expected 3 chapters (1-1, 1-2, 1-10), got %+v", chapPayload)
	}
	if chapPayload.Chapters[0].Name != "1-1" || chapPayload.Chapters[0].ReadyCount != 1 || chapPayload.Chapters[0].TotalCount != 3 || chapPayload.Chapters[0].TotalSizeEstimate <= 0 {
		t.Fatalf("unexpected 1-1 summary: %+v", chapPayload.Chapters[0])
	}
	if chapPayload.Chapters[1].Name != "1-2" || chapPayload.Chapters[1].ReadyCount != 2 || chapPayload.Chapters[1].TotalCount != 2 {
		t.Fatalf("unexpected 1-2 summary: %+v", chapPayload.Chapters[1])
	}
	if chapPayload.Chapters[2].Name != "1-10" || chapPayload.Chapters[2].ReadyCount != 0 || chapPayload.Chapters[2].TotalSizeEstimate != 0 {
		t.Fatalf("unexpected 1-10 summary: %+v", chapPayload.Chapters[2])
	}
	if chapPayload.TotalReadyCount != 3 {
		t.Fatalf("expected totalReadyCount=3, got %d", chapPayload.TotalReadyCount)
	}

	// 3. POST /api/v1/831/remote/episodes/download with explicit selectedChapters: ["1-1"] -> ONLY downloads chapter 1-1!
	dlDir := filepath.Join(t.TempDir(), "selected_only")
	dlReq, _ := json.Marshal(map[string]any{
		"creationId":       "1539",
		"workTitle":        "风雪断魂刀",
		"selectedChapters": []string{"1-1"},
		"destDir":          dlDir,
		"concurrency":      2,
	})
	dlResp, err := http.Post(apiSrv.URL+"/api/v1/831/remote/episodes/download", "application/json", bytes.NewReader(dlReq))
	if err != nil || dlResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /episodes/download(selectedChapters) failed: resp=%+v err=%v", dlResp, err)
	}
	var dlPayload struct {
		OK  bool                      `json:"ok"`
		Job *RemoteEpisodeDownloadJob `json:"job"`
	}
	if err := json.NewDecoder(dlResp.Body).Decode(&dlPayload); err != nil || dlPayload.Job == nil {
		t.Fatalf("decode download job: %v", err)
	}
	_ = dlResp.Body.Close()

	if dlPayload.Job.TotalCount != 1 {
		t.Fatalf("expected exactly 1 video from selected chapter 1-1, got %d (%+v)", dlPayload.Job.TotalCount, dlPayload.Job.Items)
	}

	deadline := time.Now().Add(4 * time.Second)
	var finalJob *RemoteEpisodeDownloadJob
	for time.Now().Before(deadline) {
		finalJob, _ = svc.GetRemoteEpisodeDownloadJob("local-admin", dlPayload.Job.ID)
		if finalJob != nil && finalJob.State == "completed" {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if finalJob == nil || finalJob.State != "completed" || finalJob.DoneCount != 1 || finalJob.FailedCount != 0 {
		t.Fatalf("selectedChapters download did not complete cleanly: %+v", finalJob)
	}
	if finalJob.Items[0].ChapterName != "1-1" {
		t.Fatalf("expected downloaded item from chapter 1-1 only, got %+v", finalJob.Items[0])
	}
	if _, err := os.Stat(finalJob.Items[0].DestPath); err != nil {
		t.Fatalf("expected downloaded MP4 on disk at %s: %v", finalJob.Items[0].DestPath, err)
	}
}

func TestLiveClient_DualDomainFailover_DirectProxyBypass_AndFriendlyChineseTLSDiagnosis(t *testing.T) {
	ctx := context.Background()

	// 1. Verify default LiveClient origin is https://w2.831xz.com with fallback https://www.831xz.com,
	//    DirectHTTPClient (Proxy:nil), and PhysicalLANDirectHTTPClient (TUN bypass).
	defCli := NewLiveClient("", nil)
	if defCli.BaseOrigin != "https://w2.831xz.com" {
		t.Fatalf("expected default BaseOrigin=%s, got %s", Primary831Origin, defCli.BaseOrigin)
	}
	if len(defCli.FallbackOrigins) != 1 || defCli.FallbackOrigins[0] != "https://www.831xz.com" {
		t.Fatalf("expected fallback [%s], got %v", Fallback831Origin, defCli.FallbackOrigins)
	}
	if defCli.DirectHTTPClient == nil {
		t.Fatalf("expected non-nil DirectHTTPClient for Proxy:nil direct retry")
	}
	if tr, ok := defCli.DirectHTTPClient.Transport.(*http.Transport); !ok || tr.Proxy != nil {
		t.Fatalf("expected DirectHTTPClient transport with Proxy == nil")
	}
	if defCli.PhysicalLANDirectHTTPClient == nil {
		t.Fatalf("expected non-nil PhysicalLANDirectHTTPClient for physical NIC TUN bypass")
	}

	wwwCli := NewLiveClient("https://www.831xz.com", nil)
	if wwwCli.BaseOrigin != Fallback831Origin || len(wwwCli.FallbackOrigins) != 1 || wwwCli.FallbackOrigins[0] != Primary831Origin {
		t.Fatalf("expected www client to failover to w2, got base=%s fallbacks=%v", wwwCli.BaseOrigin, wwwCli.FallbackOrigins)
	}

	okJSONResp := func(req *http.Request, workName string) *http.Response {
		body := fmt.Sprintf(`{"code":0,"data":{"list":[{"id":"9001","creationName":%q}]}}`, workName)
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(body)),
			Request:    req,
		}
	}

	// 2. TUN / proxy TLS reset -> PhysicalLANDirectHTTPClient succeeds immediately on w2.831xz.com!
	var proxyHits, lanHits atomic.Int32
	cliDirect := NewLiveClient("https://w2.831xz.com", &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			proxyHits.Add(1)
			return nil, errors.New("tls: handshake failure: wsarecv: An existing connection was forcibly closed by the remote host")
		}),
	})
	cliDirect.PhysicalLANDirectHTTPClient = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			lanHits.Add(1)
			if req.URL.Host == "w2.831xz.com" {
				return okJSONResp(req, "物理网卡直连成功剧"), nil
			}
			return nil, errors.New("unexpected host")
		}),
	}
	worksDirect, err := cliDirect.FetchWorks(ctx, "Bearer tok")
	if err != nil || len(worksDirect) != 1 || worksDirect[0].Name != "物理网卡直连成功剧" {
		t.Fatalf("expected PhysicalLANDirectHTTPClient retry to succeed, works=%+v err=%v", worksDirect, err)
	}
	if proxyHits.Load() != 1 || lanHits.Load() != 1 {
		t.Fatalf("expected 1 default hit + 1 physical LAN hit, got default=%d lan=%d", proxyHits.Load(), lanHits.Load())
	}

	// 3. Dual-domain failover: w2.831xz.com fails TLS reset on default & direct -> automatically fails over to www.831xz.com!
	var visitedHosts []string
	var hostMu sync.Mutex
	failoverRT := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		hostMu.Lock()
		visitedHosts = append(visitedHosts, req.URL.Host)
		hostMu.Unlock()
		if req.URL.Host == "w2.831xz.com" {
			return nil, errors.New("remote error: tls: handshake failure")
		}
		if req.URL.Host == "www.831xz.com" {
			return okJSONResp(req, "备用线路容灾成功剧"), nil
		}
		return nil, errors.New("unexpected host: " + req.URL.Host)
	})
	cliFailover := NewLiveClient("https://w2.831xz.com", &http.Client{Transport: failoverRT})
	cliFailover.DirectHTTPClient = &http.Client{Transport: failoverRT}
	worksFailover, err := cliFailover.FetchWorks(ctx, "Bearer tok")
	if err != nil || len(worksFailover) != 1 || worksFailover[0].Name != "备用线路容灾成功剧" {
		t.Fatalf("expected w2 -> www failover to succeed, works=%+v err=%v hosts=%v", worksFailover, err, visitedHosts)
	}

	// 4. Reverse failover: www.831xz.com fails TLS reset -> automatically fails over to w2.831xz.com!
	revRT := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host == "www.831xz.com" {
			return nil, errors.New("EOF")
		}
		if req.URL.Host == "w2.831xz.com" {
			return okJSONResp(req, "主站回切成功剧"), nil
		}
		return nil, errors.New("unexpected host")
	})
	cliRev := NewLiveClient("https://www.831xz.com", &http.Client{Transport: revRT})
	cliRev.DirectHTTPClient = &http.Client{Transport: revRT}
	worksRev, err := cliRev.FetchWorks(ctx, "Bearer tok")
	if err != nil || len(worksRev) != 1 || worksRev[0].Name != "主站回切成功剧" {
		t.Fatalf("expected www -> w2 reverse failover to succeed, works=%+v err=%v", worksRev, err)
	}

	// 5. All domains + direct fail TLS handshake -> returns actionable Chinese Network831Error + HTTP 502 with TLS_HANDSHAKE_FAILED
	allFailRT := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return nil, errors.New("read tcp 127.0.0.1:1234->198.18.0.5:443: wsarecv: An existing connection was forcibly closed by the remote host")
	})
	cliAllFail := NewLiveClient("https://w2.831xz.com", &http.Client{Transport: allFailRT})
	cliAllFail.DirectHTTPClient = &http.Client{Transport: allFailRT}
	_, tlsErr := cliAllFail.FetchWorks(ctx, "Bearer tok")
	if tlsErr == nil {
		t.Fatalf("expected friendly Chinese TLS error when all lines fail")
	}
	var net831 *Network831Error
	if !errors.As(tlsErr, &net831) || net831.Code != ErrorCodeTLSHandshakeFailed {
		t.Fatalf("expected *Network831Error(TLS_HANDSHAKE_FAILED), got %T %v", tlsErr, tlsErr)
	}
	for _, kw := range []string{"TLS 握手被重置", "网络代理/TUN", "831xz.com", "直连", "www.831xz.com"} {
		if !strings.Contains(tlsErr.Error(), kw) {
			t.Fatalf("expected Chinese diagnostic error to contain %q, got %q", kw, tlsErr.Error())
		}
	}

	rec := httptest.NewRecorder()
	writeRemoteErr(rec, tlsErr)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("expected HTTP 502 for TLS network error, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), ErrorCodeTLSHandshakeFailed) || !strings.Contains(rec.Body.String(), "TLS 握手被重置") {
		t.Fatalf("unexpected writeRemoteErr response: %s", rec.Body.String())
	}

	// 6. Verify ipconfig /all parser extracts real physical Ethernet DNS (multiline) while skipping Meta TUN & Hyper-V
	sampleIPConfig := `
Unknown adapter Meta:
   Description . . . . . . . . . . . : Meta Tunnel
   IPv4 Address. . . . . . . . . . . : 198.18.0.1(Preferred)
   Default Gateway . . . . . . . . . : 198.18.0.2
   DNS Servers . . . . . . . . . . . : 198.18.0.2

Ethernet adapter Ethernet:
   Description . . . . . . . . . . . : Realtek Gaming 2.5GbE Family Controller
   IPv4 Address. . . . . . . . . . . : 192.168.110.26(Preferred)
   Default Gateway . . . . . . . . . : 192.168.110.1
   DNS Servers . . . . . . . . . . . : fe80::1%9
                                       192.168.110.1
   NetBIOS over Tcpip. . . . . . . . : Enabled
`
	metaMap := parseIPconfigAllOutput(sampleIPConfig)
	ethMeta, ok := metaMap["192.168.110.26"]
	if !ok || len(ethMeta.Gateways) != 1 || ethMeta.Gateways[0].String() != "192.168.110.1" {
		t.Fatalf("expected physical gateway 192.168.110.1, got %+v", ethMeta)
	}
	if len(ethMeta.DNSServers) != 1 || ethMeta.DNSServers[0].String() != "192.168.110.1" {
		t.Fatalf("expected multiline IPv4 DNS 192.168.110.1, got %+v", ethMeta.DNSServers)
	}
	if metaTun, exists := metaMap["198.18.0.1"]; exists && len(metaTun.DNSServers) > 0 {
		t.Fatalf("expected 198.18.0.2 TUN DNS to be filtered out, got %+v", metaTun.DNSServers)
	}
}
