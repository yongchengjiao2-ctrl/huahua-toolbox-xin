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
	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cutgw"
	"huahua-toolbox/core-engine/internal/entitlement"
	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/planquote"
	"huahua-toolbox/core-engine/internal/pricing"
)

var (
	ErrBillingLocked = errors.New("站长还没有开放收费功能，没有冻结积分")
	ErrRequote       = errors.New("报价已失效或价格、权限发生变化，请重新报价并确认")
	ErrQuoteInput    = planquote.ErrQuoteInput
	ErrQuoteTimeline = errors.New("时间线还是空的，请先把素材放到时间线。没有冻结积分")
	ErrQuoteBusy     = errors.New("待确认报价过多，请稍后再试")
	requestKey       = regexp.MustCompile("^[a-zA-Z0-9_-]{12,80}$")
	hashKey          = regexp.MustCompile("^[0-9a-f]{64}$")
)

// These are bounded input dimensions, not a caller-selected price or quantity.
// Execution must match InputHash and never exceed these quoted limits.
type TaskInput struct {
	BatchSize           int64    `json:"soundBatchSize,omitempty"`
	SoundDesign         bool     `json:"soundDesign,omitempty"`
	SelectedExtras      []string `json:"selectedExtras,omitempty"`
	NarrationCharacters *int64   `json:"narrationCharacters,omitempty"`
	SourceDurationUs    int64    `json:"sourceDurationUs,omitempty"`
	TimelineDurationUs  int64    `json:"timelineDurationUs,omitempty"`
	Hash                string   `json:"hash"`
	ProjectID           string   `json:"projectId"`
	ProjectRev          int64    `json:"projectRev"`
	InputHash           string   `json:"inputHash"`
	DurationUs          int64    `json:"durationUs"`
	Images              int64    `json:"images"`
	Characters          int64    `json:"characters"`
	Client              Client   `json:"client"`
}

type TaskLine = planquote.TaskLine
type TaskQuote planquote.TaskQuote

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

func (t *TaskQuotes) calculate(uid string, in TaskInput, a membership.PricingAccount, now time.Time, stamp cutgw.RuntimeStamp) (pendingQuote, error) {
	var zero pendingQuote
	if stamp.Mode == "off" {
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
	access := t.Service.cutAccess(uid, a)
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
	if in.SoundDesign && (in.BatchSize < 1 || in.BatchSize > 5 || len(d.Workflow.Steps) != 1 || (view.FeatureID != "cut.sfx.video" && view.FeatureID != "cut.sfx.text") || in.SourceDurationUs != in.DurationUs || in.TimelineDurationUs != in.DurationUs) {
		return zero, ErrQuoteInput
	}
	var q TaskQuote
	rate := d.Workflow.Pricing
	if rate != nil && rate.Unit == "minute" && rate.Basis == "output" && in.TimelineDurationUs == 0 {
		return zero, ErrQuoteTimeline
	}
	if !selectQuotedSteps(&d, in.SelectedExtras) {
		return zero, ErrQuoteInput
	}
	var steps []pricing.Quote
	for _, step := range d.Workflow.Steps {
		duration, chars := in.stepDimensions(view.FeatureID, step.FeatureID)
		// Do not create new holds for an unsupported provider operation.
		switch step.FeatureID {
		case "cut.vision":
			if in.Images < 1 || in.Images > 32 {
				return zero, ErrQuoteInput
			}
		case "cut.asr":
			if view.FeatureID != agentFeature && (in.DurationUs <= 0 || in.DurationUs > 600000000) {
				return zero, ErrQuoteInput
			}
		case "cut.sfx.video":
			if !in.SoundDesign || chars == 0 || duration < 4000000 || duration > 60000000 || step.Primary.Route.Mode != "video" || !t.Prices.Gateway.SoundVideoReady(step.Primary.Route) {
				return zero, ErrQuoteInput
			}
		case "cut.sfx.text":
			if view.FeatureID == agentFeature {
				break // generated on demand, see AgentSound
			}
			if (view.FeatureID != "cut.copywrite" && chars == 0) || duration < 100000 || duration > 60000000 {
				return zero, ErrQuoteInput
			}
		case "cut.tts":
			if chars <= 0 || chars > in.Characters {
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
			if chars > 0 {
				units = 1 + (chars-1)/1000
			}
		case cutgw.UnitMinute:
			if duration > 0 {
				units = 1 + (duration-1)/60000000
			}
		case cutgw.UnitImage:
			units = in.Images
		}
		if units < 1 || units > 1000 {
			return zero, ErrQuoteInput
		}
		sel := pricing.Selection{AppID: "cut", FeatureID: step.FeatureID, ServiceID: id, SchemeID: step.PriceScheme(d.Workflow.Plan), Quantity: units * membership.MicrocreditScale}
		item, err := pricing.Calculate(cfg, sel, a, access, uid, now)
		if err != nil || item.Final < 0 || (rate == nil && item.Final > 9007199254740991-q.Final) {
			return zero, ErrQuoteInput
		}
		steps = append(steps, item)
		if rate == nil {
			q.Final += item.Final
		}
		q.Lines = append(q.Lines, TaskLine{Kind: "extra", SkillID: sel.SchemeID, FeatureID: step.FeatureID, Unit: item.Unit, Units: units, Final: item.Final})
	}
	if rate != nil {
		if err := q.bundle(view.FeatureID, view.PlanID, *rate, in, steps); err != nil {
			return zero, err
		}
	} else {
		main := slices.IndexFunc(q.Lines, func(l TaskLine) bool { return l.FeatureID == view.FeatureID })
		if main < 0 {
			return zero, ErrQuoteInput
		}
		q.Lines[main].Kind = "plan"
	}
	q.Lines[0].VoiceID = view.VoiceID
	q.Lines[0].Category = view.Category
	raw, err := json.Marshal(TaskPrice{Runtime: stamp, Revision: rev, Input: in, Steps: steps, Retail: rate, Lines: q.Lines})
	if err != nil {
		return zero, ErrQuoteInput
	}
	q.RuntimeRev = stamp.Rev
	if stamp.Mode == "test" {
		q.TestAccess = true
		q.Final = 0
		for i := range q.Lines {
			q.Lines[i].Final = 0
		}
	}
	digest := sha256.Sum256(raw)
	q.RequestDigest = hex.EncodeToString(digest[:])
	return pendingQuote{uid, view.FeatureID, view.PlanID, in, q, string(raw)}, nil
}

func (t *TaskQuotes) Quote(uid string, in TaskInput) (TaskQuote, error) {
	now := time.Now()
	stamp, ok := t.Prices.Gateway.RuntimeFor(uid)
	if !ok {
		return TaskQuote{}, ErrBillingLocked
	}
	p, err := t.calculate(uid, in, t.Prices.Members.PricingAccount(uid, now), now, stamp)
	if err != nil {
		return TaskQuote{}, err
	}
	p.input.Client.Features = slices.Clone(in.Client.Features)
	p.input.SelectedExtras = slices.Clone(in.SelectedExtras)
	if in.NarrationCharacters != nil {
		n := *in.NarrationCharacters
		p.input.NarrationCharacters = &n
	}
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
	stamp, ok, release := t.Prices.Gateway.PinRuntime(uid)
	defer release()
	if !ok {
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
			current, err := t.calculate(uid, p.input, a, now, stamp)
			if err != nil || current.price != p.price {
				return task, ErrRequote
			}
			return membership.CutTaskBinding{
				RuntimeMode: stamp.Mode, RuntimeRev: stamp.Rev, ConfigHash: p.input.Hash, RequestDigest: p.quote.RequestDigest,
				ProjectID: p.input.ProjectID, ProjectRev: p.input.ProjectRev,
				FeatureID: p.feature, PlanID: p.plan, PriceJSON: p.price, Final: p.quote.Final,
			}, nil
		})
		return err
	})
	if err == nil && !stamp.Matches(result.RuntimeMode, result.RuntimeRev) {
		return membership.CutTaskBinding{}, ErrRequote
	}
	if err == nil {
		t.mu.Lock()
		delete(t.pending, c.QuoteID)
		t.mu.Unlock()
		err = t.Prices.Registry.RegisterCut(result.TaskID, uid, result.ProjectID, result.FeatureID, result.ConfigHash, result.Final)
	}
	return result, err
}

// DialogAllowed uses the same live account and feature permissions as an edit task.
func (s Service) DialogAllowed(uid string) bool {
	return s.cutAccess(uid, s.Prices.Members.PricingAccount(uid, time.Now())).Allowed
}

func (s Service) cutAccess(uid string, a membership.PricingAccount) entitlement.AccessDecision {
	reg := s.Prices.Registry
	apps, err := reg.List("cut", true)
	if err != nil || len(apps) != 1 {
		return entitlement.AccessDecision{}
	}
	u, ok := s.Prices.Users.FindUser(uid)
	if !ok || u.ID != uid || u.Status != auth.StatusActive {
		return entitlement.AccessDecision{}
	}
	access := s.Prices.Access.EvaluateAccess(entitlement.AccessEvalRequest{FeatureID: apps[0].Entry, User: entitlement.UserEntitlementState{
		UserID: uid, Role: string(u.Role), MembershipTier: string(a.Plan.ID), HasPaidMember: a.Paid, PaidTopupMicros: a.Topup, FirstMonthTrialActive: a.Trial}})
	return access
}

// TaskAllowed 已确认的任务现在还能不能继续。运营关闭、换了模式、用户被停用时不能；
// 发布新版本或撤回灰度不影响它，它按确认时的快照做完（HH-31、HH-48）。
func (s Service) TaskAllowed(t membership.CutTaskBinding) bool {
	stamp, ok := s.Prices.Gateway.RuntimeFor(t.UserID)
	if !ok || !stamp.Matches(t.RuntimeMode, t.RuntimeRev) {
		return false
	}
	if stamp.Rev == 0 {
		return true
	}
	released, err := s.Prices.Registry.WasReleased(t.ConfigHash)
	return err == nil && released
}

type TaskPrice struct {
	Runtime  cutgw.RuntimeStamp   `json:"runtime"`
	Retail   *catalog.PlanPricing `json:"retail,omitempty"`
	Lines    []TaskLine           `json:"lines,omitempty"`
	Revision int64
	Input    TaskInput
	Steps    []pricing.Quote
}
