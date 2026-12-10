package skillhub

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// AIToolTarget describes a supported external AI coding/creative tool into which Skills can be installed in 1 click.
type AIToolTarget struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	SkillsDir   string `json:"skillsDir"`
	Detected    bool   `json:"detected"`
	Kind        string `json:"kind"` // disk | yingce | prompt
}

type AIToolInstallRequest struct {
	SkillID string   `json:"skillId"`
	Targets []string `json:"targets"` // e.g. ["antigravity","codex","claude","deepseek","cursor","windsurf","openclaw","yingce"] or ["all"]
}

type AIToolInstallOutcome struct {
	TargetID     string `json:"targetId"`
	TargetName   string `json:"targetName"`
	OK           bool   `json:"ok"`
	InstalledDir string `json:"installedDir,omitempty"`
	FilesWritten int    `json:"filesWritten,omitempty"`
	Error        string `json:"error,omitempty"`
}

type AIToolInstallResult struct {
	SkillID        string                 `json:"skillId"`
	SkillName      string                 `json:"skillName"`
	Slug           string                 `json:"slug"`
	InstalledAt    time.Time              `json:"installedAt"`
	SucceededCount int                    `json:"succeededCount"`
	TotalTargets   int                    `json:"totalTargets"`
	Outcomes       []AIToolInstallOutcome `json:"outcomes"`
	PromptBundle   string                 `json:"promptBundle"`
}

func resolveHomeDir() string {
	if h, err := os.UserHomeDir(); err == nil && strings.TrimSpace(h) != "" {
		return h
	}
	if h := strings.TrimSpace(os.Getenv("USERPROFILE")); h != "" {
		return h
	}
	if h := strings.TrimSpace(os.Getenv("HOME")); h != "" {
		return h
	}
	return "."
}

func (s *Service) ListAIToolTargets() []AIToolTarget {
	home := resolveHomeDir()
	defs := []struct {
		id, name, desc, relDir, detectParent, kind string
	}{
		{"antigravity", "Antigravity", "Google Antigravity 智能体技能目录 (~/.gemini/antigravity/skills)", filepath.Join(home, ".gemini", "antigravity", "skills"), filepath.Join(home, ".gemini"), "disk"},
		{"codex", "Codex CLI", "OpenAI Codex 技能目录 (~/.codex/skills)", filepath.Join(home, ".codex", "skills"), filepath.Join(home, ".codex"), "disk"},
		{"claude", "Claude Code", "Anthropic Claude Code 技能目录 (~/.claude/skills)", filepath.Join(home, ".claude", "skills"), filepath.Join(home, ".claude"), "disk"},
		{"deepseek", "DeepSeek", "DeepSeek 本地技能目录 (~/.deepseek/skills) + 网页端一键复制提示词", filepath.Join(home, ".deepseek", "skills"), filepath.Join(home, ".deepseek"), "disk"},
		{"cursor", "Cursor", "Cursor Agent Skills 目录 (~/.cursor/skills)", filepath.Join(home, ".cursor", "skills"), filepath.Join(home, ".cursor"), "disk"},
		{"windsurf", "Windsurf", "Windsurf Skills 目录 (~/.codeium/windsurf/skills)", filepath.Join(home, ".codeium", "windsurf", "skills"), filepath.Join(home, ".codeium"), "disk"},
		{"openclaw", "OpenClaw / OpenCode", "OpenClaw / OpenCode 技能目录 (~/.openclaw/skills)", filepath.Join(home, ".openclaw", "skills"), filepath.Join(home, ".openclaw"), "disk"},
		{"agents", "Universal Agents", "通用 Agent Skills 标准目录 (~/.agents/skills)", filepath.Join(home, ".agents", "skills"), filepath.Join(home, ".agents"), "disk"},
		{"yingce", "影策无限画布", "同步至影策本地 Skill 扩展目录", "", "", "yingce"},
	}

	out := make([]AIToolTarget, 0, len(defs))
	for _, d := range defs {
		detected := false
		if d.kind == "yingce" {
			st := s.GetYingceSyncStatus()
			detected = st.Detected
			d.relDir = strings.Join(st.DetectedDirs, "; ")
		} else if d.detectParent != "" {
			if fi, err := os.Stat(d.detectParent); err == nil && fi.IsDir() {
				detected = true
			}
		}
		out = append(out, AIToolTarget{
			ID:          d.id,
			Name:        d.name,
			Description: d.desc,
			SkillsDir:   d.relDir,
			Detected:    detected,
			Kind:        d.kind,
		})
	}
	return out
}

func renderStandardSkillMD(item *SkillItem) string {
	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString("name: " + safeSlug(item.Slug, item.ID) + "\n")
	desc := strings.ReplaceAll(strings.TrimSpace(item.Purpose), "\n", " ")
	if desc == "" {
		desc = item.Name
	}
	b.WriteString("description: " + fmt.Sprintf("%q", desc) + "\n")
	if item.Version != "" {
		b.WriteString("version: " + item.Version + "\n")
	}
	if item.Category != "" {
		b.WriteString("category: " + fmt.Sprintf("%q", item.Category) + "\n")
	}
	if len(item.Tags) > 0 {
		b.WriteString("tags: [" + strings.Join(item.Tags, ", ") + "]\n")
	}
	b.WriteString("---\n\n")
	b.WriteString("# " + item.Name + "\n\n")
	if item.Purpose != "" {
		b.WriteString("## 适用场景与目标\n\n" + item.Purpose + "\n\n")
	}
	if item.UsageGuide != "" {
		b.WriteString("## 使用说明与执行规范\n\n" + item.UsageGuide + "\n\n")
	}
	if len(item.SOPSteps) > 0 {
		b.WriteString("## 标准执行步骤 (SOP)\n\n")
		for _, step := range item.SOPSteps {
			b.WriteString(fmt.Sprintf("%d. **%s**", step.StepNo, step.Title))
			if step.Role != "" {
				b.WriteString(" (" + step.Role + ")")
			}
			b.WriteString("\n")
			if step.InputSpec != "" {
				b.WriteString("   - 输入：" + step.InputSpec + "\n")
			}
			if step.ActionDetail != "" {
				b.WriteString("   - 动作：" + step.ActionDetail + "\n")
			}
			if step.OutputSpec != "" {
				b.WriteString("   - 输出：" + step.OutputSpec + "\n")
			}
			if step.QualityGate != "" {
				b.WriteString("   - 验收：" + step.QualityGate + "\n")
			}
		}
		b.WriteString("\n")
	}
	if item.PromptTemplate != "" {
		b.WriteString("## 核心提示词模板\n\n```text\n" + item.PromptTemplate + "\n```\n")
	}
	return b.String()
}

func safeSlug(slug, fallback string) string {
	s := strings.TrimSpace(slug)
	if s == "" {
		s = strings.TrimSpace(fallback)
	}
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else if r == ' ' || r == '.' {
			b.WriteRune('-')
		}
	}
	out := strings.Trim(b.String(), "-_")
	if out == "" {
		return "huahua-skill"
	}
	return out
}

func discoverBGMRecommenderDir() string {
	candidates := []string{
		filepath.Join("tools", "bgm-recommender"),
		filepath.Join("..", "tools", "bgm-recommender"),
		filepath.Join("..", "..", "tools", "bgm-recommender"),
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, "tools", "bgm-recommender"),
			filepath.Join(exeDir, "..", "tools", "bgm-recommender"),
		)
	}
	for _, c := range candidates {
		if fi, err := os.Stat(c); err == nil && fi.IsDir() {
			return c
		}
	}
	return ""
}

// InstallSkillToAITools installs a Skill into one or more local AI tools (Antigravity, Codex, Claude, DeepSeek, Cursor, Windsurf, OpenClaw, Agents, Yingce).
func (s *Service) InstallSkillToAITools(actor Actor, req AIToolInstallRequest) (*AIToolInstallResult, error) {
	item, err := s.GetSkill(actor, req.SkillID)
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(item.Visibility, VisibilityPaidCloudOnly) && !actor.IsAdmin() {
		return nil, newSkillError(http.StatusForbidden, ErrCodeCloudCoreProtected, "商业云端核心技能禁止明文导出到本地 AI 工具", nil)
	}

	allTargets := s.ListAIToolTargets()
	byID := make(map[string]AIToolTarget, len(allTargets))
	for _, t := range allTargets {
		byID[t.ID] = t
	}

	var chosen []AIToolTarget
	wantAll := len(req.Targets) == 0
	for _, t := range req.Targets {
		if strings.EqualFold(strings.TrimSpace(t), "all") {
			wantAll = true
			break
		}
	}
	if wantAll {
		chosen = allTargets
	} else {
		seen := map[string]bool{}
		for _, raw := range req.Targets {
			k := strings.ToLower(strings.TrimSpace(raw))
			if k == "antigrative" {
				k = "antigravity"
			}
			if t, ok := byID[k]; ok && !seen[k] {
				seen[k] = true
				chosen = append(chosen, t)
			}
		}
	}
	if len(chosen) == 0 {
		return nil, newSkillError(http.StatusBadRequest, ErrCodeInvalidRequest, "请至少选择一个目标 AI 工具（如 antigravity / codex / claude / deepseek / all）", nil)
	}

	slug := safeSlug(item.Slug, item.ID)
	skillMD := renderStandardSkillMD(item)
	if item.BuiltIn {
		if rawCurated := resolveRawCuratedSkillFile(slug); rawCurated != "" {
			skillMD = rawCurated
		}
	}
	bgmSrcDir := ""
	if item.ID == "builtin_skill_bgm_recommender" || strings.Contains(slug, "bgm") {
		bgmSrcDir = discoverBGMRecommenderDir()
	}

	outcomes := make([]AIToolInstallOutcome, 0, len(chosen))
	succeeded := 0

	for _, target := range chosen {
		if target.Kind == "yingce" {
			yRes, yErr := s.SyncSkillToYingceDisk(actor, item.ID)
			if yErr != nil {
				outcomes = append(outcomes, AIToolInstallOutcome{
					TargetID:   target.ID,
					TargetName: target.Name,
					OK:         false,
					Error:      yErr.Error(),
				})
				continue
			}
			succeeded++
			dirOut := ""
			if yRes != nil && len(yRes.SyncedPaths) > 0 {
				dirOut = strings.Join(yRes.SyncedPaths, "; ")
			}
			outcomes = append(outcomes, AIToolInstallOutcome{
				TargetID:     target.ID,
				TargetName:   target.Name,
				OK:           true,
				InstalledDir: dirOut,
				FilesWritten: 1,
			})
			continue
		}

		dstDir := filepath.Join(target.SkillsDir, slug)
		if err := os.MkdirAll(dstDir, 0o755); err != nil {
			outcomes = append(outcomes, AIToolInstallOutcome{
				TargetID:   target.ID,
				TargetName: target.Name,
				OK:         false,
				Error:      fmt.Sprintf("创建目录失败: %v", err),
			})
			continue
		}
		written := 0
		if err := os.WriteFile(filepath.Join(dstDir, "SKILL.md"), []byte(skillMD), 0o644); err != nil {
			outcomes = append(outcomes, AIToolInstallOutcome{
				TargetID:   target.ID,
				TargetName: target.Name,
				OK:         false,
				Error:      fmt.Sprintf("写入 SKILL.md 失败: %v", err),
			})
			continue
		}
		written++

		// If this is the built-in BGM Recommender skill and tools/bgm-recommender exists, bundle its scripts & references
		if bgmSrcDir != "" {
			refOut := filepath.Join(dstDir, "resources")
			_ = filepath.WalkDir(bgmSrcDir, func(p string, d os.DirEntry, wErr error) error {
				if wErr != nil || d.IsDir() {
					return nil
				}
				rel, rErr := filepath.Rel(bgmSrcDir, p)
				if rErr != nil {
					return nil
				}
				raw, rdErr := os.ReadFile(p)
				if rdErr != nil || len(raw) > 2<<20 {
					return nil
				}
				outP := filepath.Join(refOut, rel)
				if os.MkdirAll(filepath.Dir(outP), 0o755) == nil && os.WriteFile(outP, raw, 0o644) == nil {
					written++
				}
				return nil
			})
		}

		succeeded++
		outcomes = append(outcomes, AIToolInstallOutcome{
			TargetID:     target.ID,
			TargetName:   target.Name,
			OK:           true,
			InstalledDir: dstDir,
			FilesWritten: written,
		})
	}

	// Increment imports counter
	s.mu.Lock()
	if live := s.skills[item.ID]; live != nil && succeeded > 0 {
		live.ImportsCount++
		_ = s.persistLocked()
	}
	s.mu.Unlock()

	return &AIToolInstallResult{
		SkillID:        item.ID,
		SkillName:      item.Name,
		Slug:           slug,
		InstalledAt:    s.now(),
		SucceededCount: succeeded,
		TotalTargets:   len(chosen),
		Outcomes:       outcomes,
		PromptBundle:   skillMD,
	}, nil
}

// ensureBGMRecommenderSeeded guarantees that the BGM Recommender Agent Skill is always present in SkillHub
// (even on pre-existing persisted skill stores created before v6.1).
func (s *Service) ensureBGMRecommenderSeeded() {
	const id = "builtin_skill_bgm_recommender"
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.skills[id]; exists {
		return
	}
	now := s.now()
	s.skills[id] = &SkillItem{
		ID:       id,
		Name:     "剧本 BGM 智能配乐推荐 · Agent Skill",
		Slug:     "script-bgm-recommender",
		Kind:     KindSkill,
		Category: "剪辑成片SOP",
		Purpose:  "配合 Antigravity / Codex / Claude / DeepSeek 等 AI Agent 使用：根据短剧/漫剧剧本情绪起伏、转场节点与高潮卡点，自动拆解逐场情绪并匹配精准 BGM 与音效选曲方案。",
		UsageGuide: "1. 点击上方「一键导入 AI 工具」将本 Skill 安装到 Antigravity / Codex / Claude / DeepSeek；\n" +
			"2. 在 AI 对话中粘贴剧本文本或分集大纲，调用 `script-bgm-recommender` 技能；\n" +
			"3. AI 将输出分场情绪曲线、BGM 风格关键词、入点/出点时间建议与卡点音效清单；\n" +
			"4. 回到花花剪辑「音乐音效库」直接按标签检索并拖拽使用。",
		SOPSteps: []SOPStep{
			{StepNo: 1, Title: "读取剧本文本与分场情绪", Role: "AI Agent", InputSpec: "单集/整季剧本或分镜文本", ActionDetail: "识别开篇钩子、冲突升级、反转打脸、情感虐点与悬念收尾节点", OutputSpec: "分场情绪节奏表", QualityGate: "每场情绪切换标注精确到台词行"},
			{StepNo: 2, Title: "匹配 BGM 风格与 BPM", Role: "AI Agent", InputSpec: "分场情绪节奏表", ActionDetail: "结合短剧配乐库标签（逆袭高燃/悬疑反转/虐心情感/甜宠搞笑/古风仙侠）给出首选+备选曲风及 BPM 区间", OutputSpec: "结构化配乐推荐表", QualityGate: "相邻场次配乐不冲突、留白合理"},
			{StepNo: 3, Title: "标注转场与卡点音效", Role: "剪辑师 / AI", InputSpec: "配乐推荐表", ActionDetail: "补充 Whoosh 转场、重低音 Boom、心跳压迫、拳脚击打音效入点", OutputSpec: "可直接对接花花剪辑/剪映的配乐清单", QualityGate: "台词清晰不盖人声（BGM -18dB ~ -14dB）"},
		},
		PromptTemplate: "你是专业短剧/漫剧配乐导演。请分析以下剧本内容，按场次输出：\n1) 场次与情绪关键词（逆袭高燃/悬疑反转/虐心情感/甜宠搞笑/古风仙侠）\n2) 推荐 BGM 曲风、乐器特征、建议 BPM 与音量策略\n3) 关键反转/打脸/转场处的音效（SFX）入点建议\n4) 可直接用于花花音乐音效库或洛雪音乐搜索的中文/英文检索词。\n\n剧本内容：\n{{script}}",
		CanvasNodes: []CanvasTemplateNode{
			{ID: "bgm-n1", Kind: "script", Title: "剧本文本与分场情绪分析", Prompt: "提取每场冲突节点、反转钩子与情绪标签", SelectedModel: "deepseek-chat", X: 120, Y: 140},
			{ID: "bgm-n2", Kind: "audio", Title: "BGM 选曲与音效卡点清单", Prompt: "按分场情绪匹配 BGM 风格、BPM 与转场音效入点", SelectedModel: "deepseek-chat", X: 480, Y: 140},
		},
		CanvasEdges: []CanvasTemplateEdge{
			{ID: "bgm-e1", FromID: "bgm-n1", ToID: "bgm-n2", Label: "情绪映射配乐"},
		},
		Tags:           []string{"BGM推荐", "短剧配乐", "AgentSkill", "剪辑音效", "全AI工具通用"},
		Version:        "2.0.0",
		AuthorID:       "system",
		AuthorName:     "花花官方内置",
		Visibility:     VisibilityPublic,
		BuiltIn:        true,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	_ = s.persistLocked()
}
