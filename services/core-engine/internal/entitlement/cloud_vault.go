package entitlement

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type persistedVaultStore struct {
	SchemaVersion int                             `json:"schemaVersion"`
	UpdatedAt     time.Time                       `json:"updatedAt"`
	Assets        map[string]*PersistedVaultAsset `json:"assets"`
}

// CloudVault stores all cloud-only core commercial assets encrypted at rest with AES-256-GCM.
// Plaintext templates, lexicons, SOPs, and scoring weights are NEVER written to disk and NEVER
// returned over any API; they are decrypted strictly inside transient server memory to render
// single-use outputs for authorized clients.
type CloudVault struct {
	mu          sync.RWMutex
	storageFile string
	vaultKey    []byte
	now         func() time.Time
	assets      map[string]*PersistedVaultAsset
}

var (
	privateBlockRe     = regexp.MustCompile(`(?s)\[\[PRIVATE:.*?\]\]|<!--\s*SECRET:.*?-->`)
	lexiconTokenRe     = regexp.MustCompile(`\{\{#lexicon:([a-zA-Z0-9_\-]+)\}\}`)
	paramPlaceholderRe = regexp.MustCompile(`\{\{([a-zA-Z0-9_.\-]+)\}\}`)
)

func newCloudVault(storageFile string, vaultKey []byte, nowFn func() time.Time) (*CloudVault, error) {
	if len(vaultKey) != 32 {
		return nil, errors.New("cloud vault AES-256 key must be 32 bytes")
	}
	v := &CloudVault{
		storageFile: storageFile,
		vaultKey:    vaultKey,
		now:         nowFn,
		assets:      make(map[string]*PersistedVaultAsset),
	}
	if err := v.loadLocked(); err != nil {
		if !os.IsNotExist(err) {
			return nil, err
		}
	}
	if err := v.ensureBuiltinAssetsLocked(); err != nil {
		return nil, err
	}
	return v, nil
}

func (v *CloudVault) ensureBuiltinAssetsLocked() error {
	now := v.now().UTC()
	builtins := []UpsertVaultAssetInput{
		{
			ID:             "combat-seedance-v2-core",
			FeatureID:      "combat-prompt",
			Name:           "Seedance 2.0 打戏精品词库与徒手技法引擎",
			Category:       VaultCategoryCombatLexicon,
			Description:    "云端加密保管的高张力动作编舞词库、徒手搏击物理力学规则与 <=15s 连续锚点切镜引擎",
			RequiredParams: []string{"hero", "scene", "style"},
			OutputFormat:   "markdown",
			SystemDirective: "HUAHUA_PROPRIETARY_COMBAT_DIRECTIVE_V6: enforce micro-anticipation 0.3s pre-strike tension, 3-beat impact recoil curve, camera whip-pan damping 0.84, zero local export.",
			SecretWeights: map[string]float64{
				"kinetic_impact":  0.38,
				"camera_momentum": 0.34,
				"vfx_coherence":   0.28,
			},
			LexiconEntries: map[string]string{
				"wuxia_sword":  "贴身低机位推轨跟拍，剑锋横撩带起雨丝弧线，格挡火花四溅后接 0.4 秒慢镜定格与破空反刺",
				"modern_mma":   "肩扛手持近距环绕镜头，侧步闪避接肘击破防、低扫卸力与重拳穿透打击感，尘雾随重心下沉炸开",
				"super_chase":  "高速无人机低空掠地穿行，楼宇霓虹拉丝拖影，翻滚跃障与能量冲击波震碎玻璃幕墙",
				"gun_tactical": "战术越肩跟拍切换掩体视角，点射枪口焰照亮暗廊烟尘，快速换弹滑步压制推进",
				"default":      "多机位动态跟拍，起手蓄力—高速交锋—受击反作用力三拍闭环，确保 <=15 秒内情绪与物理轨迹连贯",
			},
			RenderTemplate: "### Seedance 2.0 云端单次打戏分镜方案\n" +
				"[[PRIVATE:CORE_WEIGHT_SCHEMA_DO_NOT_EXPOSED]]" +
				"- 主角设定：{{hero}}\n" +
				"- 战斗场景：{{scene}}\n" +
				"- 动作风格：{{style}}\n" +
				"- 分镜编舞执行指引：{{#lexicon:style}}\n" +
				"- 连续锚点建议：0-5s 压迫对峙蓄力 → 5-11s 核心交锋与受击反馈 → 11-15s 尾帧姿态锚定衔接下一段。\n" +
				"- 动作张力评分：{{computed.score}} / 100（评级 {{computed.grade}}）",
		},
		{
			ID:             "overseas-bi-scoring-weights",
			FeatureID:      "overseas-drama-ranking",
			Name:           "海外剧榜单四维商业选品权重引擎",
			Category:       VaultCategoryRankingWeights,
			Description:    "云端加密保管的海外短剧平台流量增速、集数留存衰减、题材变现 CPM 与 ROI 综合评分模型",
			RequiredParams: []string{"platform", "theme", "episodes"},
			OutputFormat:   "markdown",
			SystemDirective: "HUAHUA_PROPRIETARY_OVERSEAS_ROI_MODEL_V6: weighted retention alpha=0.41, paywall cliff ep8-12 multiplier=1.27, confidential studio BI calibration.",
			SecretWeights: map[string]float64{
				"platform_velocity": 0.32,
				"theme_cpm":         0.35,
				"episode_retention": 0.21,
				"localization_fit":  0.12,
			},
			LexiconEntries: map[string]string{
				"werewolf":   "欧美强付费狼人/超自然题材：建议前 5 集密集制造身份反转，第 8 集设立核心付费卡点",
				"billionaire": "霸总闪婚反转题材：强调高密度情绪爽点与豪门羞辱反击，单集控制在 75~95 秒",
				"revenge":    "复仇逆袭题材：前 30 秒必出强冲突钩子，高频铺设小爽点维系高完播率",
				"default":    "海外短剧通用爆款模型：建议强化前 3 集钩子节奏，搭配本地化双语字幕与高对比度封面",
			},
			RenderTemplate: "### 海外剧四维商业选品评估（云端实时计算）\n" +
				"- 目标平台：{{platform}}\n" +
				"- 核心题材：{{theme}}（规划集数：{{episodes}} 集）\n" +
				"- 综合商业潜力分：{{computed.score}} / 100（推荐等级：{{computed.grade}}）\n" +
				"- 选品与付费卡点建议：{{#lexicon:theme}}",
		},
		{
			ID:             "huahua-edit-pacing-rules",
			FeatureID:      "huahua-edit",
			Name:           "花花剪辑分轨高光节奏规则引擎",
			Category:       VaultCategoryEditingRules,
			Description:    "云端加密保管的短剧黄金 3 秒钩子剪辑、停顿压缩阈值与双语字幕音画对齐规则",
			RequiredParams: []string{"dramaGenre", "targetDurationSec"},
			OutputFormat:   "markdown",
			SystemDirective: "HUAHUA_PROPRIETARY_EDIT_PACING_V6: silence_trim_ms=160, j_cut_lead_frames=6, climax_bpm_lock=true, internal studio rulebook.",
			SecretWeights: map[string]float64{
				"hook_density":    0.45,
				"dialogue_cadence": 0.35,
				"bgm_transition":  0.20,
			},
			LexiconEntries: map[string]string{
				"suspense": "悬疑反转节奏：前 2.5 秒前置高能画面闪回，对白气口压缩至 160ms 以内，尾帧停在台词悬念处",
				"romance":  "甜宠情感节奏：保留眼神特写 0.6s 呼吸感，关键台词提前 6 帧切 J-Cut 烘托情绪",
				"default":  "标准爆款短剧节奏：首 3 秒强冲突入画，平均 2.2 秒切换景别，高潮段落收紧音效与字幕卡点",
			},
			RenderTemplate: "### 花花剪辑云端节奏编排方案\n" +
				"- 剧集类型：{{dramaGenre}}（目标时长：{{targetDurationSec}} 秒）\n" +
				"- 分轨与卡点策略：{{#lexicon:dramaGenre}}\n" +
				"- 节奏紧凑度评估：{{computed.score}} / 100（{{computed.grade}}）",
		},
		{
			ID:             "production-2k-commercial-sop",
			FeatureID:      "production-workflow",
			Name:           "2K 成片商业交付与封装 SOP 引擎",
			Category:       VaultCategoryProductionSOP,
			Description:    "云端加密保管的 2K 横竖屏分集、预告推剧与交付质检商业 SOP 流水线",
			RequiredParams: []string{"seriesName", "episodeCount", "aspectRatio"},
			OutputFormat:   "markdown",
			SystemDirective: "HUAHUA_PROPRIETARY_2K_SOP_V6: studio bitrate ladder 2560x1440@18Mbps / 1440x2560@16Mbps, LUFS -14 integrated loudness, confidential delivery spec.",
			SecretWeights: map[string]float64{
				"visual_clarity": 0.40,
				"audio_loudness": 0.30,
				"batch_throughput": 0.30,
			},
			LexiconEntries: map[string]string{
				"9:16":    "竖屏 2K 商业交付规范：1440×2560 封装、字幕安全区避开底部 18% 交互遮挡、首帧高对比标题封面注入",
				"16:9":    "横屏 2K 商业交付规范：2560×1440 母版导出、双语字幕居中安全基线、片尾 3 秒追剧引导卡",
				"default": "全平台 2K 商业成片流水线：统一响度标准化 + 黑边巡检 + 集数命名核验 + 断点续作校验",
			},
			RenderTemplate: "### 剧集 2K 商业成片执行清单\n" +
				"- 剧目名称：{{seriesName}}（共 {{episodeCount}} 集 · 画幅 {{aspectRatio}}）\n" +
				"- 画幅封装与质检标准：{{#lexicon:aspectRatio}}\n" +
				"- 流水线质量评分：{{computed.score}} / 100（{{computed.grade}}）",
		},
		{
			ID:             "skill-pro-manga-pipeline",
			FeatureID:      "skill-hub-import-pro",
			Name:           "商业 Skill 云端蓝图：AI 漫剧全流程画布编排",
			Category:       VaultCategoryCommercialSkill,
			Description:    "官方付费商业 Skill：按需在云端安全生成单次漫剧角色一致性与画布节点编排计划，绝不下发原始蓝图模板",
			RequiredParams: []string{"projectTitle", "artStyle"},
			OutputFormat:   "markdown",
			SystemDirective: "HUAHUA_PROPRIETARY_SKILL_BLUEPRINT_V6: multi-pass IP-Adapter weight=0.72, character seed lock + lighting token matrix, never serialize raw blueprint.",
			SecretWeights: map[string]float64{
				"consistency_lock": 0.50,
				"scene_continuity": 0.30,
				"render_efficiency": 0.20,
			},
			LexiconEntries: map[string]string{
				"anime_cinematic": "电影级日系厚涂漫剧管线：角色三视图锁定 → 分镜草图引导 → 统一赛璐珞体积光精修",
				"guofeng_3d":      "国风 3D 玄幻漫剧管线：服饰纹样锚点锁帧 → 景深粒子雾效统一 → 15 秒连续动态运镜",
				"default":         "商业漫剧标准编排管线：角色资产卡绑定 → 场景光影基线对齐 → 分镜批量并行生图与成片串联",
			},
			RenderTemplate: "### 商业 Skill 单次画布执行方案（云端受控渲染）\n" +
				"- 项目名称：{{projectTitle}}｜美术风格：{{artStyle}}\n" +
				"- 推荐节点编排路径：{{#lexicon:artStyle}}\n" +
				"- 一致性预期评分：{{computed.score}} / 100（{{computed.grade}}）",
		},
		{
			ID:             "bgm-emotion-scoring-engine",
			FeatureID:      "bgm-recommender",
			Name:           "商业短剧 BGM 情绪曲线与 BPM 匹配引擎",
			Category:       VaultCategoryPromptTemplate,
			Description:    "云端加密保管的情绪张力阶梯、BPM 跃迁规则与人声避让混音参数库",
			RequiredParams: []string{"sceneMood", "tempoTarget"},
			OutputFormat:   "markdown",
			SystemDirective: "HUAHUA_PROPRIETARY_BGM_RULES_V6: ducking -9dB @ 1.8kHz vocal pocket, pre-drop riser 1.5s, studio proprietary audio recipe.",
			SecretWeights: map[string]float64{
				"mood_match":    0.45,
				"bpm_precision": 0.35,
				"mix_headroom":  0.20,
			},
			LexiconEntries: map[string]string{
				"epic":     "史诗压迫感配乐：低音铜管铺底 + 128-142 BPM 战鼓推进，高潮前 1.5 秒插入短促静音反差拉爆张力",
				"tense":    "悬疑紧张配乐：脉冲合成器心跳低频 + 95-110 BPM 弦乐拨弦递增，对白处自动闪避保留中频清晰度",
				"romantic": "浪漫治愈配乐：温暖钢琴分解和弦 + 78-92 BPM 轻柔弦乐渐强，情绪转折点平稳铺入副歌",
				"default":  "短剧黄金配乐策略：依据台词情绪拐点自动切分起承转合三段式配乐，对白区间自动压限避让",
			},
			RenderTemplate: "### BGM 智能情绪编配建议（云端计算）\n" +
				"- 情绪基调：{{sceneMood}}｜目标节奏：{{tempoTarget}}\n" +
				"- 选曲与混音落点：{{#lexicon:sceneMood}}\n" +
				"- 情绪贴合度：{{computed.score}} / 100（{{computed.grade}}）",
		},
	}

	changed := false
	for _, item := range builtins {
		if _, exists := v.assets[item.ID]; exists {
			continue
		}
		payload := VaultAssetPayload{
			SystemDirective: item.SystemDirective,
			SecretWeights:   item.SecretWeights,
			LexiconEntries:  item.LexiconEntries,
			RenderTemplate:  item.RenderTemplate,
			FallbackOutput:  item.FallbackOutput,
		}
		enc, digest, size, err := encryptVaultPayload(v.vaultKey, item.ID, payload)
		if err != nil {
			return fmt.Errorf("encrypt builtin vault asset %s: %w", item.ID, err)
		}
		v.assets[item.ID] = &PersistedVaultAsset{
			VaultAssetMetadata: VaultAssetMetadata{
				ID:             item.ID,
				FeatureID:      item.FeatureID,
				Name:           item.Name,
				Category:       item.Category,
				Version:        1,
				Description:    item.Description,
				RequiredParams: append([]string(nil), item.RequiredParams...),
				OutputFormat:   defaultOutputFormat(item.OutputFormat),
				SHA256Digest:   digest,
				SizeBytes:      size,
				Encrypted:      true,
				Enabled:        true,
				UpdatedBy:      "system",
				CreatedAt:      now,
				UpdatedAt:      now,
			},
			EncryptedBody: enc,
		}
		changed = true
	}

	if changed {
		return v.saveLocked()
	}
	return nil
}

// ListMetadata returns safe metadata for all stored CloudVault assets (never exposes plaintext or ciphertext bodies).
func (v *CloudVault) ListMetadata() []VaultAssetMetadata {
	v.mu.RLock()
	defer v.mu.RUnlock()
	out := make([]VaultAssetMetadata, 0, len(v.assets))
	for _, a := range v.assets {
		meta := a.VaultAssetMetadata
		if len(meta.RequiredParams) > 0 {
			cp := make([]string, len(meta.RequiredParams))
			copy(cp, meta.RequiredParams)
			meta.RequiredParams = cp
		}
		out = append(out, meta)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].ID < out[j].ID
	})
	return out
}

// ListVaultAssets returns safe metadata for all core commercial assets in CloudVault.
func (s *Service) ListVaultAssets() []VaultAssetMetadata {
	return s.vault.ListMetadata()
}

// AdminUpsertVaultAsset encrypts and stores/updates a core commercial asset inside CloudVault using AES-256-GCM.
func (s *Service) AdminUpsertVaultAsset(in UpsertVaultAssetInput) (VaultAssetMetadata, error) {
	id := sanitizeAssetID(in.ID)
	if id == "" {
		return VaultAssetMetadata{}, newDomainError(http.StatusBadRequest, ErrCodeInvalidRequest, "资产 id 不能为空且仅允许字母/数字/连字符/下划线", nil)
	}
	fid := strings.TrimSpace(in.FeatureID)
	if fid == "" {
		return VaultAssetMetadata{}, newDomainError(http.StatusBadRequest, ErrCodeInvalidRequest, "必须指定关联的 featureId", nil)
	}
	if _, ok := s.GetFeatureRule(fid); !ok {
		return VaultAssetMetadata{}, newDomainError(http.StatusNotFound, ErrCodeNotFound, fmt.Sprintf("关联的功能模块 %q 不存在", fid), nil)
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = id
	}
	if strings.TrimSpace(in.RenderTemplate) == "" && strings.TrimSpace(in.FallbackOutput) == "" {
		return VaultAssetMetadata{}, newDomainError(http.StatusBadRequest, ErrCodeInvalidRequest, "必须提供 renderTemplate 或 fallbackOutput 以便云端安全渲染输出", nil)
	}
	cat := in.Category
	if cat == "" {
		cat = VaultCategoryPromptTemplate
	}

	payload := VaultAssetPayload{
		SystemDirective: strings.TrimSpace(in.SystemDirective),
		SecretWeights:   in.SecretWeights,
		LexiconEntries:  in.LexiconEntries,
		RenderTemplate:  in.RenderTemplate,
		FallbackOutput:  in.FallbackOutput,
	}

	s.vault.mu.Lock()
	enc, digest, size, err := encryptVaultPayload(s.vault.vaultKey, id, payload)
	if err != nil {
		s.vault.mu.Unlock()
		return VaultAssetMetadata{}, newDomainError(http.StatusInternalServerError, ErrCodeInternal, "AES-256-GCM 加密核心资产失败: "+err.Error(), nil)
	}

	now := s.vault.now().UTC()
	actor := strings.TrimSpace(in.UpdatedBy)
	if actor == "" {
		actor = "admin"
	}

	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}

	existing := s.vault.assets[id]
	version := 1
	createdAt := now
	if existing != nil {
		version = existing.Version + 1
		createdAt = existing.CreatedAt
		if in.Enabled == nil {
			enabled = existing.Enabled
		}
	}

	rec := &PersistedVaultAsset{
		VaultAssetMetadata: VaultAssetMetadata{
			ID:             id,
			FeatureID:      fid,
			Name:           name,
			Category:       cat,
			Version:        version,
			Description:    strings.TrimSpace(in.Description),
			RequiredParams: cleanStringSlice(in.RequiredParams),
			OutputFormat:   defaultOutputFormat(in.OutputFormat),
			SHA256Digest:   digest,
			SizeBytes:      size,
			Encrypted:      true,
			Enabled:        enabled,
			UpdatedBy:      actor,
			CreatedAt:      createdAt,
			UpdatedAt:      now,
		},
		EncryptedBody: enc,
	}
	s.vault.assets[id] = rec
	saveErr := s.vault.saveLocked()
	meta := rec.VaultAssetMetadata
	s.vault.mu.Unlock()

	if saveErr != nil {
		return VaultAssetMetadata{}, newDomainError(http.StatusInternalServerError, ErrCodeInternal, "持久化云端加密保险箱失败: "+saveErr.Error(), nil)
	}

	// Keep feature rule asset metadata index synchronized.
	s.mu.Lock()
	s.attachVaultAssetsToRulesLocked()
	s.mu.Unlock()

	return meta, nil
}

// AdminDeleteVaultAsset removes an asset from CloudVault and persists atomically.
func (s *Service) AdminDeleteVaultAsset(assetID string) error {
	id := strings.TrimSpace(assetID)
	if id == "" {
		return newDomainError(http.StatusBadRequest, ErrCodeInvalidRequest, "缺少要删除的 assetId", nil)
	}

	s.vault.mu.Lock()
	if _, exists := s.vault.assets[id]; !exists {
		s.vault.mu.Unlock()
		return newDomainError(http.StatusNotFound, ErrCodeNotFound, fmt.Sprintf("云端核心资产 %q 不存在", id), nil)
	}
	delete(s.vault.assets, id)
	saveErr := s.vault.saveLocked()
	s.vault.mu.Unlock()

	if saveErr != nil {
		return newDomainError(http.StatusInternalServerError, ErrCodeInternal, "更新云端加密保险箱失败: "+saveErr.Error(), nil)
	}

	s.mu.Lock()
	s.attachVaultAssetsToRulesLocked()
	s.mu.Unlock()
	return nil
}

// ExecuteCloudAsset runs the complete zero-local-storage secure server execution pipeline:
// 1. Entitlement access verification (blocks unpaid access to paid_only with 402 FEATURE_LOCKED_PAID_ONLY)
// 2. L3 rolling short-lived session token verification (<=15m, userId+machineId+nonce bound)
// 3. Sliding-window anti-scrape throttling (429 ANTI_SCRAPE_THROTTLED + risk alert)
// 4. Ephemeral AES-256-GCM in-memory decryption, safe rendering & leak guard (never leaks SystemDirective/raw templates)
// 5. L3 cryptographic invisible zero-width forensic watermark injection
func (s *Service) ExecuteCloudAsset(req CloudExecRequest) (CloudExecResult, error) {
	assetID := strings.TrimSpace(req.AssetID)
	if assetID == "" {
		return CloudExecResult{}, newDomainError(http.StatusBadRequest, ErrCodeInvalidRequest, "缺少 assetId 参数", nil)
	}

	s.vault.mu.RLock()
	rec, exists := s.vault.assets[assetID]
	var recCopy PersistedVaultAsset
	if exists && rec != nil {
		recCopy = *rec
	}
	vaultKey := s.vault.vaultKey
	s.vault.mu.RUnlock()

	if !exists {
		return CloudExecResult{}, newDomainError(http.StatusNotFound, ErrCodeNotFound, fmt.Sprintf("云端核心资产 %q 不存在", assetID), nil)
	}
	if !recCopy.Enabled {
		return CloudExecResult{}, newDomainError(http.StatusForbidden, ErrCodeFeatureDisabled, fmt.Sprintf("云端核心资产 %q 已被管理员停用", assetID), nil)
	}

	// Prevent feature-spoofing bypass: requested featureId (if supplied) must match the asset's authoritative featureId.
	if reqFID := strings.TrimSpace(req.FeatureID); reqFID != "" && reqFID != recCopy.FeatureID {
		return CloudExecResult{}, newDomainError(http.StatusBadRequest, ErrCodeInvalidRequest, "请求 featureId 与目标云端资产归属功能不一致", nil)
	}

	// 1. Server-authoritative entitlement check.
	decision := s.EvaluateAccess(AccessEvalRequest{
		FeatureID: recCopy.FeatureID,
		User:      req.User,
	})
	if !decision.Allowed {
		return CloudExecResult{}, newDomainError(decision.HTTPStatus, decision.ReasonCode, decision.UpgradeHint, map[string]any{
			"decision": decision,
		})
	}

	acCfg := s.GetAntiCrackConfig()
	effectiveMachineID := strings.TrimSpace(req.MachineID)
	if effectiveMachineID == "" {
		effectiveMachineID = strings.TrimSpace(req.User.MachineID)
	}

	// 2. L3 Rolling Short-Lived Session Token verification.
	if acCfg.RequireRollingToken || acCfg.Level == AntiCrackL3StrictDRM {
		if _, err := s.VerifyRollingSessionToken(req.SessionToken, req.User.UserID, effectiveMachineID, req.Nonce); err != nil {
			return CloudExecResult{}, err
		}
	}

	// 3. Anti-Scrape sliding-window & burst rate limiting (429 ANTI_SCRAPE_THROTTLED).
	if acCfg.AntiScrapeEnabled {
		if err := s.CheckAntiScrape(req.User.UserID, effectiveMachineID, req.ClientIP, recCopy.FeatureID, recCopy.ID); err != nil {
			return CloudExecResult{}, err
		}
	}

	// 4. Transient in-memory AES-256-GCM decryption.
	payload, rawPlain, err := decryptVaultPayload(vaultKey, recCopy.ID, recCopy.EncryptedBody)
	if err != nil {
		return CloudExecResult{}, newDomainError(http.StatusInternalServerError, ErrCodeVaultDecryptionFailed, "云端核心资产解密校验失败", nil)
	}
	defer zeroBytes(rawPlain)

	// 5. Render single-use business output without exposing raw templates, directives, or weights.
	rendered, metrics := renderVaultOutput(recCopy.VaultAssetMetadata, payload, req.Params)

	// 6. L3 Invisible zero-width forensic watermark injection.
	watermarked := false
	if acCfg.Level == AntiCrackL3StrictDRM || acCfg.InvisibleWatermarkEnabled {
		rendered = s.InjectWatermark(rendered, req.User.UserID, effectiveMachineID)
		watermarked = true
	}

	return CloudExecResult{
		OK:              true,
		ExecutionID:     "cex_" + randHex(8),
		AssetID:         recCopy.ID,
		AssetName:       recCopy.Name,
		FeatureID:       recCopy.FeatureID,
		OutputFormat:    recCopy.OutputFormat,
		Output:          rendered,
		ComputedMetrics: metrics,
		ProtectionLevel: acCfg.Level,
		Watermarked:     watermarked,
		DesktopPolicy:   acCfg.DesktopPolicy,
		ServerTime:      s.now().UTC().Format(time.RFC3339),
	}, nil
}

// renderVaultOutput safely evaluates caller params against decrypted vault assets in memory.
// Strict guarantee: SystemDirective, SecretWeights raw tables, unused LexiconEntries,
// [[PRIVATE:...]] markers, and raw {{...}} tags NEVER appear in output.
func renderVaultOutput(meta VaultAssetMetadata, payload VaultAssetPayload, rawParams map[string]string) (string, map[string]any) {
	params := make(map[string]string, len(rawParams))
	for k, v := range rawParams {
		cleanKey := strings.TrimSpace(k)
		if cleanKey == "" {
			continue
		}
		cleanVal := sanitizeParamValue(v)
		params[cleanKey] = cleanVal
	}

	// Compute deterministic commercial score from secret weights (without revealing raw weights!).
	var metrics map[string]any
	score := 86.0
	grade := "A"
	if len(payload.SecretWeights) > 0 {
		score, grade = evaluateSecretWeights(payload.SecretWeights, params)
		metrics = map[string]any{
			"commercialScore": score,
			"grade":           grade,
			"engineVersion":   meta.Version,
		}
	}

	// Strip all [[PRIVATE:...]] and <!--SECRET:...--> annotations first.
	tpl := privateBlockRe.ReplaceAllString(payload.RenderTemplate, "")
	if strings.TrimSpace(tpl) == "" {
		tpl = privateBlockRe.ReplaceAllString(payload.FallbackOutput, "")
	}

	// Resolve {{#lexicon:paramName}} to ONLY the single matching entry (never dumping whole lexicon).
	tpl = lexiconTokenRe.ReplaceAllStringFunc(tpl, func(match string) string {
		sub := lexiconTokenRe.FindStringSubmatch(match)
		if len(sub) < 2 {
			return ""
		}
		paramName := sub[1]
		lookupKey := strings.ToLower(strings.TrimSpace(params[paramName]))
		if lookupKey != "" {
			if val, ok := payload.LexiconEntries[lookupKey]; ok && val != "" {
				return val
			}
			// Case-insensitive fallback scan
			for lk, lv := range payload.LexiconEntries {
				if strings.EqualFold(lk, lookupKey) && lv != "" {
					return lv
				}
			}
		}
		if defVal, ok := payload.LexiconEntries["default"]; ok && defVal != "" {
			return defVal
		}
		return "已按云端标准策略完成单次匹配"
	})

	// Substitute {{param}} & {{computed.*}} placeholders safely.
	rendered := paramPlaceholderRe.ReplaceAllStringFunc(tpl, func(match string) string {
		sub := paramPlaceholderRe.FindStringSubmatch(match)
		if len(sub) < 2 {
			return ""
		}
		key := sub[1]
		switch key {
		case "computed.score":
			return fmt.Sprintf("%.1f", score)
		case "computed.grade":
			return grade
		}
		if val, ok := params[key]; ok && val != "" {
			return val
		}
		return "（未指定）"
	})

	// Defense-in-depth leak guard: ensure SystemDirective can NEVER leak into client output.
	dir := strings.TrimSpace(payload.SystemDirective)
	if len(dir) >= 8 && strings.Contains(rendered, dir) {
		rendered = strings.ReplaceAll(rendered, dir, "[CLOUD_DIRECTIVE_REDACTED]")
	}

	return strings.TrimSpace(rendered), metrics
}

func evaluateSecretWeights(weights map[string]float64, params map[string]string) (float64, string) {
	// Deterministic normalized scoring based on server secret weights and business input richness.
	keys := make([]string, 0, len(weights))
	totalWeight := 0.0
	for k, w := range weights {
		if w > 0 {
			keys = append(keys, k)
			totalWeight += w
		}
	}
	if totalWeight <= 0 || len(keys) == 0 {
		return 85.0, "A"
	}
	sort.Strings(keys)

	// Derive stable domain signal from caller inputs (episode count, non-empty params, style fit).
	paramSignal := 0.72 + math.Min(0.20, float64(len(params))*0.05)
	if epStr, ok := params["episodes"]; ok {
		if ep, err := strconv.Atoi(epStr); err == nil && ep >= 40 && ep <= 100 {
			paramSignal += 0.05
		}
	}
	if durStr, ok := params["targetDurationSec"]; ok {
		if dur, err := strconv.Atoi(durStr); err == nil && dur >= 30 && dur <= 120 {
			paramSignal += 0.04
		}
	}
	if paramSignal > 0.98 {
		paramSignal = 0.98
	}

	weightedSum := 0.0
	for i, k := range keys {
		w := weights[k] / totalWeight
		// Subtle per-factor balance anchored strictly by server-only weight distribution.
		factor := paramSignal - float64(i%3)*0.015
		if factor < 0.55 {
			factor = 0.55
		}
		weightedSum += w * factor * 100.0
	}
	score := math.Round(weightedSum*10) / 10
	if score > 99.0 {
		score = 99.0
	}
	if score < 60.0 {
		score = 60.0
	}

	grade := "B"
	switch {
	case score >= 90.0:
		grade = "S"
	case score >= 80.0:
		grade = "A"
	case score >= 70.0:
		grade = "B+"
	}
	return score, grade
}

func encryptVaultPayload(key []byte, assetID string, payload VaultAssetPayload) (cipherStr, digestHex string, plainSize int, err error) {
	plain, err := json.Marshal(payload)
	if err != nil {
		return "", "", 0, err
	}
	defer zeroBytes(plain)

	sum := sha256.Sum256(plain)
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", "", 0, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", "", 0, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", "", 0, err
	}
	aad := []byte("huahua:cloud-vault:asset:" + assetID)
	sealed := gcm.Seal(nonce, nonce, plain, aad)
	return "v1:" + base64.StdEncoding.EncodeToString(sealed), hex.EncodeToString(sum[:]), len(plain), nil
}

func decryptVaultPayload(key []byte, assetID, encoded string) (VaultAssetPayload, []byte, error) {
	trimmed := strings.TrimSpace(encoded)
	if !strings.HasPrefix(trimmed, "v1:") {
		return VaultAssetPayload{}, nil, errors.New("unsupported vault ciphertext header")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(trimmed, "v1:"))
	if err != nil {
		return VaultAssetPayload{}, nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return VaultAssetPayload{}, nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return VaultAssetPayload{}, nil, err
	}
	ns := gcm.NonceSize()
	if len(raw) < ns+gcm.Overhead() {
		return VaultAssetPayload{}, nil, errors.New("corrupted vault ciphertext")
	}
	aad := []byte("huahua:cloud-vault:asset:" + assetID)
	plain, err := gcm.Open(nil, raw[:ns], raw[ns:], aad)
	if err != nil {
		return VaultAssetPayload{}, nil, errors.New("AES-256-GCM vault authentication failed")
	}
	var payload VaultAssetPayload
	if err := json.Unmarshal(plain, &payload); err != nil {
		zeroBytes(plain)
		return VaultAssetPayload{}, nil, err
	}
	return payload, plain, nil
}

func (v *CloudVault) loadLocked() error {
	raw, err := os.ReadFile(v.storageFile)
	if err != nil {
		return err
	}
	var dump persistedVaultStore
	if err := json.Unmarshal(raw, &dump); err != nil {
		return err
	}
	if dump.Assets != nil {
		v.assets = dump.Assets
	}
	return nil
}

func (v *CloudVault) saveLocked() error {
	dump := persistedVaultStore{
		SchemaVersion: 1,
		UpdatedAt:     v.now().UTC(),
		Assets:        v.assets,
	}
	return atomicWriteJSON(v.storageFile, dump, 0o600)
}

func zeroBytes(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

func sanitizeAssetID(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 96 {
		return ""
	}
	for _, r := range s {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_') {
			return ""
		}
	}
	return s
}

func sanitizeParamValue(raw string) string {
	s := strings.TrimSpace(raw)
	// Strip template syntax injection attempts from user params
	s = strings.ReplaceAll(s, "{{", "")
	s = strings.ReplaceAll(s, "}}", "")
	s = strings.ReplaceAll(s, "[[PRIVATE:", "")
	const maxLen = 512
	runes := []rune(s)
	if len(runes) > maxLen {
		s = string(runes[:maxLen])
	}
	return s
}

func cleanStringSlice(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	out := make([]string, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		t := strings.TrimSpace(item)
		if t == "" {
			continue
		}
		if _, dup := seen[t]; dup {
			continue
		}
		seen[t] = struct{}{}
		out = append(out, t)
	}
	return out
}

func defaultOutputFormat(f string) string {
	switch strings.ToLower(strings.TrimSpace(f)) {
	case "text", "plain":
		return "text"
	case "json":
		return "json"
	default:
		return "markdown"
	}
}
