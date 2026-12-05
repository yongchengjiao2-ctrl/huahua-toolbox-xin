package editing

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	ErrSandboxForbidden = errors.New("安全沙箱拦截：云端多租户模式下严禁访问用户专属沙箱以外的路径或跨租户资源")
	ErrSandboxBadPath   = errors.New("非法路径参数：包含危险路径穿越、根目录越界或不支持的字符")
	ErrProjectForbidden = errors.New("无权访问其他用户的剪辑工程或沙箱草稿")
	ErrProjectNotFound  = errors.New("指定的剪辑工程或记录不存在")
)

var safeUserIDPattern = regexp.MustCompile(`^[A-Za-z0-9_\-\.@]{1,80}$`)

// SandboxResolver enforces strict filesystem confinement in --mode server while allowing legitimate local paths in --mode local.
type SandboxResolver struct {
	mode          string // "local" | "server"
	workspacesDir string
}

func NewSandboxResolver(dataDir, mode string) (*SandboxResolver, error) {
	m := strings.ToLower(strings.TrimSpace(mode))
	if m != "server" {
		m = "local"
	}
	absData, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, err
	}
	wsRoot := filepath.Join(absData, "workspaces")
	if err := os.MkdirAll(wsRoot, 0o755); err != nil {
		return nil, err
	}
	return &SandboxResolver{
		mode:          m,
		workspacesDir: wsRoot,
	}, nil
}

func (s *SandboxResolver) IsServerMode() bool {
	return s.mode == "server"
}

// UserRoot returns and ensures `<dataDir>/workspaces/<userId>` on disk.
func (s *SandboxResolver) UserRoot(userID string) (string, error) {
	uid := strings.TrimSpace(userID)
	if uid == "" {
		if s.IsServerMode() {
			return "", ErrSandboxForbidden
		}
		uid = "local-admin"
	}
	if !safeUserIDPattern.MatchString(uid) || strings.Contains(uid, "..") {
		return "", ErrSandboxBadPath
	}
	root := filepath.Clean(filepath.Join(s.workspacesDir, uid))
	if !isStrictChildOfRoot(s.workspacesDir, root) {
		return "", ErrSandboxForbidden
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", err
	}
	return root, nil
}

// ResolvePath validates rawPath according to runtime mode:
// - In --mode server:
//   * Rejects empty userID, null bytes, UNC paths (\\server\share, //server/share),
//     Windows drive-letter paths (C:\..., D:...), POSIX absolute paths (/etc/passwd, \Windows),
//     URL-encoded or literal ".." traversal segments, and symlink escapes outside `<dataDir>/workspaces/<userId>`.
//   * Resolves relative sandbox paths strictly inside `<dataDir>/workspaces/<userId>`.
func (s *SandboxResolver) ResolvePath(userID, rawPath, defaultRelSubdir string) (string, error) {
	userRoot, err := s.UserRoot(userID)
	if err != nil {
		return "", err
	}

	p := strings.TrimSpace(rawPath)
	if err := validateRawChars(p); err != nil {
		return "", err
	}

	if p == "" {
		if defaultRelSubdir == "" {
			return userRoot, nil
		}
		target := filepath.Clean(filepath.Join(userRoot, filepath.FromSlash(defaultRelSubdir)))
		if !isWithinRoot(userRoot, target) {
			return "", ErrSandboxForbidden
		}
		if s.IsServerMode() {
			if err := verifySymlinkConfinement(userRoot, target); err != nil {
				return "", err
			}
		}
		return target, nil
	}

	if s.IsServerMode() {
		if err := rejectHostOrTraversalPath(p); err != nil {
			return "", err
		}
		normalized := strings.ReplaceAll(p, `\`, "/")
		target := filepath.Clean(filepath.Join(userRoot, filepath.FromSlash(normalized)))
		if !isWithinRoot(userRoot, target) {
			return "", ErrSandboxForbidden
		}
		if err := verifySymlinkConfinement(userRoot, target); err != nil {
			return "", err
		}
		return target, nil
	}

	// --mode local: allow legitimate local absolute paths OR relative workspace paths
	if filepath.IsAbs(p) || strings.HasPrefix(p, `\\`) {
		return filepath.Clean(p), nil
	}
	normalized := strings.ReplaceAll(p, `\`, "/")
	for _, seg := range strings.Split(normalized, "/") {
		if seg == ".." {
			return "", ErrSandboxBadPath
		}
	}
	target := filepath.Clean(filepath.Join(userRoot, filepath.FromSlash(normalized)))
	return target, nil
}

// ResolveStrictChildPath resolves rawPath like ResolvePath, and in --mode server ADDITIONALLY forbids
// resolving to userRoot itself ("." or "") so single-draft / output / recycle / staging operations
// can never operate on userRoot or place sibling files in `<dataDir>/workspaces/`!
func (s *SandboxResolver) ResolveStrictChildPath(userID, rawPath, defaultRelSubdir string) (string, error) {
	target, err := s.ResolvePath(userID, rawPath, defaultRelSubdir)
	if err != nil {
		return "", err
	}
	if s.IsServerMode() {
		userRoot, uErr := s.UserRoot(userID)
		if uErr != nil {
			return "", uErr
		}
		if !isStrictChildOfRoot(userRoot, target) {
			return "", fmt.Errorf("%w: 该操作目录必须是用户沙箱下的具体子目录，不能直接使用沙箱根目录 (.)", ErrSandboxBadPath)
		}
	}
	return target, nil
}

// ValidateOptionalPath validates rawPath if it is non-empty, ensuring unused optional request fields
// can never sneak unvalidated paths past API boundaries.
func (s *SandboxResolver) ValidateOptionalPath(userID, rawPath string, mustBeStrictChild bool) (string, error) {
	if strings.TrimSpace(rawPath) == "" {
		return "", nil
	}
	if mustBeStrictChild {
		return s.ResolveStrictChildPath(userID, rawPath, "")
	}
	return s.ResolvePath(userID, rawPath, "")
}

// CheckEmbeddedMaterialFile safely checks whether a material path embedded inside an untrusted
// draft_content.json exists WITHOUT acting as an arbitrary file-existence oracle in --mode server!
// Any path outside the caller's userRoot (including C:\..., /etc/..., \\UNC\..., .., or other tenants)
// is rejected purely in memory with ZERO os.Stat calls!
func (s *SandboxResolver) CheckEmbeddedMaterialFile(userID, rawEmbeddedPath string) (string, bool) {
	p := strings.TrimSpace(rawEmbeddedPath)
	if p == "" {
		return "", false
	}
	if validateRawChars(p) != nil {
		return "", false
	}
	userRoot, err := s.UserRoot(userID)
	if err != nil {
		return "", false
	}

	if !s.IsServerMode() {
		cand := filepath.Clean(p)
		if !filepath.IsAbs(p) && !strings.HasPrefix(p, `\\`) {
			cand = filepath.Clean(filepath.Join(userRoot, filepath.FromSlash(strings.ReplaceAll(p, `\`, "/"))))
		}
		if isRegularFile(cand) {
			return cand, true
		}
		return "", false
	}

	// --mode server: ZERO os.Stat oracle!
	// Reject UNC paths immediately in memory
	if strings.HasPrefix(p, `\\`) || strings.HasPrefix(p, "//") {
		return "", false
	}
	// Reject any ".." segment anywhere in raw path before touching filepath.Clean
	normSlash := strings.ReplaceAll(p, `\`, "/")
	for _, seg := range strings.Split(normSlash, "/") {
		if seg == ".." {
			return "", false
		}
	}

	var cand string
	if filepath.IsAbs(p) || (len(p) >= 2 && isAlphaASCII(p[0]) && p[1] == ':') || strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\`) {
		// Only permit if it points strictly inside THIS user's own userRoot (never another tenant or host OS!)
		cleaned := filepath.Clean(filepath.FromSlash(normSlash))
		if !isStrictChildOfRoot(userRoot, cleaned) {
			return "", false
		}
		cand = cleaned
	} else {
		cand = filepath.Clean(filepath.Join(userRoot, filepath.FromSlash(normSlash)))
		if !isStrictChildOfRoot(userRoot, cand) {
			return "", false
		}
	}

	if verifySymlinkConfinement(userRoot, cand) != nil {
		return "", false
	}
	if !isRegularFile(cand) {
		return "", false
	}
	return cand, true
}

// ResolveSafeRelocationCandidate safely joins a stripped relative suffix under absNewDir,
// blocking any "..", drive letter, rooted path, or UNC escape (Critical #1 fix).
func (s *SandboxResolver) ResolveSafeRelocationCandidate(userID, absNewDir, rawRelSuffix string) (string, bool) {
	rel := strings.TrimSpace(rawRelSuffix)
	rel = strings.TrimLeft(rel, `/\`)
	if rel == "" || validateRawChars(rel) != nil {
		return "", false
	}
	if rejectHostOrTraversalPath(rel) != nil {
		return "", false
	}
	norm := strings.ReplaceAll(rel, `\`, "/")
	for _, seg := range strings.Split(norm, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", false
		}
	}
	cand := filepath.Clean(filepath.Join(absNewDir, filepath.FromSlash(norm)))
	if !isStrictChildOfRoot(absNewDir, cand) {
		return "", false
	}
	if s.IsServerMode() {
		userRoot, err := s.UserRoot(userID)
		if err != nil || !isStrictChildOfRoot(userRoot, cand) {
			return "", false
		}
		if verifySymlinkConfinement(userRoot, cand) != nil {
			return "", false
		}
	}
	if !isRegularFile(cand) {
		return "", false
	}
	return cand, true
}

// DisplayPath formats an absolute path into a clean relative sandbox path in server mode (never leaking server host layout),
// or returns the clean OS path in local mode.
func (s *SandboxResolver) DisplayPath(userID, absPath string) string {
	if strings.TrimSpace(absPath) == "" {
		return ""
	}
	if !s.IsServerMode() {
		return filepath.Clean(absPath)
	}
	userRoot, err := s.UserRoot(userID)
	if err != nil {
		return filepath.Base(absPath)
	}
	// If already a clean relative sandbox path, normalize slashes
	if !filepath.IsAbs(absPath) && !strings.HasPrefix(absPath, `\\`) && !(len(absPath) >= 2 && isAlphaASCII(absPath[0]) && absPath[1] == ':') {
		cleanRel := filepath.ToSlash(filepath.Clean(filepath.FromSlash(strings.ReplaceAll(absPath, `\`, "/"))))
		if cleanRel != "." && cleanRel != ".." && !strings.HasPrefix(cleanRel, "../") {
			return cleanRel
		}
	}
	rel, err := filepath.Rel(userRoot, filepath.Clean(absPath))
	if err != nil || strings.HasPrefix(rel, "..") {
		return filepath.Base(absPath)
	}
	if rel == "." {
		return ""
	}
	return filepath.ToSlash(rel)
}

func validateRawChars(p string) error {
	if strings.ContainsRune(p, 0) || strings.ContainsAny(p, "\r\n") {
		return ErrSandboxBadPath
	}
	lower := strings.ToLower(p)
	if strings.Contains(lower, "%2e") || strings.Contains(lower, "%5c") || strings.Contains(lower, "%2f") || strings.Contains(lower, "%00") {
		return ErrSandboxBadPath
	}
	return nil
}

func rejectHostOrTraversalPath(p string) error {
	if strings.HasPrefix(p, `\\`) || strings.HasPrefix(p, "//") {
		return fmt.Errorf("%w: 禁止访问网络共享 UNC 路径", ErrSandboxForbidden)
	}
	if len(p) >= 2 && isAlphaASCII(p[0]) && p[1] == ':' {
		return fmt.Errorf("%w: 云端模式禁止传入宿主机绝对盘符路径", ErrSandboxForbidden)
	}
	if strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\`) || filepath.IsAbs(p) || strings.ContainsRune(p, ':') {
		return fmt.Errorf("%w: 云端模式禁止传入宿主机绝对根路径或驱动器冒号", ErrSandboxForbidden)
	}
	normalized := strings.ReplaceAll(p, `\`, "/")
	for _, seg := range strings.Split(normalized, "/") {
		if seg == ".." {
			return fmt.Errorf("%w: 检测到路径穿越攻击 (..)", ErrSandboxForbidden)
		}
	}
	return nil
}

func isAlphaASCII(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func isWithinRoot(root, candidate string) bool {
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(candidate))
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return true
}

func isStrictChildOfRoot(root, candidate string) bool {
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(candidate))
	if err != nil {
		return false
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return true
}

func verifySymlinkConfinement(userRoot, target string) error {
	evalRoot, err := filepath.EvalSymlinks(userRoot)
	if err != nil {
		evalRoot = filepath.Clean(userRoot)
	}
	cur := filepath.Clean(target)
	for {
		if _, statErr := os.Lstat(cur); statErr == nil {
			evalCur, evalErr := filepath.EvalSymlinks(cur)
			if evalErr != nil {
				return ErrSandboxForbidden
			}
			if !isWithinRoot(evalRoot, evalCur) {
				return fmt.Errorf("%w: 符号链接越界已被拦截", ErrSandboxForbidden)
			}
			return nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return nil
}
