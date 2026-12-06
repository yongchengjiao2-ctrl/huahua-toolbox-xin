package studio

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// ============================================================================
// Wave 2: Real Enterprise NAS Mount Whitelist & Dual-Active 221/220 Resolver
// ============================================================================

const (
	DualActivePrimaryIP    = "192.168.110.221"
	DualActiveAlternateIP  = "192.168.110.220"
	DualActivePrimaryUNC   = `\\192.168.110.221\`
	DualActiveAlternateUNC = `\\192.168.110.220\`
	DualActiveMarkerSuffix = `短剧项目\四组\工具发布\喵喵工具箱\update.ini`
)

type NASMountRoot struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Kind      string    `json:"kind"` // sandbox | local | smb
	RootPath  string    `json:"rootPath"`
	ReadOnly  bool      `json:"readOnly,omitempty"`
	BuiltIn   bool      `json:"builtIn,omitempty"`
	Available bool      `json:"available"`
	AddedBy   string    `json:"addedBy,omitempty"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type DualActiveNodeStatus struct {
	IP        string `json:"ip"`
	UNC       string `json:"unc"`
	Reachable bool   `json:"reachable"`
	LatencyMs int64  `json:"latencyMs"`
	Message   string `json:"message,omitempty"`
}

type DualActiveNASStatus struct {
	SelectedIP     string                 `json:"selectedIp"`
	SelectedUNC    string                 `json:"selectedUnc"`
	PreferredGroup string                 `json:"preferredGroup,omitempty"`
	CheckedAt      time.Time              `json:"checkedAt"`
	Nodes          []DualActiveNodeStatus `json:"nodes"`
}

var (
	dualActiveMu          sync.RWMutex
	dualActiveSelectedIP  = DualActivePrimaryIP
	dualActiveLastStatus  *DualActiveNASStatus
	dualActiveProbeFn     = defaultDualActiveProbe
)

func defaultDualActiveProbe(hostUNC string, timeout time.Duration) (bool, int64, string) {
	start := time.Now()
	done := make(chan bool, 1)
	go func() {
		// Check confirmation marker or top-level share folder
		marker := hostUNC + DualActiveMarkerSuffix
		if _, err := os.Stat(marker); err == nil {
			done <- true
			return
		}
		if fi, err := os.Stat(hostUNC + "短剧项目"); err == nil && fi.IsDir() {
			done <- true
			return
		}
		done <- false
	}()
	select {
	case ok := <-done:
		ms := time.Since(start).Milliseconds()
		if ok {
			return true, ms, "SMB 共享在线"
		}
		return false, ms, "未检测到共享目录或当前不在公司内网"
	case <-time.After(timeout):
		return false, timeout.Milliseconds(), "SMB 探测超时"
	}
}

func preferredDualActiveIPForGroup(groupName string) string {
	g := strings.TrimSpace(groupName)
	switch g {
	case "6", "6组", "六组", "7", "7组", "七组":
		return DualActiveAlternateIP
	default:
		return DualActivePrimaryIP
	}
}

func isDualActiveManagedUNC(path string) bool {
	low := strings.ToLower(strings.TrimSpace(path))
	return strings.HasPrefix(low, strings.ToLower(DualActivePrimaryUNC)) ||
		strings.HasPrefix(low, strings.ToLower(DualActiveAlternateUNC))
}

func rewriteDualActiveUNC(path, targetIP string) string {
	trimmed := strings.TrimSpace(path)
	low := strings.ToLower(trimmed)
	var suffix string
	switch {
	case strings.HasPrefix(low, strings.ToLower(DualActivePrimaryUNC)):
		suffix = trimmed[len(DualActivePrimaryUNC):]
	case strings.HasPrefix(low, strings.ToLower(DualActiveAlternateUNC)):
		suffix = trimmed[len(DualActiveAlternateUNC):]
	default:
		return trimmed
	}
	return `\\` + targetIP + `\` + suffix
}

// ProbeDualActiveNAS probes both 192.168.110.221 and 192.168.110.220 concurrently with bounded timeout
// and automatically selects the healthy active node (mirroring original SharedPathResolver.cs).
func (s *Service) ProbeDualActiveNAS(groupName string, timeout time.Duration) DualActiveNASStatus {
	if timeout <= 0 {
		timeout = 2500 * time.Millisecond
	}
	preferred := preferredDualActiveIPForGroup(groupName)
	ips := []string{DualActivePrimaryIP, DualActiveAlternateIP}
	if preferred == DualActiveAlternateIP {
		ips = []string{DualActiveAlternateIP, DualActivePrimaryIP}
	}

	results := make([]DualActiveNodeStatus, 2)
	var wg sync.WaitGroup
	for idx, ip := range ips {
		wg.Add(1)
		go func(i int, addr string) {
			defer wg.Done()
			unc := `\\` + addr + `\`
			ok, ms, msg := dualActiveProbeFn(unc, timeout)
			results[i] = DualActiveNodeStatus{
				IP:        addr,
				UNC:       unc,
				Reachable: ok,
				LatencyMs: ms,
				Message:   msg,
			}
		}(idx, ip)
	}
	wg.Wait()

	selected := preferred
	if results[0].Reachable {
		selected = results[0].IP
	} else if results[1].Reachable {
		selected = results[1].IP
	}

	st := DualActiveNASStatus{
		SelectedIP:     selected,
		SelectedUNC:    `\\` + selected + `\`,
		PreferredGroup: strings.TrimSpace(groupName),
		CheckedAt:      time.Now(),
		Nodes:          results,
	}
	dualActiveMu.Lock()
	dualActiveSelectedIP = selected
	cp := st
	dualActiveLastStatus = &cp
	dualActiveMu.Unlock()
	return st
}

// GetDualActiveNASStatus returns cached dual-active status or initializes default without blocking.
func (s *Service) GetDualActiveNASStatus() DualActiveNASStatus {
	dualActiveMu.RLock()
	if dualActiveLastStatus != nil {
		cp := *dualActiveLastStatus
		dualActiveMu.RUnlock()
		return cp
	}
	sel := dualActiveSelectedIP
	dualActiveMu.RUnlock()
	return DualActiveNASStatus{
		SelectedIP:  sel,
		SelectedUNC: `\\` + sel + `\`,
		Nodes: []DualActiveNodeStatus{
			{IP: DualActivePrimaryIP, UNC: DualActivePrimaryUNC, Reachable: false, Message: "尚未探测，点击「探测双活节点」检测"},
			{IP: DualActiveAlternateIP, UNC: DualActiveAlternateUNC, Reachable: false, Message: "尚未探测，点击「探测双活节点」检测"},
		},
	}
}

// ResolveDualActivePath hot-swaps 221 <-> 220 SMB share entrances when primary is unreachable.
func (s *Service) ResolveDualActivePath(rawPath string) string {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" {
		return ""
	}
	if !isDualActiveManagedUNC(trimmed) {
		return filepath.Clean(trimmed)
	}
	dualActiveMu.RLock()
	primary := dualActiveSelectedIP
	dualActiveMu.RUnlock()
	if primary != DualActivePrimaryIP && primary != DualActiveAlternateIP {
		primary = DualActivePrimaryIP
	}
	alt := DualActiveAlternateIP
	if primary == DualActiveAlternateIP {
		alt = DualActivePrimaryIP
	}

	for _, ip := range []string{primary, alt} {
		cand := rewriteDualActiveUNC(trimmed, ip)
		done := make(chan bool, 1)
		go func(p string) {
			_, err := os.Stat(p)
			done <- (err == nil)
		}(cand)
		select {
		case ok := <-done:
			if ok {
				dualActiveMu.Lock()
				dualActiveSelectedIP = ip
				dualActiveMu.Unlock()
				return cand
			}
		case <-time.After(1500 * time.Millisecond):
		}
	}
	return rewriteDualActiveUNC(trimmed, primary)
}

func (s *Service) defaultSandboxMount() NASMountRoot {
	return NASMountRoot{
		ID:        "default",
		Name:      "团队共享沙盒目录",
		Kind:      "sandbox",
		RootPath:  filepath.Clean(s.nasRootDir),
		BuiltIn:   true,
		Available: true,
		UpdatedAt: time.Now(),
	}
}

func isMountRootAvailable(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

// ListNASMounts returns the built-in sandbox root plus all whitelisted local/SMB NAS mounts.
func (s *Service) ListNASMounts() []NASMountRoot {
	s.mu.RLock()
	saved := make([]*NASMountRoot, len(s.data.NASMounts))
	copy(saved, s.data.NASMounts)
	s.mu.RUnlock()

	out := make([]NASMountRoot, 0, len(saved)+1)
	out = append(out, s.defaultSandboxMount())
	for _, m := range saved {
		if m == nil {
			continue
		}
		cp := *m
		resolved := cp.RootPath
		if cp.Kind == "smb" || isDualActiveManagedUNC(cp.RootPath) {
			resolved = s.ResolveDualActivePath(cp.RootPath)
		}
		cp.Available = isMountRootAvailable(resolved)
		out = append(out, cp)
	}
	return out
}

// AddNASMount adds a real local folder or SMB share (\\server\share) into the NAS mount whitelist.
func (s *Service) AddNASMount(actor Actor, name, rawRootPath string, readOnly bool) (*NASMountRoot, error) {
	if s.mode == "server" && !actor.IsAdmin {
		return nil, fmt.Errorf("%w: 云端模式仅管理员可添加真实 NAS 挂载根白名单", ErrStudioForbidden)
	}
	trimmedPath := strings.TrimSpace(rawRootPath)
	if trimmedPath == "" || strings.ContainsRune(trimmedPath, 0) {
		return nil, fmt.Errorf("%w: 挂载目录路径不能为空", ErrStudioBadInput)
	}
	isSMB := strings.HasPrefix(trimmedPath, `\\`) || strings.HasPrefix(trimmedPath, `//`)
	if isSMB {
		trimmedPath = `\\` + strings.TrimLeft(strings.ReplaceAll(trimmedPath, "/", `\`), `\`)
	} else {
		if !filepath.IsAbs(trimmedPath) {
			return nil, fmt.Errorf("%w: 挂载根必须是本地绝对路径或 SMB 共享路径 (\\\\server\\share)", ErrStudioBadInput)
		}
		trimmedPath = filepath.Clean(trimmedPath)
	}
	if strings.Contains(trimmedPath, "..") {
		return nil, ErrNASTraversal
	}

	resolvedCheck := trimmedPath
	if isSMB {
		resolvedCheck = s.ResolveDualActivePath(trimmedPath)
	}
	if !isSMB {
		fi, err := os.Stat(resolvedCheck)
		if err != nil || !fi.IsDir() {
			return nil, fmt.Errorf("%w: 指定的本地挂载目录不存在: %s", ErrStudioNotFound, trimmedPath)
		}
	}

	kind := "local"
	if isSMB {
		kind = "smb"
	}
	displayName := strings.TrimSpace(name)
	if displayName == "" {
		base := filepath.Base(strings.TrimRight(trimmedPath, `\/`))
		if base == "" || base == `\` || base == "." {
			displayName = trimmedPath
		} else {
			displayName = base
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.data.NASMounts {
		if existing != nil && strings.EqualFold(filepath.Clean(existing.RootPath), filepath.Clean(trimmedPath)) {
			existing.Name = displayName
			existing.ReadOnly = readOnly
			existing.UpdatedAt = time.Now()
			_ = s.saveLocked()
			cp := *existing
			cp.Available = isMountRootAvailable(resolvedCheck)
			return &cp, nil
		}
	}

	mount := &NASMountRoot{
		ID:        "mnt_" + randHex(6),
		Name:      displayName,
		Kind:      kind,
		RootPath:  trimmedPath,
		ReadOnly:  readOnly,
		Available: isMountRootAvailable(resolvedCheck),
		AddedBy:   defaultStr(actor.DisplayName, actor.UserID),
		UpdatedAt: time.Now(),
	}
	s.data.NASMounts = append(s.data.NASMounts, mount)
	_ = s.saveLocked()
	cp := *mount
	return &cp, nil
}

func (s *Service) RemoveNASMount(actor Actor, mountID string) error {
	if s.mode == "server" && !actor.IsAdmin {
		return ErrStudioForbidden
	}
	id := strings.TrimSpace(mountID)
	if id == "" || id == "default" {
		return fmt.Errorf("%w: 内置默认共享根目录不可移除", ErrStudioBadInput)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i, m := range s.data.NASMounts {
		if m != nil && m.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return ErrStudioNotFound
	}
	s.data.NASMounts = append(s.data.NASMounts[:idx], s.data.NASMounts[idx+1:]...)
	return s.saveLocked()
}

func (s *Service) findMountRootLocked(mountID string) (NASMountRoot, error) {
	id := strings.TrimSpace(mountID)
	if id == "" || id == "default" {
		return s.defaultSandboxMount(), nil
	}
	for _, m := range s.data.NASMounts {
		if m != nil && m.ID == id {
			return *m, nil
		}
	}
	return NASMountRoot{}, fmt.Errorf("%w: 挂载根 %q 不在白名单中", ErrStudioNotFound, id)
}

// ResolveSafeNASPathInMount strictly confines relative navigation inside the specified whitelisted mount root.
// Any '..', encoded traversal, drive prefix, UNC prefix, leading slash, null byte, or symlink escape returns ErrNASTraversal!
func (s *Service) ResolveSafeNASPathInMount(mountID, rawRel string, allowRootSlash bool) (absPath, cleanRel string, mount NASMountRoot, err error) {
	s.mu.RLock()
	mount, err = s.findMountRootLocked(mountID)
	s.mu.RUnlock()
	if err != nil {
		return "", "", NASMountRoot{}, err
	}

	rootBase := mount.RootPath
	if mount.Kind == "smb" || isDualActiveManagedUNC(rootBase) {
		rootBase = s.ResolveDualActivePath(rootBase)
	}
	rootClean := filepath.Clean(rootBase)

	trimmed := strings.TrimSpace(rawRel)
	lower := strings.ToLower(trimmed)
	if strings.Contains(lower, "%2e") ||
		strings.Contains(lower, "%2f") ||
		strings.Contains(lower, "%5c") ||
		strings.Contains(trimmed, ":") ||
		strings.ContainsRune(trimmed, 0) {
		return "", "", mount, ErrNASTraversal
	}
	if trimmed == "" || trimmed == "." {
		return rootClean, "", mount, nil
	}
	if trimmed == "/" && allowRootSlash {
		return rootClean, "", mount, nil
	}
	if strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, `\`) {
		return "", "", mount, ErrNASTraversal
	}
	normSlash := strings.ReplaceAll(trimmed, `\`, "/")
	for _, seg := range strings.Split(normSlash, "/") {
		if seg == ".." {
			return "", "", mount, ErrNASTraversal
		}
	}
	normSlash = strings.Trim(normSlash, "/")
	if normSlash == "" || normSlash == "." {
		return rootClean, "", mount, nil
	}

	target := filepath.Clean(filepath.Join(rootClean, filepath.FromSlash(normSlash)))
	relCheck, relErr := filepath.Rel(rootClean, target)
	if relErr != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(os.PathSeparator)) || filepath.IsAbs(relCheck) {
		return "", "", mount, ErrNASTraversal
	}
	prefix := rootClean
	if !strings.HasSuffix(prefix, string(os.PathSeparator)) {
		prefix += string(os.PathSeparator)
	}
	if !strings.HasPrefix(strings.ToLower(target), strings.ToLower(prefix)) {
		return "", "", mount, ErrNASTraversal
	}

	// Symlink escape guard for local mounts
	if mount.Kind != "smb" {
		if evalRoot, rErr := filepath.EvalSymlinks(rootClean); rErr == nil {
			checkPath := target
			for {
				if evalTarget, tErr := filepath.EvalSymlinks(checkPath); tErr == nil {
					evalPrefix := evalRoot
					if !strings.HasSuffix(evalPrefix, string(os.PathSeparator)) {
						evalPrefix += string(os.PathSeparator)
					}
					if !strings.EqualFold(evalTarget, evalRoot) && !strings.HasPrefix(strings.ToLower(evalTarget), strings.ToLower(evalPrefix)) {
						return "", "", mount, ErrNASTraversal
					}
					break
				}
				parent := filepath.Dir(checkPath)
				if parent == checkPath {
					break
				}
				checkPath = parent
			}
		}
	}
	return target, filepath.ToSlash(relCheck), mount, nil
}

func (s *Service) ListNASFilesInMount(mountID, relDir string) ([]NASFileItem, string, NASMountRoot, NASRemoteConfig, error) {
	absDir, cleanRel, mount, err := s.ResolveSafeNASPathInMount(mountID, relDir, true)
	if err != nil {
		return nil, "", NASMountRoot{}, NASRemoteConfig{}, err
	}
	info, statErr := os.Stat(absDir)
	if statErr != nil || !info.IsDir() {
		return nil, "", mount, NASRemoteConfig{}, fmt.Errorf("%w: 目录不可访问 (%s)", ErrStudioNotFound, absDir)
	}
	entries, err := os.ReadDir(absDir)
	if err != nil {
		return nil, "", mount, NASRemoteConfig{}, err
	}

	items := make([]NASFileItem, 0, len(entries))
	for _, ent := range entries {
		if strings.HasPrefix(ent.Name(), ".") {
			continue
		}
		fi, fErr := ent.Info()
		if fErr != nil {
			continue
		}
		itemRel := ent.Name()
		if cleanRel != "" {
			itemRel = cleanRel + "/" + ent.Name()
		}
		dlURL := ""
		if !ent.IsDir() {
			dlURL = "/api/v1/studio/nas/v2/download?mountId=" + url.QueryEscape(mount.ID) + "&path=" + url.QueryEscape(itemRel)
		}
		items = append(items, NASFileItem{
			Name:        ent.Name(),
			RelPath:     itemRel,
			IsDir:       ent.IsDir(),
			SizeBytes:   fi.Size(),
			DownloadURL: dlURL,
			UpdatedAt:   fi.ModTime(),
		})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].IsDir != items[j].IsDir {
			return items[i].IsDir
		}
		return naturalSortKey(items[i].Name) < naturalSortKey(items[j].Name)
	})

	s.mu.RLock()
	cfg := NASRemoteConfig{
		PortalURL:     "https://quickconnect.cn/zzdy-nas",
		SMBMountHint:  DualActivePrimaryUNC + `短剧项目\剧集素材共享`,
		LocalSyncHint: `D:\花花NAS素材`,
	}
	if s.data.NASConfig != nil {
		cfg = *s.data.NASConfig
	}
	s.mu.RUnlock()
	mount.Available = true
	return items, cleanRel, mount, cfg, nil
}

func (s *Service) MakeNASDirInMount(actor Actor, mountID, relDir string) (string, error) {
	if s.mode == "server" && strings.TrimSpace(actor.UserID) == "" {
		return "", ErrStudioForbidden
	}
	if strings.TrimSpace(relDir) == "" {
		return "", fmt.Errorf("%w: 新建目录名称不能为空", ErrStudioBadInput)
	}
	absDir, cleanRel, mount, err := s.ResolveSafeNASPathInMount(mountID, relDir, false)
	if err != nil {
		return "", err
	}
	if mount.ReadOnly {
		return "", fmt.Errorf("%w: 该挂载目录为只读模式", ErrStudioForbidden)
	}
	if err := os.MkdirAll(absDir, 0o755); err != nil {
		return "", err
	}
	return cleanRel, nil
}

// UploadNASFileInMount streams uploaded bytes directly to disk using io.CopyBuffer (256KB) to avoid OOM.
func (s *Service) UploadNASFileInMount(actor Actor, mountID, relDir, rawFileName string, r io.Reader) (*NASFileItem, error) {
	if s.mode == "server" && strings.TrimSpace(actor.UserID) == "" {
		return nil, ErrStudioForbidden
	}
	absDir, cleanDirRel, mount, err := s.ResolveSafeNASPathInMount(mountID, relDir, true)
	if err != nil {
		return nil, err
	}
	if mount.ReadOnly {
		return nil, fmt.Errorf("%w: 该挂载目录为只读模式", ErrStudioForbidden)
	}
	safeName, err := sanitizeNASFileName(rawFileName)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(absDir, 0o755); err != nil {
		return nil, err
	}
	targetRel := safeName
	if cleanDirRel != "" {
		targetRel = cleanDirRel + "/" + safeName
	}
	absFile, finalRel, _, err := s.ResolveSafeNASPathInMount(mount.ID, targetRel, false)
	if err != nil {
		return nil, err
	}

	tmp := absFile + "." + randHex(4) + ".tmp"
	outFile, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, err
	}
	copyBuf := make([]byte, 256*1024)
	written, copyErr := io.CopyBuffer(outFile, io.LimitReader(r, MaxNASUploadBytes+1), copyBuf)
	closeErr := outFile.Close()
	if copyErr != nil {
		_ = os.Remove(tmp)
		return nil, copyErr
	}
	if closeErr != nil {
		_ = os.Remove(tmp)
		return nil, closeErr
	}
	if written > MaxNASUploadBytes {
		_ = os.Remove(tmp)
		return nil, fmt.Errorf("%w: 上传共享文件超过 128MB 上限", ErrMediaTooLarge)
	}
	if err := os.Rename(tmp, absFile); err != nil {
		_ = os.Remove(tmp)
		return nil, err
	}
	fi, _ := os.Stat(absFile)
	modAt := time.Now()
	if fi != nil {
		modAt = fi.ModTime()
	}
	return &NASFileItem{
		Name:        safeName,
		RelPath:     finalRel,
		IsDir:       false,
		SizeBytes:   written,
		DownloadURL: "/api/v1/studio/nas/v2/download?mountId=" + url.QueryEscape(mount.ID) + "&path=" + url.QueryEscape(finalRel),
		UpdatedAt:   modAt,
	}, nil
}

func (s *Service) ServeNASDownloadInMount(w http.ResponseWriter, r *http.Request, actor Actor, mountID, rawPath string) error {
	if s.mode == "server" && strings.TrimSpace(actor.UserID) == "" {
		return ErrStudioForbidden
	}
	if strings.TrimSpace(rawPath) == "" {
		return ErrStudioBadInput
	}
	absFile, _, _, err := s.ResolveSafeNASPathInMount(mountID, rawPath, false)
	if err != nil {
		return err
	}
	fi, err := os.Stat(absFile)
	if err != nil || fi.IsDir() {
		return ErrStudioNotFound
	}
	f, err := os.Open(absFile)
	if err != nil {
		return ErrStudioNotFound
	}
	defer f.Close()

	baseName := filepath.Base(absFile)
	safeASCII := strings.NewReplacer(`"`, "", "\r", "", "\n", "", `\`, "_", "/", "_").Replace(baseName)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, safeASCII, url.PathEscape(baseName)))
	http.ServeContent(w, r, baseName, fi.ModTime(), f)
	return nil
}
