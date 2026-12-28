package huahua

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Bridge 是花花对接层的运行时对象。
type Bridge struct {
	cfg Config
	db  *gorm.DB
	svc *service.Service

	// userMu 串行化“建用户/建会话”的慢路径，避免同一账号并发首请求重复建号。
	userMu  sync.Mutex
	cacheMu sync.Mutex
	cache   map[string]*ssoEntry

	// syncMu 串行化官方渠道同步；core-engine 会在启动和每 20 秒的活跃请求后重复调用。
	syncMu   sync.Mutex
	lastSync *SyncResult

	// HC-06：花花账本（core-engine 官方网关）地址与 Key，来自最近一次同步；ledgerHTTP 为空时用默认客户端。
	ledgerMu   sync.RWMutex
	ledgerBase string
	ledgerKey  string
	ledgerHTTP *http.Client

	// teams 记录每个花花账号上次同步的团队头（HC-09，见 teams.go）。
	teams teamState

	// legacy 是旧版画布数据迁移的状态（HC-20，见 legacy.go）。
	legacy legacyState

	now func() time.Time
}

// New 创建对接层。cfg 未启用时返回 (nil, nil)，调用方据此保持上游原样行为。
func New(db *gorm.DB, svc *service.Service, cfg Config) (*Bridge, error) {
	if !cfg.Enabled() {
		return nil, nil
	}
	if db == nil || svc == nil {
		return nil, errors.New("花花对接层缺少数据库或服务")
	}
	b := &Bridge{cfg: cfg, db: db, svc: svc, cache: map[string]*ssoEntry{}, now: time.Now}
	if err := b.Bootstrap(); err != nil {
		return nil, err
	}
	svc.SetAgentChargeQuoter(b.quoteAgentCharge)  // HC-13
	svc.SetGatewayActorSigner(b.signGatewayActor) // HC-21
	svc.SetTeamChargeQuoter(b.quoteTeamCharge)    // HC-21
	return b, nil
}

// Bootstrap 在引擎启动时准备内部管理员、花花用户分组，并把功能开关锁定为花花模式。可重复调用。
func (b *Bridge) Bootstrap() error {
	if _, err := b.systemActor(); err != nil {
		return fmt.Errorf("准备花花内部管理员失败：%w", err)
	}
	if _, err := b.ensureUserGroup(""); err != nil {
		return fmt.Errorf("准备花花用户分组失败：%w", err)
	}
	if err := b.EnforceFeatureLockdown(); err != nil {
		return fmt.Errorf("锁定功能开关失败：%w", err)
	}
	if err := b.migrateTeamTables(); err != nil {
		return fmt.Errorf("准备花花团队映射表失败：%w", err)
	}
	if err := b.migrateLegacyTables(); err != nil {
		return fmt.Errorf("准备旧版数据迁移表失败：%w", err)
	}
	if err := b.seedBrand(); err != nil {
		// 品牌只影响展示，失败不阻止启动。
		slog.Warn("huahua brand seed failed", "error", err)
	}
	return nil
}

// BrandName / BrandSlug 是用户可见的产品名（内部名 yingce-* 不变）。
const (
	BrandName = "花花画布"
	BrandSlug = "huahua-canvas"
)

// LogoURL 是花花画布的默认 Logo（HC-04 前端静态包里的花花小猫）。
const LogoURL = "/yingce-canvas/brand/huahua-logo-128.png"

// upstreamAgentName 是上游外观里画布助手的默认名。
const upstreamAgentName = "影策"

// upstreamDefaultLogoURL 是上游没上传 Logo 时返回的默认地址。
const upstreamDefaultLogoURL = "/logo.svg"

// servePublicAppearance 与上游 GET /api/public/appearance 相同，只把上游默认 Logo 换成花花小猫；
// 站长上传过的 Logo 原样返回。
func (b *Bridge) servePublicAppearance(c *gin.Context) {
	setting, err := b.svc.Appearance()
	if err != nil || setting == nil {
		c.Next()
		return
	}
	value := *setting
	if value.LogoURL == "" || value.LogoURL == upstreamDefaultLogoURL {
		value.LogoURL = LogoURL
	}
	if value.DarkLogoURL == "" || value.DarkLogoURL == upstreamDefaultLogoURL {
		value.DarkLogoURL = LogoURL
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"code": service.CodeOK, "data": gin.H{"appearance": value}, "msg": "ok"})
	c.Abort()
}

// seedBrand 准备花花外观：
//   - 外观从未配置过时，品牌改为「花花画布 / huahua-canvas」，并把默认皮肤设为「花花」；
//   - 皮肤库里没有「花花」皮肤时补上（站长删掉后下次启动会补回，但不会改站长选中的皮肤）。
//
// 站长之后在画布后台改过的品牌和皮肤选择以站长为准，不再覆盖。
func (b *Bridge) seedBrand() error {
	var count int64
	if err := b.db.Model(&model.SystemSetting{}).Where(&model.SystemSetting{Key: "appearance"}).Count(&count).Error; err != nil {
		return err
	}
	firstSeed := count == 0
	actor, err := b.systemActor()
	if err != nil {
		return err
	}
	current, err := b.svc.AdminAppearance(actor)
	if err != nil {
		return err
	}
	value := current.AppearanceSetting
	changed := false
	hasSkin := false
	var classic *service.AppearanceSkinTheme
	for i := range value.SkinThemes {
		switch value.SkinThemes[i].ID {
		case SkinID:
			hasSkin = true
		case "classic":
			classic = &value.SkinThemes[i]
		}
	}
	if !hasSkin {
		base := service.AppearanceSkinTheme{}
		if classic != nil {
			base = *classic
		} else if len(value.SkinThemes) > 0 {
			base = value.SkinThemes[0]
		}
		skin, err := buildHuahuaSkin(base)
		if err != nil {
			return err
		}
		value.SkinThemes = append(value.SkinThemes, skin)
		changed = true
	}
	if firstSeed {
		value.BrandName = BrandName
		value.BrandSlug = BrandSlug
		value.SkinID = SkinID
		changed = true
	}
	// HC-13：Agent 的自称（系统提示里的 agentIdentity.name）取自外观的画布助手名；上游默认是「影策」，
	// 和前端 applyHuahuaAppearance 一样只替换上游默认值，站长自己起的名字不动。老数据目录也会补上。
	if name := strings.TrimSpace(value.Canvas.AgentName); name == "" || name == upstreamAgentName {
		value.Canvas.AgentName = BrandName
		changed = true
	}
	if !changed {
		return nil
	}
	_, err = b.svc.UpdateAppearance(actor, value)
	return err
}

// Install 把中间件和内部路由挂到引擎上。必须在注册任何业务路由之前调用：
// Gin 只把中间件应用到之后注册的路由（NoRoute 处理器除外，它总会重建）。
func (b *Bridge) Install(r *gin.Engine) {
	r.Use(b.Middleware())
	r.POST(SyncPath, b.handleSync)
	r.GET(StatusPath, b.handleStatus)
}

// Mount 是 main.go 用的一行入口：未启用时什么也不做。
func Mount(r *gin.Engine, db *gorm.DB, svc *service.Service) (*Bridge, error) {
	b, err := New(db, svc, ConfigFromEnv())
	if err != nil || b == nil {
		return nil, err
	}
	b.Install(r)
	slog.Info("huahua bridge enabled", "sync", SyncPath)
	return b, nil
}

func (b *Bridge) secretOK(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" || b.cfg.SSOSecret == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(value), []byte(b.cfg.SSOSecret)) == 1
}

// isPublicProbePath 是不需要密钥的探活接口：只返回进程状态，不涉及账号与数据。
func isPublicProbePath(path string) bool {
	switch path {
	case "/api/health", "/api/health/live", "/api/health/ready", "/api/health/startup":
		return true
	}
	return false
}

// isSignedResourcePath 是引擎自己签发的匿名资源地址（/api/public/resources/<id>/file?expires=&signature=）：
// 上游由 publicResourceHandler 校验 HMAC 签名与有效期，不带账号。画布播放视频、读波形、下载和本机导出成片都用它，
// 浏览器直接请求时没有花花密钥头，所以只对 GET/HEAD 放行（HC-15）。
func isSignedResourcePath(method, path string) bool {
	return (method == http.MethodGet || method == http.MethodHead) && strings.HasPrefix(path, "/api/public/resources/")
}

// Middleware 是花花模式的总入口：密钥校验 → 关闭入口 → 身份映射 → 管理员校验 → 注入上游会话。
func (b *Bridge) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		path := c.Request.URL.Path
		if isPublicProbePath(path) || isSignedResourcePath(c.Request.Method, path) || c.Request.Method == http.MethodOptions {
			c.Next()
			return
		}
		if !b.secretOK(c.GetHeader(HeaderSSOSecret)) {
			// 一律拒绝：不回退到上游的账号密码登录。
			abortJSON(c, http.StatusUnauthorized, "花花画布只接受花花工具箱的登录，请从花花工具箱打开画布")
			return
		}
		if path == SyncPath || path == StatusPath {
			c.Next()
			return
		}
		// HC-23：密钥对得上，说明请求来自 core-engine，它带来的访问域名可信。
		if host := strings.TrimSpace(c.GetHeader("X-Forwarded-Host")); host != "" {
			c.Set(TrustedHostKey, host)
		}
		if IsBridgeDevicePath(c.Request.Method, path) {
			c.Next()
			return
		}
		if msg, blocked := lockdownMessage(c.Request.Method, path); blocked {
			abortJSON(c, http.StatusForbidden, msg)
			return
		}
		ident, err := ParseIdentity(c.Request.Header)
		if err != nil {
			abortJSON(c, http.StatusUnauthorized, err.Error())
			return
		}
		if !ident.Admin {
			if isAdminPath(path) {
				abortJSON(c, http.StatusForbidden, adminOnlyMessage)
				return
			}
			if isUserChannelWrite(c.Request.Method, path) {
				abortJSON(c, http.StatusForbidden, channelManagedMessage)
				return
			}
		} else if b.isOfficialChannelWrite(c.Request.Method, path) {
			abortJSON(c, http.StatusForbidden, officialChannelReadonlyMessage)
			return
		} else if msg, managed := adminManagedWrite(c.Request.Method, path); managed {
			abortJSON(c, http.StatusForbidden, msg)
			return
		}
		user, cookie, err := b.Resolve(ident)
		if err != nil {
			slog.Error("huahua sso resolve failed", "uid", ident.UserID, "error", err)
			abortJSON(c, http.StatusInternalServerError, "花花账号对接失败，请稍后重试")
			return
		}
		injectSessionCookie(c.Request, cookie)
		// core-engine 只放行等于花花用户 ID 的期望账号头；引擎里的本地用户 ID 可能不同，这里换算过去。
		if expected := strings.TrimSpace(c.GetHeader(HeaderExpectedUser)); expected != "" && expected == ident.UserID {
			c.Request.Header.Set(HeaderExpectedUser, user.ID)
		}
		c.Set("huahua.identity", ident)
		c.Set("huahua.user", user)
		// HC-09：按 X-Huahua-Teams 同步所在花花团队，再按花花团队角色检查团队操作。
		if err := b.SyncTeams(ident, user, c.GetHeader(HeaderTeams)); err != nil {
			slog.Error("huahua team sync failed", "uid", ident.UserID, "error", err)
		}
		if !b.enforceTeams(c, user) {
			return
		}

		// HC-20：旧版画布数据的一键迁移
		if b.handleLegacy(c, user) {
			return
		}
		// HC-06：积分读接口与生成前余额检查改走花花账本
		if b.handleCredits(c, ident) {
			return
		}
		switch {
		case c.Request.Method == http.MethodGet && path == "/api/auth/settings":
			b.serveAuthSettings(c)
			return
		case c.Request.Method == http.MethodGet && path == "/api/public/appearance":
			b.servePublicAppearance(c)
			return
		case c.Request.Method == http.MethodPost && path == "/api/auth/logout":
			// 登录态由花花工具箱统一管理；画布内退出不吊销会话，避免下一次请求又被自动登录造成闪烁。
			c.JSON(http.StatusOK, gin.H{"code": service.CodeOK, "data": gin.H{"ok": true, "managedBy": "huahua"}, "msg": "ok"})
			c.Abort()
			return
		}
		if b.runDecorated(c, user) {
			return
		}
		c.Next()
		if c.Request.Method == http.MethodPatch && path == "/api/admin/settings/features" && c.Writer.Status() < 300 {
			// 站长在画布后台改功能开关后，重新锁定花花必须关闭的项。
			if err := b.EnforceFeatureLockdown(); err != nil {
				slog.Error("huahua feature lockdown failed", "error", err)
			}
		}
	}
}

func abortJSON(c *gin.Context, status int, msg string) {
	c.AbortWithStatusJSON(status, gin.H{"code": status, "data": nil, "msg": msg, "reason": "huahua_" + strings.ToLower(strings.ReplaceAll(http.StatusText(status), " ", "_"))})
}

// injectSessionCookie 把花花会话写进请求的上游会话 Cookie，替换浏览器可能带来的旧会话。
func injectSessionCookie(r *http.Request, cookie string) {
	kept := make([]string, 0, 4)
	for _, item := range r.Cookies() {
		if item.Name == service.SessionCookieName {
			continue
		}
		kept = append(kept, item.Name+"="+item.Value)
	}
	kept = append(kept, service.SessionCookieName+"="+cookie)
	r.Header.Set("Cookie", strings.Join(kept, "; "))
}

// systemActor 返回执行同步等后台写操作的内部管理员（没有密码，不能登录）。
func (b *Bridge) systemActor() (*model.User, error) {
	var user model.User
	err := b.db.Where("id = ?", SystemActorID).First(&user).Error
	if err == nil {
		if user.Role != model.UserRoleAdmin {
			user.Role = model.UserRoleAdmin
			if err := b.db.Model(&user).Update("role", model.UserRoleAdmin).Error; err != nil {
				return nil, err
			}
		}
		if user.Status != model.UserStatusActive { // HC-17：批量停用误选到它时恢复，否则模型同步会一直失败
			user.Status = model.UserStatusActive
			if err := b.db.Model(&user).Update("status", model.UserStatusActive).Error; err != nil {
				return nil, err
			}
		}
		return &user, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	now := b.now()
	user = model.User{
		ID: SystemActorID, Username: SystemActorID, DisplayName: "花花工具箱同步",
		Role: model.UserRoleAdmin, Status: model.UserStatusActive, CreatedAt: now, UpdatedAt: now,
	}
	if err := b.db.Create(&user).Error; err != nil {
		return nil, err
	}
	return &user, nil
}
