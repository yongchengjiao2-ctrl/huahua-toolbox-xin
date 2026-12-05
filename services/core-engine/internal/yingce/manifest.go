package yingce

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
)

const (
	SupportedAPIVersion   = "yingce.plugin/v2"
	SupportedAPIVersionV1 = "yingce.plugin/v1"
)

type Capability string

const (
	CapabilityText  Capability = "text"
	CapabilityImage Capability = "image"
	CapabilityVideo Capability = "video"
	CapabilityAudio Capability = "audio"
)

type Manifest struct {
	APIVersion    string                `json:"apiVersion"`
	ID            string                `json:"id"`
	Name          string                `json:"name"`
	Version       string                `json:"version"`
	Author        string                `json:"author,omitempty"`
	Description   string                `json:"description,omitempty"`
	Documentation string                `json:"documentation,omitempty"`
	Entry         string                `json:"entry,omitempty"`
	Surfaces      []string              `json:"surfaces,omitempty"`
	Enabled       *bool                 `json:"enabled,omitempty"`
	Installable   bool                  `json:"installable,omitempty"`
	Runtime       ManifestRuntime       `json:"runtime,omitempty"`
	Permissions   []string              `json:"permissions,omitempty"`
	Configuration ManifestConfiguration `json:"configuration,omitempty"`
	Contributes   ManifestContributions `json:"contributes"`
	SourcePath    string                `json:"sourcePath,omitempty"`
	SourceKind    string                `json:"sourceKind,omitempty"` // builtin_core | yingce_repo | custom
}

type ManifestRuntime struct {
	Backend      string `json:"backend,omitempty"`
	BackendEntry string `json:"backendEntry,omitempty"`
	Web          string `json:"web,omitempty"`
}

type ManifestConfiguration struct {
	Fields []ManifestField `json:"fields,omitempty"`
}

type ManifestField struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Label       string `json:"label,omitempty"`
	Required    bool   `json:"required,omitempty"`
	Secret      bool   `json:"secret,omitempty"`
	Default     any    `json:"default,omitempty"`
	Description string `json:"description,omitempty"`
	Values      any    `json:"values,omitempty"`
}

type ManifestContributions struct {
	Providers        []ManifestProvider        `json:"providers,omitempty"`
	PaymentProviders []ManifestPaymentProvider `json:"paymentProviders,omitempty"`
	SMSProviders     []ManifestSMSProvider     `json:"smsProviders,omitempty"`
	Workflows        []ManifestWorkflow        `json:"workflows,omitempty"`
	CanvasNodes      []ManifestCanvasNode      `json:"canvasNodes,omitempty"`
	Transforms       []ManifestTransform       `json:"transforms,omitempty"`
	Commands         []ManifestCommand         `json:"commands,omitempty"`
}

type ManifestSMSProvider struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type ManifestPaymentProvider struct {
	ID           string `json:"id"`
	Label        string `json:"label"`
	Icon         string `json:"icon,omitempty"`
	CheckoutMode string `json:"checkoutMode,omitempty"`
}

type ManifestWorkflow struct {
	ID         string         `json:"id"`
	Label      string         `json:"label"`
	ProviderID string         `json:"providerId"`
	Capability Capability     `json:"capability"`
	Parameters []Parameter    `json:"parameters,omitempty"`
	Defaults   map[string]any `json:"defaults,omitempty"`
}

type ManifestCanvasNode struct {
	ID           string         `json:"id"`
	Label        string         `json:"label"`
	DefaultTitle string         `json:"defaultTitle,omitempty"`
	DefaultSize  map[string]int `json:"defaultSize,omitempty"`
	Renderer     string         `json:"renderer,omitempty"`
}

type ManifestTransform struct {
	ID      string `json:"id"`
	Input   string `json:"input"`
	Output  string `json:"output"`
	Runtime string `json:"runtime"`
}

type ManifestCommand struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type Parameter struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Required    bool   `json:"required,omitempty"`
	Description string `json:"description,omitempty"`
	Values      any    `json:"values,omitempty"`
	Mapping     string `json:"mapping,omitempty"`
}

type ImageParameter struct {
	Name     string `json:"name"`
	Label    string `json:"label,omitempty"`
	Type     string `json:"type"`
	Binding  string `json:"binding,omitempty"`
	Encoding string `json:"encoding,omitempty"`
	Values   any    `json:"values,omitempty"`
	Default  any    `json:"default,omitempty"`
	Enabled  *bool  `json:"enabled,omitempty"`
	Pricing  bool   `json:"pricing,omitempty"`
}

type ManifestAuth struct {
	Type        string `json:"type"`
	Field       string `json:"field,omitempty"`
	SecretField string `json:"secretField,omitempty"`
	Header      string `json:"header,omitempty"`
	Prefix      string `json:"prefix,omitempty"`
	Query       string `json:"query,omitempty"`
	Username    string `json:"username,omitempty"`
	Service     string `json:"service,omitempty"`
	Region      string `json:"region,omitempty"`
}

type ManifestValidation struct {
	Assert  any    `json:"assert"`
	Message string `json:"message"`
}

type ManifestFilePart struct {
	Name     string `json:"name"`
	Source   any    `json:"source"`
	Filename any    `json:"filename,omitempty"`
	MIMEType any    `json:"mimeType,omitempty"`
}

type ManifestOperation struct {
	Method              string             `json:"method"`
	Path                string             `json:"path"`
	PathTemplate        any                `json:"pathTemplate,omitempty"`
	OriginPath          bool               `json:"originPath,omitempty"`
	ContentType         string             `json:"contentType,omitempty"`
	ContentTypeTemplate any                `json:"contentTypeTemplate,omitempty"`
	Headers             map[string]any     `json:"headers,omitempty"`
	Query               map[string]any     `json:"query,omitempty"`
	Body                any                `json:"body,omitempty"`
	Fields              map[string]string  `json:"fields,omitempty"`
	Files               []ManifestFilePart `json:"files,omitempty"`
}

type ManifestResponse struct {
	TaskIDPaths       []string `json:"taskIdPaths,omitempty"`
	StatusPaths       []string `json:"statusPaths,omitempty"`
	ErrorPaths        []string `json:"errorPaths,omitempty"`
	MessagePaths      []string `json:"messagePaths,omitempty"`
	TextPaths         []string `json:"textPaths,omitempty"`
	ReasoningPaths    []string `json:"reasoningPaths,omitempty"`
	ResultURLPaths    []string `json:"resultUrlPaths,omitempty"`
	ResultPaths       []string `json:"resultPaths,omitempty"`
	ResultKind        string   `json:"resultKind,omitempty"`
	ResultEphemeral   bool     `json:"resultEphemeral,omitempty"`
	BinaryPayload     bool     `json:"binaryPayload,omitempty"`
	StreamedJSONAudio bool     `json:"streamedJsonAudio,omitempty"`
	TaskID            any      `json:"taskId,omitempty"`
	Status            any      `json:"status,omitempty"`
	Message           any      `json:"message,omitempty"`
	Text              any      `json:"text,omitempty"`
	Reasoning         any      `json:"reasoning,omitempty"`
	Images            any      `json:"images,omitempty"`
	Videos            any      `json:"videos,omitempty"`
	Audios            any      `json:"audios,omitempty"`
	Usage             any      `json:"usage,omitempty"`
}

type ManifestProvider struct {
	ID                      string               `json:"id"`
	Label                   string               `json:"label"`
	Capabilities            []Capability         `json:"capabilities"`
	Scopes                  []string             `json:"scopes,omitempty"`
	BaseURL                 string               `json:"baseUrl,omitempty"`
	RequiresPublicMediaURLs bool                 `json:"requiresPublicMediaUrls,omitempty"`
	Auth                    ManifestAuth         `json:"auth,omitempty"`
	Parameters              []Parameter          `json:"parameters,omitempty"`
	ImageParameters         []ImageParameter     `json:"imageParameters,omitempty"`
	Validations             []ManifestValidation `json:"validations,omitempty"`
	Create                  ManifestOperation    `json:"create"`
	Agent                   *ManifestOperation   `json:"agent,omitempty"`
	Poll                    *ManifestOperation   `json:"poll,omitempty"`
	Cancel                  *ManifestOperation   `json:"cancel,omitempty"`
	Result                  *ManifestOperation   `json:"result,omitempty"`
	Response                ManifestResponse     `json:"response"`
}

// PluginSummary is the lightweight public view returned by /api/v1/yingce/plugins (omitting huge markdown docs unless requested).
type PluginSummary struct {
	APIVersion       string          `json:"apiVersion"`
	ID               string          `json:"id"`
	Name             string          `json:"name"`
	Version          string          `json:"version"`
	Author           string          `json:"author,omitempty"`
	Description      string          `json:"description,omitempty"`
	SourceKind       string          `json:"sourceKind"`
	SourcePath       string          `json:"sourcePath,omitempty"`
	Permissions      []string        `json:"permissions,omitempty"`
	ConfigFields     []ManifestField `json:"configFields,omitempty"`
	ProviderIDs      []string        `json:"providerIds,omitempty"`
	Capabilities     []Capability    `json:"capabilities,omitempty"`
	PaymentProviders []string        `json:"paymentProviders,omitempty"`
}

type ProviderDescriptor struct {
	PluginID     string           `json:"pluginId"`
	PluginName   string           `json:"pluginName"`
	Version      string           `json:"version"`
	SourceKind   string           `json:"sourceKind"`
	ConfigFields []ManifestField  `json:"configFields,omitempty"`
	Provider     ManifestProvider `json:"provider"`
}

type SelectableModel struct {
	ModelID     string     `json:"modelId"`
	Label       string     `json:"label"`
	Capability  Capability `json:"capability"`
	ProviderID  string     `json:"providerId"`
	PluginID    string     `json:"pluginId"`
	BasePoints  int64      `json:"basePoints"`
	Scene       string     `json:"scene"`
	Description string     `json:"description"`
}

type RegistryStats struct {
	TotalPlugins        int            `json:"totalPlugins"`
	TotalProviders      int            `json:"totalProviders"`
	ManifestsParsed     int            `json:"manifestsParsed"`
	RawEntriesScanned   int            `json:"rawEntriesScanned"`
	CapabilityCounts    map[string]int `json:"capabilityCounts"`
	SourceCounts        map[string]int `json:"sourceCounts"`
	BuiltinCoreDir      string         `json:"builtinCoreDir,omitempty"`
	YingceRepoPluginDir string         `json:"yingceRepoPluginDir,omitempty"`
	YingceRepoFound     bool           `json:"yingceRepoFound"`
}

type RegistryOptions struct {
	BuiltinDir      string
	YingceRepoDir   string
	CustomPluginDir string
	DisableAutoScan bool
}

type Registry struct {
	mu        sync.RWMutex
	manifests map[string]*Manifest
	order     []string
	providers map[string]*ProviderDescriptor
	stats     RegistryStats
}

// PluginRegistry is an alias of Registry for API clarity in dynamic plugin deployment workflows.
type PluginRegistry = Registry

// PluginPackage wraps a yingce.plugin/v2 manifest and optional sidecar files for dynamic hot registration.
type PluginPackage struct {
	SchemaVersion string            `json:"schemaVersion,omitempty"`
	Manifest      Manifest          `json:"manifest"`
	ExtraFiles    map[string][]byte `json:"-"`
}

var validPluginIDPattern = regexp.MustCompile(`^[a-z0-9_-]+$`)

// ValidatePluginID ensures plugin and provider IDs strictly match [a-z0-9-_] to prevent path traversal or injection.
func ValidatePluginID(id string) error {
	trimmed := strings.TrimSpace(id)
	if trimmed == "" {
		return errors.New("插件 ID 不能为空")
	}
	if len(trimmed) > 80 {
		return fmt.Errorf("插件 ID %q 长度超出上限 (最多 80 字符)", trimmed)
	}
	if strings.Contains(trimmed, "..") || strings.ContainsAny(trimmed, `/\`) {
		return fmt.Errorf("安全策略拦截：非法插件 ID %q（禁止路径穿越字符，仅允许 [a-z0-9-_]）", trimmed)
	}
	if !validPluginIDPattern.MatchString(trimmed) {
		return fmt.Errorf("非法插件 ID %q（仅允许小写字母、数字、连字符与下划线 [a-z0-9-_]）", trimmed)
	}
	return nil
}

// IsValidCapability reports whether capKind is one of text | image | video | audio.
func IsValidCapability(capKind Capability) bool {
	switch capKind {
	case CapabilityText, CapabilityImage, CapabilityVideo, CapabilityAudio:
		return true
	default:
		return false
	}
}

// ValidateDynamicManifest validates a manifest before persisting or hot-registering into PluginRegistry.
func ValidateDynamicManifest(m *Manifest) error {
	if m == nil {
		return errors.New("插件清单不能为空")
	}
	if strings.TrimSpace(m.APIVersion) != SupportedAPIVersion {
		return fmt.Errorf("动态插件仅支持 apiVersion/schemaVersion=%q，当前为 %q", SupportedAPIVersion, m.APIVersion)
	}
	if err := ValidatePluginID(m.ID); err != nil {
		return err
	}
	if strings.TrimSpace(m.Name) == "" {
		return errors.New("插件清单缺少必填名称 (name)")
	}
	if strings.TrimSpace(m.Version) == "" {
		return errors.New("插件清单缺少必填版本号 (version)")
	}
	if len(m.Contributes.Providers) == 0 {
		return errors.New("插件清单必须至少声明 1 个合法的 provider")
	}
	seenProv := make(map[string]bool, len(m.Contributes.Providers))
	for idx, prov := range m.Contributes.Providers {
		if err := ValidatePluginID(prov.ID); err != nil {
			return fmt.Errorf("第 %d 个 provider ID 不合法: %w", idx+1, err)
		}
		if seenProv[prov.ID] {
			return fmt.Errorf("插件清单包含重复的 provider ID: %s", prov.ID)
		}
		seenProv[prov.ID] = true
		if strings.TrimSpace(prov.Label) == "" {
			return fmt.Errorf("provider %q 缺少显示名称 (label)", prov.ID)
		}
		if len(prov.Capabilities) == 0 {
			return fmt.Errorf("provider %q 必须至少声明 1 项能力 (text|image|video|audio)", prov.ID)
		}
		for _, c := range prov.Capabilities {
			if !IsValidCapability(c) {
				return fmt.Errorf("provider %q 包含不支持的能力类型 %q（仅允许 text|image|video|audio）", prov.ID, c)
			}
		}
		if strings.TrimSpace(prov.Create.Path) == "" && prov.Create.PathTemplate == nil {
			return fmt.Errorf("provider %q 缺少 create.path 或 create.pathTemplate", prov.ID)
		}
	}
	return nil
}

// UpsertDynamicPlugin validates a yingce.plugin/v2 package, atomically persists it under
// <data-dir>/yingce_plugins/<pluginId>/manifest.json, and hot-updates in-memory Registry indexes without restart.
func (r *Registry) UpsertDynamicPlugin(dataDir string, pkg PluginPackage) error {
	if r == nil {
		return errors.New("PluginRegistry 未初始化")
	}
	cleanDataDir := strings.TrimSpace(dataDir)
	if cleanDataDir == "" {
		return errors.New("插件持久化目录 (dataDir) 不能为空")
	}

	m := pkg.Manifest
	schemaVer := strings.TrimSpace(pkg.SchemaVersion)
	apiVer := strings.TrimSpace(m.APIVersion)
	if schemaVer != "" && apiVer != "" && schemaVer != apiVer {
		return fmt.Errorf("schemaVersion (%q) 与 manifest.apiVersion (%q) 不一致", schemaVer, apiVer)
	}
	if apiVer == "" && schemaVer != "" {
		m.APIVersion = schemaVer
	}
	m.ID = strings.TrimSpace(m.ID)
	m.Name = strings.TrimSpace(m.Name)
	m.Version = strings.TrimSpace(m.Version)
	if m.Version == "" {
		m.Version = "1.0.0"
	}

	if err := ValidateDynamicManifest(&m); err != nil {
		return err
	}

	// Marshal clean manifest payload (without transient runtime SourcePath/SourceKind) and round-trip verify.
	persistManifest := m
	persistManifest.SourcePath = ""
	persistManifest.SourceKind = ""
	rawJSON, err := json.MarshalIndent(persistManifest, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化插件清单失败: %w", err)
	}
	parsed, err := ParseManifest(rawJSON)
	if err != nil {
		return fmt.Errorf("插件清单二次校验失败: %w", err)
	}

	pluginsRoot, err := filepath.Abs(filepath.Join(cleanDataDir, "yingce_plugins"))
	if err != nil {
		return fmt.Errorf("解析插件根目录失败: %w", err)
	}
	pluginDir := filepath.Join(pluginsRoot, m.ID)
	rel, err := filepath.Rel(pluginsRoot, pluginDir)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") || strings.ContainsAny(rel, `/\`) {
		return fmt.Errorf("安全策略拦截：插件目标路径越界 (%s)", m.ID)
	}
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		return fmt.Errorf("创建插件目录失败: %w", err)
	}

	targetPath := filepath.Join(pluginDir, "manifest.json")
	if err := writeFileAtomically(targetPath, rawJSON, 0o644); err != nil {
		return fmt.Errorf("原子写入 manifest.json 失败: %w", err)
	}

	for name, content := range pkg.ExtraFiles {
		cleanName := filepath.Clean(strings.TrimSpace(name))
		if cleanName == "" || cleanName == "." || strings.HasPrefix(cleanName, "..") || filepath.IsAbs(cleanName) || strings.EqualFold(cleanName, "manifest.json") {
			continue
		}
		extraPath := filepath.Join(pluginDir, cleanName)
		extraRel, rErr := filepath.Rel(pluginDir, extraPath)
		if rErr != nil || strings.HasPrefix(extraRel, "..") {
			continue
		}
		_ = os.MkdirAll(filepath.Dir(extraPath), 0o755)
		if wErr := writeFileAtomically(extraPath, content, 0o644); wErr != nil {
			return fmt.Errorf("写入插件附属文件 %s 失败: %w", cleanName, wErr)
		}
	}

	parsed.SourcePath = targetPath
	parsed.SourceKind = "custom"

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.manifests == nil {
		r.manifests = make(map[string]*Manifest)
	}
	r.manifests[parsed.ID] = parsed
	r.rebuildIndexes()
	return nil
}

func writeFileAtomically(targetPath string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(targetPath)
	tmpPath := filepath.Join(dir, fmt.Sprintf(".%s.tmp.%s", filepath.Base(targetPath), randHex(6)))
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func ParseManifest(raw []byte) (*Manifest, error) {
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("解析 yingce.plugin/v2 清单失败: %w", err)
	}
	ver := strings.TrimSpace(m.APIVersion)
	if ver != SupportedAPIVersion && ver != SupportedAPIVersionV1 {
		return nil, fmt.Errorf("不支持的插件 apiVersion %q (支持 %s / %s)", m.APIVersion, SupportedAPIVersion, SupportedAPIVersionV1)
	}
	if strings.TrimSpace(m.ID) == "" || strings.TrimSpace(m.Name) == "" || strings.TrimSpace(m.Version) == "" {
		return nil, errors.New("插件清单缺少必填元数据 (id/name/version)")
	}
	return &m, nil
}

func NewRegistry(opts RegistryOptions) (*Registry, error) {
	r := &Registry{
		manifests: make(map[string]*Manifest),
		providers: make(map[string]*ProviderDescriptor),
		stats: RegistryStats{
			CapabilityCounts: make(map[string]int),
			SourceCounts:     make(map[string]int),
		},
	}

	builtinDir := strings.TrimSpace(opts.BuiltinDir)
	if builtinDir == "" && !opts.DisableAutoScan {
		builtinDir = discoverBuiltinPluginDir()
	}
	extraPluginDir := strings.TrimSpace(opts.YingceRepoDir)
	if extraPluginDir == "" && !opts.DisableAutoScan {
		if envExtra := strings.TrimSpace(os.Getenv("HUAHUA_EXTRA_PLUGIN_DIR")); envExtra != "" {
			extraPluginDir = envExtra
		} else if envRepo := strings.TrimSpace(os.Getenv("YINGCE_PLUGIN_REPO_DIR")); envRepo != "" {
			extraPluginDir = envRepo
		}
	}

	// 1. Scan built-in plugins/yingce-core (105+ embedded plugin manifests bundled in every install & container)
	if builtinDir != "" {
		if info, err := os.Stat(builtinDir); err == nil && info.IsDir() {
			r.stats.BuiltinCoreDir = builtinDir
			rawCount, _ := r.scanDirectory(builtinDir, "builtin_core", false)
			r.stats.RawEntriesScanned += rawCount
		}
	}

	// 2. Scan optional extra plugin directory (HUAHUA_EXTRA_PLUGIN_DIR / YingceRepoDir) if explicitly configured
	if extraPluginDir != "" && !strings.EqualFold(filepath.Clean(extraPluginDir), filepath.Clean(builtinDir)) {
		if info, err := os.Stat(extraPluginDir); err == nil && info.IsDir() {
			r.stats.YingceRepoPluginDir = extraPluginDir
			r.stats.YingceRepoFound = true
			rawCount, _ := r.scanDirectory(extraPluginDir, "yingce_repo", true)
			r.stats.RawEntriesScanned += rawCount
		}
	}

	// 3. Scan <data-dir>/plugins and custom user plugins directory if provided
	if customDir := strings.TrimSpace(opts.CustomPluginDir); customDir != "" {
		parentDataDir := filepath.Dir(filepath.Clean(customDir))
		siblingPluginsDir := filepath.Join(parentDataDir, "plugins")
		if !strings.EqualFold(siblingPluginsDir, filepath.Clean(customDir)) {
			if info, err := os.Stat(siblingPluginsDir); err == nil && info.IsDir() {
				_, _ = r.scanDirectory(siblingPluginsDir, "custom", true)
			}
		}
		_ = os.MkdirAll(customDir, 0o755)
		_, _ = r.scanDirectory(customDir, "custom", true)
	}

	r.rebuildIndexes()
	return r, nil
}

func discoverBuiltinPluginDir() string {
	if envDir := strings.TrimSpace(os.Getenv("HUAHUA_PLUGINS_DIR")); envDir != "" {
		if info, err := os.Stat(envDir); err == nil && info.IsDir() {
			return envDir
		}
	}
	var candidates []string
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, "plugins", "yingce-core"),
			filepath.Join(exeDir, "..", "..", "plugins", "yingce-core"),
			filepath.Join(exeDir, "..", "..", "..", "plugins", "yingce-core"),
		)
	}
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates,
			filepath.Join(wd, "plugins", "yingce-core"),
			filepath.Join(wd, "..", "..", "plugins", "yingce-core"),
			filepath.Join(wd, "..", "..", "..", "plugins", "yingce-core"),
			filepath.Join(wd, "..", "..", "..", "..", "plugins", "yingce-core"),
		)
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && info.IsDir() {
			abs, err := filepath.Abs(c)
			if err == nil {
				return abs
			}
			return c
		}
	}
	return ""
}

func (r *Registry) scanDirectory(dirPath, sourceKind string, allowOverride bool) (int, error) {
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return 0, err
	}
	rawEntries := len(entries)

	// First pass: directory packages (<dir>/<plugin>/manifest.json)
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		mPath := filepath.Join(dirPath, entry.Name(), "manifest.json")
		raw, err := os.ReadFile(mPath)
		if err != nil {
			continue
		}
		m, err := ParseManifest(raw)
		if err != nil {
			continue
		}
		if sourceKind == "yingce_repo" || !r.stats.YingceRepoFound {
			r.stats.ManifestsParsed++
		}
		if _, exists := r.manifests[m.ID]; exists && !allowOverride {
			continue
		}
		m.SourcePath = mPath
		m.SourceKind = sourceKind
		r.manifests[m.ID] = m
	}

	// Second pass: packaged .yingce-plugin zip archives if not already loaded from directory
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".yingce-plugin") {
			continue
		}
		pkgPath := filepath.Join(dirPath, entry.Name())
		m, err := readManifestFromZipPackage(pkgPath)
		if err != nil {
			continue
		}
		if _, exists := r.manifests[m.ID]; exists && !allowOverride {
			continue
		}
		m.SourcePath = pkgPath
		m.SourceKind = sourceKind
		r.manifests[m.ID] = m
	}

	return rawEntries, nil
}

func readManifestFromZipPackage(pkgPath string) (*Manifest, error) {
	zr, err := zip.OpenReader(pkgPath)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	for _, f := range zr.File {
		clean := strings.TrimPrefix(filepath.ToSlash(f.Name), "./")
		if clean == "manifest.json" || strings.HasSuffix(clean, "/manifest.json") {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			raw, rErr := io.ReadAll(io.LimitReader(rc, 4<<20))
			_ = rc.Close()
			if rErr != nil {
				return nil, rErr
			}
			return ParseManifest(raw)
		}
	}
	return nil, errors.New("zip package missing manifest.json")
}

func (r *Registry) rebuildIndexes() {
	r.order = make([]string, 0, len(r.manifests))
	r.providers = make(map[string]*ProviderDescriptor)
	r.stats.CapabilityCounts = map[string]int{
		string(CapabilityText):  0,
		string(CapabilityImage): 0,
		string(CapabilityVideo): 0,
		string(CapabilityAudio): 0,
	}
	r.stats.SourceCounts = make(map[string]int)

	for id := range r.manifests {
		r.order = append(r.order, id)
	}
	sort.Strings(r.order)

	for _, id := range r.order {
		m := r.manifests[id]
		r.stats.SourceCounts[m.SourceKind]++
		for _, prov := range m.Contributes.Providers {
			desc := &ProviderDescriptor{
				PluginID:     m.ID,
				PluginName:   m.Name,
				Version:      m.Version,
				SourceKind:   m.SourceKind,
				ConfigFields: normalizeConfigFields(m.Configuration.Fields),
				Provider:     prov,
			}
			r.providers[prov.ID] = desc
			// Also allow lookup by plugin ID when unambiguous
			if _, exists := r.providers[m.ID]; !exists {
				r.providers[m.ID] = desc
			}
			for _, capItem := range prov.Capabilities {
				r.stats.CapabilityCounts[string(capItem)]++
			}
		}
	}
	r.stats.TotalPlugins = len(r.manifests)
	uniqueProviders := 0
	seen := make(map[*ProviderDescriptor]bool)
	for _, d := range r.providers {
		if !seen[d] {
			seen[d] = true
			uniqueProviders++
		}
	}
	r.stats.TotalProviders = uniqueProviders
}

func normalizeConfigFields(fields []ManifestField) []ManifestField {
	if len(fields) == 0 {
		return []ManifestField{
			{Name: "apiKey", Type: "secret", Label: "API Key", Required: true, Secret: true},
		}
	}
	out := make([]ManifestField, len(fields))
	for i, f := range fields {
		if strings.EqualFold(f.Type, "secret") || strings.Contains(strings.ToLower(f.Name), "key") || strings.Contains(strings.ToLower(f.Name), "secret") || strings.Contains(strings.ToLower(f.Name), "token") {
			f.Secret = true
		}
		out[i] = f
	}
	return out
}

func (r *Registry) Stats() RegistryStats {
	r.mu.RLock()
	defer r.mu.RUnlock()
	raw, _ := json.Marshal(r.stats)
	var out RegistryStats
	_ = json.Unmarshal(raw, &out)
	return out
}

func (r *Registry) ListPlugins(capabilityFilter string) []PluginSummary {
	r.mu.RLock()
	defer r.mu.RUnlock()
	filter := strings.ToLower(strings.TrimSpace(capabilityFilter))
	out := make([]PluginSummary, 0, len(r.order))
	for _, id := range r.order {
		m := r.manifests[id]
		var provIDs []string
		capSet := make(map[Capability]bool)
		var caps []Capability
		for _, p := range m.Contributes.Providers {
			provIDs = append(provIDs, p.ID)
			for _, c := range p.Capabilities {
				if !capSet[c] {
					capSet[c] = true
					caps = append(caps, c)
				}
			}
		}
		if filter != "" && !capSet[Capability(filter)] {
			continue
		}
		var payIDs []string
		for _, pay := range m.Contributes.PaymentProviders {
			payIDs = append(payIDs, pay.ID)
		}
		out = append(out, PluginSummary{
			APIVersion:       m.APIVersion,
			ID:               m.ID,
			Name:             m.Name,
			Version:          m.Version,
			Author:           m.Author,
			Description:      m.Description,
			SourceKind:       m.SourceKind,
			SourcePath:       m.SourcePath,
			Permissions:      m.Permissions,
			ConfigFields:     normalizeConfigFields(m.Configuration.Fields),
			ProviderIDs:      provIDs,
			Capabilities:     caps,
			PaymentProviders: payIDs,
		})
	}
	return out
}

func (r *Registry) ListProviders(capabilityFilter string) []*ProviderDescriptor {
	r.mu.RLock()
	defer r.mu.RUnlock()
	filter := strings.ToLower(strings.TrimSpace(capabilityFilter))
	seen := make(map[*ProviderDescriptor]bool)
	var out []*ProviderDescriptor
	for _, id := range r.order {
		m := r.manifests[id]
		for _, p := range m.Contributes.Providers {
			desc := r.providers[p.ID]
			if desc == nil || seen[desc] {
				continue
			}
			if filter != "" {
				matched := false
				for _, c := range desc.Provider.Capabilities {
					if strings.EqualFold(string(c), filter) {
						matched = true
						break
					}
				}
				if !matched {
					continue
				}
			}
			seen[desc] = true
			out = append(out, desc)
		}
	}
	return out
}

func (r *Registry) GetPlugin(pluginID string) (*Manifest, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	m, ok := r.manifests[strings.TrimSpace(pluginID)]
	return m, ok
}

func (r *Registry) FindProvider(idOrAlias string) (*ProviderDescriptor, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	key := strings.TrimSpace(idOrAlias)
	if desc, ok := r.providers[key]; ok {
		return desc, true
	}
	return nil, false
}

// CanonicalProviderID resolves a provider ID or plugin ID alias to its canonical provider.id.
func (r *Registry) CanonicalProviderID(idOrAlias string) string {
	key := strings.TrimSpace(idOrAlias)
	if key == "" || key == "*" || r == nil {
		return key
	}
	if desc, ok := r.FindProvider(key); ok && desc.Provider.ID != "" {
		return desc.Provider.ID
	}
	return key
}

// ProviderSupportsCapability reports whether the given provider or plugin ID supports the requested capability.
func (r *Registry) ProviderSupportsCapability(idOrAlias string, cap Capability) bool {
	if r == nil || strings.TrimSpace(idOrAlias) == "" {
		return false
	}
	if strings.TrimSpace(idOrAlias) == "*" {
		return true
	}
	desc, ok := r.FindProvider(idOrAlias)
	if !ok {
		return false
	}
	for _, c := range desc.Provider.Capabilities {
		if strings.EqualFold(string(c), string(cap)) {
			return true
		}
	}
	return false
}

// RecommendedModels returns canonical selectable models ("选用模型") backed by loaded yingce.plugin/v2 protocols.
func (r *Registry) RecommendedModels() []SelectableModel {
	catalog := []SelectableModel{
		// Video / Storyboard models
		{ModelID: "doubao-seedance-2.0", Label: "Seedance 2.0 (豆包电影级生视频)", Capability: CapabilityVideo, ProviderID: "a6api-seedance-video", PluginID: "a6api-seedance-video", BasePoints: 15, Scene: "canvas_ai_gen", Description: "支持高动态打戏与运镜衔接"},
		{ModelID: "doubao-seedance-2.0-fast", Label: "Seedance 2.0 Fast (极速预演视频)", Capability: CapabilityVideo, ProviderID: "a6api-seedance-video", PluginID: "a6api-seedance-video", BasePoints: 10, Scene: "canvas_ai_gen", Description: "快速分镜动态预演"},
		{ModelID: "kling-v2-master", Label: "可灵 Kling V2 Master", Capability: CapabilityVideo, ProviderID: "kling-video", PluginID: "kling-video", BasePoints: 20, Scene: "831_video_gen", Description: "首尾帧角色一致性强"},
		{ModelID: "jimeng-video-3.0", Label: "即梦视频 3.0 (火山引擎)", Capability: CapabilityVideo, ProviderID: "volcengine-jimeng-video", PluginID: "volcengine-jimeng-video", BasePoints: 15, Scene: "canvas_ai_gen", Description: "国风短剧与人物微表情"},
		{ModelID: "MiniMax-Hailuo-02", Label: "海螺 MiniMax Hailuo V2 / H3", Capability: CapabilityVideo, ProviderID: "minimax-video", PluginID: "minimax-hailuo-video-v2", BasePoints: 18, Scene: "canvas_ai_gen", Description: "支持首尾帧自适应与音频联动"},
		{ModelID: "wan2.1-t2v-plus", Label: "通义万相 Wan 2.1 Plus", Capability: CapabilityVideo, ProviderID: "dashscope-wan-video", PluginID: "dashscope-wan-video", BasePoints: 12, Scene: "canvas_ai_gen", Description: "大幅度物理运动与宽画幅"},
		{ModelID: "vidu-q1", Label: "Vidu Q1 多参考生视频", Capability: CapabilityVideo, ProviderID: "vidu-video", PluginID: "vidu-video", BasePoints: 14, Scene: "canvas_ai_gen", Description: "多主体参考一致性视频"},

		// Image / Character / Scene models
		{ModelID: "gpt-image-1", Label: "OpenAI GPT-Image-1 (高精构图)", Capability: CapabilityImage, ProviderID: "openai-image", PluginID: "openai-images", BasePoints: 6, Scene: "image_gen", Description: "精准文字排版与复杂指令角色图"},
		{ModelID: "jimeng-image-3.0", Label: "即梦图片 3.0 (角色/场景三视图)", Capability: CapabilityImage, ProviderID: "volcengine-jimeng-image", PluginID: "volcengine-jimeng-image", BasePoints: 6, Scene: "image_gen", Description: "中式短剧服饰与光影设定"},
		{ModelID: "flux-1.1-pro", Label: "BFL FLUX 1.1 Pro (电影概念图)", Capability: CapabilityImage, ProviderID: "bfl-flux", PluginID: "bfl-flux", BasePoints: 6, Scene: "image_gen", Description: "质感写实场景与镜头氛围图"},
		{ModelID: "qwen-image-plus", Label: "通义千问图像 Plus", Capability: CapabilityImage, ProviderID: "dashscope-qwen-image", PluginID: "dashscope-qwen-image", BasePoints: 5, Scene: "image_gen", Description: "高性价比漫剧分镜底图"},

		// Script / Text models
		{ModelID: "gpt-4.1", Label: "OpenAI GPT-4.1 (剧本拆解与分镜编导)", Capability: CapabilityText, ProviderID: "chat-completion", PluginID: "openai-chat-completions", BasePoints: 2, Scene: "llm_prompt", Description: "场次拆解、台词润色与运镜设计"},
		{ModelID: "deepseek-chat", Label: "DeepSeek V3 (短剧爽点扩写)", Capability: CapabilityText, ProviderID: "deepseek-chat", PluginID: "deepseek-chat", BasePoints: 2, Scene: "llm_prompt", Description: "短剧钩子、反转冲突与打戏提示词"},
		{ModelID: "claude-sonnet-4-20250514", Label: "Claude Sonnet 4 (长篇人物小传)", Capability: CapabilityText, ProviderID: "claude-api", PluginID: "anthropic-messages", BasePoints: 3, Scene: "llm_prompt", Description: "细腻对白与多线叙事"},
		{ModelID: "glm-4-plus", Label: "智谱 GLM-4-Plus (中文剧本助手)", Capability: CapabilityText, ProviderID: "zhipu-glm-chat", PluginID: "zhipu-glm-chat", BasePoints: 2, Scene: "llm_prompt", Description: "古风与都市短剧台词生成"},

		// Audio / TTS models
		{ModelID: "gpt-4o-mini-tts", Label: "OpenAI Audio Speech (情感配音)", Capability: CapabilityAudio, ProviderID: "openai-audio", PluginID: "openai-audio", BasePoints: 5, Scene: "tts_synth", Description: "多音色角色台词与旁白合成"},
		{ModelID: "doubao-tts-emotion", Label: "豆包流式情感配音 TTS", Capability: CapabilityAudio, ProviderID: "doubao-streaming-tts", PluginID: "doubao-streaming-tts", BasePoints: 5, Scene: "tts_synth", Description: "短剧高张力情绪对白合成"},
	}

	out := make([]SelectableModel, 0, len(catalog))
	for _, item := range catalog {
		if _, ok := r.FindProvider(item.ProviderID); ok {
			out = append(out, item)
		} else if _, ok := r.GetPlugin(item.PluginID); ok {
			out = append(out, item)
		} else {
			// Keep available even in minimal custom dirs while preferring loaded provider IDs
			out = append(out, item)
		}
	}
	return out
}
