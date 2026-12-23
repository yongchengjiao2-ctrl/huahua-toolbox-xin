package configdraft

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"slices"
	"time"
	"unicode/utf8"

	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cutgw"
	"huahua-toolbox/core-engine/internal/cutjob"
	"huahua-toolbox/core-engine/internal/membership"
)

var ErrTask = errors.New("任务、工程版本或已确认用量不匹配")

// ErrStopped replaces the internal conflict seen by a request whose task was
// cancelled by the user or stopped by the operator while it was running.
var ErrStopped = errors.New("任务已中止，冻结的积分会退回")
var ErrRunning = errors.New("任务执行中或未取得有效结果，请勿重复提交")

func verifyInput(task membership.CutTaskBinding, in cutjob.Input, d *Document) (TaskPrice, error) {
	var p TaskPrice
	if fmt.Sprintf("%x", sha256.Sum256([]byte(task.PriceJSON))) != task.RequestDigest || json.Unmarshal([]byte(task.PriceJSON), &p) != nil {
		return p, ErrTask
	}
	q := p.Input
	if !selectQuotedSteps(d, q.SelectedExtras) {
		return p, ErrTask
	}
	if q.Hash != task.ConfigHash || q.ProjectID != in.Project || q.ProjectRev != in.Rev || task.ProjectID != in.Project || task.ProjectRev != in.Rev {
		return p, ErrTask
	}
	if task.FeatureID != d.Feature.ID || d.Workflow.Plan.ID != task.PlanID || d.Feature.Hidden || d.Feature.AppID != "cut" || len(p.Steps) != len(d.Workflow.Steps) || len(p.Steps) == 0 {
		return p, ErrTask
	}
	if len(in.Clips) > 4096 || len(in.Sources) > 1000 || len(in.Script) > 100000 || q.InputHash != cutjob.Hash(in) || q.Characters != int64(utf8.RuneCountInString(in.Script)) {
		return p, ErrTask
	}
	for _, m := range in.Sources {
		if m.Duration < 0 || m.Duration > 86400000000 || len(m.ID) > 128 {
			return p, ErrTask
		}
	}
	for _, c := range in.Clips {
		if c.Start < 0 || c.Duration <= 0 || c.Duration > 86400000000 || c.Start > 86400000000 || len(c.ID) > 128 || len(c.MediaID) > 128 {
			return p, ErrTask
		}
	}
	if len(in.SoundVideo) > 0 && (task.FeatureID != "cut.sfx.video" || !q.SoundDesign) {
		return p, ErrTask
	}
	if q.DurationUs != in.Duration() || q.Images != int64(len(in.Frames)) {
		return p, ErrTask
	}
	for _, frame := range in.Frames {
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(frame))
		if err != nil || cfg.Width > 4096 || cfg.Height > 4096 || len(frame) > 2<<20 {
			return p, ErrTask
		}
	}
	if rate := d.Workflow.Pricing; rate != nil {
		var sources, timeline int64
		for _, m := range in.Sources {
			sources += m.Duration
		}
		for _, c := range in.Clips {
			timeline = max(timeline, c.Start+c.Duration)
		}
		line, err := planLine(*rate, q, task.FeatureID)
		if err != nil || p.Retail == nil || *p.Retail != *rate || p.Steps[0].Final != line.Final || (rate.Unit == "minute" && (rate.Basis == "input" && sources != q.SourceDurationUs || rate.Basis == "output" && timeline != q.TimelineDurationUs)) {
			return p, ErrTask
		}
	} else if p.Retail != nil {
		return p, ErrTask
	}
	total := int64(0)
	for i, step := range d.Workflow.Steps {
		item := p.Steps[i]
		if item.UserID != task.UserID || item.ServiceID != step.Primary.Route.ID || item.FeatureID != step.FeatureID || item.SchemeID != step.PriceScheme(d.Workflow.Plan) || item.AppID != "cut" || item.Unit != step.Primary.Route.Unit || len(step.Skills) == 0 || step.Prompt == "" {
			return p, ErrTask
		}
		if p.Retail != nil && i > 0 && item.Final != p.Retail.ExtraPoints(step.FeatureID)*membership.MicrocreditScale {
			return p, ErrTask
		}
		total += item.Final
		duration, chars := q.stepDimensions(task.FeatureID, step.FeatureID)
		units := int64(1)
		switch item.Unit {
		case cutgw.UnitCall:
		case cutgw.UnitKChars:
			units = (chars + 999) / 1000
		case cutgw.UnitMinute:
			units = (duration + 59999999) / 60000000
		case cutgw.UnitImage:
			units = q.Images
		default:
			return p, ErrTask
		}
		if units <= 0 || units > 1000 || units*membership.MicrocreditScale != item.Quantity {
			return p, ErrTask
		}
		switch step.FeatureID {
		case "cut.asr":
			if task.FeatureID == agentFeature {
				// Recognized on demand while the agent works. The quoted size
				// must still be the material that was confirmed.
				var material int64
				for _, m := range in.Sources {
					material += m.Duration
				}
				if material != q.SourceDurationUs {
					return p, ErrTask
				}
				break
			}
			duration := cutjob.WAVDuration(in.Audio)
			if duration <= 0 || duration > q.DurationUs+1000 || duration+1000 < q.DurationUs || (duration+59999999)/60000000 > units {
				return p, ErrTask
			}
		case "cut.vision":
			if q.Images < 1 || q.Images > 32 || item.Unit != cutgw.UnitImage {
				return p, ErrTask
			}
		case "cut.tts":
			if task.FeatureID == "cut.copywrite" && q.NarrationCharacters != nil && (chars <= 0 || chars != int64(utf8.RuneCountInString(cutjob.RoughScript(in.Script)))) {
				return p, ErrTask
			}
			if in.Script == "" {
				return p, ErrTask
			}
		case "cut.sfx.video":
			if !q.SoundDesign || len(d.Workflow.Steps) != 1 || in.Script == "" || duration < 4000000 || duration > 60000000 || !cutgw.SoundVideoValid(in.SoundVideo, duration) {
				return p, ErrTask
			}
		case "cut.sfx.text":
			if duration < 100000 || duration > 60000000 || (task.FeatureID != "cut.copywrite" && in.Script == "") {
				return p, ErrTask
			}
		case "cut.copywrite", "cut.agent", "cut.title", "cut.translate":
		default:
			return p, ErrTask
		}
	}
	if p.Runtime.Mode != task.RuntimeMode || p.Runtime.Rev != task.RuntimeRev {
		return p, ErrTask
	}
	if task.RuntimeMode == "test" {
		total = 0
	}
	if total != task.Final {
		return p, ErrTask
	}
	return p, nil
}

func (s Service) Execute(ctx context.Context, uid string, req cutjob.Request) (cutjob.Output, error) {
	out, err := s.execute(ctx, uid, req)
	if err != nil {
		if state, _, e := s.Prices.Registry.CutResult(req.Task, uid); e == nil && state == "cancelled" {
			err = ErrStopped
		}
	}
	return out, err
}

func (s Service) execute(ctx context.Context, uid string, req cutjob.Request) (out cutjob.Output, err error) {
	prices := s.Prices
	stamp, allowed := prices.Gateway.RuntimeFor(uid)
	if !allowed {
		return out, ErrBillingLocked
	}
	task, ok := prices.Members.CutTask(uid, req.Task)
	if !ok || !stamp.Matches(task.RuntimeMode, task.RuntimeRev) || !s.TaskAllowed(task) || !prices.Members.ExecutableCut(uid, req.Task) {
		return out, ErrTask
	}
	snap, err := s.Load(task.ConfigHash)
	if err != nil {
		return out, ErrTask
	}
	d, err := snap.Internal()
	if err != nil {
		return out, ErrTask
	}
	price, err := verifyInput(task, req.Input, &d)
	if err != nil {
		return out, err
	}
	if task.FeatureID == agentFeature {
		// The single-call dialog has no use for the on-demand speech step.
		main := slices.IndexFunc(d.Workflow.Steps, func(v cutgw.FrozenStep) bool { return v.FeatureID == agentFeature })
		if main < 0 {
			return out, ErrTask
		}
		d.Workflow.Steps, price.Steps = d.Workflow.Steps[main:main+1], price.Steps[main:main+1]
	}
	reg := prices.Registry
	if err = reg.RegisterCut(task.TaskID, uid, task.ProjectID, task.FeatureID, task.ConfigHash, task.Final); err != nil {
		return out, err
	}
	if time.Since(task.ConfirmedAt) >= 30*time.Minute {
		if err = s.ReconcileCut(uid, req.Task); err != nil {
			return out, err
		}
		return s.Result(uid, req.Task)
	}
	if err = reg.QueueCut(req.Task, uid, len(d.Workflow.Steps)); err != nil {
		if err == catalog.ErrConflict {
			return s.Result(uid, req.Task)
		}
		return out, err
	}
	defer func() {
		if err != nil {
			msg := "执行失败，请核对任务记录"
			if cutgw.AgentCode(err) != "" || err == cutgw.ErrFrozenUnavailable || err == cutgw.ErrFrozenRejected || err == cutgw.ErrFrozenResponse || err == ErrRequote || err == ErrTask {
				msg = err.Error()
			}
			state := "failed"
			if err == context.DeadlineExceeded || (ctx != nil && ctx.Err() == context.DeadlineExceeded) {
				state, msg = "timed_out", "执行超时"
			}
			_ = reg.FinishCut(req.Task, uid, state, msg, "", nil)
			_ = s.ReconcileCut(uid, req.Task)
		}
	}()
	ctx = prices.Gateway.WithRuntime(ctx, uid, req.Task, stamp)
	ctx, done, err := reg.StartCut(ctx, req.Task, uid)
	if err != nil {
		return out, err
	}
	defer done()
	if task.FeatureID == "cut.agent" {
		if err = cutgw.CheckAgentTurn(req.Input); err != nil {
			return out, err
		}
	}
	out = cutjob.Output{Task: req.Task, Project: task.ProjectID, Rev: task.ProjectRev, InputHash: price.Input.InputHash}
	var prior []string
	number := 0
	for i, step := range d.Workflow.Steps {
		stepInput := req.Input
		var cue int64
		roughSound := task.FeatureID == "cut.copywrite" && (step.FeatureID == "cut.tts" || step.FeatureID == "cut.sfx.text")
		if roughSound {
			var ok bool
			stepInput, cue, ok = out.Result.RoughSoundInput(req.Input, step.FeatureID)
			if !ok {
				return out, ErrTask
			}
		}
		call := func(t cutgw.FrozenTarget, phase string) (cutjob.Result, error) {
			if !s.TaskAllowed(task) || !prices.Members.ExecutableCut(uid, req.Task) || ctx.Err() != nil {
				return cutjob.Result{}, ErrTask
			}
			if err := reg.CutStep(req.Task, uid, phase, step.FeatureID, "", 0); err != nil {
				return cutjob.Result{}, ErrTask
			}
			number++
			route := t.Route
			skills, _ := json.Marshal(step.Skills)
			a := catalog.Attempt{
				Number: number, Step: step.ID, Feature: step.FeatureID, Channel: route.ChannelID,
				Route: route.ID, Account: route.AccountID, Supplier: route.SupplierID, Model: route.Model,
				Protocol: t.Protocol, CredentialVersion: route.CredentialVersion, Skills: skills,
				Started: time.Now().UTC(), Status: "started", Unit: route.Unit, Quantity: price.Steps[i].Quantity,
			}
			if err := reg.SaveAttempt(req.Task, a); err != nil {
				return cutjob.Result{}, err
			}
			v, e := prices.Gateway.InvokeFrozen(ctx, req.Task, step, t, stepInput, prior, &a)
			if step.FeatureID == "cut.agent" && e == cutgw.ErrFrozenResponse && a.HTTP == 200 {
				e = cutgw.ErrAgentFormat
			}
			if e == nil && roughSound && !out.Result.AddRoughSound(v, cue) {
				e = cutgw.ErrFrozenResponse
			}
			end := time.Now().UTC()
			a.Finished = &end
			a.Status = "success"
			if e != nil {
				a.Status = e.Error()
			}
			if err := reg.SaveAttempt(req.Task, a); err != nil {
				return cutjob.Result{}, err
			}
			phase, msg := "step_done", ""
			if e != nil {
				phase, msg = "attempt_failed", e.Error()
			}
			if err := reg.CutStep(req.Task, uid, phase, step.FeatureID, msg, end.Sub(a.Started).Milliseconds()); err != nil {
				s.flag(task, "任务结束后又收到模型的结果，请核对费用")
				return cutjob.Result{}, ErrTask
			}
			return v, e
		}
		v, e := call(step.Primary, "step_started")
		if (e == cutgw.ErrFrozenUnavailable || e == cutgw.ErrFrozenRejected) && step.OnFailure == "fallback" && step.Backup != nil {
			// Never replay uncertain submissions. Even a definite rejection needs a
			// matching price, unit, membership and frozen backup before retry.
			if !s.backupPriced(uid, &d, step, price.Steps[i], price.Retail != nil) {
				return out, ErrRequote
			}
			v, e = call(*step.Backup, "retry")
		}
		if e != nil {
			return out, e
		}
		if v.Text != "" {
			prior = append(prior, v.Text)
		}
		if step.FeatureID == task.FeatureID {
			out.Result = v
		}
	}
	if !s.TaskAllowed(task) || out.Result.Feature == "" || ctx.Err() != nil {
		return out, ErrTask
	}
	var audioUs int64
	if price.Retail != nil && price.Retail.Unit == "second" {
		audioUs = cutjob.WAVDuration(out.Result.Audio)
		if audioUs <= 0 || len(price.Lines) == 0 || audioUs > price.Lines[0].DurationUs {
			return cutjob.Output{}, ErrTask
		}
	}
	b, err := json.Marshal(out)
	if err != nil {
		return out, err
	}
	sealed, err := prices.Gateway.Store().ProtectResult(req.Task, uid, b)
	if err != nil {
		return out, err
	}
	err = reg.FinishCutMeasured(req.Task, uid, "ready", "", cutjob.Hash(out), sealed, audioUs)
	return out, err
}

func (s Service) Result(uid, task string) (cutjob.Output, error) {
	var out cutjob.Output
	if err := s.ReconcileCut(uid, task); err != nil {
		return out, ErrTask
	}
	t, ok := s.Prices.Members.CutTask(uid, task)
	if !ok || !s.TaskAllowed(t) {
		return out, ErrTask
	}
	state, b, err := s.Prices.Registry.CutResult(task, uid)
	if err != nil || state != "ready" || s.Prices.Gateway == nil {
		return out, ErrRunning
	}
	plain, err := s.Prices.Gateway.Store().OpenResult(task, uid, b)
	if err != nil || json.Unmarshal(plain, &out) != nil || out.Task != task {
		return out, ErrRunning
	}
	return out, nil
}

func (s Service) Acknowledge(uid string, a cutjob.Ack) error {
	t, ok := s.Prices.Members.CutTask(uid, a.Task)
	if !ok || a.Project != t.ProjectID {
		return ErrTask
	}
	if e, err := s.Prices.Registry.CutCheckpoint(t.TaskID, uid, t.ConfigHash, t.ProjectID, t.FeatureID, t.Final); err != nil || !appliedRevision(t, e, a.Rev) {
		return ErrTask
	}
	release := func() {}
	if s.Prices.Gateway != nil || t.RuntimeMode != "" || t.RuntimeRev != 0 {
		if !s.TaskAllowed(t) {
			return ErrTask
		}
		stamp, allowed, done := s.Prices.Gateway.PinRuntime(uid)
		release = done
		if !allowed || !stamp.Matches(t.RuntimeMode, t.RuntimeRev) {
			release()
			return ErrTask
		}
	}
	ackErr := s.Prices.Registry.AckCut(a.Task, uid, a.Project, a.Digest, a.Rev)
	release()
	if ackErr != nil {
		_ = s.ReconcileCut(uid, a.Task)
		if e, err := s.Prices.Registry.CutCheckpoint(t.TaskID, uid, t.ConfigHash, t.ProjectID, t.FeatureID, t.Final); err == nil && e.State == "expired" && e.Digest != "" && e.Digest == a.Digest {
			s.flag(t, "任务过期后剪辑端才确认应用，请核对扣费")
		}
		return ErrTask
	}
	return s.ReconcileCut(uid, a.Task)
}

// One plan per sound candidate, all quoted on the same timeline. Importing
// earlier candidates advances the project revision before later receipts.
func validAppliedRevision(t membership.CutTaskBinding, rev int64) bool {
	if rev == t.ProjectRev+1 {
		return true
	}
	if rev <= t.ProjectRev || rev-t.ProjectRev > 5 || (t.FeatureID != "cut.sfx.video" && t.FeatureID != "cut.sfx.text") {
		return false
	}
	var price TaskPrice
	return json.Unmarshal([]byte(t.PriceJSON), &price) == nil && price.Input.SoundDesign && price.Input.ProjectRev == t.ProjectRev && price.Input.ProjectID == t.ProjectID && price.Input.BatchSize <= 5 && rev-t.ProjectRev <= price.Input.BatchSize
}
