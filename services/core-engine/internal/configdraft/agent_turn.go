package configdraft

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cutgw"
	"huahua-toolbox/core-engine/internal/cutjob"
	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/pricing"
)

// ErrNoSpeech means the released Skill has no transcription step.
var ErrNoSpeech = errors.New("这个 Skill 没有配置识别台词的服务")

// ErrSpeechLimit keeps recognition within the material which was priced.
var ErrSpeechLimit = errors.New("识别的声音超过了报价时的素材总时长")

// ErrSpeechTries stops sending audio which the provider keeps failing on.
var ErrSpeechTries = errors.New("识别服务多次没有成功，这次任务不再重试")

// ErrNoSound means the released Skill has no model for sound effects.
var ErrNoSound = errors.New("这个 Skill 没有配置生成音效的模型")

// ErrSoundLimit keeps generated effects within the quoted length.
var ErrSoundLimit = errors.New("生成的音效总长超过了报价的时长")

// ErrSoundTries stops asking a provider which keeps failing.
var ErrSoundTries = errors.New("音效服务多次没有成功，这次任务不再重试")

// speechTries is how often the whole material may be sent, failures included.
const speechTries = 3

// speechSlack absorbs rounding when long audio is cut into pieces.
const speechSlack = 3000000

// agentIdle is how long a multi-turn task may be left alone before its hold is
// returned. It matches the lifetime of a finished preview. Working tasks have
// no limit on turns, pictures or total time.
const agentIdle = 24 * time.Hour

type agentTask struct {
	task  membership.CutTaskBinding
	price TaskPrice
	doc   Document
	step  cutgw.FrozenStep
	index int
	stamp cutgw.RuntimeStamp
}

// agentTaskFor verifies owner, runtime, reservation and the released snapshot.
// Every multi-turn endpoint starts here.
func (s Service) agentTaskFor(uid, id string) (agentTask, error) {
	var out agentTask
	stamp, allowed := s.Prices.Gateway.RuntimeFor(uid)
	if !allowed {
		return out, ErrBillingLocked
	}
	task, ok := s.Prices.Members.CutTask(uid, id)
	if !ok || task.FeatureID != agentFeature || !stamp.Matches(task.RuntimeMode, task.RuntimeRev) || !s.TaskAllowed(task) {
		return out, ErrTask
	}
	if !s.Prices.Members.ExecutableCut(uid, id) {
		if state, _, err := s.Prices.Registry.CutResult(id, uid); err == nil && state == "cancelled" {
			return out, ErrStopped
		}
		return out, ErrTask
	}
	doc, err := s.document(task.ConfigHash)
	if err != nil {
		return out, ErrTask
	}
	out = agentTask{task: task, doc: doc, stamp: stamp}
	out.index = slices.IndexFunc(doc.Workflow.Steps, func(v cutgw.FrozenStep) bool { return v.FeatureID == agentFeature })
	if out.index < 0 {
		return out, ErrTask
	}
	out.step = doc.Workflow.Steps[out.index]
	return out, nil
}

// backupPriced repeats the checks which allow a definite rejection to be
// retried on the released backup without changing what the user pays.
func (s Service) backupPriced(uid string, d *Document, step cutgw.FrozenStep, item pricing.Quote, retail bool) bool {
	sel := item.Selection
	sel.ServiceID = step.Backup.Route.ID
	now := time.Now()
	account := s.Prices.Members.PricingAccount(uid, now)
	backup, err := pricing.Calculate(d.Prices[sel.ServiceID].Config, sel, account, item.Access, uid, now)
	return !(step.FeatureID == "cut.tts" && !sameVoice(step.Primary.Route.Voice, step.Backup.Route.Voice)) && err == nil && backup.PlanID == item.PlanID && (retail || backup.Final == item.Final) && backup.Unit == item.Unit && step.Backup.Route.Unit == item.Unit
}

func (s Service) sealJSON(task, uid string, v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return s.Prices.Gateway.Store().ProtectResult(task, uid, b)
}

func (s Service) stored(task, uid, key string, v any) (bool, error) {
	body, ok, err := s.Prices.Registry.CutTurn(task, uid, key)
	if err != nil || !ok {
		return false, err
	}
	plain, err := s.Prices.Gateway.Store().OpenResult(task, uid, body)
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal(plain, v)
}

type storedTurn struct {
	Turn   cutjob.AgentTurn  `json:"turn"`
	Memory cutgw.AgentMemory `json:"memory"`
	// Heard is the length of all verified sources. The price may be based on
	// the videos alone, recognition still covers every recording.
	Heard int64 `json:"heardUs,omitempty"`
}

func turnKey(seq int) string { return "turn:" + strconv.Itoa(seq) }

// attempt records one provider request around call, exactly once before it
// leaves and once with its outcome.
func (s Service) attempt(at agentTask, step cutgw.FrozenStep, index int, target cutgw.FrozenTarget, call func(*catalog.Attempt) error) (time.Duration, error) {
	reg := s.Prices.Registry
	past, err := reg.CutAttempts(at.task.TaskID)
	if err != nil {
		return 0, err
	}
	number := 1
	for _, v := range past {
		number = max(number, v.Number+1)
	}
	route := target.Route
	skills, _ := json.Marshal(step.Skills)
	a := catalog.Attempt{
		Number: number, Step: step.ID, Feature: step.FeatureID, Channel: route.ChannelID,
		Route: route.ID, Account: route.AccountID, Supplier: route.SupplierID, Model: route.Model,
		Protocol: target.Protocol, CredentialVersion: route.CredentialVersion, Skills: skills,
		Started: time.Now().UTC(), Status: "started", Unit: route.Unit, Quantity: at.price.Steps[index].Quantity,
	}
	if err := reg.SaveAttempt(at.task.TaskID, a); err != nil {
		return 0, err
	}
	callErr := call(&a)
	end := time.Now().UTC()
	a.Finished, a.Status = &end, "success"
	if callErr != nil {
		a.Status = callErr.Error()
	}
	if err := reg.SaveAttempt(at.task.TaskID, a); err != nil {
		return 0, err
	}
	return end.Sub(a.Started), callErr
}

// AgentTurn answers one numbered turn. The same number never reaches the
// provider twice once it has an answer. Unanswered turns may be repeated: the
// hold stays, the task is not settled and nothing was delivered.
func (s Service) AgentTurn(ctx context.Context, uid string, req cutjob.AgentRequest, push func(cutjob.AgentDelta)) (out cutjob.AgentTurn, err error) {
	if !req.Valid() {
		return out, cutjob.ErrAgentRequest
	}
	at, err := s.agentTaskFor(uid, req.Task)
	if err != nil {
		return out, err
	}
	var saved storedTurn
	if ok, err := s.stored(req.Task, uid, turnKey(req.Seq), &saved); err != nil {
		return out, err
	} else if ok {
		return saved.Turn, nil
	}
	if at.price, err = verifyInput(at.task, req.Input, &at.doc); err != nil {
		return out, err
	}
	at.index = slices.IndexFunc(at.doc.Workflow.Steps, func(v cutgw.FrozenStep) bool { return v.FeatureID == agentFeature })
	grant, err := at.step.AgentGrant(req.Tools)
	if err != nil {
		return out, err
	}
	reg, gate := s.Prices.Registry, s.Prices.Gateway
	id := at.task.TaskID
	if err = reg.RegisterCut(id, uid, at.task.ProjectID, at.task.FeatureID, at.task.ConfigHash, at.task.Final); err != nil {
		return out, err
	}
	if req.Seq == 1 {
		if state, _, err := reg.CutResult(id, uid); err == nil && state == "confirmed" && time.Since(at.task.ConfirmedAt) >= 30*time.Minute {
			_ = s.ReconcileCut(uid, id)
			return out, ErrTask
		}
	}
	memory := map[string]cutgw.AgentMemory{}
	for seq := 1; seq < req.Seq; seq++ {
		var past storedTurn
		if ok, err := s.stored(id, uid, turnKey(seq), &past); err != nil {
			return out, err
		} else if !ok {
			return out, ErrTask // numbers follow each other
		}
		memory[strconv.Itoa(seq)] = past.Memory
	}
	if !cutgw.KnownCalls(req, memory) {
		return out, cutjob.ErrAgentRequest
	}
	ctx = gate.WithRuntime(ctx, uid, id, at.stamp)
	ctx, release, err := reg.HoldCut(ctx, id)
	if err != nil {
		if errors.Is(err, catalog.ErrConflict) {
			err = ErrRunning
		}
		return out, err
	}
	defer release()
	// A parallel request may have finished between the lookup and the hold.
	if ok, _ := s.stored(id, uid, turnKey(req.Seq), &saved); ok {
		return saved.Turn, nil
	}
	if err = reg.StartTurn(id, uid, req.Seq, at.step.FeatureID); err != nil {
		if errors.Is(err, catalog.ErrConflict) {
			err = s.endedAs(id, uid)
		}
		return out, err
	}
	var reply cutgw.AgentMemory
	var took time.Duration
	status := 0
	mode := cutgw.AgentMode{Usage: true}
	for _, m := range memory {
		mode.Plain = mode.Plain || m.Plain
	}
	send := func(target cutgw.FrozenTarget) error {
		// A provider may refuse token counts, tool definitions or streaming.
		// Every refusal removes one of them, so this ends after a few tries.
		broken := false
		for {
			retry, next := false, mode
			if ctx.Err() != nil || !s.TaskAllowed(at.task) || !s.Prices.Members.ExecutableCut(uid, id) {
				return s.endedAs(id, uid)
			}
			ms, err := s.attempt(at, at.step, at.index, target, func(a *catalog.Attempt) (err error) {
				out, reply, next, retry, err = gate.InvokeAgent(ctx, at.step, target, req, grant, memory, mode, a, push)
				status = a.HTTP
				return err
			})
			took = ms
			if !retry {
				// Without tool definitions a model may answer in loose JSON.
				if err == cutgw.ErrAgentFormat && !broken && (mode.Plain || target.Protocol == "json") {
					broken = true
					continue
				}
				return err
			}
			mode = next
		}
	}
	err = send(at.step.Primary)
	if (err == cutgw.ErrFrozenUnavailable || err == cutgw.ErrFrozenRejected) && at.step.OnFailure == "fallback" && at.step.Backup != nil {
		if s.backupPriced(uid, &at.doc, at.step, at.price.Steps[at.index], at.price.Retail != nil) {
			err = send(*at.step.Backup)
		}
	}
	if err != nil {
		return cutjob.AgentTurn{}, s.turnFailed(at, uid, req.Seq, status, err)
	}
	body, err := s.sealJSON(id, uid, storedTurn{out, reply, req.Input.AllSourcesUs()})
	if err != nil {
		return out, err
	}
	if err = reg.SaveTurn(id, uid, turnKey(req.Seq), at.step.FeatureID, took.Milliseconds(), body); err != nil {
		if errors.Is(err, catalog.ErrConflict) {
			s.flag(at.task, "任务结束后又收到模型的结果，请核对费用")
			return cutjob.AgentTurn{}, s.endedAs(id, uid)
		}
		return cutjob.AgentTurn{}, err
	}
	return out, nil
}

// endedAs explains a conflict: usually the user or the operator stopped it.
func (s Service) endedAs(id, uid string) error {
	if state, _, err := s.Prices.Registry.CutResult(id, uid); err == nil && state == "cancelled" {
		return ErrStopped
	}
	return ErrTask
}

// turnFailed ends the task when repeating the turn cannot help, and leaves it
// open otherwise so that the user can continue or give up.
func (s Service) turnFailed(at agentTask, uid string, seq, status int, cause error) error {
	reg, id := s.Prices.Registry, at.task.TaskID
	final := cause == cutgw.ErrAgentVision || cause == cutgw.ErrAgentNoTools || cause == cutgw.ErrAgentRefused
	if seq == 1 && (cause == cutgw.ErrFrozenUnavailable || cause == cutgw.ErrFrozenRejected && status != 429) {
		final = true
	}
	msg := "这一轮没有完成"
	if cutgw.AgentCode(cause) != "" || cause == cutgw.ErrFrozenUnavailable || cause == cutgw.ErrFrozenRejected || cause == cutgw.ErrFrozenResponse {
		msg = cause.Error()
	}
	var err error
	if final {
		if err = reg.FinishCut(id, uid, "failed", msg, "", nil); err == nil {
			_ = s.ReconcileCut(uid, id)
		}
	} else {
		err = reg.CutStep(id, uid, "attempt_failed", at.step.FeatureID, msg, 0)
	}
	if errors.Is(err, catalog.ErrConflict) {
		return s.endedAs(id, uid)
	}
	return cause
}

// AgentPlan moves a task from planning to "waiting for the user". It needs a
// stored answer which really submitted a plan, and it charges nothing.
func (s Service) AgentPlan(uid string, p cutjob.AgentPlan) error {
	at, err := s.agentTaskFor(uid, p.Task)
	if err != nil {
		return err
	}
	if !hashKey.MatchString(p.Digest) {
		return ErrTask
	}
	var turn storedTurn
	if ok, err := s.stored(p.Task, uid, turnKey(p.Seq), &turn); err != nil {
		return err
	} else if !ok || turn.Turn.Submitted() == "" {
		return ErrTask
	}
	if err = s.Prices.Registry.ReadyPlan(at.task.TaskID, uid, p.Seq, p.Digest); errors.Is(err, catalog.ErrConflict) {
		return s.endedAs(p.Task, uid)
	}
	return err
}

// allowed bounds one kind of on-demand work by what already left for the
// provider, whether or not it was answered. A retry of the same piece adds
// nothing to the length, but no piece may be sent over and over again.
func (s Service) allowed(at agentTask, feature, piece string, us, limit int64, over, tries error) error {
	past, err := s.Prices.Registry.CutAttempts(at.task.TaskID)
	if err != nil {
		return err
	}
	different, total := us, us
	seen := map[string]bool{piece: true}
	for _, a := range past {
		if a.Speech == "" || a.Feature != feature || !a.Called() {
			continue
		}
		total += a.SpeechUs
		if !seen[a.Speech] {
			seen[a.Speech] = true
			different += a.SpeechUs
		}
	}
	switch {
	case different > limit:
		return over
	case total > speechTries*limit:
		return tries
	}
	return nil
}

func (s Service) speechAllowed(at agentTask, audio string, us int64) error {
	var first storedTurn
	if _, err := s.stored(at.task.TaskID, at.task.UserID, turnKey(1), &first); err != nil {
		return err
	}
	limit := max(first.Heard, at.price.Input.SourceDurationUs) + speechSlack
	return s.allowed(at, "cut.asr", audio, us, limit, ErrSpeechLimit, ErrSpeechTries)
}

// soundLimit is the length the user was quoted for.
func (p TaskPrice) soundLimit() int64 {
	if len(p.Lines) > 0 && p.Lines[0].DurationUs > 0 {
		return p.Lines[0].DurationUs
	}
	return max(p.Input.SourceDurationUs, p.Input.TimelineDurationUs)
}

// onDemand prepares an optional step the agent uses while it works.
func (s Service) onDemand(uid, id, feature, tool string, missing error) (agentTask, cutgw.FrozenStep, int, error) {
	var step cutgw.FrozenStep
	at, err := s.agentTaskFor(uid, id)
	if err != nil {
		return at, step, 0, err
	}
	find := func() int {
		return slices.IndexFunc(at.doc.Workflow.Steps, func(v cutgw.FrozenStep) bool { return v.FeatureID == feature })
	}
	if find() < 0 || !slices.Contains(at.step.AgentTools(), tool) {
		return at, step, 0, missing
	}
	if err = json.Unmarshal([]byte(at.task.PriceJSON), &at.price); err != nil || !selectQuotedSteps(&at.doc, at.price.Input.SelectedExtras) {
		return at, step, 0, ErrTask
	}
	index := find()
	if index < 0 || index >= len(at.price.Steps) {
		return at, step, 0, missing
	}
	return at, at.doc.Workflow.Steps[index], index, nil
}

// holdRunning takes the task for one provider call.
func (s Service) holdRunning(ctx context.Context, uid, id string, at agentTask) (context.Context, func(), error) {
	reg := s.Prices.Registry
	ctx, release, err := reg.HoldCut(s.Prices.Gateway.WithRuntime(ctx, uid, id, at.stamp), id)
	if err != nil {
		if errors.Is(err, catalog.ErrConflict) {
			err = ErrRunning
		}
		return ctx, nil, err
	}
	if state, _, err := reg.CutResult(id, uid); err != nil || state != "running" {
		release()
		return ctx, nil, s.endedAs(id, uid)
	}
	return ctx, release, nil
}

// AgentSound generates one effect with the released sound step. The same
// description and length of one task is generated once.
func (s Service) AgentSound(ctx context.Context, uid string, in cutjob.AgentSound) (cutjob.AgentSoundFile, error) {
	out := cutjob.AgentSoundFile{Task: in.Task}
	in.Text = strings.TrimSpace(in.Text)
	at, step, index, err := s.onDemand(uid, in.Task, "cut.sfx.text", cutjob.ToolMakeSound, ErrNoSound)
	if err != nil {
		return out, err
	}
	if in.Duration < 500000 || in.Duration > 30000000 || in.Text == "" || utf8.RuneCountInString(in.Text) > 500 {
		return out, cutjob.ErrAgentRequest
	}
	piece := cutjob.Hash([]any{in.Text, in.Duration})
	key := "sfx:" + piece
	if ok, err := s.stored(in.Task, uid, key, &out); err != nil || ok {
		return out, err
	}
	ctx, release, err := s.holdRunning(ctx, uid, in.Task, at)
	if err != nil {
		return out, err
	}
	defer release()
	// Checked while the task is held: parallel requests cannot slip past.
	if err := s.allowed(at, "cut.sfx.text", piece, in.Duration, at.price.soundLimit(), ErrSoundLimit, ErrSoundTries); err != nil {
		return out, err
	}
	input := cutjob.Input{Project: at.task.ProjectID, Rev: at.task.ProjectRev, Script: in.Text, Sources: []cutjob.Source{{ID: "sound", Kind: "text", Duration: in.Duration}}}
	reg, gate := s.Prices.Registry, s.Prices.Gateway
	took, err := s.attempt(at, step, index, step.Primary, func(a *catalog.Attempt) error {
		a.Quantity = (in.Duration + 59999999) / 60000000 * membership.MicrocreditScale
		a.Speech, a.SpeechUs = piece, in.Duration
		if err := reg.SaveAttempt(in.Task, *a); err != nil {
			return err
		}
		result, err := gate.InvokeFrozen(ctx, in.Task, step, step.Primary, input, nil, a)
		out.Audio = result.Audio
		return err
	})
	if err != nil {
		return out, err
	}
	body, err := s.sealJSON(in.Task, uid, out)
	if err != nil {
		return out, err
	}
	if err = reg.SaveTurn(in.Task, uid, key, "cut.sfx.text", took.Milliseconds(), body); errors.Is(err, catalog.ErrConflict) {
		return out, s.endedAs(in.Task, uid)
	}
	return out, err
}

// AgentSpeech transcribes one piece of local audio with the released speech
// step. The same audio of one task is recognized once.
func (s Service) AgentSpeech(ctx context.Context, uid string, in cutjob.AgentSpeech) (cutjob.AgentTranscript, error) {
	out := cutjob.AgentTranscript{Task: in.Task}
	at, step, index, err := s.onDemand(uid, in.Task, "cut.asr", "get_transcript", ErrNoSpeech)
	if err != nil {
		return out, err
	}
	duration := cutjob.WAVDuration(in.Audio)
	if duration <= 0 || duration > 601000000 || len(in.Audio) > 20<<20 {
		return out, cutjob.ErrAgentRequest
	}
	audio := fmt.Sprintf("%x", sha256.Sum256(in.Audio))
	key := "asr:" + audio
	if ok, err := s.stored(in.Task, uid, key, &out); err != nil || ok {
		return out, err
	}
	reg, gate := s.Prices.Registry, s.Prices.Gateway
	ctx, release, err := s.holdRunning(ctx, uid, in.Task, at)
	if err != nil {
		return out, err
	}
	defer release()
	// Checked while the task is held: parallel requests cannot slip past.
	if err := s.speechAllowed(at, audio, duration); err != nil {
		return out, err
	}
	input := cutjob.Input{Project: at.task.ProjectID, Rev: at.task.ProjectRev, Audio: in.Audio, Sources: []cutjob.Source{{ID: "audio", Kind: "audio", Duration: duration}}}
	var result cutjob.Result
	took, err := s.attempt(at, step, index, step.Primary, func(a *catalog.Attempt) (err error) {
		a.Quantity = (duration + 59999999) / 60000000 * membership.MicrocreditScale
		a.Speech, a.SpeechUs = audio, duration
		if err := reg.SaveAttempt(in.Task, *a); err != nil {
			return err
		}
		result, err = gate.InvokeFrozen(ctx, in.Task, step, step.Primary, input, nil, a)
		return err
	})
	if err != nil {
		return out, err
	}
	out.Segments, out.Text = cutjob.Timed(result)
	body, err := s.sealJSON(in.Task, uid, out)
	if err != nil {
		return out, err
	}
	if err = reg.SaveTurn(in.Task, uid, key, "cut.asr", took.Milliseconds(), body); errors.Is(err, catalog.ErrConflict) {
		return out, s.endedAs(in.Task, uid)
	}
	return out, err
}
