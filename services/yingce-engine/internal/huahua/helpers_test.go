package huahua_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"

	"yingce/backend/internal/database"
	"yingce/backend/internal/handler"
	"yingce/backend/internal/huahua"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const testSecret = "hhsso_test_secret_0123456789"

type testEngine struct {
	t      *testing.T
	db     *gorm.DB
	svc    *service.Service
	bridge *huahua.Bridge
	router *gin.Engine
}

// newTestEngine 按 cmd/server/main.go 的顺序组装一个完整的引擎路由（SQLite 临时库）。
func newTestEngine(t *testing.T) *testEngine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	t.Setenv(huahua.EnvSSOSecret, testSecret)
	t.Setenv("CANVAS_ALLOW_PRIVATE_UPSTREAMS", "true")
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1,localhost")
	// 官方插件包（*.yingce-plugin）在仓库的 plugins/huahua-canvas-packages（上游 plugin-packages）。
	pluginDir, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "plugins", "huahua-canvas-packages"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CANVAS_OFFICIAL_PLUGIN_DIR", pluginDir)
	dir := t.TempDir()
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(dir, "engine.db"), DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	svc := service.New(repository.New(db), dir)
	t.Cleanup(func() { _ = svc.Close() })
	if err := svc.EnsureSystemChannelModels(); err != nil {
		t.Fatal(err)
	}
	if err := svc.EnsureDefaultUserGroup(); err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	bridge, err := huahua.Mount(r, db, svc)
	if err != nil {
		t.Fatal(err)
	}
	if bridge == nil {
		t.Fatal("bridge should be enabled when secret is set")
	}
	handler.ConfigureRuntime(svc)
	api := r.Group("/api")
	api.GET("/health/live", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"code": 0, "data": gin.H{"status": "ok"}, "msg": "ok"})
	})
	handler.RegisterCanvasAPI(api, svc)
	r.NoRoute(handler.SystemProxyNoRouteHandler(svc))
	return &testEngine{t: t, db: db, svc: svc, bridge: bridge, router: r}
}

type actor struct {
	uid, username, display, role string
}

var (
	alice = actor{uid: "u_alice", username: "alice", display: "爱丽丝 Alice", role: "user"}
	boss  = actor{uid: "u_boss", username: "boss", display: "花花站长", role: "admin"}
)

func (a actor) headers() http.Header {
	h := http.Header{}
	h.Set(huahua.HeaderSSOSecret, testSecret)
	h.Set(huahua.HeaderUserID, a.uid)
	h.Set(huahua.HeaderUsername, url.QueryEscape(a.username))
	h.Set(huahua.HeaderDisplayName, url.QueryEscape(a.display))
	h.Set(huahua.HeaderRole, a.role)
	return h
}

type response struct {
	Status int
	Code   int             `json:"code"`
	Msg    string          `json:"msg"`
	Data   json.RawMessage `json:"data"`
	Raw    string
}

func (e *testEngine) do(method, path string, headers http.Header, body any) response {
	e.t.Helper()
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			e.t.Fatal(err)
		}
		reader = bytes.NewReader(encoded)
	}
	req := httptest.NewRequest(method, path, reader)
	for k, vs := range headers {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	out := response{Status: rec.Code, Raw: rec.Body.String()}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out
}

func (r response) decode(t *testing.T, dst any) {
	t.Helper()
	if err := json.Unmarshal(r.Data, dst); err != nil {
		t.Fatalf("decode %s: %v", r.Raw, err)
	}
}

func secretOnly() http.Header {
	h := http.Header{}
	h.Set(huahua.HeaderSSOSecret, testSecret)
	return h
}

func sampleSync() huahua.SyncRequest {
	return huahua.SyncRequest{
		ChannelName:    huahua.DefaultChannelName,
		GatewayBaseURL: "http://127.0.0.1:18321/api/v1/yingce/official-gateway/v1",
		GatewayAPIKey:  "hhgw_test_gateway_key",
		Models: []huahua.SyncModel{
			{ModelKey: "gpt-4.1", DisplayName: "GPT-4.1 官方旗舰文本", Capability: "text", BillingMode: "token", InputTokenPriceMicrocredits: 2_000_000, OutputTokenPriceMicrocredits: 4_000_000},
			{ModelKey: "gpt-image-1", DisplayName: "GPT-Image-1 影视分镜生图", Capability: "image", BillingMode: "fixed_request", UnitPriceMicrocredits: 4_000_000},
			{ModelKey: "doubao-seedance-2.0", DisplayName: "即梦 Seedance 2.0 动态视频", Capability: "video", BillingMode: "per_second", UnitPriceMicrocredits: 5_000_000},
			{ModelKey: "gpt-4o-mini-tts", DisplayName: "花花官方多情感配音 TTS", Capability: "audio", BillingMode: "fixed_request", UnitPriceMicrocredits: 2_000_000},
		},
	}
}
