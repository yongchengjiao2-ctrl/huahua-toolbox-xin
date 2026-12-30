package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/assethub"
	"huahua-toolbox/core-engine/internal/assistant831"
	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/billingpolicy"
	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/chat"
	"huahua-toolbox/core-engine/internal/collab"
	"huahua-toolbox/core-engine/internal/creation"
	"huahua-toolbox/core-engine/internal/cutgw"
	"huahua-toolbox/core-engine/internal/dramaintel"
	"huahua-toolbox/core-engine/internal/ecosystem"
	"huahua-toolbox/core-engine/internal/editing"
	"huahua-toolbox/core-engine/internal/entitlement"
	"huahua-toolbox/core-engine/internal/licensing"
	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/overseasrank"
	"huahua-toolbox/core-engine/internal/payment"
	"huahua-toolbox/core-engine/internal/petagent"
	"huahua-toolbox/core-engine/internal/pricing"
	"huahua-toolbox/core-engine/internal/runtimehub"
	"huahua-toolbox/core-engine/internal/siteadmin"
	"huahua-toolbox/core-engine/internal/skillhub"
	"huahua-toolbox/core-engine/internal/soundgw"
	"huahua-toolbox/core-engine/internal/studio"
	"huahua-toolbox/core-engine/internal/team"
	"huahua-toolbox/core-engine/internal/timeline"
	"huahua-toolbox/core-engine/internal/ttsruntime"
	"huahua-toolbox/core-engine/internal/updater"
	"huahua-toolbox/core-engine/internal/usportal"
	"huahua-toolbox/core-engine/internal/webmaster"
	"huahua-toolbox/core-engine/internal/ws"
	"huahua-toolbox/core-engine/internal/yingce"
)

// buildVersion is injected at compile time via -ldflags "-X main.buildVersion=..."
var buildVersion = "6.9.33"

type ctxKey int

const principalCtxKey ctxKey = 1

type AppConfig struct {
	Mode                   string
	DataDir                string
	AnchorDir              string
	MachineID              string
	WebDir                 string
	WebsiteDir             string
	AdminDir               string
	PluginsDir             string
	PublicURL              string
	YingceOnly             bool
	FirstMonthFreeNoPoints bool // 后台没有设置过积分收费开关时的默认值（来自环境变量）
	HTTPClient             *http.Client
	soundPipeline          func(*soundgw.ServiceOptions)                         // 只有测试会设置
	runtimeSetup           func(*runtimehub.ManagerOptions, *ttsruntime.Options) // 仅用于隔离测试的本机运行环境
}

type AppComponents struct {
	applications   *catalog.Registry
	adminAccess    *adminaccess.Store
	stopDramaDaily func()
	CutGateway     *cutgw.Gateway
	Sound          *soundgw.Service
	Handler        http.Handler
	Auth           *auth.Service
	Membership     *membership.Engine
	Licensing      *licensing.Engine
	Payment        *payment.Gateway
	Collab         *collab.Hub
	Chat           *chat.Service
	Editing        *editing.Service
	Studio         *studio.Service
	Assistant831   *assistant831.Service
	Creation       *creation.Service
	Ecosystem      *ecosystem.Service
	OverseasRank   *overseasrank.Service
	DramaIntel     *dramaintel.Service
	USPortal       *usportal.Service
	SiteAdmin      *siteadmin.Service
	Webmaster      *webmaster.Service
	SkillHub       *skillhub.Service
	AssetHub       *assethub.Service
	Entitlement    *entitlement.Service
	RuntimeHub     *runtimehub.Manager
	TTSRuntime     *ttsruntime.Manager
	Updater        *updater.Manager
	YingceRegistry *yingce.Registry
	YingceChannels *yingce.ChannelStore
	YingceTasks    *yingce.TaskManager
	Team           *team.Service
	PetAgent       *petagent.Service
}

// Shutdown gracefully stops background workers (LAN discovery, updater downloads, support WS & daily drama-intel scheduler).
func (a *AppComponents) Shutdown() {
	if a == nil {
		return
	}
	// HC-05：花花画布引擎（yingce-engine 子进程）随 core-engine 一起退出。
	stopYingceSidecar()
	if a.stopDramaDaily != nil {
		a.stopDramaDaily()
	}
	if a.applications != nil {
		_ = a.applications.Close()
	}
	if a.adminAccess != nil {
		_ = a.adminAccess.Close()
	}
	if a.Sound != nil {
		_ = a.Sound.Close()
	}
	if a.CutGateway != nil {
		_ = a.CutGateway.Close()
	}
	if a.Updater != nil {
		a.Updater.CancelDownload()
	}
	if a.Webmaster != nil {
		a.Webmaster.Shutdown()
	}
	if a.DramaIntel != nil {
		a.DramaIntel.StopScheduler()
	}
	if a.Chat != nil {
		a.Chat.StopLANDiscovery()
	}
	if a.Team != nil {
		_ = a.Team.Close()
	}
}

func main() {
	if len(os.Args) == 4 && os.Args[1] == "--inspect-components" {
		if err := runtimehub.InspectSetup(os.Args[2], os.Args[3]); err != nil {
			fmt.Println("ERROR|" + err.Error())
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 4 && os.Args[1] == "--prepare-components" {
		if err := runtimehub.PrepareSelected(os.Args[2], os.Args[3]); err != nil {
			fmt.Println("ERROR|" + err.Error())
			os.Exit(1)
		}
		return
	}
	defaultMode := strings.ToLower(strings.TrimSpace(os.Getenv("HUAHUA_MODE")))
	if defaultMode != "server" {
		defaultMode = "local"
	}

	modeFlag := flag.String("mode", defaultMode, "runtime mode: local (offline desktop default) or server (cloud multi-user JWT mode)")
	addrFlag := flag.String("addr", "", "listen address (defaults to 127.0.0.1:18660 in local mode, 0.0.0.0:8080 in server mode)")
	dataDirFlag := flag.String("data-dir", os.Getenv("HUAHUA_DATA_DIR"), "persistent data directory")
	webDirFlag := flag.String("web-dir", os.Getenv("HUAHUA_WEB_DIR"), "workspace-web static assets directory")
	websiteDirFlag := flag.String("website-dir", os.Getenv("HUAHUA_WEBSITE_DIR"), "official marketing website static assets directory")
	adminDirFlag := flag.String("admin-dir", os.Getenv("HUAHUA_ADMIN_DIR"), "standalone webmaster admin static assets directory")
	pluginsDirFlag := flag.String("plugins-dir", os.Getenv("HUAHUA_PLUGINS_DIR"), "yingce.plugin/v2 core plugins directory")
	publicURLFlag := flag.String("public-url", os.Getenv("HUAHUA_PUBLIC_URL"), "external base URL for payment async callbacks (e.g. https://studio.example.com)")
	machineIDFlag := flag.String("machine-id", os.Getenv("HUAHUA_MACHINE_ID"), "optional native desktop shell hardware machine ID")
	yingceOnlyFlag := flag.Bool("yingce-only", strings.TrimSpace(os.Getenv("HUAHUA_YINGCE_ONLY")) == "1", "lightweight Yingce-only mode (skips heavy desktop local TTS auto-start)")
	watchStdinFlag := flag.Bool("watch-stdin", false, "exit gracefully when stdin pipe closes/reaches EOF (prevents orphan processes when desktop shell exits)")
	flag.Parse()

	mode := strings.ToLower(strings.TrimSpace(*modeFlag))
	if mode != "server" {
		mode = "local"
	}

	listenAddr := strings.TrimSpace(*addrFlag)
	if listenAddr == "" {
		listenAddr = strings.TrimSpace(os.Getenv("HUAHUA_ADDR"))
	}
	if listenAddr == "" {
		if mode == "server" {
			listenAddr = "0.0.0.0:8080"
		} else {
			listenAddr = "127.0.0.1:18660"
		}
	}

	dataDir := strings.TrimSpace(*dataDirFlag)
	if dataDir == "" {
		if mode == "server" {
			dataDir = filepath.Join(".", "server-data")
		} else if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
			dataDir = filepath.Join(localAppData, "HuahuaToolboxV6", "data")
		} else {
			dataDir = filepath.Join(".", ".local-data")
		}
	}

	webDir := strings.TrimSpace(*webDirFlag)
	if webDir == "" {
		exePath, _ := os.Executable()
		exeDir := filepath.Dir(exePath)
		candidates := []string{
			filepath.Join(exeDir, "ui"),
			filepath.Join(exeDir, "..", "..", "apps", "workspace-web"),
			filepath.Join(".", "apps", "workspace-web"),
		}
		for _, c := range candidates {
			if info, err := os.Stat(filepath.Join(c, "index.html")); err == nil && !info.IsDir() {
				webDir = c
				break
			}
		}
	}

	websiteDir := strings.TrimSpace(*websiteDirFlag)
	if websiteDir == "" {
		websiteDir = resolveWebsiteDir(webDir)
	}
	adminDir := strings.TrimSpace(*adminDirFlag)
	if adminDir == "" {
		adminDir = resolveAdminDir(webDir)
	}

	firstMonthFree := strings.ToLower(strings.TrimSpace(os.Getenv("HUAHUA_ENABLE_POINTS_BILLING"))) != "true"

	app, err := BuildApp(AppConfig{
		Mode:                   mode,
		DataDir:                dataDir,
		MachineID:              *machineIDFlag,
		WebDir:                 webDir,
		WebsiteDir:             websiteDir,
		AdminDir:               adminDir,
		PluginsDir:             *pluginsDirFlag,
		PublicURL:              *publicURLFlag,
		YingceOnly:             *yingceOnlyFlag,
		FirstMonthFreeNoPoints: firstMonthFree,
	})
	if err != nil {
		log.Fatalf("init core-engine (%s) failed: %v", mode, err)
	}

	listenNet := "tcp"
	if strings.HasPrefix(listenAddr, "0.0.0.0:") {
		listenNet = "tcp4"
	}
	listener, err := net.Listen(listenNet, listenAddr)
	if err != nil {
		log.Fatalf("listen %s failed: %v", listenAddr, err)
	}
	actualAddr := listener.Addr().String()
	origin := "http://" + actualAddr
	if tcpAddr, ok := listener.Addr().(*net.TCPAddr); ok && tcpAddr.Port > 0 && app.Chat != nil {
		if lan := app.Chat.LANDiscovery(); lan != nil {
			if localU, found := app.Auth.FindUser("local-admin"); found && localU != nil && mode == "local" {
				lan.UpdateIdentity(chat.LANBeaconPacket{
					UserID:      localU.ID,
					Username:    localU.Username,
					DisplayName: localU.DisplayName,
					FriendCode:  localU.FriendCode,
					AvatarURL:   localU.AvatarURL,
					HTTPPort:    tcpAddr.Port,
					MachineID:   app.Licensing.HostIdentity().MachineID,
				})
			}
		}
	}

	serverCtx, serverCancel := context.WithCancel(context.Background())
	if tcpAddr, ok := listener.Addr().(*net.TCPAddr); ok {
		coreListenPort.Store(int32(tcpAddr.Port))
	}
	startCanvasSupervisor(serverCtx, mode) // HC-21：云端模式随服务拉起画布引擎
	if app.DramaIntel != nil && strings.TrimSpace(os.Getenv("HUAHUA_DISABLE_AUTO_SCHEDULER")) != "1" {
		app.DramaIntel.StartScheduler(serverCtx)
	}

	hostHW := app.Licensing.HostIdentity()
	// Emit single-line JSON handshake for Desktop Shell parent process & container logs
	handshake, _ := json.Marshal(map[string]string{
		"origin":          origin,
		"mode":            mode,
		"dataDir":         dataDir,
		"webDir":          webDir,
		"websiteDir":      websiteDir,
		"version":         buildVersion,
		"machineId":       hostHW.MachineID,
		"fingerprintHash": hostHW.FingerprintHash,
	})
	fmt.Println(string(handshake))

	server := &http.Server{
		Handler:           app.Handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	var stopOnce sync.Once
	shutdownDone := make(chan struct{})
	triggerGracefulStop := func() {
		stopOnce.Do(func() {
			defer close(shutdownDone)
			serverCancel()
			app.Shutdown()
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = server.Shutdown(ctx)
			_ = server.Close()
		})
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigCh
		triggerGracefulStop()
	}()

	if *watchStdinFlag {
		go watchStdinForParentExit(os.Stdin, triggerGracefulStop)
	}

	if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
		log.Fatalf("serve failed: %v", err)
	}
	select {
	case <-shutdownDone:
	case <-time.After(2500 * time.Millisecond):
	}
}

func watchStdinForParentExit(r io.Reader, onParentGone func()) {
	buf := make([]byte, 256)
	for {
		_, err := r.Read(buf)
		if err != nil {
			if onParentGone != nil {
				onParentGone()
			}
			return
		}
	}
}

func BuildApp(cfg AppConfig) (*AppComponents, error) {
	return buildAppWithGateway(cfg, cutgw.Mount)
}

func buildAppWithGateway(cfg AppConfig, mount func(*http.ServeMux, string, *auth.Service, *membership.Engine) (*cutgw.Gateway, error)) (*AppComponents, error) {
	mode := strings.ToLower(strings.TrimSpace(cfg.Mode))
	if mode != "server" {
		mode = "local"
	}

	authSvc, err := auth.NewService(cfg.DataDir, mode)
	if err != nil {
		return nil, fmt.Errorf("init auth service: %w", err)
	}
	memberEngine, err := membership.NewEngine(cfg.DataDir)
	if err != nil {
		return nil, fmt.Errorf("init membership engine: %w", err)
	}
	// Ensure any bootstrapped admin user also has initialized membership state
	for _, u := range authSvc.ListUsers() {
		memberEngine.EnsureUserAccount(u.ID, u.DisplayName)
	}

	paymentGw, err := payment.NewToolboxGateway(cfg.DataDir, mode, memberEngine, cfg.HTTPClient)
	if err != nil {
		return nil, fmt.Errorf("init payment gateway: %w", err)
	}
	yingceReg, err := yingce.NewRegistry(yingce.RegistryOptions{
		BuiltinDir:      cfg.PluginsDir,
		CustomPluginDir: filepath.Join(cfg.DataDir, "yingce_plugins"),
	})
	if err != nil {
		return nil, fmt.Errorf("init yingce plugin registry: %w", err)
	}
	yingceChannels, err := yingce.NewChannelStore(cfg.DataDir, yingceReg)
	if err != nil {
		return nil, fmt.Errorf("init yingce channel store: %w", err)
	}
	if cfg.HTTPClient != nil {
		yingceChannels.SetHTTPClient(cfg.HTTPClient)
	}
	yingceTasks, err := yingce.NewTaskManager(cfg.DataDir, yingceReg, yingceChannels, memberEngine, cfg.HTTPClient)
	if err != nil {
		return nil, fmt.Errorf("init yingce task manager: %w", err)
	}
	collabHub, err := collab.NewHubWithConfig(cfg.DataDir, mode, func(ownerUserID string) (int, string) {
		pl := memberEngine.GetUserPlan(ownerUserID)
		return pl.MaxCollabEditors, pl.Name
	}, yingceReg.Stats().TotalPlugins)
	if err != nil {
		return nil, fmt.Errorf("init collab hub: %w", err)
	}
	yingceTasks.SetBroadcaster(collabHub)
	chatSvc, err := chat.NewServiceWithConfig(chat.Config{
		DataDir: cfg.DataDir,
		Mode:    mode,
		// 服务器默认只中转聊天、不保存聊天内容；HUAHUA_CHAT_SERVER_PERSIST=1 可恢复旧的服务器存档行为。
		RelayOnly: mode == "server" && strings.TrimSpace(os.Getenv("HUAHUA_CHAT_SERVER_PERSIST")) != "1",
		UserDirectory: func() []chat.UserDirectoryItem {
			users := authSvc.ListUsers()
			items := make([]chat.UserDirectoryItem, 0, len(users))
			for _, u := range users {
				if u.Status != auth.StatusActive {
					continue
				}
				items = append(items, chat.UserDirectoryItem{
					UserID:      u.ID,
					Username:    u.Username,
					DisplayName: u.DisplayName,
					AvatarURL:   u.AvatarURL,
					Signature:   u.Signature,
					FriendCode:  u.FriendCode,
					Phone:       u.Phone,
					IsAdmin:     u.Role == auth.RoleAdmin,
				})
			}
			return items
		},
	})
	if err != nil {
		return nil, fmt.Errorf("init chat service: %w", err)
	}

	configDir := ""
	if cfg.WebDir != "" {
		cfgCandidates := []string{
			filepath.Join(filepath.Dir(cfg.WebDir), "config"),
			filepath.Join(filepath.Dir(filepath.Dir(cfg.WebDir)), "config"),
		}
		for _, candCfg := range cfgCandidates {
			if info, statErr := os.Stat(candCfg); statErr == nil && info.IsDir() {
				configDir = candCfg
				break
			}
		}
	}
	// M18: Unified FFmpeg & TTS Runtime Hub (initialized before editing/creation for hot toolchain discovery)
	runtimeOpts := runtimehub.ManagerOptions{
		DataDir:    cfg.DataDir,
		HTTPClient: cfg.HTTPClient,
	}
	ttsOpts := ttsruntime.Options{
		DataDir: filepath.Join(cfg.DataDir, "ttsruntime"),
		Mode:    mode,
	}
	if cfg.runtimeSetup != nil {
		cfg.runtimeSetup(&runtimeOpts, &ttsOpts)
	}
	rtMgr, err := runtimehub.NewManager(runtimeOpts)
	if err != nil {
		return nil, fmt.Errorf("init runtimehub manager: %w", err)
	}
	runtimehub.SetDefaultManager(rtMgr)
	// 安装向导勾选的配套组件（数据目录下 runtime-install-queue.json）：首次启动时自动开始下载
	if mode == "local" && flag.Lookup("test.v") == nil {
		go rtMgr.ConsumeInstallerQueue(filepath.Join(cfg.DataDir, runtimehub.InstallerQueueFile))
	}

	// R3: Real Local TTS Runtime Manager (Index-TTS2 7860 + VoxCPM2 8808 + GPU VRAM cooperation + Gradio bridge)
	ttsOpts.RuntimeMgr = rtMgr
	ttsMgr := ttsruntime.NewManager(ttsOpts)
	ttsruntime.SetDefaultManager(ttsMgr)
	if mode == "local" && !cfg.YingceOnly && flag.Lookup("test.v") == nil && strings.TrimSpace(os.Getenv("HUAHUA_DISABLE_TTS_AUTOSTART")) != "1" {
		go func() {
			_ = ttsMgr.AutoStartAvailableEngines(context.Background())
		}()
	}

	editSvc, err := editing.NewService(editing.Config{
		ExtractDialogue:    creation.RoughCutDialogues,
		DecodeScript:       creation.DecodeScriptBytes,
		DataDir:            cfg.DataDir,
		Mode:               mode,
		WorkspaceConfigDir: configDir,
		Membership:         memberEngine,
	})
	if err != nil {
		return nil, fmt.Errorf("init editing service: %w", err)
	}
	studioSvc, err := studio.NewService(studio.Config{
		DataDir: cfg.DataDir,
		Mode:    mode,
		Sandbox: editSvc.Sandbox(),
	})
	if err != nil {
		return nil, fmt.Errorf("init studio service: %w", err)
	}
	a831Svc, err := assistant831.NewService(assistant831.Config{
		DataDir:    cfg.DataDir,
		Mode:       mode,
		Membership: memberEngine,
		HTTPClient: cfg.HTTPClient,
	})
	if err != nil {
		return nil, fmt.Errorf("init assistant831 service: %w", err)
	}
	createSvc, err := creation.NewService(creation.Config{
		DataDir:            cfg.DataDir,
		Mode:               mode,
		WorkspaceConfigDir: configDir,
		Membership:         memberEngine,
		Sandbox:            editSvc.Sandbox(),
		Toolchain:          editSvc.Toolchain(),
	})
	if err != nil {
		return nil, fmt.Errorf("init creation service: %w", err)
	}
	ecoSvc, err := ecosystem.NewService(ecosystem.Config{
		DataDir:            cfg.DataDir,
		Mode:               mode,
		WorkspaceConfigDir: configDir,
	})
	if err != nil {
		return nil, fmt.Errorf("init ecosystem service: %w", err)
	}
	licEng, err := licensing.NewEngine(licensing.Config{
		DataDir:            cfg.DataDir,
		AnchorDir:          cfg.AnchorDir,
		WorkspaceConfigDir: configDir,
		Mode:               mode,
		MachineIDFlag:      cfg.MachineID,
		Membership:         memberEngine,
		HTTPClient:         cfg.HTTPClient,
	})
	if err != nil {
		return nil, fmt.Errorf("init licensing engine: %w", err)
	}
	// P0-06: Bind local hardware machine ID onto membership engine for strict machine-bound OfflineLease verification
	memberEngine.SetLocalMachineID(licEng.HostIdentity().MachineID)

	overseasSvc, err := overseasrank.NewService(cfg.DataDir)
	if err != nil {
		return nil, fmt.Errorf("init overseasrank service: %w", err)
	}
	portalCfg := usportal.ConfigFromEnv(cfg.DataDir, mode, cfg.PublicURL)
	portalCfg.Auth = authSvc
	portalCfg.Membership = memberEngine
	portalCfg.Payment = paymentGw
	portalCfg.Licensing = licEng
	portalCfg.HTTPClient = cfg.HTTPClient
	portalSvc, err := usportal.NewService(portalCfg)
	if err != nil {
		return nil, fmt.Errorf("init usportal service: %w", err)
	}

	// M28: Start UDP LAN Peer Discovery (configurable via HUAHUA_LAN_DISCOVERY_PORT; 0 disables UDP binding)
	lanPort := chat.DefaultLANDiscoveryPort
	if rawLanPort := strings.TrimSpace(os.Getenv("HUAHUA_LAN_DISCOVERY_PORT")); rawLanPort != "" {
		if parsedPort, pErr := strconv.Atoi(rawLanPort); pErr == nil {
			lanPort = parsedPort
		}
	}
	defaultHTTPPort := 18660
	if mode == "server" {
		defaultHTTPPort = 8080
	}
	lanCfg := chat.DefaultLANDiscoveryConfig(defaultHTTPPort, licEng.HostIdentity().MachineID)
	lanCfg.Port = lanPort
	chatSvc.StartLANDiscovery(lanCfg)

	syncUserToChatAndLAN := func(u *auth.UserAccount, updateLAN bool) {
		if u == nil || strings.TrimSpace(u.ID) == "" {
			return
		}
		chatSvc.SyncPersonalUser(chat.PersonalPeer{
			UserID:      u.ID,
			Username:    u.Username,
			DisplayName: u.DisplayName,
			AvatarURL:   u.AvatarURL,
			Signature:   u.Signature,
			FriendCode:  u.FriendCode,
			Phone:       u.Phone,
			PhoneMasked: auth.MaskPhone(u.Phone),
		})
		if updateLAN {
			if lan := chatSvc.LANDiscovery(); lan != nil {
				lan.UpdateIdentity(chat.LANBeaconPacket{
					UserID:      u.ID,
					Username:    u.Username,
					DisplayName: u.DisplayName,
					FriendCode:  u.FriendCode,
					AvatarURL:   u.AvatarURL,
					MachineID:   licEng.HostIdentity().MachineID,
				})
			}
		}
	}

	// Sync all existing active accounts into chatSvc personal index & set local LAN beacon identity
	for _, u := range authSvc.ListUsers() {
		if u.Status != auth.StatusActive {
			continue
		}
		uCopy := u
		syncUserToChatAndLAN(&uCopy, mode == "local" && u.ID == "local-admin")
	}

	// M28: Unified Portal <-> Core Session Bridge (SMS/Register/WeChat -> coreToken + userID + friendCode + chat/LAN sync)
	portalSvc.SetCoreSessionBridge(func(phone, username, displayName string) (string, string, string, error) {
		cleanPhone := strings.TrimSpace(phone)
		if cleanPhone != "" {
			u, tok, bErr := authSvc.EnsurePersonalUserByPhone(cleanPhone, displayName, username)
			if bErr != nil {
				return "", "", "", bErr
			}
			memberEngine.EnsureUserAccount(u.ID, u.DisplayName)
			syncUserToChatAndLAN(u, true)
			return tok, u.ID, u.FriendCode, nil
		}
		if cleanUser := strings.TrimSpace(username); cleanUser != "" {
			if u, ok := authSvc.FindUser(cleanUser); ok && u != nil {
				memberEngine.EnsureUserAccount(u.ID, u.DisplayName)
				syncUserToChatAndLAN(u, true)
				return "", u.ID, u.FriendCode, nil
			}
		}
		return "", "", "", nil
	})
	// M13B: Unified Site Admin, Login Audit, Payout Destinations, Anti-Bot & Release Download Center
	siteAdminSvc, err := siteadmin.NewService(siteadmin.Config{
		DataDir:    cfg.DataDir,
		HTTPClient: cfg.HTTPClient,
	})
	if err != nil {
		return nil, fmt.Errorf("init siteadmin service: %w", err)
	}
	// Server upgrades never infer a desktop release. Only seed an explicit client manifest.
	if clientVersion := strings.TrimSpace(os.Getenv("HUAHUA_SITE_CLIENT_VERSION")); flag.Lookup("test.v") == nil && clientVersion != "" {
		cdnReleaseURL := strings.TrimSpace(os.Getenv("HUAHUA_SITE_DOWNLOAD_URL"))
		if cdnReleaseURL == "" {
			cdnReleaseURL = fmt.Sprintf("https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/releases/download/v%s/HuahuaToolbox-Setup-x64.exe", strings.TrimPrefix(clientVersion, "v"))
		}
		var envDlSize int64
		if rawSz := strings.TrimSpace(os.Getenv("HUAHUA_SITE_DOWNLOAD_SIZE")); rawSz != "" {
			if parsedSz, pErr := strconv.ParseInt(rawSz, 10, 64); pErr == nil && parsedSz > 0 {
				envDlSize = parsedSz
			}
		}
		siteAdminSvc.EnsureMinimumRelease(
			clientVersion,
			resolveLocalInstallerPath(),
			cdnReleaseURL,
			os.Getenv("HUAHUA_SITE_DOWNLOAD_SHA256"),
			envDlSize,
			os.Getenv("HUAHUA_SITE_RELEASE_NOTES"),
		)
	}
	// M14: Skill & Workflow SOP Hub
	skillSvc, err := skillhub.NewService(cfg.DataDir)
	if err != nil {
		return nil, fmt.Errorf("init skillhub service: %w", err)
	}
	// v6.3: Unified Media Asset Hub (Shared & Local Image Assets + Voice Assets + Canvas Bridge)
	assetSvc, err := assethub.NewService(cfg.DataDir)
	if err != nil {
		return nil, fmt.Errorf("init assethub service: %w", err)
	}
	// M17: 3-Tier Feature Entitlement Matrix, CloudVault & L1/L2/L3 Anti-Crack Engine
	entSvc, err := entitlement.NewService(entitlement.Config{
		DataDir: cfg.DataDir,
	})
	if err != nil {
		return nil, fmt.Errorf("init entitlement service: %w", err)
	}
	// HC-28 积分收费开关：三处共用一个标志；切换时经会员引擎的锁写入，不会插在一次冻结或结算中间。
	freeFlag := new(billingpolicy.Flag)
	memberEngine.ShareFirstMonthFree(freeFlag)
	licEng.ShareFirstMonthFree(freeFlag)
	entSvc.ShareFirstMonthFree(freeFlag)
	pointsBilling, err := billingpolicy.Open(cfg.DataDir, !cfg.FirstMonthFreeNoPoints, memberEngine.SetFirstMonthFreeNoPoints)
	if err != nil {
		return nil, fmt.Errorf("init points billing switch: %w", err)
	}
	priceNotice, err := billingpolicy.OpenNotice(cfg.DataDir)
	if err != nil {
		return nil, fmt.Errorf("init price notice: %w", err)
	}
	priceNotice.SetAccountCreated(func(uid string) time.Time {
		if u, ok := authSvc.FindUser(uid); ok && u != nil && u.ID == uid {
			return u.CreatedAt
		}
		return time.Time{}
	})
	if err := pointsBilling.BindNotice(priceNotice); err != nil {
		return nil, fmt.Errorf("init price notice: %w", err)
	}
	yingceTasks.SetPriceNotice(priceNotice)
	yingceTasks.PricingStore().SetRaiseObserver(func() {
		if freeFlag.Free() {
			return
		}
		if err := priceNotice.Raise(); err != nil {
			log.Printf("记录画布涨价失败：%v", err)
		}
	})
	if pointsBilling.State().Source == billingpolicy.SourceDamaged {
		log.Printf("积分收费设置文件 %s 已损坏，先按不扣积分运行，请站长在后台重新设置", billingpolicy.FileName)
	}
	// U1: Real In-App Update Checker, Streaming Downloader & PE/SHA-256 Verifier
	defaultUpdateServer := ""
	enableGHFallback := false
	if flag.Lookup("test.v") == nil {
		defaultUpdateServer = "https://huahua-toolbox.duckdns.org"
		enableGHFallback = true
	}
	updaterMgr, err := updater.NewManager(updater.ManagerOptions{
		DataDir:              cfg.DataDir,
		CurrentVersion:       buildVersion,
		Mode:                 mode,
		PublicURL:            cfg.PublicURL,
		DefaultServerURL:     defaultUpdateServer,
		EnableGitHubFallback: enableGHFallback,
		HTTPClient:           updateClient(cfg.HTTPClient, mode),
	})
	if err != nil {
		return nil, fmt.Errorf("init updater manager: %w", err)
	}

	// Instant revocation hook: sever open WebSocket sessions immediately when an account is revoked!
	authSvc.OnRevoke(func(userID string) {
		collabHub.DisconnectUser(userID)
		chatSvc.DisconnectUser(userID)
		ecoSvc.DisconnectUser(userID)
	})

	var tlMu sync.Mutex
	demoTimeline := timeline.NewTimeline("tl_ep01", "第01集·风雪破庙初剪", "9:16", 30)
	_ = demoTimeline.AppendLinkedShot("shot01", "01-1 破门拔剑", 0, 90, "是谁在门外装神弄鬼？")
	_ = demoTimeline.AppendLinkedShot("shot02", "01-2 寒芒对峙", 15, 120, "交出寒冰之冠，饶你不死！")
	_ = demoTimeline.AppendLinkedShot("shot03", "01-3 剑气横扫", 0, 75, "凭你也配！")

	mux := http.NewServeMux()

	// =========================================================================
	// 1. Public Endpoints (Exempt from JWT in both local and server modes)
	// =========================================================================
	mux.HandleFunc("/api/v1/health", func(w http.ResponseWriter, r *http.Request) {
		hw := licEng.HostIdentity()
		resp := map[string]any{
			"ok":               true,
			"version":          buildVersion,
			"mode":             mode,
			"authRequired":     mode == "server",
			"hasPasswordAdmin": authSvc.HasPasswordAdmin(),
			"machineId":        hw.MachineID,
			"fingerprintHash":  hw.FingerprintHash,
			"sandboxEnabled":   paymentGw.IsSandboxAllowed(),
			"dataDir":          cfg.DataDir,
			"timestamp":        time.Now().Format(time.RFC3339),
		}
		if mode == "server" {
			resp["leasePublicKey"] = memberEngine.LeasePublicKeyHex()
		}
		writeJSON(w, http.StatusOK, resp)
	})

	// Admin account password setup (fail-closed: allowed only when no passworded admin exists yet OR caller is already admin)
	mux.HandleFunc("/api/v1/auth/admin-setup", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		if authSvc.HasPasswordAdmin() {
			caller, authErr := authSvc.AuthenticateRequest(r)
			if authErr != nil || caller == nil || caller.Role != auth.RoleAdmin {
				writeErr(w, http.StatusForbidden, "管理员账号已配置，请直接使用管理员账号密码登录")
				return
			}
		}
		var req struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求参数格式无效")
			return
		}
		u, token, err := authSvc.SetupAdminAccount(req.Username, req.Password)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		hw := licEng.HostIdentity()
		memberEngine.EnsureUserAccount(u.ID, u.DisplayName)
		if portalSvc != nil {
			portalSvc.MirrorDirectUser(r.Context(), u.ID, u.Username, u.DisplayName, "", u.FriendCode, string(u.Role), hw.MachineID, licensing.ExtractClientIP(r))
		}
		syncUserToChatAndLAN(u, mode == "local")
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":          true,
			"user":        u,
			"token":       token,
			"accessToken": token,
			"mode":        mode,
			"machineId":   hw.MachineID,
		})
	})

	mux.HandleFunc("/api/v1/auth/register", func(w http.ResponseWriter, r *http.Request) {
		if mode == "server" && !serverDirectRegisterForTests {
			writeErr(w, 410, "请前往官网完成邮箱验证注册")
			return
		}
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		if portalSvc != nil && !portalSvc.IsFreeRegisterAllowed(r.Context()) {
			writeErr(w, http.StatusForbidden, "站点管理员当前已暂停开放自由注册")
			return
		}
		var req struct {
			Username    string `json:"username"`
			Password    string `json:"password"`
			DisplayName string `json:"displayName"`
			Email       string `json:"email"`
			MachineID   string `json:"machineId"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求参数格式无效")
			return
		}
		machineID, mErr := licEng.ResolveRequestMachineID(r, req.MachineID)
		if mErr != nil {
			writeLicenseErr(w, mErr)
			return
		}
		clientIP := licensing.ExtractClientIP(r)
		// Ensure machine is not frozen before allowing registration
		if bErr := licEng.ValidateAndBindAccountMachine("", "", machineID, false, clientIP); bErr != nil {
			writeLicenseErr(w, bErr)
			return
		}
		user, token, err := authSvc.Register(req.Username, req.Password, req.DisplayName)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		_ = licEng.ValidateAndBindAccountMachine(user.ID, user.Username, machineID, user.Role == auth.RoleAdmin, clientIP)
		memberEngine.EnsureUserAccount(user.ID, user.DisplayName)
		if portalSvc != nil {
			portalSvc.MirrorDirectUser(r.Context(), user.ID, user.Username, user.DisplayName, req.Email, user.FriendCode, string(user.Role), machineID, clientIP)
		}
		syncUserToChatAndLAN(user, mode == "local")
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":          true,
			"user":        user,
			"token":       token,
			"accessToken": token,
			"mode":        mode,
			"machineId":   machineID,
		})
	})

	mux.HandleFunc("/api/v1/auth/login", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			Username  string `json:"username"`
			Password  string `json:"password"`
			MachineID string `json:"machineId"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求参数格式无效")
			return
		}
		machineID, mErr := licEng.ResolveRequestMachineID(r, req.MachineID)
		if mErr != nil {
			writeLicenseErr(w, mErr)
			return
		}

		if strings.Contains(req.Username, "@") {
			if u, ok, err := portalSvc.Store().GetUserByEmail(r.Context(), strings.ToLower(strings.TrimSpace(req.Username))); err == nil && ok && u.EmailVerified {
				req.Username = u.Username
			}
		}
		clientIP := licensing.ExtractClientIP(r)
		surface := siteadmin.SurfaceWebsite
		if mode == "local" || strings.TrimSpace(req.MachineID) != "" || strings.TrimSpace(r.Header.Get(licensing.HeaderMachineID)) != "" {
			surface = siteadmin.SurfaceDesktopApp
		}

		// Delegate to external account server when configured in remote / hybrid_fallback mode
		adpMode := licEng.Remote().Mode()
		if adpMode == licensing.AdapterModeRemote || adpMode == licensing.AdapterModeHybrid {
			extRes, rErr := licEng.Remote().RemoteExternalLogin(r.Context(), licensing.ExternalLoginInput{
				Username:  req.Username,
				Password:  req.Password,
				MachineID: machineID,
				ClientIP:  clientIP,
			})
			if rErr == nil {
				u, token, syncErr := authSvc.SyncExternalUserAndIssueToken(extRes.UserID, extRes.Username, extRes.DisplayName, auth.Role(extRes.Role))
				if syncErr != nil {
					_, _ = siteAdminSvc.RecordLoginEvent(siteadmin.LoginAuditEvent{
						UserID:        extRes.UserID,
						Username:      extRes.Username,
						Method:        siteadmin.LoginMethodPassword,
						ClientSurface: surface,
						IP:            clientIP,
						UserAgent:     r.UserAgent(),
						MachineID:     machineID,
						Success:       false,
						FailureReason: syncErr.Error(),
					})
					writeErr(w, http.StatusForbidden, syncErr.Error())
					return
				}
				memberEngine.EnsureUserAccount(u.ID, u.DisplayName)
				syncUserToChatAndLAN(u, mode == "local")
				_, _ = siteAdminSvc.RecordLoginEvent(siteadmin.LoginAuditEvent{
					UserID:        u.ID,
					Username:      u.Username,
					Method:        siteadmin.LoginMethodPassword,
					ClientSurface: surface,
					IP:            clientIP,
					UserAgent:     r.UserAgent(),
					MachineID:     machineID,
					Success:       true,
				})
				writeJSON(w, http.StatusOK, map[string]any{
					"user":          u,
					"token":         token,
					"mode":          mode,
					"machineId":     machineID,
					"licenseStatus": extRes.LicenseStatus,
				})
				return
			}
			if adpMode == licensing.AdapterModeRemote {
				_, _ = siteAdminSvc.RecordLoginEvent(siteadmin.LoginAuditEvent{
					Username:      req.Username,
					Method:        siteadmin.LoginMethodPassword,
					ClientSurface: surface,
					IP:            clientIP,
					UserAgent:     r.UserAgent(),
					MachineID:     machineID,
					Success:       false,
					FailureReason: rErr.Error(),
				})
				writeLicenseErr(w, rErr)
				return
			}
			var le *licensing.LicenseError
			if errors.As(rErr, &le) {
				_, _ = siteAdminSvc.RecordLoginEvent(siteadmin.LoginAuditEvent{
					Username:      req.Username,
					Method:        siteadmin.LoginMethodPassword,
					ClientSurface: surface,
					IP:            clientIP,
					UserAgent:     r.UserAgent(),
					MachineID:     machineID,
					Success:       false,
					FailureReason: rErr.Error(),
				})
				writeLicenseErr(w, rErr)
				return
			}
		}

		user, token, err := authSvc.LoginWithIP(req.Username, req.Password, clientIP)
		if err != nil {
			_, _ = siteAdminSvc.RecordLoginEvent(siteadmin.LoginAuditEvent{
				Username:      req.Username,
				Method:        siteadmin.LoginMethodPassword,
				ClientSurface: surface,
				IP:            clientIP,
				UserAgent:     r.UserAgent(),
				MachineID:     machineID,
				Success:       false,
				FailureReason: err.Error(),
			})
			writeErr(w, auth.HTTPStatusFromError(err), err.Error())
			return
		}
		if user.Role != auth.RoleAdmin && portalSvc.NeedsEmail(user.ID) {
			writeErr(w, 403, "请先在官网使用原账号补绑邮箱")
			return
		}
		if bErr := licEng.ValidateAndBindAccountMachine(user.ID, user.Username, machineID, user.Role == auth.RoleAdmin, clientIP); bErr != nil {
			_, _ = siteAdminSvc.RecordLoginEvent(siteadmin.LoginAuditEvent{
				UserID:        user.ID,
				Username:      user.Username,
				Method:        siteadmin.LoginMethodPassword,
				ClientSurface: surface,
				IP:            clientIP,
				UserAgent:     r.UserAgent(),
				MachineID:     machineID,
				Success:       false,
				FailureReason: bErr.Error(),
			})
			writeLicenseErr(w, bErr)
			return
		}
		if mode == "server" && surface == siteadmin.SurfaceDesktopApp {
			// 一次只允许一台主机在线：在新主机登录会让旧主机的登录态失效
			if fresh, _, cErr := authSvc.ClaimSingleDeviceSession(user.ID, machineID, token); cErr == nil {
				token = fresh
			}
		}
		memberEngine.EnsureUserAccount(user.ID, user.DisplayName)
		syncUserToChatAndLAN(user, mode == "local")
		_, _ = siteAdminSvc.RecordLoginEvent(siteadmin.LoginAuditEvent{
			UserID:        user.ID,
			Username:      user.Username,
			Method:        siteadmin.LoginMethodPassword,
			ClientSurface: surface,
			IP:            clientIP,
			UserAgent:     r.UserAgent(),
			MachineID:     machineID,
			Success:       true,
		})
		writeJSON(w, http.StatusOK, map[string]any{
			"user":      user,
			"token":     token,
			"mode":      mode,
			"machineId": machineID,
		})
	})

	// GET /api/v1/auth/session-check：客户端定时自检登录态；账号在另一台电脑登录后返回 401 + SESSION_REPLACED
	mux.HandleFunc("/api/v1/auth/session-check", func(w http.ResponseWriter, r *http.Request) {
		_, u, aErr := authSvc.AuthenticateToken(auth.ExtractTokenFromRequest(r))
		if errors.Is(aErr, auth.ErrSessionReplaced) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": aErr.Error(), "errorCode": "SESSION_REPLACED"})
			return
		}
		if aErr != nil || u == nil {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": auth.ErrUnauthorized.Error(), "errorCode": "UNAUTHORIZED"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "userId": u.ID, "activeMachineId": u.ActiveMachineID})
	})

	// Public asynchronous payment gateway callback endpoint: /api/v1/payment/notify/{provider}
	mux.HandleFunc("/api/v1/payment/notify/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost && r.Method != http.MethodGet {
			writeErr(w, http.StatusMethodNotAllowed, "POST or GET required")
			return
		}
		providerID := strings.TrimPrefix(r.URL.Path, "/api/v1/payment/notify/")
		providerID = strings.Trim(providerID, "/")
		if providerID == "" {
			writeErr(w, http.StatusBadRequest, "missing provider")
			return
		}
		rawBody, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
		if err != nil {
			writeErr(w, http.StatusBadRequest, "read body failed")
			return
		}
		// Support GET query notifications (used by some Epay gateways) when body is empty
		if len(rawBody) == 0 && r.URL.RawQuery != "" {
			rawBody = []byte(r.URL.RawQuery)
		}
		resp, _, _ := paymentGw.HandleCallback(r.Context(), providerID, r.Header, rawBody)
		if resp.ContentType != "" {
			w.Header().Set("Content-Type", resp.ContentType)
		}
		status := resp.Status
		if status == 0 {
			status = http.StatusOK
		}
		w.WriteHeader(status)
		if resp.Body != "" {
			_, _ = w.Write([]byte(resp.Body))
		}
	})

	// =========================================================================
	// 2. Authenticated Session & Admin Security Endpoints
	// =========================================================================
	mux.HandleFunc("/api/v1/auth/me", func(w http.ResponseWriter, r *http.Request) {
		p := currentPrincipal(r)
		if p != nil {
			if fresh, ok := authSvc.FindUser(p.ID); ok && fresh != nil {
				p = fresh
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"user": p,
			"mode": mode,
		})
	})

	mux.HandleFunc("/api/v1/admin/users", func(w http.ResponseWriter, r *http.Request) {
		if !requireAdmin(w, r) {
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"users": authSvc.ListUsers(),
		})
	})

	mux.HandleFunc("/api/v1/admin/users/create", func(w http.ResponseWriter, r *http.Request) {
		if !requireAdmin(w, r) {
			return
		}
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			Username    string `json:"username"`
			Password    string `json:"password"`
			DisplayName string `json:"displayName"`
			Role        string `json:"role"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		u, err := authSvc.CreateUserByAdmin(req.Username, req.Password, req.DisplayName, auth.Role(req.Role))
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		memberEngine.EnsureUserAccount(u.ID, u.DisplayName)
		syncUserToChatAndLAN(u, false)
		writeJSON(w, http.StatusOK, map[string]any{"user": u})
	})

	mux.HandleFunc("/api/v1/admin/users/revoke", func(w http.ResponseWriter, r *http.Request) {
		if !requireAdmin(w, r) {
			return
		}
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			UserID   string `json:"userId"`
			Username string `json:"username"`
			Reason   string `json:"reason"`
			Action   string `json:"action"` // revoke | disable | restore | rotate_token
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		target := defaultStr(req.UserID, req.Username)
		p := currentPrincipal(r)
		if p != nil && (target == p.ID || strings.EqualFold(target, p.Username)) && req.Action != "restore" {
			writeErr(w, http.StatusBadRequest, "不能撤销当前正在操作的管理员自身会话")
			return
		}
		updated, err := authSvc.RevokeUser(target, req.Reason, req.Action)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"user": updated})
	})

	registerUserPassword(mux, portalSvc)

	// =========================================================================
	// 3. Payment Gateway Admin & Public Endpoints
	// =========================================================================
	mux.HandleFunc("/api/v1/payment/providers", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"providers":      paymentGw.ListProvidersPublic(),
			"sandboxEnabled": paymentGw.IsSandboxAllowed(),
		})
	})

	registerPaymentScanRoutes(mux, mode, cfg.PublicURL, memberEngine, paymentGw)

	mux.HandleFunc("/api/v1/admin/payment/providers", func(w http.ResponseWriter, r *http.Request) {
		if !requireAdmin(w, r) {
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"providers":      paymentGw.ListProvidersAdmin(),
			"sandboxEnabled": paymentGw.IsSandboxAllowed(),
			"mode":           mode,
			"notifyBaseUrl":  resolvePublicOrigin(r, cfg.PublicURL) + "/api/v1/payment/notify/",
		})
	})

	mux.HandleFunc("/api/v1/admin/payment/sandbox", func(w http.ResponseWriter, r *http.Request) {
		if !requireAdmin(w, r) {
			return
		}
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			Enabled bool `json:"enabled"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if err := paymentGw.SetAllowSandboxInServer(req.Enabled); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"sandboxEnabled": paymentGw.IsSandboxAllowed()})
	})

	mux.HandleFunc("/api/v1/admin/payment/notifications", func(w http.ResponseWriter, r *http.Request) {
		if !requireAdmin(w, r) {
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"notifications": paymentGw.ListNotifications(50),
		})
	})

	// =========================================================================
	// 4. Full 45-Tool Catalog (+ /api/v1/catalog/tools alias)
	// =========================================================================
	serveCatalog := func(w http.ResponseWriter, r *http.Request) {
		tools := catalog.AllTools()
		visible := tools[:0:0]
		for _, tool := range tools {
			if tool.ID != "drama-roughcut" && tool.ID != "codex-edit" {
				visible = append(visible, tool)
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"tools": visible,
		})
	}
	mux.HandleFunc("/api/v1/catalog", serveCatalog)
	mux.HandleFunc("/api/v1/catalog/tools", serveCatalog)

	// =========================================================================
	// 5. Membership, Dual-Bucket Credits, Recharge & Redeem APIs
	// =========================================================================
	mux.HandleFunc("/api/v1/membership/state", func(w http.ResponseWriter, r *http.Request) {
		userID := resolveUserID(r, r.URL.Query().Get("userId"), mode)
		_, _, trialActive := memberEngine.TrialStatus(userID) // 首次查询即开始首月免费计时
		var state *membership.UserMembershipState
		var plan membership.MembershipPlan
		var ledgers []membership.LedgerEntry
		var orders []*membership.RechargeOrder
		var report *membership.LedgerReport
		if p := currentPrincipal(r); p != nil && p.ID == userID && r.URL.Query().Get("history") == "1" {
			var snapshot membership.LedgerReport
			state, plan, ledgers, orders, snapshot = memberEngine.BillingState(userID)
			report = &snapshot
		} else {
			state, plan, ledgers, orders = memberEngine.GetState(userID)
		}
		if p := currentPrincipal(r); p == nil || p.ID != userID {
			visible := orders[:0]
			for _, o := range orders {
				if o.Provider != membership.ManualProvider {
					visible = append(visible, o)
				}
			}
			orders = visible
		}
		teams, activeTeam, teamLedgers := memberEngine.ListUserTeams(userID)
		settings := memberEngine.CatalogSettingsSnapshot()
		writeJSON(w, http.StatusOK, map[string]any{
			"reconciliation":        report,
			"user":                  state,
			"plan":                  plan,
			"plans":                 memberEngine.Plans(),
			"products":              memberEngine.Products(),
			"rechargeSettings":      map[string]any{"adminContact": settings.AdminContact, "manualEnabled": settings.ManualEnabled},
			"providers":             paymentGw.ListProvidersPublic(),
			"sandboxEnabled":        paymentGw.IsSandboxAllowed(),
			"ledgers":               ledgers,
			"orders":                orders,
			"teams":                 teams,
			"activeTeam":            activeTeam,
			"teamLedgers":           teamLedgers,
			"officialApiOnly":       true,
			"trialActive":           trialActive,
			"trialDays":             membership.FirstMonthTrialDays,
			"scale":                 membership.MicrocreditScale,
			"offlineLease":          state.ActiveOfflineLease,
			"trustedLeasePublicKey": memberEngine.TrustedLeasePublicKeyHex(),
			"leasePublicKey":        memberEngine.LeasePublicKeyHex(),
		})
	})

	// Cloud Server: issue signed tamper-proof OfflineLease for authenticated user
	mux.HandleFunc("/api/v1/membership/lease", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeErr(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		if mode != "server" {
			writeErr(w, http.StatusForbidden, "离线权益租约仅限云端服务器 (--mode server) 签发")
			return
		}
		p := currentPrincipal(r)
		if p == nil {
			writeErr(w, http.StatusUnauthorized, auth.ErrUnauthorized.Error())
			return
		}
		issuer := resolvePublicOrigin(r, cfg.PublicURL)
		clientMachineID := defaultStr(r.URL.Query().Get("machineId"), r.Header.Get(licensing.HeaderMachineID))
		lease, err := memberEngine.IssueOfflineLeaseForMachine(p.ID, p.Username, p.DisplayName, issuer, r.URL.Query().Get("alg"), clientMachineID)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"mode":      mode,
			"lease":     lease,
			"token":     lease.Token,
			"publicKey": lease.PublicKey,
		})
	})

	// Local Desktop Micro-kernel: verify & cache cloud-signed OfflineLease for offline travel entitlement
	mux.HandleFunc("/api/v1/membership/lease/import", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		if mode != "local" {
			writeErr(w, http.StatusForbidden, "离线权益租约导入仅适用于本机微内核 (--mode local)")
			return
		}
		var req membership.ImportLeaseInput
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "离线租约请求 JSON 格式无效")
			return
		}
		userID := resolveUserID(r, "", mode)
		verified, st, effPlan, err := memberEngine.ImportOfflineLease(userID, req)
		if err != nil {
			code := http.StatusBadRequest
			if errors.Is(err, membership.ErrLeaseInvalidSignature) ||
				errors.Is(err, membership.ErrLeaseTampered) ||
				errors.Is(err, membership.ErrLeaseUntrustedKey) ||
				errors.Is(err, membership.ErrLeaseMachineMismatch) ||
				errors.Is(err, membership.ErrLeaseClockRollback) {
				code = http.StatusForbidden
			}
			writeErr(w, code, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":                    true,
			"lease":                 verified,
			"user":                  st,
			"plan":                  effPlan,
			"trustedLeasePublicKey": memberEngine.TrustedLeasePublicKeyHex(),
		})
	})

	mux.HandleFunc("/api/v1/membership/lease/config", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		if mode != "local" {
			writeErr(w, http.StatusForbidden, "仅本机微内核模式支持配置离线验签信任根")
			return
		}
		var req struct {
			TrustedPublicKey *string `json:"trustedPublicKey,omitempty"`
			ClearLease       bool    `json:"clearLease,omitempty"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "配置请求格式无效")
			return
		}
		if req.TrustedPublicKey != nil {
			if err := memberEngine.SetTrustedLeasePublicKey(*req.TrustedPublicKey); err != nil {
				code := http.StatusBadRequest
				if errors.Is(err, membership.ErrLeaseEnvKeyLocked) {
					code = http.StatusForbidden
				}
				writeErr(w, code, err.Error())
				return
			}
		}
		userID := resolveUserID(r, "", mode)
		if req.ClearLease {
			_ = memberEngine.ClearOfflineLease(userID)
		}
		st, plan, _, _ := memberEngine.GetState(userID)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":                    true,
			"user":                  st,
			"plan":                  plan,
			"trustedLeasePublicKey": memberEngine.TrustedLeasePublicKeyHex(),
			"envPinned":             memberEngine.IsLeasePublicKeyEnvPinned(),
		})
	})

	mux.HandleFunc("/api/v1/membership/byok", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			UserID  string `json:"userId"`
			Enabled bool   `json:"enabled"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Enabled {
			writeErr(w, http.StatusForbidden, "系统已启用官方统一算力网关管控：严禁客户端或个人接入自有 API Key (BYOK)，所有模型调用统一走花花官方认证通道")
			return
		}
		userID := resolveUserID(r, req.UserID, mode)
		st := memberEngine.SetBYOKMode(userID, false)
		writeJSON(w, http.StatusOK, map[string]any{"user": st, "officialApiOnly": true})
	})

	mux.HandleFunc("/api/v1/membership/order/manual", func(w http.ResponseWriter, r *http.Request) {
		p := currentPrincipal(r)
		if p == nil {
			writeErr(w, 401, "请登录")
			return
		}
		usportal.HandleManualAction(w, r, memberEngine, p.ID)
	})
	mux.HandleFunc("/api/v1/membership/order/create", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			RequestID     string `json:"requestId"`
			UserID        string `json:"userId"`
			TargetTeamID  string `json:"targetTeamId"`
			ProductID     string `json:"productId"`
			Provider      string `json:"provider"`
			SubPayType    string `json:"subPayType"`
			ClientChannel string `json:"clientChannel"`
			MachineID     string `json:"machineId"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, 400, "订单参数无效")
			return
		}
		if strings.TrimSpace(req.Provider) == membership.ManualProvider {
			p := currentPrincipal(r)
			if p == nil {
				writeErr(w, 401, "请登录")
				return
			}
			if req.TargetTeamID != "" {
				writeErr(w, 400, "人工充值仅支持个人账户")
				return
			}
			o, err := memberEngine.CreateManualOrder(p.ID, req.ProductID, usportal.ClientChannelDesktopApp, req.RequestID)
			if err != nil {
				writeErr(w, 400, err.Error())
				return
			}
			writeJSON(w, 200, map[string]any{"order": o})
			return
		}
		userID := resolveUserID(r, req.UserID, mode)
		origin := resolvePublicOrigin(r, cfg.PublicURL)
		outcome, err := paymentGw.CreateOrderWithOptions(r.Context(), payment.CreateOrderOptions{
			UserID:       userID,
			TargetTeamID: req.TargetTeamID,
			ProductID:    req.ProductID,
			ProviderID:   req.Provider,
			SubPayType:   req.SubPayType,
			PublicOrigin: origin,
		})
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		ord := outcome.Order
		clientCh := strings.ToLower(strings.TrimSpace(req.ClientChannel))
		if clientCh != usportal.ClientChannelWeb && clientCh != usportal.ClientChannelDesktopApp {
			clientCh = usportal.ClientChannelDesktopApp
		}
		memberEngine.SetOrderClientChannel(ord.ID, clientCh)
		ord.ClientChannel = clientCh
		if portalSvc != nil && portalSvc.Store() != nil {
			payURL := ord.PayCodeURL
			qrCodeURL := ""
			if ord.CheckoutMode != "redirect" {
				qrCodeURL = ord.PayCodeURL
			}
			_ = portalSvc.Store().SaveOrderMeta(r.Context(), &usportal.PortalOrderMeta{
				OrderID:         ord.ID,
				MerchantOrderNo: ord.MerchantOrderNo,
				UserID:          userID,
				ProductID:       ord.ProductID,
				ProductName:     ord.ProductName,
				Provider:        ord.Provider,
				CheckoutMode:    ord.CheckoutMode,
				ClientChannel:   clientCh,
				MachineID:       defaultStr(req.MachineID, r.Header.Get(licensing.HeaderMachineID)),
				AmountCents:     ord.AmountFen,
				BonusFen:        ord.BonusFen,
				GrantPoints:     ord.GrantMicros / membership.MicrocreditScale,
				Status:          ord.Status,
				PayURL:          payURL,
				QRCodeURL:       qrCodeURL,
				ExpiresAt:       ord.ExpiresAt,
				CreditedAt:      ord.CreditedAt,
				CreatedAt:       ord.CreatedAt,
				UpdatedAt:       time.Now(),
			})
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"order":        ord,
			"scanTask":     outcome.ScanTask,
			"qrSvg":        outcome.QRSvg,
			"scanShortUrl": outcome.ScanShortURL,
		})
	})

	// Admin membership catalog pricing, bonus points, bonus amount (赠送金额), and direct grant endpoints
	mux.HandleFunc("/api/v1/admin/membership/catalog", func(w http.ResponseWriter, r *http.Request) {
		if !requireAdmin(w, r) {
			return
		}
		switch r.Method {
		case http.MethodGet:
			c := memberEngine.GetCatalogConfig()
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":       true,
				"plans":    c.Plans,
				"products": c.Products,
				"settings": c.Settings,
			})
		case http.MethodPut, http.MethodPost:
			var in membership.CatalogUpdateInput
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				writeErr(w, http.StatusBadRequest, "套餐与赠金配置 JSON 格式无效")
				return
			}
			actor := "admin"
			if p := currentPrincipal(r); p != nil {
				actor = p.Username
			}
			c, err := memberEngine.UpdateCatalogConfig(in, actor)
			if err != nil {
				writeErr(w, http.StatusBadRequest, err.Error())
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":       true,
				"plans":    c.Plans,
				"products": c.Products,
				"settings": c.Settings,
			})
		default:
			writeErr(w, http.StatusMethodNotAllowed, "GET, PUT or POST required")
		}
	})

	mux.HandleFunc("/api/v1/admin/membership/grant", func(w http.ResponseWriter, r *http.Request) {
		if !requireAdmin(w, r) {
			return
		}
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			Kind     string `json:"kind"`
			UserID   string `json:"userId"`
			Username string `json:"username"`
			Points   int64  `json:"points"`
			BonusFen int64  `json:"bonusFen"`
			Note     string `json:"note"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "发放参数 JSON 格式无效")
			return
		}
		targetID := strings.TrimSpace(req.UserID)
		if targetID == "" && strings.TrimSpace(req.Username) != "" {
			if u, ok := authSvc.FindUser(req.Username); ok && u != nil {
				targetID = u.ID
			}
		}
		if targetID == "" {
			writeErr(w, http.StatusBadRequest, "请提供目标 userId 或 username")
			return
		}
		target, found := authSvc.FindUser(targetID)
		if !found || target.ID != targetID || (req.Kind != "" && req.Kind != "points") {
			writeErr(w, 400, "账户不存在或发放类型无效")
			return
		}
		st, err := memberEngine.AdminGrantUserCredits(target.ID, req.Points, req.BonusFen, req.Note, currentPrincipal(r).ID)
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		adminaccess.GrantDiff(r, target.ID, req.Points, req.BonusFen, false)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":   true,
			"user": st,
		})
	})

	mux.HandleFunc("/api/v1/membership/order/confirm", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			OrderID string `json:"orderId"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		p := currentPrincipal(r)
		isAdmin := p != nil && p.Role == auth.RoleAdmin
		ord, st, err := paymentGw.ConfirmLocalSandbox(req.OrderID, isAdmin)
		if err != nil {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		teams, activeTeam, _ := memberEngine.ListUserTeams(ord.UserID)
		writeJSON(w, http.StatusOK, map[string]any{"order": ord, "user": st, "teams": teams, "activeTeam": activeTeam})
	})

	mux.HandleFunc("/api/v1/membership/redeem", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			UserID string `json:"userId"`
			Code   string `json:"code"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		userID := resolveUserID(r, req.UserID, mode)
		st, granted, err := memberEngine.Redeem(userID, req.Code)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"user": st, "grantedMicros": granted})
	})

	mux.HandleFunc("/api/v1/membership/redeem/generate", func(w http.ResponseWriter, r *http.Request) {
		if !requireAdmin(w, r) {
			return
		}
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			Points int64  `json:"points"`
			PlanID string `json:"planId"`
			Note   string `json:"note"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		code, card, err := memberEngine.GenerateRedeemCode(req.Points, req.PlanID, defaultStr(req.Note, "管理员生成卡密"))
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"code": code, "card": card})
	})

	mux.HandleFunc("/api/v1/membership/consume-demo", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			UserID       string `json:"userId"`
			Scene        string `json:"scene"`
			SimulateFail bool   `json:"simulateFail"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		userID := resolveUserID(r, req.UserID, mode)
		res, err := memberEngine.ReserveCredits(userID, defaultStr(req.Scene, "canvas_ai_gen"), "", 0)
		if err != nil {
			writeErr(w, http.StatusPaymentRequired, err.Error())
			return
		}
		if req.SimulateFail {
			res, st, err := memberEngine.RefundReservation(res.ID, "模拟上游模型超时自动退回")
			if err != nil {
				writeErr(w, http.StatusInternalServerError, err.Error())
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"reservation": res, "user": st, "action": "refunded"})
			return
		}
		actual := (res.ReservedMicros * 80) / 100
		res, st, err := memberEngine.SettleReservation(res.ID, actual)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"reservation": res, "user": st, "action": "settled"})
	})

	// Reserved Yingce Canvas Unified Payment / Points Metering Bridge (linked to Huahua Membership)
	yingceBilling := yingce.NewBillingBridge(memberEngine)
	yingceBilling.RegisterRoutes(mux, func(r *http.Request) (string, string, string, bool) {
		if u, err := authSvc.AuthenticateRequest(r); err == nil && u != nil {
			return u.ID, u.Username, string(u.Role), true
		}
		if mode != "server" {
			return "local-admin", "local-admin", string(auth.RoleAdmin), true
		}
		return "", "", "", false
	})

	// =========================================================================
	// 6. Yingce Plugin Registry, Encrypted Official Channels & Multimodal Task Gateway
	// =========================================================================
	yingcePricing := yingceTasks.PricingStore()
	if yingcePricing == nil {
		yingcePricing, _ = yingce.NewPricingStore(cfg.DataDir)
		yingceTasks.SetPricingStore(yingcePricing)
	}
	registerTeamAndOfficialGatewayRoutes(mux, mode, authSvc, memberEngine, licEng, yingceReg, yingceChannels, yingceTasks, cfg.HTTPClient)
	// 剪辑云端仅供查账，MCP 在本机执行。
	var cutGateway *cutgw.Gateway
	var sound *soundgw.Service
	if mode == "server" {
		cutGateway, err = mount(mux, cfg.DataDir, authSvc, memberEngine)
		if err == nil {
			cutGateway.CanvasRows = yingceTasks.OperationsRows
		}
		if err != nil {
			return nil, fmt.Errorf("启动剪辑模型管控失败，保留原存储并检查配置: %w", err)
		}
		// 声音设计有自己的开关和配置，不经过 cutgw，也不改变它的锁。
		if sound, err = soundgw.Mount(mux, cfg.DataDir, authSvc, memberEngine, cfg.soundPipeline); err != nil {
			return nil, fmt.Errorf("启动声音设计失败，保留原存储并检查配置: %w", err)
		}
	}
	registerHuahuaCanvasRoutes(mux, mode, authSvc, memberEngine, yingceReg, yingceChannels, yingceTasks, yingcePricing, cfg.WebDir)
	registerEmbeddedYingceCanvasRoutes(mux, mode, cfg.DataDir, cfg.WebDir, authSvc, memberEngine, yingceReg, yingceChannels, yingcePricing)
	currentYingceSidecar().remoteURL = func() string { return resolveRemoteOfficialServerURL(licEng) } // HC-21
	if _, err := registerYingceDramaStudioRoutes(mux, mode, cfg.DataDir, authSvc, collabHub, skillSvc, yingceTasks); err != nil {
		return nil, fmt.Errorf("init yingce drama studio store: %w", err)
	}

	mux.HandleFunc("/api/v1/yingce/plugins", func(w http.ResponseWriter, r *http.Request) {
		capFilter := r.URL.Query().Get("capability")
		writeJSON(w, http.StatusOK, map[string]any{
			"plugins":         yingceReg.ListPlugins(capFilter),
			"providers":       yingceReg.ListProviders(capFilter),
			"models":          yingceReg.RecommendedModels(),
			"stats":           yingceReg.Stats(),
			"officialApiOnly": true,
		})
	})

	// M22: AI-assisted / deterministic API documentation parser & one-click hot plugin deployer (Official-API-Only RBAC)
	mux.HandleFunc("/api/v1/yingce/plugins/deploy-from-doc", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		p := currentPrincipal(r)
		if mode == "server" && p == nil {
			writeErr(w, http.StatusUnauthorized, auth.ErrUnauthorized.Error())
			return
		}
		userID := resolveUserID(r, "", mode)
		isAdmin := isOfficialChannelAdmin(r, mode)

		var req yingce.DeployPluginFromDocRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "接口文档热部署请求 JSON 格式无效")
			return
		}

		// Official-API-Only & anti-SSRF boundaries across BOTH desktop and server modes
		if !isAdmin {
			if strings.EqualFold(strings.TrimSpace(string(req.ChannelScope)), string(yingce.ScopeSystem)) || strings.TrimSpace(req.APIKey) != "" || strings.TrimSpace(req.SecretKey) != "" {
				writeErr(w, http.StatusForbidden, "系统已启用官方统一算力网关管控：严禁非管理员自行接入 API Key 或创建模型渠道")
				return
			}
			if req.AllowLocalEndpoint {
				writeErr(w, http.StatusForbidden, "仅平台超级管理员允许启用本地/内网端点探测（防 SSRF 保护）")
				return
			}
			if !req.DryRun {
				writeErr(w, http.StatusForbidden, "写入全局插件目录仅限平台管理员操作（普通用户仅可使用 dryRun: true 预览协议解析结构）")
				return
			}
		}

		res, err := yingce.DeployPluginFromDoc(r.Context(), yingceReg, yingceChannels, cfg.DataDir, userID, isAdmin, req)
		if err != nil {
			writeYingceErr(w, err, nil)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("/api/v1/yingce/models", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"models":          yingceReg.RecommendedModels(),
			"stats":           yingceReg.Stats(),
			"officialApiOnly": true,
		})
	})

	mux.HandleFunc("/api/v1/yingce/channels", func(w http.ResponseWriter, r *http.Request) {
		userID := resolveUserID(r, r.URL.Query().Get("userId"), mode)
		isAdmin := isOfficialChannelAdmin(r, mode)

		if r.Method == http.MethodPost {
			if !isAdmin {
				writeErr(w, http.StatusForbidden, "系统已启用官方统一算力网关管控：禁止客户端或个人自行接入第三方 API Key")
				return
			}
			var req yingce.SaveChannelInput
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "渠道配置 JSON 格式无效")
				return
			}
			view, err := yingceChannels.SaveChannel(userID, isAdmin, req)
			if err != nil {
				writeYingceErr(w, err, nil)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"channel": view})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"channels":        yingceChannels.ListVisibleChannels(userID, isAdmin),
			"officialApiOnly": true,
		})
	})

	mux.HandleFunc("/api/v1/yingce/channels/delete", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		userID := resolveUserID(r, "", mode)
		isAdmin := isOfficialChannelAdmin(r, mode)
		if !isAdmin {
			writeErr(w, http.StatusForbidden, "仅平台超级管理员可删除官方模型渠道")
			return
		}
		var req struct {
			ChannelID string `json:"channelId"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if err := yingceChannels.DeleteChannel(userID, isAdmin, req.ChannelID); err != nil {
			writeYingceErr(w, err, nil)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	// M15: Real upstream connectivity & model discovery probe for official Yingce channels (Admin Only)
	mux.HandleFunc("/api/v1/yingce/channels/probe", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		userID := resolveUserID(r, "", mode)
		isAdmin := isOfficialChannelAdmin(r, mode)
		var req yingce.ProbeChannelRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "渠道连通性探测请求 JSON 格式无效")
			return
		}
		res := yingceChannels.ProbeChannel(r.Context(), userID, isAdmin, req)
		writeJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("/api/v1/yingce/tasks/generate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req yingce.SubmitTaskInput
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "生成请求参数格式无效")
			return
		}
		p := currentPrincipal(r)
		req.UserID = resolveUserID(r, req.UserID, mode)
		isAdmin := p != nil && p.Role == auth.RoleAdmin
		if p != nil && (req.ActorName == "" || mode == "server") {
			req.ActorName = p.DisplayName
		}
		if req.ActorName == "" {
			req.ActorName = "本机创作者"
		}

		if strings.TrimSpace(req.RoomID) != "" {
			if err := collabHub.CheckNodeEditable(req.RoomID, req.NodeID, req.UserID, req.ActorName, isAdmin); err != nil {
				if errors.Is(err, collab.ErrNodeLocked) {
					writeErr(w, http.StatusConflict, err.Error())
					return
				}
				writeErr(w, http.StatusForbidden, err.Error())
				return
			}
		}

		licReceipt, okGate := enforceFeatureAccessGate(w, r, licEng, req.UserID, "canvas.ai_generate")
		if !okGate {
			return
		}
		task, err := yingceTasks.Submit(r.Context(), req)
		finishFeatureAccessGate(licEng, licReceipt, err)
		if err != nil {
			writeYingceErr(w, err, task)
			return
		}
		st, _, _, _ := memberEngine.GetState(req.UserID)
		teams, activeTeam, _ := memberEngine.ListUserTeams(req.UserID)
		writeJSON(w, http.StatusOK, map[string]any{
			"task":       task,
			"user":       st,
			"teams":      teams,
			"activeTeam": activeTeam,
		})
	})

	mux.HandleFunc("/api/v1/yingce/tasks", func(w http.ResponseWriter, r *http.Request) {
		p := currentPrincipal(r)
		userID := resolveUserID(r, r.URL.Query().Get("userId"), mode)
		isAdmin := mode != "server" || (p != nil && p.Role == auth.RoleAdmin)
		writeJSON(w, http.StatusOK, map[string]any{
			"tasks": yingceTasks.ListTasks(userID, isAdmin, 30),
		})
	})

	mux.HandleFunc("/api/v1/yingce/tasks/", func(w http.ResponseWriter, r *http.Request) {
		rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/yingce/tasks/"), "/")
		if rest == "" {
			writeErr(w, http.StatusBadRequest, "缺少 taskId")
			return
		}
		p := currentPrincipal(r)
		userID := resolveUserID(r, "", mode)
		isAdmin := mode != "server" || (p != nil && p.Role == auth.RoleAdmin)

		if strings.HasSuffix(rest, "/cancel") {
			if r.Method != http.MethodPost {
				writeErr(w, http.StatusMethodNotAllowed, "POST required")
				return
			}
			taskID := strings.TrimSuffix(rest, "/cancel")
			t, err := yingceTasks.CancelTask(taskID, userID, isAdmin)
			if err != nil {
				writeYingceErr(w, err, nil)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"task": t})
			return
		}

		t, ok := yingceTasks.GetTask(rest)
		if !ok {
			writeErr(w, http.StatusNotFound, "生成任务不存在")
			return
		}
		if mode == "server" && !isAdmin && t.UserID != userID {
			writeErr(w, http.StatusForbidden, "无权查看他人任务")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"task": t})
	})

	mux.HandleFunc("/api/v1/yingce/media/", func(w http.ResponseWriter, r *http.Request) {
		rawName := strings.TrimPrefix(r.URL.Path, "/api/v1/yingce/media/")
		safeName := filepath.Base(rawName)
		if safeName == "" || safeName == "." || safeName == ".." || strings.Contains(rawName, "/") || strings.Contains(rawName, `\`) {
			http.NotFound(w, r)
			return
		}
		// P0-08: Always enforce nosniff and sandbox/force-download active document types (SVG/HTML/XML) to prevent stored XSS
		w.Header().Set("X-Content-Type-Options", "nosniff")
		ext := strings.ToLower(filepath.Ext(safeName))
		switch ext {
		case ".svg", ".svgz", ".html", ".htm", ".xml", ".xhtml":
			w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
			w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, strings.NewReplacer(`"`, "", "\r", "", "\n", "").Replace(safeName)))
		default:
			w.Header().Set("Content-Security-Policy", "default-src 'none'; media-src 'self'; img-src 'self'")
		}
		fullPath := filepath.Join(yingceTasks.MediaDir(), safeName)
		if ext := strings.ToLower(filepath.Ext(fullPath)); ext == ".html" || ext == ".js" || ext == ".css" {
			w.Header().Set("Cache-Control", "no-cache")
		}
		http.ServeFile(w, r, fullPath)
	})

	// =========================================================================
	// 6b. Collaborative Canvas Rooms, Role Invites, Snapshots & Guarded WebSocket
	// =========================================================================
	mux.HandleFunc("/api/v1/collab/rooms", func(w http.ResponseWriter, r *http.Request) {
		p := currentPrincipal(r)
		userID := resolveUserID(r, "", mode)
		isAdmin := p != nil && p.Role == auth.RoleAdmin
		dispName := "本机创作者"
		if p != nil && p.DisplayName != "" {
			dispName = p.DisplayName
		}

		if r.Method == http.MethodPost {
			var req struct {
				Name string `json:"name"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			rm := collabHub.CreateRoomForUser(defaultStr(req.Name, "新建多人协作分镜画布"), userID, dispName)
			writeJSON(w, http.StatusOK, map[string]any{"room": rm})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"rooms": collabHub.ListRoomsForUser(userID, isAdmin)})
	})

	mux.HandleFunc("/api/v1/collab/rooms/join", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		p := currentPrincipal(r)
		userID := resolveUserID(r, "", mode)
		var req struct {
			InviteCode  string `json:"inviteCode"`
			DisplayName string `json:"displayName"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		dispName := req.DisplayName
		if p != nil && (dispName == "" || mode == "server") {
			dispName = p.DisplayName
		}
		snap, member, err := collabHub.JoinRoomByInvite(req.InviteCode, userID, defaultStr(dispName, userID))
		if err != nil {
			code := http.StatusBadRequest
			if errors.Is(err, collab.ErrEditorQuotaExceeded) {
				code = http.StatusForbidden
			}
			writeErr(w, code, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"room":   snap,
			"member": member,
		})
	})

	mux.HandleFunc("/api/v1/collab/rooms/", func(w http.ResponseWriter, r *http.Request) {
		rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/collab/rooms/"), "/")
		if rest == "" {
			writeErr(w, http.StatusBadRequest, "缺少 roomId")
			return
		}
		parts := strings.Split(rest, "/")
		roomID := parts[0]
		p := currentPrincipal(r)
		userID := resolveUserID(r, "", mode)
		isAdmin := p != nil && p.Role == auth.RoleAdmin
		actorName := "本机创作者"
		if p != nil && p.DisplayName != "" {
			actorName = p.DisplayName
		}

		// GET /api/v1/collab/rooms/{roomId}
		if len(parts) == 1 {
			snap, role, maxEd, planName, err := collabHub.GetRoomDetail(roomID, userID, isAdmin)
			if err != nil {
				writeCollabErr(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"room":             snap,
				"role":             role,
				"maxCollabEditors": maxEd,
				"planName":         planName,
			})
			return
		}

		switch parts[1] {
		case "invites":
			if r.Method == http.MethodPost {
				var req struct {
					Role           string `json:"role"`
					ExpiresInHours int    `json:"expiresInHours"`
					MaxUses        int    `json:"maxUses"`
				}
				_ = json.NewDecoder(r.Body).Decode(&req)
				inv, err := collabHub.CreateInvite(roomID, userID, isAdmin, collab.RoomRole(defaultStr(req.Role, "editor")), req.ExpiresInHours, req.MaxUses)
				if err != nil {
					writeCollabErr(w, err)
					return
				}
				writeJSON(w, http.StatusOK, map[string]any{"invite": inv})
				return
			}
			snap, role, _, _, err := collabHub.GetRoomDetail(roomID, userID, isAdmin)
			if err != nil {
				writeCollabErr(w, err)
				return
			}
			if role != collab.RoleOwner && !isAdmin {
				writeErr(w, http.StatusForbidden, "仅房主可查看房间邀请码列表")
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"invites": snap.Invites})

		case "snapshots":
			// POST /api/v1/collab/rooms/{roomId}/snapshots/{snapId}/restore
			if len(parts) >= 4 && parts[3] == "restore" {
				if r.Method != http.MethodPost {
					writeErr(w, http.StatusMethodNotAllowed, "POST required")
					return
				}
				snapID := parts[2]
				restored, err := collabHub.RestoreSnapshot(roomID, snapID, userID, actorName, isAdmin)
				if err != nil {
					writeCollabErr(w, err)
					return
				}
				writeJSON(w, http.StatusOK, map[string]any{"room": restored})
				return
			}

			if r.Method == http.MethodPost {
				var req struct {
					Title  string `json:"title"`
					Reason string `json:"reason"`
				}
				_ = json.NewDecoder(r.Body).Decode(&req)
				created, err := collabHub.CreateSnapshot(roomID, userID, actorName, req.Title, req.Reason, isAdmin)
				if err != nil {
					writeCollabErr(w, err)
					return
				}
				writeJSON(w, http.StatusOK, map[string]any{"snapshot": created})
				return
			}

			snaps, curLamport, err := collabHub.ListSnapshots(roomID, userID, isAdmin)
			if err != nil {
				writeCollabErr(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"snapshots":      snaps,
				"currentLamport": curLamport,
			})

		case "export":
			bundle, err := collabHub.ExportProject(roomID, userID, isAdmin)
			if err != nil {
				writeCollabErr(w, err)
				return
			}
			writeJSON(w, http.StatusOK, bundle)

		case "import":
			if r.Method != http.MethodPost {
				writeErr(w, http.StatusMethodNotAllowed, "POST required")
				return
			}
			var bundle collab.CanvasProjectBundle
			if err := json.NewDecoder(io.LimitReader(r.Body, 16<<20)).Decode(&bundle); err != nil {
				writeErr(w, http.StatusBadRequest, "导入 JSON 工程格式无效")
				return
			}
			restored, err := collabHub.ImportProject(roomID, userID, actorName, isAdmin, bundle)
			if err != nil {
				writeCollabErr(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"room": restored})

		case "import-nodes":
			if r.Method != http.MethodPost {
				writeErr(w, http.StatusMethodNotAllowed, "POST required")
				return
			}
			var req struct {
				Nodes []*collab.CanvasNode `json:"nodes"`
				Edges []*collab.CanvasEdge `json:"edges"`
			}
			if err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "批量导入画布节点 JSON 格式无效")
				return
			}
			res, err := collabHub.ImportNodesAndEdgesForUser(roomID, userID, actorName, isAdmin, req.Nodes, req.Edges)
			if err != nil {
				writeCollabErr(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":     true,
				"result": res,
			})

		default:
			writeErr(w, http.StatusNotFound, "未知的协作房间子路由")
		}
	})

	mux.HandleFunc("/ws/collab", func(w http.ResponseWriter, r *http.Request) {
		p := currentPrincipal(r)
		q := r.URL.Query()
		roomID := defaultStr(q.Get("roomId"), "room-main-studio")
		userID := defaultStr(q.Get("userId"), "local-admin")
		dispName := q.Get("name")
		isAdmin := false
		if p != nil {
			userID = p.ID
			isAdmin = p.Role == auth.RoleAdmin
			if dispName == "" {
				dispName = p.DisplayName
			}
		}
		role, authErr := collabHub.AuthorizeWSConnect(roomID, userID, isAdmin)
		if authErr != nil {
			writeCollabErr(w, authErr)
			return
		}
		conn, err := ws.Upgrade(w, r)
		if err != nil {
			if errors.Is(err, ws.ErrForbiddenOrigin) {
				return
			}
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		collabHub.ServeWSWithRole(conn, roomID, userID, dispName, q.Get("color"), role)
	})

	// =========================================================================
	// 7. Instant Chat 2.0: Strict ACL Channels, Rich Media, Dice & WebSocket
	// =========================================================================
	mux.HandleFunc("/api/v1/chat/lobby", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, 405, "POST required")
			return
		}
		var req struct {
			Joined *bool `json:"joined"`
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || req.Joined == nil {
			writeErr(w, 400, "请选择加入或退出大厅")
			return
		}
		actor := chatActor(r, mode, "", "", "")
		if err := chatSvc.SetLobbyJoined(actor, *req.Joined); err != nil {
			writeChatErr(w, err)
			return
		}
		if *req.Joined {
			_, _ = chatSvc.MarkRead(actor, "group:all", 0)
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/v1/chat/channels", func(w http.ResponseWriter, r *http.Request) {
		actor := chatActor(r, mode, "", "", "")
		writeJSON(w, http.StatusOK, map[string]any{
			"channels": chatSvc.ChannelsForActor(actor), "lobbyMembership": true,
			"contacts": chatSvc.Contacts(),
			"profile":  chatSvc.GetProfile(actor),
		})
	})

	mux.HandleFunc("/api/v1/chat/contacts", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"contacts": chatSvc.Contacts(),
		})
	})

	mux.HandleFunc("/api/v1/chat/profile", func(w http.ResponseWriter, r *http.Request) {
		actor := chatActor(r, mode, "", "", "")
		if r.Method == http.MethodPost {
			var req chat.ProfileUpdateInput
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "资料格式无效")
				return
			}
			prof, err := chatSvc.UpdateProfile(actor, req)
			if err != nil {
				writeChatErr(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"profile": prof})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"profile": chatSvc.GetProfile(actor)})
	})

	mux.HandleFunc("/api/v1/chat/groups", func(w http.ResponseWriter, r *http.Request) {
		actor := chatActor(r, mode, "", "", "")
		if r.Method == http.MethodPost {
			var req struct {
				Name      string   `json:"name"`
				MemberIDs []string `json:"memberIds"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "建群请求格式无效")
				return
			}
			grp, err := chatSvc.CreateGroup(actor, req.Name, req.MemberIDs)
			if err != nil {
				writeChatErr(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"group": grp})
			return
		}
		all := chatSvc.ChannelsForActor(actor)
		var groups []chat.Channel
		for _, ch := range all {
			if ch.Kind == "custom" {
				groups = append(groups, ch)
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"groups": groups})
	})

	mux.HandleFunc("/api/v1/chat/groups/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/chat/groups/"), "/")
		rest = strings.TrimSuffix(rest, "/members")
		rest = strings.Trim(rest, "/")
		if rest == "" {
			writeErr(w, http.StatusBadRequest, "缺少群聊 ID")
			return
		}
		var req struct {
			Name            *string  `json:"name,omitempty"`
			MemberIDs       []string `json:"memberIds"`
			AddMemberIDs    []string `json:"addMemberIds"`
			RemoveMemberIDs []string `json:"removeMemberIds"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "群成员更新请求格式无效")
			return
		}
		actor := chatActor(r, mode, "", "", "")
		grp, err := chatSvc.UpdateGroup(actor, rest, req.Name, req.MemberIDs, req.AddMemberIDs, req.RemoveMemberIDs)
		if err != nil {
			writeChatErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"group": grp})
	})

	mux.HandleFunc("/api/v1/chat/dm/open", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			TargetUserID string `json:"targetUserId"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		actor := chatActor(r, mode, "", "", "")
		dmID, err := chat.DirectChannelID(actor.UserID, req.TargetUserID)
		if err != nil {
			writeChatErr(w, err)
			return
		}
		canon, err := chatSvc.AuthorizeChannel(actor, dmID)
		if err != nil {
			writeChatErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"channelId": canon})
	})

	mux.HandleFunc("/api/v1/chat/messages", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var req struct {
				chat.SendInput
				SenderID string `json:"senderId"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "消息参数格式无效")
				return
			}
			actor := chatActor(r, mode, req.SenderID, req.DisplayName, req.RoleBadge)
			msg, err := chatSvc.SendRich(actor, req.SendInput)
			if err != nil {
				writeChatErr(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"message": msg})
			return
		}
		q := r.URL.Query()
		beforeSeq, _ := strconv.ParseInt(q.Get("beforeSeq"), 10, 64)
		limit, _ := strconv.Atoi(q.Get("limit"))
		actor := chatActor(r, mode, "", "", "")
		msgs, err := chatSvc.QueryHistoryAuthorized(actor, q.Get("channelId"), beforeSeq, limit, q.Get("q"))
		if err != nil {
			writeChatErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"messages": msgs})
	})

	mux.HandleFunc("/api/v1/chat/search", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		limit, _ := strconv.Atoi(q.Get("limit"))
		actor := chatActor(r, mode, "", "", "")
		msgs, err := chatSvc.SearchAuthorized(actor, q.Get("channelId"), q.Get("q"), limit)
		if err != nil {
			writeChatErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"messages": msgs})
	})

	mux.HandleFunc("/api/v1/chat/read", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			ChannelID string `json:"channelId"`
			SeqID     int64  `json:"seqId"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		actor := chatActor(r, mode, "", "", "")
		ch, err := chatSvc.MarkRead(actor, req.ChannelID, req.SeqID)
		if err != nil {
			writeChatErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"channel": ch})
	})

	mux.HandleFunc("/api/v1/chat/dice", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			ChannelID   string `json:"channelId"`
			ClientMsgID string `json:"clientMsgId"`
			RoleBadge   string `json:"roleBadge"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		actor := chatActor(r, mode, "", "", req.RoleBadge)
		msg, err := chatSvc.SendRich(actor, chat.SendInput{
			ChannelID:   req.ChannelID,
			ClientMsgID: req.ClientMsgID,
			RoleBadge:   req.RoleBadge,
			MediaKind:   "dice",
		})
		if err != nil {
			writeChatErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"message": msg})
	})

	mux.HandleFunc("/api/v1/admin/chat/dice-override", func(w http.ResponseWriter, r *http.Request) {
		if !requireAdmin(w, r) {
			return
		}
		actor := chatActor(r, mode, "", "", "")
		if r.Method == http.MethodPost {
			var req struct {
				TargetUserID   string `json:"targetUserId"`
				TargetUsername string `json:"targetUsername"`
				Value          int    `json:"value"`
				Clear          bool   `json:"clear"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "请求参数格式无效")
				return
			}
			val := req.Value
			if req.Clear {
				val = 0
			}
			ov, err := chatSvc.SetDiceOverride(actor, req.TargetUserID, req.TargetUsername, val)
			if err != nil {
				writeChatErr(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "override": ov})
			return
		}
		list, err := chatSvc.ListDiceOverrides(actor)
		if err != nil {
			writeChatErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"overrides": list})
	})

	mux.HandleFunc("/api/v1/admin/chat/settings", func(w http.ResponseWriter, r *http.Request) {
		if !requireAdmin(w, r) {
			return
		}
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			AllowMemberMentionAll bool `json:"allowMemberMentionAll"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		chatSvc.SetAllowMemberMentionAll(req.AllowMemberMentionAll)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "allowMemberMentionAll": req.AllowMemberMentionAll})
	})

	mux.HandleFunc("/api/v1/chat/media/upload", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		// Enforce hard 32MB ceiling (+1MB multipart boundary overhead)
		r.Body = http.MaxBytesReader(w, r.Body, chat.MaxMediaUploadBytes+(1<<20))
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			var maxBytesErr *http.MaxBytesError
			if errors.As(err, &maxBytesErr) || strings.Contains(strings.ToLower(err.Error()), "request body too large") {
				writeErr(w, http.StatusRequestEntityTooLarge, chat.ErrMediaTooLarge.Error())
				return
			}
			writeErr(w, http.StatusBadRequest, "上传表单格式无效: "+err.Error())
			return
		}
		defer func() {
			if r.MultipartForm != nil {
				_ = r.MultipartForm.RemoveAll()
			}
		}()

		file, hdr, err := r.FormFile("file")
		if err != nil {
			writeErr(w, http.StatusBadRequest, "缺少上传文件字段 file")
			return
		}
		defer file.Close()

		channelID := defaultStr(r.FormValue("channelId"), r.URL.Query().Get("channelId"))
		mediaKind := defaultStr(r.FormValue("mediaKind"), r.URL.Query().Get("mediaKind"))
		durSec, _ := strconv.ParseFloat(defaultStr(r.FormValue("duration"), "0"), 64)
		transcript := r.FormValue("transcript")
		actor := chatActor(r, mode, "", "", "")

		meta, err := chatSvc.SaveMedia(actor, channelID, hdr.Filename, mediaKind, durSec, transcript, file)
		if err != nil {
			writeChatErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"media": meta})
	})

	mux.HandleFunc("/api/v1/chat/media/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; media-src 'self'; img-src 'self'")
		rawFileID := strings.TrimPrefix(r.URL.Path, "/api/v1/chat/media/")
		actor := chatActor(r, mode, "", "", "")
		if err := chatSvc.ServeMedia(w, r, actor, rawFileID); err != nil {
			writeChatErr(w, err)
		}
	})

	mux.HandleFunc("/api/v1/chat/recall", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			MessageID string `json:"messageId"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		actor := chatActor(r, mode, "", "", "")
		if err := chatSvc.RecallByActor(actor, req.MessageID); err != nil {
			if errors.Is(err, chat.ErrRecallExpired) {
				writeJSON(w, http.StatusForbidden, map[string]any{
					"error":     err.Error(),
					"errorCode": "RECALL_EXPIRED",
					"code":      "RECALL_EXPIRED",
				})
				return
			}
			if errors.Is(err, chat.ErrRecallForbidden) {
				writeErr(w, http.StatusForbidden, err.Error())
				return
			}
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	mux.HandleFunc("/api/v1/chat/burst", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		if mode == "server" && !requireAdmin(w, r) {
			return
		}
		var req struct {
			ChannelID string `json:"channelId"`
			Count     int    `json:"count"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		actor := chatActor(r, mode, "", "", "")
		canon, err := chatSvc.AuthorizeChannel(actor, defaultStr(req.ChannelID, "group:all"))
		if err != nil {
			writeChatErr(w, err)
			return
		}
		total := chatSvc.BenchmarkBurst(canon, req.Count)
		writeJSON(w, http.StatusOK, map[string]any{"total": total})
	})

	mux.HandleFunc("/ws/chat", func(w http.ResponseWriter, r *http.Request) {
		actor := chatActor(r, mode, "", "", "")
		conn, err := ws.Upgrade(w, r)
		if err != nil {
			if errors.Is(err, ws.ErrForbiddenOrigin) {
				return
			}
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		chatSvc.ServeWSActor(conn, actor)
	})

	// =========================================================================
	// 8. Canonical Frame-Accurate Timeline API
	// =========================================================================
	mux.HandleFunc("/api/v1/timeline", func(w http.ResponseWriter, r *http.Request) {
		tlMu.Lock()
		defer tlMu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"timeline": demoTimeline})
	})

	mux.HandleFunc("/api/v1/timeline/trim", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			ClipID         string `json:"clipId"`
			DurationFrames int64  `json:"durationFrames"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		tlMu.Lock()
		err := demoTimeline.RippleTrimClip(req.ClipID, req.DurationFrames)
		snap := demoTimeline
		tlMu.Unlock()
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"timeline": snap})
	})

	mux.HandleFunc("/api/v1/timeline/undo", func(w http.ResponseWriter, r *http.Request) {
		tlMu.Lock()
		ok := demoTimeline.Undo()
		snap := demoTimeline
		tlMu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"ok": ok, "timeline": snap})
	})

	registerEditingRoutes(mux, editSvc, licEng, mode)
	registerM5Routes(mux, mode, editSvc, studioSvc, a831Svc, createSvc, ecoSvc, collabHub, licEng)
	registerDramaDailyRoutes(mux, mode)
	stopDramaDaily := startDramaDailyCollector(context.Background(), cfg.DataDir, studioSvc)
	registerM7Routes(mux, mode, authSvc, memberEngine, licEng, siteAdminSvc, portalSvc.NeedsEmail)
	registerM8Routes(mux, mode, chatSvc, studioSvc, a831Svc, ecoSvc, licEng)
	registerM28Routes(mux, mode, authSvc, chatSvc, syncUserToChatAndLAN)
	registerChatArchiveRoutes(mux, mode, cfg.DataDir, authSvc)
	registerCloudBridgeRoutes(mux, mode, authSvc, func(u *auth.UserAccount) {
		memberEngine.EnsureUserAccount(u.ID, u.DisplayName)
		syncUserToChatAndLAN(u, true)
	})
	registerV64Routes(mux, mode, editSvc, studioSvc, memberEngine)
	videoDataDir = cfg.DataDir
	registerV65Routes(mux, mode, editSvc)

	// Shared dual-mode auth helpers for modular sub-engines (M10 / M13B / M14 / M17 / M18)
	optionalIdentity := func(r *http.Request) (userID, username, role string, loggedIn bool) {
		p := currentPrincipal(r)
		if p == nil {
			if mode == "local" {
				return "local-admin", "local-admin", string(auth.RoleAdmin), true
			}
			if authed, aErr := authSvc.AuthenticateRequest(r); aErr == nil && authed != nil {
				p = authed
			}
		}
		if p == nil {
			return "", "", "", false
		}
		return p.ID, p.Username, string(p.Role), true
	}

	requireUserIdentity := func(w http.ResponseWriter, r *http.Request) (userID, username, role string, ok bool) {
		if mode == "local" {
			if p := currentPrincipal(r); p != nil {
				return p.ID, p.Username, string(p.Role), true
			}
			return "local-admin", "local-admin", string(auth.RoleAdmin), true
		}
		p := currentPrincipal(r)
		if p == nil {
			var aErr error
			p, aErr = authSvc.AuthenticateRequest(r)
			if errors.Is(aErr, auth.ErrSessionReplaced) {
				writeJSON(w, http.StatusUnauthorized, map[string]any{"error": aErr.Error(), "errorCode": "SESSION_REPLACED"})
				return "", "", "", false
			}
			if aErr != nil || p == nil {
				writeErr(w, http.StatusUnauthorized, auth.ErrUnauthorized.Error())
				return "", "", "", false
			}
		}
		return p.ID, p.Username, string(p.Role), true
	}

	requireAdminIdentity := func(w http.ResponseWriter, r *http.Request) (userID, username string, ok bool) {
		if mode == "local" {
			if p := currentPrincipal(r); p != nil {
				if p.Role != auth.RoleAdmin && !adminaccess.Granted(r, p.ID) {
					adminAuthError(w, r, http.StatusForbidden, auth.ErrForbidden.Error())
					return "", "", false
				}
				return p.ID, p.Username, true
			}
			return "local-admin", "local-admin", true
		}
		p := currentPrincipal(r)
		if p == nil {
			var aErr error
			p, aErr = authSvc.AuthenticateRequest(r)
			if aErr != nil || p == nil {
				adminAuthError(w, r, http.StatusUnauthorized, auth.ErrUnauthorized.Error())
				return "", "", false
			}
		}
		if p.Role != auth.RoleAdmin && !adminaccess.Granted(r, p.ID) {
			adminAuthError(w, r, http.StatusForbidden, auth.ErrForbidden.Error())
			return "", "", false
		}
		return p.ID, p.Username, true
	}

	// M10 Overseas Short Drama Ranking 4D BI APIs (local mode uses local identity; server mode enforces JWT)
	overseasSvc.RegisterRoutes(mux, overseasrank.RouteOptions{
		RequireAuth: func(w http.ResponseWriter, r *http.Request) (string, string, bool) {
			uid, _, role, ok := requireUserIdentity(w, r)
			return uid, role, ok
		},
	})

	// M11 US-Server Portal Storefront (/portal), Admin Skeleton (/portal/admin) & Portal REST APIs
	portalSvc.RegisterRoutes(mux)

	// M13B Unified Site Management, Login Audit, Payment Destinations, Anti-Bot & Download Center
	// 客户端检查更新时上报的版本，交给站长后台「用户」页展示（webmasterSvc 在后面创建）。
	var clientVersionSink *webmaster.Service
	siteAdminSvc.RegisterRoutes(mux, siteadmin.RouteOptions{
		RequireAuth:        requireUserIdentity,
		RequireAdmin:       requireAdminIdentity,
		OptionalAuth:       optionalIdentity,
		LocalInstallerPath: resolveLocalInstallerPath(),
		OnUpdateCheck: func(r *http.Request, currentVersion string) {
			if clientVersionSink == nil {
				return
			}
			uid, uname, _, loggedIn := optionalIdentity(r)
			if !loggedIn || uid == "" {
				return
			}
			clientVersionSink.RecordClientVersion(uid, uname, currentVersion, r.Header.Get(licensing.HeaderMachineID), licensing.ExtractClientIP(r))
		},
		OnUserAction: func(userID, action, reason string) error {
			switch action {
			case siteadmin.ActionRevokeSessions:
				if _, ok := authSvc.FindUser(userID); !ok {
					return nil
				}
				_, err := authSvc.RevokeUser(userID, reason, "revoke")
				return err
			case siteadmin.ActionBan:
				if _, ok := authSvc.FindUser(userID); !ok {
					return nil
				}
				_, err := authSvc.RevokeUser(userID, reason, "disable")
				return err
			case siteadmin.ActionUnban:
				if _, ok := authSvc.FindUser(userID); !ok {
					return nil
				}
				_, err := authSvc.RevokeUser(userID, reason, "restore")
				return err
			default:
				return nil
			}
		},
		StatsProvider: func() siteadmin.ExternalOverviewStats {
			users := authSvc.ListUsers()
			activeUsers := 0
			for _, u := range users {
				if u.Status == auth.StatusActive {
					activeUsers++
				}
			}
			licenses, machines, _, _, _ := licEng.ListAdminOverview()
			activatedLic := 0
			for _, lc := range licenses {
				if lc != nil && strings.TrimSpace(lc.BoundMachineID) != "" && !lc.Revoked {
					activatedLic++
				}
			}
			frozenMach := 0
			for _, m := range machines {
				if m != nil && m.Status == licensing.MachineStatusFrozen {
					frozenMach++
				}
			}
			return siteadmin.ExternalOverviewStats{
				TotalRegisteredUsers: len(users),
				ActiveUsers:          activeUsers,
				BoundMachines:        len(machines),
				FrozenMachines:       frozenMach,
				TotalLicenseCodes:    len(licenses),
				ActivatedLicenses:    activatedLic,
			}
		},
	})

	// M14 Skill & Workflow SOP Hub (with live bridge into Yingce infinite canvas collab rooms)
	skillSvc.RegisterRoutes(mux, skillhub.RouteOptions{
		RequireAuth:  requireUserIdentity,
		OptionalAuth: optionalIdentity,
		OnImportToRoom: func(roomID, userID string, nodes []skillhub.CanvasImportNode, edges []skillhub.CanvasImportEdge) error {
			actorName := userID
			isAdmin := mode != "server"
			if u, ok := authSvc.FindUser(userID); ok {
				if strings.TrimSpace(u.DisplayName) != "" {
					actorName = u.DisplayName
				} else if strings.TrimSpace(u.Username) != "" {
					actorName = u.Username
				}
				if u.Role == auth.RoleAdmin {
					isAdmin = true
				}
			}
			cNodes := make([]*collab.CanvasNode, 0, len(nodes))
			for _, n := range nodes {
				cn := &collab.CanvasNode{
					ID:                n.ID,
					Kind:              n.Kind,
					Title:             n.Title,
					Prompt:            n.Prompt,
					SelectedModel:     n.SelectedModel,
					SelectedChannelID: n.SelectedChannelID,
					ProducedModel:     defaultStr(n.ProducedModel, n.OutputModel),
					MediaURL:          n.MediaURL,
					TextContent:       n.TextContent,
					X:                 n.X,
					Y:                 n.Y,
					Status:            defaultStr(n.Status, "idle"),
					UpdatedBy:         defaultStr(n.UpdatedBy, actorName),
				}
				if n.MediaMeta != nil {
					cn.MediaMeta = &collab.MediaMeta{
						Width:       n.MediaMeta.Width,
						Height:      n.MediaMeta.Height,
						SizeBytes:   n.MediaMeta.SizeBytes,
						DurationSec: n.MediaMeta.DurationSec,
						MIMEType:    n.MediaMeta.MIMEType,
						Format:      n.MediaMeta.Format,
					}
				}
				if n.Storyboard != nil {
					cn.Storyboard = &collab.StoryboardSpec{
						FirstFrameNodeID: n.Storyboard.FirstFrameNodeID,
						LastFrameNodeID:  n.Storyboard.LastFrameNodeID,
						CameraMotion:     n.Storyboard.CameraMotion,
						ShotSize:         n.Storyboard.ShotSize,
						DurationSec:      n.Storyboard.DurationSec,
						AspectRatio:      n.Storyboard.AspectRatio,
					}
				}
				cNodes = append(cNodes, cn)
			}
			cEdges := make([]*collab.CanvasEdge, 0, len(edges))
			for _, e := range edges {
				cEdges = append(cEdges, &collab.CanvasEdge{
					ID:     e.ID,
					FromID: e.FromID,
					ToID:   e.ToID,
					Label:  e.Label,
				})
			}
			_, err := collabHub.ImportNodesAndEdgesForUser(roomID, userID, actorName, isAdmin, cNodes, cEdges)
			return err
		},
	})

	// v6.3 Unified Media Asset Hub (Image Assets & Voice Assets: Shared + Local Vault + Live Canvas Bridge)
	assetSvc.RegisterRoutes(mux, assethub.RouteOptions{
		RequireAuth:  requireUserIdentity,
		OptionalAuth: optionalIdentity,
		OnImportToRoom: func(roomID, userID string, nodes []assethub.CanvasImportNode, edges []assethub.CanvasImportEdge) error {
			actorName := userID
			isAdmin := mode != "server"
			if u, ok := authSvc.FindUser(userID); ok {
				if strings.TrimSpace(u.DisplayName) != "" {
					actorName = u.DisplayName
				} else if strings.TrimSpace(u.Username) != "" {
					actorName = u.Username
				}
				if u.Role == auth.RoleAdmin {
					isAdmin = true
				}
			}
			cNodes := make([]*collab.CanvasNode, 0, len(nodes))
			for _, n := range nodes {
				cn := &collab.CanvasNode{
					ID:                n.ID,
					Kind:              n.Kind,
					Title:             n.Title,
					Prompt:            n.Prompt,
					SelectedModel:     n.SelectedModel,
					SelectedChannelID: n.SelectedChannelID,
					ProducedModel:     n.ProducedModel,
					MediaURL:          n.MediaURL,
					TextContent:       n.TextContent,
					X:                 n.X,
					Y:                 n.Y,
					Status:            defaultStr(n.Status, "ready"),
					UpdatedBy:         defaultStr(n.UpdatedBy, actorName),
				}
				if n.MediaMeta != nil {
					cn.MediaMeta = &collab.MediaMeta{
						Width:       n.MediaMeta.Width,
						Height:      n.MediaMeta.Height,
						SizeBytes:   n.MediaMeta.SizeBytes,
						DurationSec: n.MediaMeta.DurationSec,
						MIMEType:    n.MediaMeta.MIMEType,
						Format:      n.MediaMeta.Format,
					}
				}
				cNodes = append(cNodes, cn)
			}
			cEdges := make([]*collab.CanvasEdge, 0, len(edges))
			for _, e := range edges {
				cEdges = append(cEdges, &collab.CanvasEdge{
					ID:     e.ID,
					FromID: e.FromID,
					ToID:   e.ToID,
					Label:  e.Label,
				})
			}
			_, err := collabHub.ImportNodesAndEdgesForUser(roomID, userID, actorName, isAdmin, cNodes, cEdges)
			return err
		},
		LocalMediaResolver: func(rawURL string) ([]byte, string, string, bool) {
			cleanPath := strings.Split(strings.TrimSpace(rawURL), "?")[0]
			if strings.HasPrefix(cleanPath, "/api/v1/yingce/media/") {
				rawName := strings.TrimPrefix(cleanPath, "/api/v1/yingce/media/")
				safeName := filepath.Base(rawName)
				if safeName == "" || safeName == "." || safeName == ".." || strings.ContainsAny(rawName, `/\`) {
					return nil, "", "", false
				}
				fullPath := filepath.Join(yingceTasks.MediaDir(), safeName)
				b, err := os.ReadFile(fullPath)
				if err != nil || len(b) == 0 {
					return nil, "", "", false
				}
				return b, safeName, http.DetectContentType(b), true
			}
			return nil, "", "", false
		},
	})

	// HC-08 花花画布 ↔ 工具箱素材库：/yingce-canvas/hh-assets/*（同源，带画布 Cookie）
	registerYingceCanvasAssetRoutes(mux, mode, authSvc, assetSvc)

	// M17 3-Tier Feature Entitlement Matrix, CloudVault & L1/L2/L3 Anti-Crack Engine
	entSvc.RegisterRoutes(mux, entitlement.RouteOptions{
		RequireAuth:  requireUserIdentity,
		OptionalAuth: optionalIdentity,
		RequireAdmin: requireAdminIdentity,
		ResolveUserState: func(r *http.Request, userID, username, role string) entitlement.UserEntitlementState {
			uid := defaultStr(userID, "local-admin")
			isPlatformAdmin := mode == "server" && strings.EqualFold(strings.TrimSpace(role), string(auth.RoleAdmin))
			effectiveRole := role
			if mode == "local" && uid == "local-admin" {
				// Keep local desktop unactivated user evaluated truthfully against license/trial/membership rules
				effectiveRole = string(auth.RoleMember)
				isPlatformAdmin = false
			}
			state := entitlement.UserEntitlementState{
				UserID:   uid,
				Username: username,
				Role:     effectiveRole,
				IsAdmin:  isPlatformAdmin,
			}
			if machID, mErr := licEng.ResolveRequestMachineID(r, r.URL.Query().Get("machineId")); mErr == nil && machID != "" {
				state.MachineID = machID
				if st, stErr := licEng.GetStatus(r.Context(), machID, uid, licensing.ExtractClientIP(r)); stErr == nil && st != nil {
					state.HasValidLicense = st.Activated
					state.FreeTotal = st.FreeTotal
					state.FreeUsed = st.FreeUsed
					state.FreeRemaining = st.FreeRemaining
					if st.Machine != nil && st.Machine.Status == licensing.MachineStatusFrozen {
						state.MachineFrozen = true
					}
					if st.License != nil {
						state.LicenseCode = st.License.Code
						state.LicensePlanType = st.License.PlanType
					}
				}
			}
			hasPaid, paidSource := memberEngine.HasPaidEntitlement(uid)
			if _, _, trialActive := memberEngine.TrialStatus(uid); trialActive {
				state.FirstMonthTrialActive = true
			}
			memState, effPlan, _, _ := memberEngine.GetState(uid)
			state.MembershipTier = string(effPlan.ID)
			state.HasPaidMember = hasPaid && paidSource != "topup_credits"
			if memState != nil {
				var paidTopup int64
				for _, lot := range memState.Lots {
					if lot != nil && lot.Bucket == membership.BucketTopup && lot.RemainingMicros > 0 && strings.TrimSpace(lot.SourceLicenseCode) == "" {
						paidTopup += lot.RemainingMicros
					}
				}
				state.PaidTopupMicros = paidTopup
			}
			return state
		},
	})

	// M18 Unified FFmpeg & TTS Runtime Hub APIs (/api/v1/runtimes/*)
	rtMgr.RegisterRoutes(mux, runtimehub.RouteOptions{
		Mode: mode,
		RequireAuth: func(w http.ResponseWriter, r *http.Request) (string, string, bool) {
			uid, _, role, ok := requireUserIdentity(w, r)
			return uid, role, ok
		},
		RequireAdmin: requireAdminIdentity,
	})

	// Shared dual-mode route wrappers for Wave-1 real engines (R2 831 Remote, R3 TTS Runtime, R4 Media/Render/Codex MCP)
	authWrap := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			uid, uname, role, ok := requireUserIdentity(w, r)
			if !ok {
				return
			}
			// Always strip and overwrite identity headers to prevent client-side spoofing
			r.Header.Del("X-Huahua-User-Id")
			r.Header.Del("X-Huahua-Username")
			r.Header.Del("X-Huahua-User-Role")
			r.Header.Set("X-Huahua-User-Id", uid)
			if uname != "" {
				r.Header.Set("X-Huahua-Username", uname)
			}
			if role != "" {
				r.Header.Set("X-Huahua-User-Role", role)
			}
			next(w, r)
		}
	}
	mediaAuthWrap := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			// requireUserIdentity authenticates both Authorization: Bearer <jwt> and URL query ?token=<jwt>
			// (for HTML5 <video>, <audio>, <img>, and EventSource streams) in server mode, while allowing local mode.
			uid, uname, role, ok := requireUserIdentity(w, r)
			if !ok {
				return
			}
			displayName := uname
			if mode == "server" {
				if p := currentPrincipal(r); p != nil {
					if strings.TrimSpace(p.DisplayName) != "" {
						displayName = strings.TrimSpace(p.DisplayName)
					}
					role = string(p.Role)
				} else if u, found := authSvc.FindUser(uid); found && u != nil {
					if strings.TrimSpace(u.DisplayName) != "" {
						displayName = strings.TrimSpace(u.DisplayName)
					}
					role = string(u.Role)
				}
			} else if reqUID := strings.TrimSpace(r.URL.Query().Get("userId")); reqUID != "" {
				uid = reqUID
			}
			// Always strip and overwrite identity headers to prevent client-side spoofing (e.g. forged X-Huahua-User-Role: admin)
			r.Header.Del("X-Huahua-User-Id")
			r.Header.Del("X-Huahua-Username")
			r.Header.Del("X-Huahua-User-Role")
			r.Header.Set("X-Huahua-User-Id", uid)
			if displayName != "" {
				r.Header.Set("X-Huahua-Username", displayName)
			}
			if role != "" {
				r.Header.Set("X-Huahua-User-Role", role)
			}
			next(w, r)
		}
	}

	studioMediaAuthWrap := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			// Supports both Authorization: Bearer <jwt> and URL query ?token=<jwt> (for MKV stream,
			// review snapshot media, and NAS Chinese download), and injects studio.WithActorContext
			// matching studioActor so DailyWork permissions and Memo/CostLedger ownership stay exact.
			uid, uname, role, ok := requireUserIdentity(w, r)
			if !ok {
				return
			}
			actor := studioActor(r, mode)
			if strings.TrimSpace(actor.UserID) == "" {
				dispName := uname
				isAdmin := strings.EqualFold(strings.TrimSpace(role), string(auth.RoleAdmin))
				if u, found := authSvc.FindUser(uid); found && u != nil {
					if strings.TrimSpace(u.DisplayName) != "" {
						dispName = u.DisplayName
					}
					isAdmin = u.Role == auth.RoleAdmin
				}
				actor = studio.Actor{
					UserID:      uid,
					Username:    uname,
					DisplayName: dispName,
					IsAdmin:     isAdmin,
				}
			}
			r.Header.Set("X-Huahua-User-Id", actor.UserID)
			ctx := studio.WithActorContext(r.Context(), actor)
			next(w, r.WithContext(ctx))
		}
	}

	// R2: Real w2.831xz.com Session Vault & 6-Tool Remote Kernel (/api/v1/831/session/*, /api/v1/831/remote/*)
	a831Svc.SetActorResolver(func(r *http.Request) string {
		if uid := strings.TrimSpace(studioActor(r, mode).UserID); uid != "" {
			return uid
		}
		return strings.TrimSpace(r.Header.Get("X-Huahua-User-Id"))
	})
	a831Svc.RegisterRemote831Routes(mux, authWrap)

	// R3: Real Dual-Model TTS Runtime Lifecycle & Gradio Synthesis (/api/v1/tts/*)
	ttsMgr.RegisterRoutes(mux, authWrap)

	// U1: Real In-App Self-Update Routes (/api/v1/updater/*)
	updaterMgr.RegisterRoutes(mux, authWrap)

	// R4: Huahua Edit Real <video> HTTP 206 Range Streaming, FFmpeg Render, Jianying 6.0.1 Registration & Codex MCP/SSE
	editSvc.RegisterMediaAndRenderRoutes(mux, mediaAuthWrap)

	// Wave 2 R5: Real 10-Tool Editing Kernel (border-detector preview/report, tools/env, Silero VAD, async jobs, jy-draftc, library.py)
	editSvc.RegisterWave2EditingRoutes(mux, mediaAuthWrap)

	// Wave 2 R6: Real 6-Tool AI Creation Kernel (VSR, 26,942+ Audio Library + HTTP 206 stream, Combat/BGM Skills, Manga Ext, Photoshop JSX, Copywriting)
	createSvc.RegisterWave2CreationRoutes(mux, mediaAuthWrap)

	// Wave 2 R7: Real 7-Tool Studio Management Kernel (Review MKV/Snapshots/Export, Memo v2, NAS v2, Hongguo Metrics, Cost Ledger v2, DailyWork v2, Leave Reminder)
	studioSvc.RegisterWave2StudioRoutes(mux, studioMediaAuthWrap)

	// Wave 2 R8: Real 7-Tool Ecosystem Kernel (469 Pet Sprites, LX Music HUAHUA_MUSIC_DATA fix, HuahuaFilm, 316MB Arcade / 517 FC ROMs / RA2, Piik LAN + QR)
	ecoSvc.RegisterWave2EcosystemRoutes(mux, mediaAuthWrap)

	// M32A: Drama Intel (DataEye 剧查查 short drama charts + domestic/overseas viral music + daily forced scheduler)
	dramaIntelSvc, err := dramaintel.NewService(cfg.DataDir, dramaintel.WithWriteAuthGuard(func(w http.ResponseWriter, r *http.Request) (string, string, bool) {
		uid, _, role, ok := requireUserIdentity(w, r)
		return uid, role, ok
	}))
	if err != nil {
		return nil, fmt.Errorf("init dramaintel service: %w", err)
	}
	dramaIntelSvc.RegisterRoutes(mux)

	// v6.2: Pure-Go SQLite Database-Backed Team Mode (shared account, multi-seat, per-member RMB billing)
	teamSvc, err := initAndRegisterTeam(
		mux, cfg.DataDir, mode,
		authSvc, memberEngine, licEng, yingceBilling,
		studioSvc, createSvc, skillSvc, collabHub, a831Svc,
		requireUserIdentity,
	)
	if err != nil {
		return nil, err
	}

	// Desktop Pet AI Agent + Voice & Real-Time Voice + All-45-Tool Executor (/api/v1/pet-agent/*, /ws/pet-agent/realtime)
	petAgentSvc, err := petagent.NewService(petagent.Dependencies{
		DataDir:        cfg.DataDir,
		Mode:           mode,
		Auth:           authSvc,
		Membership:     memberEngine,
		Editing:        editSvc,
		Studio:         studioSvc,
		Assistant831:   a831Svc,
		Creation:       createSvc,
		Ecosystem:      ecoSvc,
		Collab:         collabHub,
		Chat:           chatSvc,
		SkillHub:       skillSvc,
		DramaIntel:     dramaIntelSvc,
		OverseasRank:   overseasSvc,
		RuntimeHub:     rtMgr,
		TTSRuntime:     ttsMgr,
		Updater:        updaterMgr,
		YingceRegistry: yingceReg,
		YingceChannels: yingceChannels,
		YingceTasks:    yingceTasks,
		HTTPClient:     cfg.HTTPClient,
	})
	if err != nil {
		return nil, fmt.Errorf("init petagent service: %w", err)
	}
	petAgentSvc.SetInternalDispatcher(mux, func(r *http.Request, actor petagent.Actor) *http.Request {
		if u, found := authSvc.FindUser(actor.UserID); found && u != nil {
			ctx := context.WithValue(r.Context(), principalCtxKey, u)
			return r.WithContext(ctx)
		}
		synthRole := auth.RoleMember
		if actor.IsAdmin || mode == "local" {
			synthRole = auth.RoleAdmin
		}
		synthUser := &auth.UserAccount{
			ID:          actor.UserID,
			Username:    actor.Username,
			DisplayName: actor.DisplayName,
			Role:        synthRole,
			Status:      auth.StatusActive,
		}
		ctx := context.WithValue(r.Context(), principalCtxKey, synthUser)
		return r.WithContext(ctx)
	})
	petAgentSvc.RegisterRoutes(mux, func(w http.ResponseWriter, r *http.Request) (petagent.Actor, bool) {
		uid, uname, role, ok := requireUserIdentity(w, r)
		if !ok {
			return petagent.Actor{}, false
		}
		dispName := uname
		isAdmin := strings.EqualFold(strings.TrimSpace(role), string(auth.RoleAdmin))
		if u, found := authSvc.FindUser(uid); found && u != nil {
			if strings.TrimSpace(u.DisplayName) != "" {
				dispName = u.DisplayName
			}
			isAdmin = u.Role == auth.RoleAdmin
		}
		return petagent.Actor{
			UserID:      uid,
			Username:    uname,
			DisplayName: dispName,
			Role:        role,
			IsAdmin:     isAdmin,
		}, true
	})

	// =========================================================================
	// 8B. Unified Webmaster Hub (Real-Time Dashboard, Maintenance Radar,
	//     Announcements Studio, Bug Triage, Contact Us & Live User Support WS)
	// =========================================================================
	webmasterSvc, err := webmaster.NewService(webmaster.Config{
		DataDir: cfg.DataDir,
	})
	if err != nil {
		return nil, fmt.Errorf("init webmaster service: %w", err)
	}
	clientVersionSink = webmasterSvc
	registerAdminEvents(mux, requireAdminIdentity, authSvc, memberEngine, siteAdminSvc, yingceTasks)
	registerUserWorkspace(mux, requireAdminIdentity, authSvc, memberEngine, siteAdminSvc, yingceTasks)
	registerManualReviews(mux, authSvc, memberEngine)
	registerWalletChanges(mux, authSvc, memberEngine)
	registerWebmasterUserBoard(mux, requireAdminIdentity, authSvc, memberEngine, siteAdminSvc, webmasterSvc, portalSvc.Store())
	webmasterSvc.RegisterRoutes(mux, webmaster.RouteOptions{
		Mode:         mode,
		RequireAdmin: requireAdminIdentity,
		OptionalAuth: optionalIdentity,
		Studio:       studioSvc,
		OnSyncSiteAnn: func(summary string) {
			if portalSvc != nil {
				portalSvc.SyncSiteAnnouncement(context.Background(), summary)
			}
		},
		ResolveUserDetail: func(userID string) (string, string, string) {
			disp, avatar, tier := "", "", "免费体验版"
			if u, ok := authSvc.FindUser(userID); ok && u != nil {
				disp = defaultStr(u.DisplayName, u.Username)
				avatar = u.AvatarURL
			}
			if pl := memberEngine.GetUserPlan(userID); pl.Name != "" {
				tier = pl.Name
			}
			return disp, avatar, tier
		},
		TelemetryProvider: func() webmaster.ExternalTelemetry {
			users := authSvc.ListUsers()
			activeUsers, disabledUsers := 0, 0
			tierCounts := map[string]int{}
			money := memberEngine.Finance(membership.FinanceFilter{})
			totalOrders, paidOrders, pendingOrders := money.Orders, money.Paid, money.Pending+money.Unpaid
			totalRevFen, todayRevFen := money.ReceivedFen, money.TodayFen
			var totalGrantBonusFen int64

			var extActivities []webmaster.ActivityFeedItem
			for _, u := range users {
				if u.Status == auth.StatusActive {
					activeUsers++
				} else {
					disabledUsers++
				}
				memState, effPlan, _, orders := memberEngine.ExistingState(u.ID)
				planKey := defaultStr(string(effPlan.ID), "free")
				tierCounts[planKey]++
				if memState != nil && memState.GiftBalanceFen > 0 {
					totalGrantBonusFen += memState.GiftBalanceFen
				}
				for _, ord := range orders {
					if ord == nil {
						continue
					}
					stLower := strings.ToLower(strings.TrimSpace(ord.Status))
					extActivities = append(extActivities, webmaster.ActivityFeedItem{
						ID:        "act_ord_" + ord.ID,
						Kind:      "order",
						Tone:      map[bool]string{true: "success", false: "info"}[stLower == "paid" || stLower == "credited"],
						Title:     fmt.Sprintf("订单 %s · ¥%.2f（%s）", ord.ProductName, float64(ord.AmountFen)/100.0, ord.Status),
						Subtitle:  fmt.Sprintf("用户 %s · 渠道 %s", defaultStr(u.DisplayName, u.Username), ord.Provider),
						Surface:   ord.ClientChannel,
						CreatedAt: ord.CreatedAt,
					})
				}
			}

			licenses, machines, _, _, _ := licEng.ListAdminOverview()
			activatedLic := 0
			for _, lc := range licenses {
				if lc != nil && strings.TrimSpace(lc.BoundMachineID) != "" && !lc.Revoked {
					activatedLic++
				}
			}
			frozenMach := 0
			for _, m := range machines {
				if m != nil && m.Status == licensing.MachineStatusFrozen {
					frozenMach++
				}
			}

			siteOv := siteAdminSvc.GetOverview(siteadmin.ExternalOverviewStats{
				TotalRegisteredUsers: len(users),
				ActiveUsers:          activeUsers,
				BoundMachines:        len(machines),
				FrozenMachines:       frozenMach,
				TotalLicenseCodes:    len(licenses),
				ActivatedLicenses:    activatedLic,
				TotalOrders:          totalOrders,
				TotalRevenueCents:    totalRevFen,
			})
			pubSite := siteAdminSvc.GetPublicSiteInfo(resolveLocalInstallerPath())

			loginPage := siteAdminSvc.ListLoginLogs(siteadmin.LoginLogFilter{Page: 1, PageSize: 8})
			for _, lg := range loginPage.Items {
				extActivities = append(extActivities, webmaster.ActivityFeedItem{
					ID:        "act_lg_" + lg.ID,
					Kind:      "login",
					Tone:      map[bool]string{true: "info", false: "warning"}[lg.Success],
					Title:     fmt.Sprintf("账号登录 · %s（%s）", defaultStr(lg.Username, lg.UserID), map[bool]string{true: "成功", false: "失败"}[lg.Success]),
					Subtitle:  fmt.Sprintf("IP %s · 方式 %s", lg.IP, lg.Method),
					Surface:   lg.ClientSurface,
					CreatedAt: lg.CreatedAt,
				})
			}

			dlPage := siteAdminSvc.ListDownloadLogs(siteadmin.DownloadLogFilter{Page: 1, PageSize: 6})
			for _, dl := range dlPage.Items {
				extActivities = append(extActivities, webmaster.ActivityFeedItem{
					ID:        "act_dl_" + dl.ID,
					Kind:      "download",
					Tone:      "info",
					Title:     fmt.Sprintf("安装包下载 · %s (v%s)", dl.FileName, dl.Version),
					Subtitle:  fmt.Sprintf("IP %s · 用户 %s", dl.IP, defaultStr(dl.Username, "访客")),
					Surface:   dl.ClientSurface,
					CreatedAt: dl.CreatedAt,
				})
			}

			payProvs := paymentGw.ListProvidersAdmin()
			var enabledPays []string
			for _, p := range payProvs {
				if p.Configured && p.Enabled {
					enabledPays = append(enabledPays, p.Name)
				}
			}

			catPol := entSvc.GetPublicCatalogPolicy()
			portalSnap := portalSvc.SnapshotForWebmaster(context.Background())

			visChans := yingceChannels.ListVisibleChannels("local-admin", true)
			sysChans, enabledChans := 0, 0
			for _, ch := range visChans {
				if ch == nil {
					continue
				}
				if ch.Scope == "system" {
					sysChans++
				}
				if ch.Enabled {
					enabledChans++
				}
			}

			skills := skillSvc.ListSkills(skillhub.Actor{UserID: "local-admin", Role: "admin", LoggedIn: true}, skillhub.ListFilter{})
			rooms := collabHub.ListRooms()
			sched := dramaIntelSvc.SchedulerStatus()
			allBugs, _, _ := studioSvc.ListBugReports(studio.Actor{UserID: "local-admin", IsAdmin: true})

			latestVer := ""
			latestFile := ""
			latestSha := ""
			if pubSite.LatestRelease != nil {
				if pubSite.LatestRelease.Version != "" {
					latestVer = pubSite.LatestRelease.Version
				}
				latestFile = pubSite.LatestRelease.FileName
				latestSha = pubSite.LatestRelease.SHA256
			}

			totalPaidYuan := float64(totalRevFen) / 100.0
			todayPaidYuan := float64(todayRevFen) / 100.0
			return webmaster.ExternalTelemetry{
				RuntimeMode:            mode,
				ServerVersion:          buildVersion,
				DataDir:                cfg.DataDir,
				PublicURL:              cfg.PublicURL,
				TotalUsers:             len(users),
				ActiveUsers:            activeUsers,
				DisabledUsers:          disabledUsers,
				WeChatBoundUsers:       portalSnap.WeChatBoundUsers,
				GoogleBoundUsers:       portalSnap.GoogleBoundUsers,
				PhoneVerified:          portalSnap.PhoneVerified,
				TodayLogins:            siteOv.LoginStats.TodayLogins,
				TotalLogins:            siteOv.LoginStats.TotalLogins,
				FailedLogins:           siteOv.LoginStats.FailedLogins,
				BotSuspectLogins:       siteOv.LoginStats.BotSuspectLogins,
				LoginsBySurface:        siteOv.LoginStats.BySurface,
				BannedUsers:            siteOv.RiskStats.BannedUsers,
				FlaggedBotUsers:        siteOv.RiskStats.FlaggedBotUsers,
				FlaggedBotIPs:          siteOv.RiskStats.FlaggedBotIPs,
				ForceHumanUsers:        siteOv.RiskStats.ForceHumanCheckUsers,
				TotalOrders:            totalOrders,
				PaidOrders:             paidOrders,
				PendingOrders:          pendingOrders,
				TotalRevenueYuan:       totalPaidYuan,
				TodayRevenueYuan:       todayPaidYuan,
				WebsiteOrders:          siteOv.PaymentStats.TotalOrders,
				DesktopOrders:          0,
				TotalGrantedBonusYuan:  float64(totalGrantBonusFen) / 100.0,
				TierCounts:             tierCounts,
				ConfiguredPayProviders: enabledPays,
				TotalPayProviders:      len(payProvs),
				PaymentSandboxEnabled:  paymentGw.IsSandboxAllowed(),
				TotalMachines:          len(machines),
				FrozenMachines:         frozenMach,
				TotalLicenses:          len(licenses),
				ActivatedLicenses:      activatedLic,
				TotalTools:             len(catalog.AllTools()),
				FreeForeverTools:       catPol.Summary.FreeCount,
				TrialTools:             catPol.Summary.TrialCount,
				PaidOnlyTools:          catPol.Summary.PaidCount,
				StandaloneTools:        catPol.Summary.StandaloneCount,
				LatestReleaseVersion:   latestVer,
				LatestReleaseFileName:  latestFile,
				LatestReleaseSHA256:    latestSha,
				TotalReleases:          siteOv.ReleaseStats.TotalReleases,
				TotalDownloads:         siteOv.ReleaseStats.TotalDownloads,
				TodayDownloads:         siteOv.ReleaseStats.TodayDownloads,
				RequireLoginToDownload: pubSite.RequireLoginToDownload,
				YingceTotalPlugins:     yingceReg.Stats().TotalPlugins,
				YingceSystemChannels:   sysChans,
				YingceEnabledChannels:  enabledChans,
				SkillCount:             len(skills),
				CollabRoomCount:        len(rooms),
				DramaSchedulerRunning:  sched.Config.Enabled,
				SiteName:               portalSnap.SiteConfig.SiteName,
				Subtitle:               portalSnap.SiteConfig.Subtitle,
				PortalAnnouncement:     portalSnap.SiteConfig.Announcement,
				RegionTag:              portalSnap.SiteConfig.RegionTag,
				DownloadWinURL:         portalSnap.SiteConfig.DownloadWinURL,
				DownloadMacURL:         portalSnap.SiteConfig.DownloadMacURL,
				PortalSupportContact:   portalSnap.SiteConfig.SupportContact,
				AllowFreeRegister:      portalSnap.SiteConfig.AllowFreeRegister,
				RequireWeChatPhoneBind: portalSnap.SiteConfig.RequireWeChatPhoneBind,
				WeChatOAuthReady:       portalSnap.WeChatOAuthReady,
				WeChatDevMock:          portalSnap.WeChatDevMock,
				GoogleOAuthReady:       portalSnap.GoogleOAuthReady,
				AntiBotEnabled:         siteOv.AntiBotStats.Enabled,
				AntiBotProvider:        siteOv.AntiBotStats.Provider,
				AntiBotBlockedCount:    siteOv.AntiBotStats.BlockedCount,
				DBDriver:               portalSnap.Stats.ActiveDriver,
				DBFallbackActive:       portalSnap.Stats.FallbackActive,
				DBFallbackReason:       portalSnap.Stats.FallbackReason,
				ExternalActivities:     extActivities,
				AllBugReports:          allBugs,
			}
		},
	})

	// =========================================================================
	// 8C. Official Admin AI & Voice Gateway + Configurable Per-Operation Scene Pricing
	//     (Authorized for Workspace Admin JWT, /admin/ Webmaster Admin JWT, and /portal/admin session token)
	// =========================================================================
	requireUnifiedAdmin := func(w http.ResponseWriter, r *http.Request) bool {
		if isOfficialChannelAdmin(r, mode) {
			return true
		}
		if tok := auth.ExtractTokenFromRequest(r); tok != "" {
			if p, aErr := authSvc.AuthenticateRequest(r); aErr == nil && p != nil {
				if p.Role == auth.RoleAdmin {
					return true
				}
				writeErr(w, http.StatusForbidden, auth.ErrForbidden.Error())
				return false
			}
		}
		if portalSvc != nil {
			if _, portalAuthed, portalAdmin := portalSvc.CheckAdminStatus(r); portalAuthed {
				if portalAdmin {
					return true
				}
				writeErr(w, http.StatusForbidden, auth.ErrForbidden.Error())
				return false
			}
		}
		if mode == "local" && auth.ExtractTokenFromRequest(r) == "" {
			return true
		}
		writeErr(w, http.StatusUnauthorized, auth.ErrUnauthorized.Error())
		return false
	}

	mux.HandleFunc("/api/v1/admin/membership/scene-pricing", func(w http.ResponseWriter, r *http.Request) {
		if !requireUnifiedAdmin(w, r) {
			return
		}
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":      true,
				"items":   memberEngine.GetScenePricingList(),
				"pricing": memberEngine.GetScenePricingMap(),
			})
		case http.MethodPut, http.MethodPost:
			rawBody, err := io.ReadAll(io.LimitReader(r.Body, 512<<10))
			if err != nil {
				writeErr(w, http.StatusBadRequest, "读取请求体失败")
				return
			}
			var wrapper struct {
				Pricing map[string]int64 `json:"pricing"`
				Updates map[string]int64 `json:"updates"`
				Scene   string           `json:"scene"`
				Points  *int64           `json:"points"`
				Items   []struct {
					Scene  string `json:"scene"`
					Points int64  `json:"points"`
				} `json:"items"`
			}
			updates := make(map[string]int64)
			if err := json.Unmarshal(rawBody, &wrapper); err == nil {
				for k, v := range wrapper.Pricing {
					updates[k] = v
				}
				for k, v := range wrapper.Updates {
					updates[k] = v
				}
				for _, it := range wrapper.Items {
					if strings.TrimSpace(it.Scene) != "" {
						updates[it.Scene] = it.Points
					}
				}
				if strings.TrimSpace(wrapper.Scene) != "" && wrapper.Points != nil {
					updates[wrapper.Scene] = *wrapper.Points
				}
			}
			if len(updates) == 0 {
				var flat map[string]any
				if err := json.Unmarshal(rawBody, &flat); err != nil {
					writeErr(w, http.StatusBadRequest, "请求参数格式无效: "+err.Error())
					return
				}
				for k, v := range flat {
					switch num := v.(type) {
					case float64:
						updates[k] = int64(num)
					}
				}
			}
			if err := memberEngine.UpdateScenePricing(updates); err != nil {
				writeErr(w, http.StatusBadRequest, err.Error())
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":      true,
				"items":   memberEngine.GetScenePricingList(),
				"pricing": memberEngine.GetScenePricingMap(),
			})
		default:
			writeErr(w, http.StatusMethodNotAllowed, "GET, PUT or POST required")
		}
	})

	mux.HandleFunc("/api/v1/admin/ai-gateway/config", func(w http.ResponseWriter, r *http.Request) {
		if !requireUnifiedAdmin(w, r) {
			return
		}
		adminActor := petagent.Actor{UserID: "_system", Username: "admin", Role: string(auth.RoleAdmin), IsAdmin: true}
		switch r.Method {
		case http.MethodGet:
			cfgView := petAgentSvc.GetSystemConfigView(true)
			caps := petAgentSvc.ProbeVoiceCapabilities(r.Context(), adminActor)
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":                true,
				"config":            cfgView,
				"voiceCapabilities": caps,
			})
		case http.MethodPut, http.MethodPost:
			rawBody, err := io.ReadAll(io.LimitReader(r.Body, 512<<10))
			if err != nil {
				writeErr(w, http.StatusBadRequest, "读取请求体失败")
				return
			}
			var wrapped struct {
				Config *petagent.AgentConfigUpdateInput `json:"config"`
			}
			var in petagent.AgentConfigUpdateInput
			if err := json.Unmarshal(rawBody, &wrapped); err == nil && wrapped.Config != nil {
				in = *wrapped.Config
			} else if err := json.Unmarshal(rawBody, &in); err != nil {
				writeErr(w, http.StatusBadRequest, "配置参数格式无效: "+err.Error())
				return
			}
			updated, err := petAgentSvc.UpdateSystemConfig(in)
			if err != nil {
				writeErr(w, http.StatusBadRequest, err.Error())
				return
			}
			caps := petAgentSvc.ProbeVoiceCapabilities(r.Context(), adminActor)
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":                true,
				"config":            updated,
				"voiceCapabilities": caps,
			})
		default:
			writeErr(w, http.StatusMethodNotAllowed, "GET, PUT or POST required")
		}
	})

	mux.HandleFunc("/api/v1/admin/ai-gateway/probe", func(w http.ResponseWriter, r *http.Request) {
		if !requireUnifiedAdmin(w, r) {
			return
		}
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var in petagent.LLMTestInput
		_ = json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&in)
		res, err := petAgentSvc.ProbeSystemLLM(r.Context(), in)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":                res.OK,
			"mode":              res.Mode,
			"provider":          res.Provider,
			"endpoint":          res.Endpoint,
			"model":             res.Model,
			"sourceDesc":        res.SourceDesc,
			"latencyMs":         res.LatencyMs,
			"toolCallSupported": res.ToolCallSupported,
			"replyPreview":      res.ReplyPreview,
			"error":             res.Error,
			"result":            res,
		})
	})

	// =========================================================================
	// 9. Official Marketing Website (/website/), Standalone Webmaster Admin (/admin/) & Static Workspace UI (/)
	// =========================================================================
	registerWebsiteToolDownloadRoutes(mux, mode, cfg.PublicURL, entSvc, memberEngine, optionalIdentity)
	websiteDir := strings.TrimSpace(cfg.WebsiteDir)
	if websiteDir == "" {
		websiteDir = resolveWebsiteDir(cfg.WebDir)
	}
	adminDir := strings.TrimSpace(cfg.AdminDir)
	if adminDir == "" {
		adminDir = resolveAdminDir(cfg.WebDir)
	}

	mountSafeStaticPrefix := func(routePrefix, rootDir string) {
		trimmedPrefix := strings.TrimRight(routePrefix, "/")
		slashPrefix := trimmedPrefix + "/"
		mux.HandleFunc(trimmedPrefix, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Content-Type-Options", "nosniff")
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				writeErr(w, http.StatusMethodNotAllowed, "GET or HEAD required")
				return
			}
			target := slashPrefix
			if r.URL.RawQuery != "" {
				target += "?" + r.URL.RawQuery
			}
			http.Redirect(w, r, target, http.StatusFound)
		})
		mux.HandleFunc(slashPrefix, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Content-Type-Options", "nosniff")
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				writeErr(w, http.StatusMethodNotAllowed, "GET or HEAD required")
				return
			}
			if rootDir == "" {
				http.NotFound(w, r)
				return
			}
			if target, ok := adminEntryRedirect(r, rootDir); ok && trimmedPrefix == "/admin" {
				http.Redirect(w, r, target, http.StatusFound)
				return
			}
			rawRel := strings.TrimPrefix(r.URL.Path, slashPrefix)
			rawEscaped := strings.ToLower(r.URL.EscapedPath())
			if strings.Contains(rawRel, "..") || strings.Contains(rawRel, `\`) ||
				strings.Contains(rawRel, "\x00") ||
				strings.Contains(rawEscaped, "%2e") || strings.Contains(rawEscaped, "%5c") {
				writeErr(w, http.StatusBadRequest, "非法路径访问已被安全网关拦截")
				return
			}
			cleanRel := filepath.FromSlash(strings.TrimPrefix(path.Clean("/"+rawRel), "/"))
			if cleanRel == "" || cleanRel == "." {
				cleanRel = "index.html"
			}
			absRoot, err := filepath.Abs(rootDir)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			fullPath := filepath.Join(absRoot, cleanRel)
			relCheck, err := filepath.Rel(absRoot, fullPath)
			if err != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) || filepath.IsAbs(relCheck) {
				writeErr(w, http.StatusBadRequest, "非法路径访问已被安全网关拦截")
				return
			}
			info, err := os.Stat(fullPath)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			if info.IsDir() {
				fullPath = filepath.Join(fullPath, "index.html")
				if idxInfo, idxErr := os.Stat(fullPath); idxErr != nil || idxInfo.IsDir() {
					http.NotFound(w, r)
					return
				}
			}
			if ext := strings.ToLower(filepath.Ext(fullPath)); ext == ".html" || ext == ".js" || ext == ".css" {
				w.Header().Set("Cache-Control", "no-cache")
			}
			http.ServeFile(w, r, fullPath)
		})
	}

	mountSafeStaticPrefix("/website", websiteDir)
	mountSafeStaticPrefix("/admin", adminDir)

	if cfg.WebDir != "" {
		fs := http.FileServer(http.Dir(cfg.WebDir))
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			upath := r.URL.Path
			ext := strings.ToLower(filepath.Ext(upath))
			if upath == "/" || ext == "" || ext == ".html" || ext == ".js" || ext == ".mjs" || ext == ".css" || ext == ".json" {
				w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
				w.Header().Set("Pragma", "no-cache")
				w.Header().Set("Expires", "0")
			}
			fs.ServeHTTP(w, r)
		})
	} else {
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = w.Write([]byte("Huahua Toolbox Core Engine Running (" + mode + ")"))
		})
	}

	access, err := adminaccess.Open(cfg.DataDir)
	if err != nil {
		return nil, fmt.Errorf("init admin access: %w", err)
	}
	access.CutReadOnly = cutGateway.MCPOnly()
	registerPointsBilling(mux, mode, pointsBilling, !cfg.FirstMonthFreeNoPoints, func() string { return resolveRemoteOfficialServerURL(licEng) })
	registerCanvasOpsRoutes(mux, cfg.WebDir, authSvc, access.RecordOperation) // HC-18：站长后台里的画布运维
	apps, err := catalog.OpenRegistry(cfg.DataDir)
	if err != nil {
		_ = access.Close()
		return nil, fmt.Errorf("init applications: %w", err)
	}
	registerApplications(mux, apps, memberEngine)
	registerVersionStatus(mux, apps, siteAdminSvc, resolveLocalInstallerPath())
	registerOpsBoard(mux, apps, authSvc, memberEngine, siteAdminSvc, webmasterSvc)
	registerResources(mux, apps, portalSvc, cutGateway)
	prices := pricing.Service{Registry: apps, Users: authSvc, Members: memberEngine, Access: entSvc, Gateway: cutGateway, SoundFeatures: sound.Features}
	registerPricing(mux, prices)
	if mode == "server" {
		registerCutDialog(mux, cfg.DataDir, prices, yingceChannels, yingcePricing)
	}
	addSoundReceipts(cutGateway, sound)
	secured := access.Middleware(mux, func(r *http.Request) (string, bool) {
		if p := currentPrincipal(r); p != nil {
			return p.ID, p.Role == auth.RoleAdmin
		}
		if id, ok, admin := portalSvc.CheckAdminStatus(r); ok {
			return id, admin
		}
		return "", false
	}, authSvc)
	guarded := corsMiddleware(s2sSignatureMiddleware(licEng, authGuardMiddleware(authSvc, teamOperatorMiddleware(teamSvc, mode, secured))))
	return &AppComponents{stopDramaDaily: stopDramaDaily, applications: apps, CutGateway: cutGateway, Sound: sound, adminAccess: access,
		Handler:        guarded,
		Auth:           authSvc,
		Membership:     memberEngine,
		Licensing:      licEng,
		Payment:        paymentGw,
		Collab:         collabHub,
		Chat:           chatSvc,
		Editing:        editSvc,
		Studio:         studioSvc,
		Assistant831:   a831Svc,
		Creation:       createSvc,
		Ecosystem:      ecoSvc,
		OverseasRank:   overseasSvc,
		DramaIntel:     dramaIntelSvc,
		USPortal:       portalSvc,
		SiteAdmin:      siteAdminSvc,
		Webmaster:      webmasterSvc,
		SkillHub:       skillSvc,
		AssetHub:       assetSvc,
		Entitlement:    entSvc,
		RuntimeHub:     rtMgr,
		TTSRuntime:     ttsMgr,
		Updater:        updaterMgr,
		YingceRegistry: yingceReg,
		YingceChannels: yingceChannels,
		YingceTasks:    yingceTasks,
		Team:           teamSvc,
		PetAgent:       petAgentSvc,
	}, nil
}

func resolveWebsiteDir(webDir string) string {
	var candidates []string
	if w := strings.TrimSpace(webDir); w != "" {
		candidates = append(candidates, filepath.Join(filepath.Dir(w), "website"))
	}
	if exePath, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exePath)
		candidates = append(candidates,
			filepath.Join(exeDir, "website"),
			filepath.Join(exeDir, "..", "..", "apps", "website"),
		)
	}
	candidates = append(candidates,
		filepath.Join(".", "apps", "website"),
		filepath.Join("..", "..", "apps", "website"),
		filepath.Join("..", "..", "..", "..", "apps", "website"),
	)
	for _, c := range candidates {
		if info, err := os.Stat(filepath.Join(c, "index.html")); err == nil && !info.IsDir() {
			return c
		}
	}
	return ""
}

func resolveAdminDir(webDir string) string {
	var candidates []string
	if w := strings.TrimSpace(webDir); w != "" {
		candidates = append(candidates,
			filepath.Join(filepath.Dir(w), "admin"),
			filepath.Join(filepath.Dir(w), "webmaster-admin"),
		)
	}
	if exePath, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exePath)
		candidates = append(candidates,
			filepath.Join(exeDir, "admin"),
			filepath.Join(exeDir, "webmaster-admin"),
			filepath.Join(exeDir, "..", "..", "apps", "webmaster-admin"),
		)
	}
	candidates = append(candidates,
		filepath.Join(".", "apps", "webmaster-admin"),
		filepath.Join("..", "..", "apps", "webmaster-admin"),
		filepath.Join("..", "..", "..", "..", "apps", "webmaster-admin"),
	)
	for _, c := range candidates {
		if info, err := os.Stat(filepath.Join(c, "index.html")); err == nil && !info.IsDir() {
			return c
		}
	}
	return ""
}

func resolveLocalInstallerPath() string {
	if envPath := strings.TrimSpace(os.Getenv("HUAHUA_INSTALLER_PATH")); envPath != "" {
		return envPath
	}
	candidates := []string{
		filepath.Join(".", "build", "dist", "HuahuaToolbox-Setup-x64.exe"),
		filepath.Join("..", "..", "build", "dist", "HuahuaToolbox-Setup-x64.exe"),
		filepath.Join(".", "build", "dist", "HuahuaToolbox-Setup-6.0.0-x64.exe"),
		filepath.Join("..", "..", "build", "dist", "HuahuaToolbox-Setup-6.0.0-x64.exe"),
	}
	if exePath, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exePath)
		candidates = append(candidates,
			filepath.Join(exeDir, "HuahuaToolbox-Setup-x64.exe"),
			filepath.Join(exeDir, "downloads", "HuahuaToolbox-Setup-x64.exe"),
			filepath.Join(exeDir, "..", "..", "build", "dist", "HuahuaToolbox-Setup-x64.exe"),
			filepath.Join(exeDir, "HuahuaToolbox-Setup-6.0.0-x64.exe"),
			filepath.Join(exeDir, "downloads", "HuahuaToolbox-Setup-6.0.0-x64.exe"),
			filepath.Join(exeDir, "..", "..", "build", "dist", "HuahuaToolbox-Setup-6.0.0-x64.exe"),
		)
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c
		}
	}
	return ""
}

func isPublicRoute(path string) bool {
	switch path {
	case publicFeatures, publicApplications, "/api/v1/health", "/api/v1/cut/ai/catalog", "/api/v1/cut/edit-skills", "/api/v1/cut/admin-ui/", "/api/v1/auth/login", "/api/v1/auth/register", "/api/v1/auth/admin-setup", "/api/v1/auth/external-login",
		"/api/v1/payment/qr",
		// M25 read-only sanitized public catalog pricing & standalone-download policy (never opens /api/v1/admin/entitlement/*)
		"/api/v1/entitlement/public-matrix",
		// M13B & Webmaster public/self-gated routes (/api/v1/site-admin/* & /api/v1/webmaster/* are strictly admin JWT gated!)
		"/api/v1/site/public-info",
		"/api/v1/site/updates/check",
		"/api/v1/site/antibot/challenge",
		"/api/v1/site/antibot/verify",
		"/api/v1/site/download/latest",
		"/api/v1/site/download/tool",
		"/api/v1/site/announcements",
		"/api/v1/site/contact",
		"/api/v1/site/contact/tickets",
		"/api/v1/site/bug-reports",
		"/api/v1/site/bug-reports/upload",
		"/api/v1/site/bug-reports/ack",
		"/api/v1/site/support/session",
		"/api/v1/site/support/messages",
		"/api/v1/site/support/read",
		"/api/v1/site/support/upload",
		"/ws/support",
		// M11 usportal endpoints: public auth/QR/SMS/catalog/site-info routes remain open,
		// while protected endpoints (/me, /pay/create, /pay/order*, /device/status, /admin/*)
		// enforce strict Bearer/Cookie JWT & admin role checks directly inside usportal.
		"/api/v1/media/channels", "/api/v1/media/catalog", "/api/v1/media/film", "/api/v1/portal/admin/media",
		"/api/v1/portal/email/send", "/api/v1/portal/password/send", "/api/v1/portal/password/reset", "/api/v1/portal/admin/email-config",
		"/api/v1/portal/sms/send",
		"/api/v1/portal/auth/register",
		"/api/v1/portal/auth/quick-register",
		"/api/v1/portal/auth/register-machine",
		"/api/v1/portal/machine-code/local",
		"/api/v1/portal/machine-code/issue",
		"/api/v1/portal/auth/login",
		"/api/v1/portal/auth/sms-login",
		"/api/v1/portal/auth/me",
		// M32A Drama Intel public read-only endpoints (write/scheduler-run/config/import strictly require auth!)
		"/api/v1/drama-intel/dashboard",
		"/api/v1/drama-intel/charts",
		"/api/v1/drama-intel/music",
		"/api/v1/drama-intel/companies",
		"/api/v1/drama-intel/scheduler/status",
		"/api/v1/drama-intel/export",
		"/api/v1/portal/auth/wechat/qr",
		"/api/v1/portal/auth/wechat/poll",
		"/api/v1/portal/auth/wechat/callback",
		"/api/v1/portal/auth/wechat/mock-scan",
		"/api/v1/portal/auth/wechat/bind-phone",
		"/api/v1/portal/auth/google/start",
		"/api/v1/portal/auth/google/callback",
		"/api/v1/portal/auth/google/onetap",
		"/api/v1/portal/auth/oauth/exchange",
		"/api/v1/portal/auth/oauth/poll", // 桌面端 Google 登录：客户端还没有令牌，靠一次性随机键取回结果
		"/api/v1/portal/pay/catalog",
		"/api/v1/portal/pay/create",
		"/api/v1/portal/pay/order",
		"/api/v1/portal/pay/orders",
		"/api/v1/portal/billing/statement",
		"/api/v1/portal/device/status",
		"/api/v1/portal/site-info",
		"/api/v1/portal/admin/overview",
		"/api/v1/portal/admin/site-config",
		"/api/v1/portal/admin/oauth-config",
		"/api/v1/portal/admin/sms-config",
		"/api/v1/portal/admin/membership/catalog",
		"/api/v1/portal/admin/membership/grant",
		// Unified self-gated admin routes (strictly enforce authSvc RoleAdmin OR usportal admin session inside requireUnifiedAdmin)
		"/api/v1/admin/membership/scene-pricing",
		"/api/v1/admin/ai-gateway/config",
		"/api/v1/admin/ai-gateway/probe",
		"/api/v1/portal/admin/yingce/pricing",
		"/api/v1/portal/admin/yingce/channels",
		"/api/v1/portal/admin/yingce/channels/toggle",
		"/api/v1/portal/admin/yingce/channels/probe",
		"/api/v1/portal/admin/yingce/channels/delete",
		"/api/v1/yingce/canvas-bootstrap",
		canvasHealthPath, // HC-21：部署脚本与监控用，只返回是否正常
		"/api/v1/yingce/pricing",
		"/api/v1/yingce/pricing/estimate",
		"/api/v1/yingce/studio/templates":
		return true
	}
	if strings.HasPrefix(path, "/api/v1/payment/notify/") ||
		strings.HasPrefix(path, "/api/v1/payment/go/") ||
		strings.HasPrefix(path, "/api/v1/auth/avatar/") ||
		strings.HasPrefix(path, "/api/v1/site/bug-reports/media/") ||
		strings.HasPrefix(path, "/api/v1/site/support/media/") ||
		strings.HasPrefix(path, "/api/v1/yingce/official-gateway/") {
		return true
	}
	if path == "/website" || strings.HasPrefix(path, "/website/") ||
		path == "/admin" || strings.HasPrefix(path, "/admin/") ||
		path == "/canvas" || strings.HasPrefix(path, "/canvas/") {
		return true
	}
	// Static frontend assets remain accessible so browsers can render the login dialog
	if !strings.HasPrefix(path, "/api/") && !strings.HasPrefix(path, "/ws/") {
		return true
	}
	return false
}

func authGuardMiddleware(authSvc *auth.Service, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawEscaped := strings.ToLower(r.URL.EscapedPath())
		rawURI := strings.ToLower(r.RequestURI)
		// Block path traversal attempts (literal "..", encoded "%2e", or backslashes) before ServeMux clean/redirect
		hasTraversal := strings.Contains(r.URL.Path, "..") ||
			strings.Contains(rawEscaped, "..") ||
			strings.Contains(rawEscaped, "%2e") ||
			strings.Contains(rawEscaped, "%5c") ||
			strings.Contains(r.URL.Path, `\`) ||
			(strings.Contains(rawURI, "/api/v1/chat/media/") && (strings.Contains(rawURI, "..") || strings.Contains(rawURI, "%2e") || strings.Contains(rawURI, `\`)))

		if (isPublicRoute(r.URL.Path) || isCanvasSelfAuthRequest(r.Method, r.URL.Path) || isS2SVerified(r)) && !hasTraversal {
			next.ServeHTTP(w, r)
			return
		}
		principal, err := authSvc.AuthenticateRequest(r)
		if err != nil {
			adminAuthError(w, r, http.StatusUnauthorized, err.Error())
			return
		}
		if hasTraversal {
			w.Header().Set("X-Content-Type-Options", "nosniff")
			writeErr(w, http.StatusBadRequest, "非法路径访问已被安全网关拦截")
			return
		}
		ctx := context.WithValue(r.Context(), principalCtxKey, principal)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func currentPrincipal(r *http.Request) *auth.UserAccount {
	if v, ok := r.Context().Value(principalCtxKey).(*auth.UserAccount); ok {
		return v
	}
	return nil
}

func requireAdmin(w http.ResponseWriter, r *http.Request) bool {
	p := currentPrincipal(r)
	if p == nil {
		writeErr(w, http.StatusUnauthorized, auth.ErrUnauthorized.Error())
		return false
	}
	if p.Role != auth.RoleAdmin && !adminaccess.Granted(r, p.ID) {
		writeErr(w, http.StatusForbidden, auth.ErrForbidden.Error())
		return false
	}
	return true
}

func resolveUserID(r *http.Request, requestedUserID, mode string) string {
	p := currentPrincipal(r)
	op, hasTeamOp := team.OperatorFromContext(r.Context())
	if mode == "server" && p != nil {
		if p.Role == auth.RoleAdmin && strings.TrimSpace(requestedUserID) != "" && requestedUserID != "local-admin" {
			return strings.TrimSpace(requestedUserID)
		}
		if hasTeamOp && op.OwnerUserID != "" {
			return op.OwnerUserID
		}
		return p.ID
	}
	if p != nil && strings.TrimSpace(requestedUserID) == "" {
		if hasTeamOp && op.OwnerUserID != "" {
			return op.OwnerUserID
		}
		return p.ID
	}
	if strings.TrimSpace(requestedUserID) == "" && hasTeamOp && op.OwnerUserID != "" {
		return op.OwnerUserID
	}
	return defaultStr(requestedUserID, "local-admin")
}

func resolvePublicOrigin(r *http.Request, configuredPublicURL string) string {
	if strings.TrimSpace(configuredPublicURL) != "" {
		return strings.TrimRight(strings.TrimSpace(configuredPublicURL), "/")
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	host := strings.TrimSpace(r.Header.Get("X-Forwarded-Host"))
	if host == "" {
		host = r.Host
	}
	if host == "" {
		host = "127.0.0.1:8080"
	}
	return scheme + "://" + host
}

func isAllowedCORSOrigin(origin string, r *http.Request) bool {
	trimmed := strings.TrimSpace(origin)
	if trimmed == "" || strings.EqualFold(trimmed, "null") {
		return false
	}
	u, err := url.Parse(trimmed)
	if err != nil || u == nil || u.Host == "" {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return false
	}
	// 1. Same-origin with current request Host (or X-Forwarded-Host)
	if r != nil {
		if reqHost := strings.TrimSpace(r.Host); reqHost != "" && strings.EqualFold(u.Host, reqHost) {
			return true
		}
		if fwdHost := strings.TrimSpace(r.Header.Get("X-Forwarded-Host")); fwdHost != "" && strings.EqualFold(u.Host, fwdHost) {
			return true
		}
	}
	// 2. Local loopback origins (127.0.0.1 / localhost / [::1]) for desktop WebView2 & local dev
	hostname := strings.ToLower(u.Hostname())
	if hostname == "127.0.0.1" || hostname == "localhost" || hostname == "::1" {
		return true
	}
	// 3. Explicit operator allowlist via HUAHUA_ALLOWED_ORIGINS (comma-separated exact origins)
	if rawAllow := strings.TrimSpace(os.Getenv("HUAHUA_ALLOWED_ORIGINS")); rawAllow != "" {
		normOrigin := strings.TrimRight(strings.ToLower(trimmed), "/")
		for _, item := range strings.Split(rawAllow, ",") {
			cand := strings.TrimRight(strings.ToLower(strings.TrimSpace(item)), "/")
			if cand != "" && cand != "*" && cand == normOrigin {
				return true
			}
		}
	}
	return false
}

// P0-01: Strict CORS middleware — NEVER emits Access-Control-Allow-Origin: *.
// Echoes exact Origin + Vary: Origin ONLY for same-origin, loopback, or HUAHUA_ALLOWED_ORIGINS whitelist.
func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := strings.TrimSpace(r.Header.Get("Origin"))
		if origin != "" {
			w.Header().Add("Vary", "Origin")
			if isAllowedCORSOrigin(origin, r) {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, POST, PUT, DELETE, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, Range, X-Huahua-Machine-Id, X-Huahua-License-Code, X-Huahua-Idempotency-Key, X-Huahua-App-Id, X-Huahua-Timestamp, X-Huahua-Nonce, X-Huahua-Signature, X-Huahua-Session-Token, X-Human-Pass-Token, X-Huahua-Team-Member-Id, X-Huahua-Team-Seat-Token, X-Admin-Reason")
				w.Header().Set("Access-Control-Expose-Headers", "X-Huahua-Timestamp, X-Huahua-Nonce, X-Huahua-Signature, X-Huahua-Protection, X-Huahua-AntiCrack-Level, X-Huahua-DRM-Policy, X-Huahua-Package-SHA256, X-Huahua-SHA256, X-Huahua-Release-Version, Content-Disposition, Accept-Ranges, Content-Range, Content-Length")
				if r.Method == http.MethodOptions {
					w.WriteHeader(http.StatusNoContent)
					return
				}
			} else if r.Method == http.MethodOptions {
				writeErr(w, http.StatusForbidden, "不允许的跨站来源 Origin")
				return
			}
		} else if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]any{"error": msg})
}

func writeYingceErr(w http.ResponseWriter, err error, task *yingce.GenerationTask) {
	code := http.StatusBadRequest
	switch {
	case errors.Is(err, yingce.ErrChannelForbidden), errors.Is(err, yingce.ErrTaskForbidden):
		code = http.StatusForbidden
	case errors.Is(err, yingce.ErrChannelNotFound), errors.Is(err, yingce.ErrTaskNotFound):
		code = http.StatusNotFound
	case errors.As(err, new(*yingce.PriceChangedError)):
		code = http.StatusConflict
	case strings.Contains(err.Error(), "积分余额不足"):
		code = http.StatusPaymentRequired
	}
	payload := map[string]any{
		"error": err.Error(),
	}
	if task != nil {
		payload["task"] = task
	}
	if diag := yingce.ExtractDiagnostic(err); diag != nil {
		payload["diagnostic"] = diag
	}
	writeJSON(w, code, payload)
}

func writeCollabErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, collab.ErrRoomNotFound):
		writeErr(w, http.StatusNotFound, err.Error())
	case errors.Is(err, collab.ErrNotRoomMember), errors.Is(err, collab.ErrPermissionDenied), errors.Is(err, collab.ErrEditorQuotaExceeded):
		writeErr(w, http.StatusForbidden, err.Error())
	case errors.Is(err, collab.ErrNodeLocked):
		writeErr(w, http.StatusConflict, err.Error())
	default:
		writeErr(w, http.StatusBadRequest, err.Error())
	}
}

func chatActor(r *http.Request, mode, fallbackSenderID, fallbackDisplayName, fallbackBadge string) chat.Actor {
	p := currentPrincipal(r)
	if mode == "server" {
		if p == nil {
			return chat.Actor{}
		}
		return chat.Actor{
			UserID:      p.ID,
			Username:    p.Username,
			DisplayName: p.DisplayName,
			RoleBadge:   fallbackBadge,
			IsAdmin:     p.Role == auth.RoleAdmin,
		}
	}
	uid := defaultStr(fallbackSenderID, "local-admin")
	uname := "local-admin"
	disp := defaultStr(fallbackDisplayName, "本机创作者")
	isAdmin := true
	if p != nil {
		if strings.TrimSpace(fallbackSenderID) == "" {
			uid = p.ID
		}
		uname = p.Username
		if strings.TrimSpace(fallbackDisplayName) == "" {
			disp = p.DisplayName
		}
		isAdmin = p.Role == auth.RoleAdmin
	}
	return chat.Actor{
		UserID:      uid,
		Username:    uname,
		DisplayName: disp,
		RoleBadge:   fallbackBadge,
		IsAdmin:     isAdmin,
	}
}

func writeChatErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, chat.ErrRecallExpired):
		writeJSON(w, http.StatusForbidden, map[string]any{
			"error":     err.Error(),
			"errorCode": "RECALL_EXPIRED",
			"code":      "RECALL_EXPIRED",
		})
	case errors.Is(err, chat.ErrDiceDirectForbidden):
		writeJSON(w, http.StatusForbidden, map[string]any{
			"error":     err.Error(),
			"errorCode": "DICE_GROUP_ONLY",
		})
	case errors.Is(err, chat.ErrDiceSpoofForbidden):
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error":     err.Error(),
			"errorCode": "DICE_SPOOF_BLOCKED",
		})
	case errors.Is(err, chat.ErrChannelForbidden),
		errors.Is(err, chat.ErrGroupManageForbidden),
		errors.Is(err, chat.ErrMentionAllForbidden),
		errors.Is(err, chat.ErrDiceOverrideForbidden),
		errors.Is(err, chat.ErrMediaForbidden),
		errors.Is(err, chat.ErrRecallForbidden),
		errors.Is(err, chat.ErrFriendRequestForbidden),
		errors.Is(err, chat.ErrNotFriendForGroup):
		writeErr(w, http.StatusForbidden, err.Error())
	case errors.Is(err, chat.ErrChannelNotFound),
		errors.Is(err, chat.ErrMessageNotFound),
		errors.Is(err, chat.ErrMediaNotFound),
		errors.Is(err, chat.ErrStickerNotFound),
		errors.Is(err, chat.ErrFriendRequestNotFound),
		errors.Is(err, chat.ErrFriendNotFound):
		writeErr(w, http.StatusNotFound, err.Error())
	case errors.Is(err, chat.ErrAlreadyFriends),
		errors.Is(err, chat.ErrFriendRequestExists):
		writeErr(w, http.StatusConflict, err.Error())
	case errors.Is(err, chat.ErrMediaTooLarge),
		errors.Is(err, chat.ErrStickerTooLarge):
		writeErr(w, http.StatusRequestEntityTooLarge, err.Error())
	default:
		writeErr(w, http.StatusBadRequest, err.Error())
	}
}

func defaultStr(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return strings.TrimSpace(v)
}
