package configdraft

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/cutgw"
	"huahua-toolbox/core-engine/internal/entitlement"
	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/pricing"
)

var (
	ErrBillingLocked = errors.New("计费已锁定，不能报价或冻结")
	ErrRequote       = errors.New("报价已失效或价格、权限发生变化，请重新报价并确认")
	ErrQuoteInput    = errors.New("项目、方案或计量范围无效")
	ErrQuoteBusy     = errors.New("待确认报价过多，请稍后再试")
	requestKey       = regexp.MustCompile("^[a-zA-Z0-9_-]{12,80}$")
	hashKey          = regexp.MustCompile("^[0-9a-f]{64}$")
)

// These are bounded input dimensions, not a caller-selected price or quantity.
// Execution must match InputHash and never exceed these quoted limits.
type TaskInput struct {
	Hash       string `json:"hash"`
	ProjectID  string `json:"projectId"`
	ProjectRev int64  `json:"projectRev"`
	InputHash  string `json:"inputHash"`
	DurationUs int64  `json:"durationUs"`
	Images     int64  `json:"images"`
	Characters int64  `json:"characters"`
	Client     Client `json:"client"`
}

type TaskLine struct {
	FeatureID string `json:"featureId"`
	Unit      string `json:"unit"`
	Units     int64  `json:"units"`
	Final     int64  `json:"finalMicros"`
}

type TaskQuote struct {
	QuoteID       string     `json:"quoteId"`
	RequestDigest string     `json:"requestDigest"`
	ExpiresAt     time.Time  `json:"expiresAt"`
	Lines         []TaskLine `json:"lines"`
	Final         int64      `json:"finalMicros"`
}

type TaskConfirmation struct {
	QuoteID       string `json:"quoteId"`
	RequestID     string `json:"requestId"`
	RequestDigest string `json:"requestDigest"`
	Accepted      *int64 `json:"acceptedMicros"`
}

type pendingQuote struct {
	uid           string
	feature, plan string
	input         TaskInput
	quote         TaskQuote
	price         string
}

type TaskQuotes struct {
	MaxAge time.Duration // Optional shorter lifetime, capped at five minutes.
	Service
	mu      sync.Mutex
	pending map[string]pendingQuote
}

func (t *TaskQuotes) calculate(uid string, in TaskInput, a membership.PricingAccount, now time.Time) (pendingQuote, error) {
	var zero pendingQuote
	if !t.Prices.Gateway.TaskBillingEnabled() {
		return zero, ErrBillingLocked
	}
	if !hashKey.MatchString(in.Hash) || !hashKey.MatchString(in.InputHash) || in.ProjectID == "" || len(in.ProjectID) > 128 || in.ProjectRev < 0 || in.DurationUs < 0 || in.Images < 0 || in.Characters < 0 || in.Client.Schema != Schema || len(in.Client.Features) > 64 {
		return zero, ErrQuoteInput
	}
	reg := t.Prices.Registry
	rev, hashes, err := reg.PublishedFor(uid)
	if err != nil || !slices.Contains(hashes, in.Hash) {
		return zero, ErrRequote
	}
	apps, err := reg.List("cut", true)
	if err != nil || len(apps) != 1 {
		return zero, ErrRequote
	}
	u, ok := t.Prices.Users.FindUser(uid)
	if !ok || u.ID != uid || u.Status != auth.StatusActive {
		return zero, ErrRequote
	}
	access := t.Prices.Access.EvaluateAccess(entitlement.AccessEvalRequest{FeatureID: apps[0].Entry, User: entitlement.UserEntitlementState{
		UserID: uid, Role: string(u.Role), MembershipTier: string(a.Plan.ID), HasPaidMember: a.Paid, PaidTopupMicros: a.Topup, FirstMonthTrialActive: a.Trial}})
	if !access.Allowed {
		return zero, ErrRequote
	}
	snap, err := t.Load(in.Hash)
	if err != nil {
		return zero, ErrRequote
	}
	view, err := snap.ClientView(in.Client)
	if err != nil || view.Hidden || view.AppID != "cut" || !slices.Contains(in.Client.Features, view.FeatureID) {
		return zero, ErrRequote
	}
	d, err := snap.Internal()
	if err != nil || len(d.Workflow.Steps) == 0 {
		return zero, ErrRequote
	}
	var q TaskQuote
	var steps []pricing.Quote
	for _, step := range d.Workflow.Steps {
		// Do not create new holds for an unsupported provider operation.
		switch step.FeatureID {
		case "cut.vision":
			if in.Images < 1 || in.Images > 32 {
				return zero, ErrQuoteInput
			}
		case "cut.asr":
			if in.DurationUs <= 0 || in.DurationUs > 600000000 {
				return zero, ErrQuoteInput
			}
		case "cut.sfx.text":
			if in.Characters == 0 || in.DurationUs < 100000 || in.DurationUs > 60000000 {
				return zero, ErrQuoteInput
			}
		case "cut.tts":
			if in.Characters == 0 {
				return zero, ErrQuoteInput
			}
		case "cut.copywrite", "cut.agent", "cut.title", "cut.translate":
		default:
			return zero, ErrQuoteInput
		}
		id := step.Primary.Route.ID
		cfg := d.Prices[id].Config
		var units int64
		switch cfg.Rule.Unit {
		case cutgw.UnitCall:
			units = 1
		case cutgw.UnitKChars:
			if in.Characters > 0 {
				units = 1 + (in.Characters-1)/1000
			}
		case cutgw.UnitMinute:
			if in.DurationUs > 0 {
				units = 1 + (in.DurationUs-1)/60000000
			}
		case cutgw.UnitImage:
			units = in.Images
		}
		if units < 1 || units > 1000 {
			return zero, ErrQuoteInput
		}
		sel := pricing.Selection{AppID: "cut", FeatureID: step.FeatureID, ServiceID: id, SchemeID: view.PlanID, Quantity: units * membership.MicrocreditScale}
		item, err := pricing.Calculate(cfg, sel, a, access, uid, now)
		if err != nil || item.Final < 0 || item.Final > 9007199254740991-q.Final {
			return zero, ErrQuoteInput
		}
		steps = append(steps, item)
		q.Final += item.Final
		q.Lines = append(q.Lines, TaskLine{step.FeatureID, item.Unit, units, item.Final})
	}
	raw, err := json.Marshal(TaskPrice{rev, in, steps})
	if err != nil {
		return zero, ErrQuoteInput
	}
	digest := sha256.Sum256(raw)
	q.RequestDigest = hex.EncodeToString(digest[:])
	return pendingQuote{uid, view.FeatureID, view.PlanID, in, q, string(raw)}, nil
}

func (t *TaskQuotes) Quote(uid string, in TaskInput) (TaskQuote, error) {
	now := time.Now()
	p, err := t.calculate(uid, in, t.Prices.Members.PricingAccount(uid, now), now)
	if err != nil {
		return TaskQuote{}, err
	}
	p.input.Client.Features = slices.Clone(in.Client.Features)
	var nonce [20]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		return TaskQuote{}, err
	}
	p.quote.QuoteID = hex.EncodeToString(nonce[:])
	age := t.MaxAge
	if age <= 0 || age > 5*time.Minute {
		age = 5 * time.Minute
	}
	p.quote.ExpiresAt = now.Add(age)
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.pending == nil {
		t.pending = map[string]pendingQuote{}
	}
	count := 0
	for id, v := range t.pending {
		if !now.Before(v.quote.ExpiresAt) {
			delete(t.pending, id)
		} else if v.uid == uid {
			count++
		}
	}
	if count >= 64 || len(t.pending) >= 4096 {
		return TaskQuote{}, ErrQuoteBusy
	}
	t.pending[p.quote.QuoteID] = p
	return p.quote, nil
}

func (t *TaskQuotes) Confirm(uid string, c TaskConfirmation) (membership.CutTaskBinding, error) {
	var result membership.CutTaskBinding
	if !t.Prices.Gateway.TaskBillingEnabled() {
		return result, ErrBillingLocked
	}
	if c.Accepted == nil || !requestKey.MatchString(c.RequestID) || !hashKey.MatchString(c.RequestDigest) {
		return result, ErrQuoteInput
	}
	t.mu.Lock()
	p := t.pending[c.QuoteID]
	t.mu.Unlock()
	err := t.Prices.Registry.WithRelease(func() error {
		var err error
		result, err = t.Prices.Members.ConfirmCut(uid, c.RequestID, c.QuoteID, c.RequestDigest, *c.Accepted, func(a membership.PricingAccount, now time.Time) (membership.CutTaskBinding, error) {
			var task membership.CutTaskBinding
			if p.uid != uid || !now.Before(p.quote.ExpiresAt) || p.quote.RequestDigest != c.RequestDigest || p.quote.Final != *c.Accepted {
				return task, ErrRequote
			}
			current, err := t.calculate(uid, p.input, a, now)
			if err != nil || current.price != p.price {
				return task, ErrRequote
			}
			return membership.CutTaskBinding{
				ConfigHash: p.input.Hash, RequestDigest: p.quote.RequestDigest,
				ProjectID: p.input.ProjectID, ProjectRev: p.input.ProjectRev,
				FeatureID: p.feature, PlanID: p.plan, PriceJSON: p.price, Final: p.quote.Final,
			}, nil
		})
		return err
	})
	if err == nil {
		t.mu.Lock()
		delete(t.pending, c.QuoteID)
		t.mu.Unlock()
		err = t.Prices.Registry.RegisterCut(result.TaskID, uid, result.ProjectID, result.FeatureID, result.ConfigHash, result.Final)
	}
	return result, err
}

type TaskPrice struct {
	Revision int64
	Input    TaskInput
	Steps    []pricing.Quote
}
