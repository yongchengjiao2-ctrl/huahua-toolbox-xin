package membership

import (
	"errors"
	"fmt"
	"maps"
	"sort"
	"strings"
	"time"
)

var defaultProductKeys = []string{"sub_pro_m_auto", "sub_pro_m", "sub_pro_y", "sub_studio", "pack_30", "pack_98", "pack_298"}

func (e *Engine) hydrateCatalogFromDataLocked() {
	if len(e.data.CustomPlans) > 0 {
		for tier, pl := range e.data.CustomPlans {
			if pl.ID == "" {
				pl.ID = tier
			}
			e.plans[tier] = pl
		}
	}
	if len(e.data.CustomProducts) > 0 {
		merged := make(map[string]TopupProduct, len(e.data.CustomProducts))
		for id, pr := range e.data.CustomProducts {
			if pr.ID == "" {
				pr.ID = id
			}
			merged[id] = pr
		}
		// v6.9.8 新增「连续包月 ¥30」：旧的自定义商品目录里没有时自动补上
		if _, ok := merged["sub_pro_m_auto"]; !ok {
			merged["sub_pro_m_auto"] = defaultProducts()["sub_pro_m_auto"]
		}
		e.products = merged
	}
}

func (e *Engine) orderedProductsLocked(includeDisabled bool) []TopupProduct {
	seen := make(map[string]bool, len(e.products))
	keys := make([]string, 0, len(e.products))
	for _, k := range e.data.ProductOrder {
		if _, ok := e.products[k]; ok && !seen[k] {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	for _, k := range defaultProductKeys {
		if _, ok := e.products[k]; ok && !seen[k] {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	var extras []string
	for k := range e.products {
		if !seen[k] {
			extras = append(extras, k)
		}
	}
	sort.Strings(extras)
	keys = append(keys, extras...)

	out := make([]TopupProduct, 0, len(keys))
	for _, k := range keys {
		p := e.products[k]
		if !includeDisabled && (!p.Enabled || p.AmountFen <= 0) {
			continue
		}
		out = append(out, e.effectiveProductLocked(p))
	}
	return out
}

func (e *Engine) welcomeBenefitsLocked() (welcomePoints int64, welcomeBonusFen int64) {
	if e.data.CatalogSettings != nil {
		pts := e.data.CatalogSettings.WelcomePoints
		if pts < 0 {
			pts = 0
		}
		bf := e.data.CatalogSettings.WelcomeBonusFen
		if bf < 0 {
			bf = 0
		}
		return pts, bf
	}
	return 100, 0
}

// CatalogSettingsSnapshot returns current registration welcome gift settings.
func (e *Engine) CatalogSettingsSnapshot() CatalogSettings {
	e.mu.Lock()
	defer e.mu.Unlock()
	pts, bf := e.welcomeBenefitsLocked()
	out := CatalogSettings{
		WelcomePoints:   pts,
		WelcomeBonusFen: bf,
	}
	if e.data.CatalogSettings != nil {
		out.AdminContact, out.ManualEnabled = e.data.CatalogSettings.AdminContact, e.data.CatalogSettings.ManualEnabled
		out.UpdatedBy = e.data.CatalogSettings.UpdatedBy
		out.UpdatedAt = e.data.CatalogSettings.UpdatedAt
	}
	return out
}

// CatalogUpdateInput carries admin edits for membership plans, topup products, and welcome bonuses.
type CatalogUpdateInput struct {
	AdminContact    *string          `json:"adminContact,omitempty"`
	ManualEnabled   *bool            `json:"manualEnabled,omitempty"`
	ResetDefaults   bool             `json:"resetDefaults,omitempty"`
	WelcomePoints   *int64           `json:"welcomePoints,omitempty"`
	WelcomeBonusFen *int64           `json:"welcomeBonusFen,omitempty"`
	Plans           []MembershipPlan `json:"plans,omitempty"`
	Products        []TopupProduct   `json:"products,omitempty"`
}

// CatalogConfigPayload is returned by admin catalog GET/PUT APIs.
type CatalogConfigPayload struct {
	Plans           []MembershipPlan `json:"plans"`
	Products        []TopupProduct   `json:"products"`
	Settings        CatalogSettings  `json:"settings"`
	WelcomePoints   int64            `json:"welcomePoints"`
	WelcomeBonusFen int64            `json:"welcomeBonusFen"`
}

func (e *Engine) GetCatalogConfig() CatalogConfigPayload {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.buildCatalogPayloadLocked()
}

// UpdateCatalogConfig validates and atomically persists custom membership pricing, bonus amounts,
// topup packs, and welcome gifts into membership_ledger_v6.json.
func (e *Engine) UpdateCatalogConfig(in CatalogUpdateInput, actor string) (result *CatalogConfigPayload, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	now := e.now()
	if strings.TrimSpace(actor) == "" {
		actor = "admin"
	}

	// Stage changes so validation and storage failures cannot publish partial prices.
	oldData, oldPlans, oldProducts := e.data, e.plans, e.products
	e.plans, e.products = maps.Clone(oldPlans), maps.Clone(oldProducts)
	if oldData.CatalogSettings != nil {
		settings := *oldData.CatalogSettings
		e.data.CatalogSettings = &settings
	}
	defer func() {
		if err != nil {
			e.data, e.plans, e.products = oldData, oldPlans, oldProducts
		}
	}()
	if in.ResetDefaults {
		e.plans = defaultPlans()
		e.products = defaultProducts()
		e.data.CustomPlans = nil
		e.data.CustomProducts = nil
		e.data.ProductOrder = nil
		e.data.CatalogSettings = &CatalogSettings{
			WelcomePoints:   100,
			WelcomeBonusFen: 0,
			UpdatedBy:       actor,
			UpdatedAt:       &now,
		}
		if err := e.saveLocked(); err != nil {
			return nil, err
		}
		payload := e.buildCatalogPayloadLocked()
		return &payload, nil
	}

	if e.data.CatalogSettings == nil {
		pts, bf := e.welcomeBenefitsLocked()
		e.data.CatalogSettings = &CatalogSettings{
			WelcomePoints:   pts,
			WelcomeBonusFen: bf,
		}
	}
	settings := e.data.CatalogSettings
	if in.AdminContact != nil {
		settings.AdminContact = strings.TrimSpace(*in.AdminContact)
		if len([]rune(settings.AdminContact)) > 120 || strings.ContainsAny(settings.AdminContact, "\r\n") {
			return nil, errors.New("管理员联系方式限单行 120 字")
		}
	}
	if in.ManualEnabled != nil {
		settings.ManualEnabled = *in.ManualEnabled
	}
	if settings.ManualEnabled && settings.AdminContact == "" {
		return nil, errors.New("启用人工收款前请填写管理员联系方式")
	}
	if in.WelcomePoints != nil {
		if *in.WelcomePoints < 0 || *in.WelcomePoints > 10_000_000 {
			return nil, errors.New("新人注册赠送积分必须在 0 ~ 10,000,000 之间")
		}
		e.data.CatalogSettings.WelcomePoints = *in.WelcomePoints
	}
	if in.WelcomeBonusFen != nil {
		if *in.WelcomeBonusFen < 0 || *in.WelcomeBonusFen > 100_000_000 {
			return nil, errors.New("新人注册赠送金额必须在 0 ~ ¥1,000,000 之间")
		}
		e.data.CatalogSettings.WelcomeBonusFen = *in.WelcomeBonusFen
	}

	// Update membership plans
	for _, incoming := range in.Plans {
		tier := incoming.ID
		cur, exists := e.plans[tier]
		if !exists {
			return nil, fmt.Errorf("未知的会员套餐档位: %s", tier)
		}
		if incoming.PriceFen < 0 || incoming.BonusFen < 0 || incoming.GrantPoints < 0 || incoming.BonusPoints < 0 {
			return nil, fmt.Errorf("套餐【%s】的价格、赠送金额与积分不能为负数", tier)
		}
		if strings.TrimSpace(incoming.Name) != "" {
			cur.Name = strings.TrimSpace(incoming.Name)
		}
		cur.PriceFen = incoming.PriceFen
		cur.BonusFen = incoming.BonusFen
		cur.GrantPoints = incoming.GrantPoints
		cur.BonusPoints = incoming.BonusPoints
		if incoming.DurationDays < 0 || incoming.DurationDays > 36500 {
			return nil, errors.New("会员有效期超出范围")
		}
		if incoming.DurationDays > 0 {
			cur.DurationDays = incoming.DurationDays
		}
		if incoming.DiscountBps >= 1000 && incoming.DiscountBps <= 10000 {
			cur.DiscountBps = incoming.DiscountBps
		}
		if incoming.MaxConcurrentTasks > 0 {
			cur.MaxConcurrentTasks = incoming.MaxConcurrentTasks
		}
		if incoming.MaxCollabEditors > 0 {
			cur.MaxCollabEditors = incoming.MaxCollabEditors
		}
		if len(incoming.Features) > 0 {
			cur.Features = incoming.Features
		}
		e.plans[tier] = cur
	}

	// Update / upsert topup & membership products
	if len(in.Products) > 0 {
		newOrder := make([]string, 0, len(in.Products))
		for _, incoming := range in.Products {
			pid := strings.TrimSpace(incoming.ID)
			if pid == "" {
				return nil, errors.New("充值商品 ID 不能为空")
			}
			if incoming.AmountFen < 0 || incoming.BonusFen < 0 || incoming.Points < 0 || incoming.BonusPoints < 0 {
				return nil, fmt.Errorf("商品【%s】的实付金额、赠送金额与积分不能为负数", pid)
			}
			if strings.TrimSpace(incoming.Name) == "" {
				return nil, fmt.Errorf("商品【%s】名称不能为空", pid)
			}
			kind := strings.TrimSpace(incoming.Kind)
			if kind != "points_pack" && kind != "membership" {
				if cur, ok := e.products[pid]; ok {
					kind = cur.Kind
				} else if strings.TrimSpace(incoming.PlanID) != "" {
					kind = "membership"
				} else {
					kind = "points_pack"
				}
			}
			incoming.PlanID = strings.TrimSpace(incoming.PlanID)
			if (kind == "membership") != (incoming.PlanID != "") {
				return nil, errors.New("商品类型与会员档位不匹配")
			}
			if incoming.PlanID != "" {
				if _, ok := e.plans[PlanTier(incoming.PlanID)]; !ok {
					return nil, errors.New("未知会员档位")
				}
			}
			if incoming.DurationDays < 0 || incoming.DurationDays > 36500 || incoming.Enabled && incoming.AmountFen == 0 ||
				incoming.Points > 1_000_000_000 || incoming.BonusPoints > 1_000_000_000 || incoming.AmountFen > 1_000_000_000 || incoming.BonusFen > 1_000_000_000 {
				return nil, fmt.Errorf("商品【%s】有效期或金额积分超限，上架实付必须大于零", pid)
			}
			incoming.ID = pid
			incoming.Name = strings.TrimSpace(incoming.Name)
			incoming.Kind = kind
			incoming.Badge = strings.TrimSpace(incoming.Badge)
			e.products[pid] = incoming
			newOrder = append(newOrder, pid)

			// Keep paired membership plan price/points/bonusFen consistent when editing a membership SKU
			if kind == "membership" && strings.TrimSpace(incoming.PlanID) != "" {
				tier := PlanTier(strings.TrimSpace(incoming.PlanID))
				if pl, ok := e.plans[tier]; ok {
					pl.PriceFen = incoming.AmountFen
					pl.GrantPoints = incoming.Points
					pl.BonusPoints = incoming.BonusPoints
					pl.BonusFen = incoming.BonusFen
					e.plans[tier] = pl
				}
			}
		}
		if len(newOrder) > 0 {
			e.data.ProductOrder = newOrder
		}
	}

	// Snapshot into persistent state
	customPlans := make(map[PlanTier]MembershipPlan, len(e.plans))
	for k, v := range e.plans {
		customPlans[k] = v
	}
	customProducts := make(map[string]TopupProduct, len(e.products))
	for k, v := range e.products {
		customProducts[k] = v
	}
	e.data.CustomPlans = customPlans
	e.data.CustomProducts = customProducts
	e.data.CatalogSettings.UpdatedBy = actor
	e.data.CatalogSettings.UpdatedAt = &now

	if err := e.saveLocked(); err != nil {
		return nil, err
	}
	payload := e.buildCatalogPayloadLocked()
	return &payload, nil
}

func (e *Engine) buildCatalogPayloadLocked() CatalogConfigPayload {
	pts, bf := e.welcomeBenefitsLocked()
	settings := CatalogSettings{
		WelcomePoints:   pts,
		WelcomeBonusFen: bf,
	}
	if e.data.CatalogSettings != nil {
		settings.AdminContact, settings.ManualEnabled = e.data.CatalogSettings.AdminContact, e.data.CatalogSettings.ManualEnabled
		settings.UpdatedBy = e.data.CatalogSettings.UpdatedBy
		settings.UpdatedAt = e.data.CatalogSettings.UpdatedAt
	}
	return CatalogConfigPayload{
		Plans: []MembershipPlan{
			e.plans[TierFree],
			e.plans[TierProMonth],
			e.plans[TierProYear],
			e.plans[TierStudioPro],
		},
		Products:        e.orderedProductsLocked(true),
		Settings:        settings,
		WelcomePoints:   pts,
		WelcomeBonusFen: bf,
	}
}

// SetOrderClientChannel stamps "web" or "desktop_app" directly on the unified RechargeOrder.
func (e *Engine) SetOrderClientChannel(orderID, clientChannel string) {
	ch := strings.ToLower(strings.TrimSpace(clientChannel))
	if orderID == "" || ch == "" {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if ord, ok := e.data.Orders[orderID]; ok && ord != nil {
		ord.ClientChannel = ch
		_ = e.saveLocked()
	}
}

// AdminGrantUserCredits allows platform admins to directly grant permanent points and/or gift balance
// (bonusFen) to any user, recording the grant in the unified ledger immediately visible on Web & App.
func (e *Engine) AdminGrantUserCredits(userID string, points int64, bonusFen int64, note, actor string) (*UserMembershipState, error) {
	uid := strings.TrimSpace(userID)
	if uid == "" {
		return nil, errors.New("目标用户 ID 不能为空")
	}
	if points < 0 || bonusFen < 0 || (points == 0 && bonusFen == 0) {
		return nil, errors.New("赠送积分或赠送金额必须至少有一项大于 0，且不可为负数")
	}
	e.mu.Lock()
	defer e.mu.Unlock()

	now := e.now()
	u := e.getOrCreateUserLocked(uid)
	grantMicros := points * MicrocreditScale
	if grantMicros > 0 {
		u.Lots = append(u.Lots, &CreditLot{
			ID:              newID("lot"),
			Bucket:          BucketTopup,
			InitialMicros:   grantMicros,
			RemainingMicros: grantMicros,
			ExpiresAt:       nil,
			SourceNote:      "管理员手动赠送积分",
			CreatedAt:       now,
		})
	}
	if bonusFen > 0 {
		u.GiftBalanceFen += bonusFen
	}
	e.recomputeBalancesLocked(u)
	u.Version++
	u.UpdatedAt = now

	cleanNote := strings.TrimSpace(note)
	if cleanNote == "" {
		parts := []string{}
		if points > 0 {
			parts = append(parts, fmt.Sprintf("+%d 永久积分", points))
		}
		if bonusFen > 0 {
			parts = append(parts, fmt.Sprintf("+赠金 ¥%.2f", float64(bonusFen)/100.0))
		}
		cleanNote = fmt.Sprintf("管理员(%s)发放福利：%s", strings.TrimSpace(actor), strings.Join(parts, "，"))
	}
	e.appendLedgerFullLocked(u, "admin_grant", grantMicros, bonusFen, "system", "admin_gift", "admin:"+strings.TrimSpace(actor), cleanNote)
	if err := e.saveLocked(); err != nil {
		return nil, err
	}
	return cloneUser(u), nil
}

// AdminGiftMonth adds 30 days without a payment order or a wallet credit.
func (e *Engine) AdminGiftMonth(userID, note, actor string, registered time.Time) (*UserMembershipState, error) {
	if userID == "" {
		return nil, errors.New("请选择用户")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.now()
	u := e.getOrCreateUserLocked(userID)
	base, tier := now, TierProMonth
	if u.PaidTierExpiresAt != nil && u.PaidTierExpiresAt.After(now) && u.PaidTier != "" && u.PaidTier != TierFree {
		base, tier = *u.PaidTierExpiresAt, u.PaidTier
	} else if u.CurrentTier != "" && u.CurrentTier != TierFree && u.TierExpiresAt != nil && u.TierExpiresAt.After(now) {
		if u.TierSourceLicenseCode != "" {
			return nil, errors.New("存在有效授权码，请在授权到期后赠送")
		}
		base, tier = *u.TierExpiresAt, u.CurrentTier
	} else if end := registered.Add(FirstMonthTrialDays * 24 * time.Hour); end.After(now) && u.PaidTierExpiresAt == nil {
		base = end
	}
	end := base.Add(30 * 24 * time.Hour)
	before := *u
	count := len(e.data.Ledgers)
	u.PaidTier, u.CurrentTier = tier, tier
	u.PaidTierExpiresAt, u.TierExpiresAt = &end, &end
	u.TierSourceLicenseCode = ""
	u.Version++
	u.UpdatedAt = now
	e.appendLedgerFullLocked(u, "admin_grant", 0, 0, "system", "admin_gift_month", "admin:"+actor, fmt.Sprintf("赠送30天会员，到期 %s %s", end.Format(time.RFC3339), strings.TrimSpace(note)))
	if err := e.saveLocked(); err != nil {
		*u = before
		e.data.Ledgers = e.data.Ledgers[:count]
		return nil, err
	}
	return cloneUser(u), nil
}

func (e *Engine) effectiveProductLocked(p TopupProduct) TopupProduct {
	if p.DurationDays == 0 && p.PlanID != "" {
		p.DurationDays = e.plans[PlanTier(p.PlanID)].DurationDays
	}
	return p
}
