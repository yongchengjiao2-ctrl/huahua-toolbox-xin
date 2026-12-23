package cut

import (
	"context"

	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"unicode/utf8"

	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cutjob"
	"huahua-toolbox/core-engine/internal/planquote"
)

// Only hashes and receipts persist between confirmation and recovery.
// Neither the prompt nor the proxy is written to the order index.
type designBinding struct {
	Feature, InputHash, Digest, ResultDigest string
	Rev, ImportedRev                         int64
}

func (a sfxInput) soundPlan(c *AICatalog) (catalog.ClientPlan, bool) {
	if a.DesignVersion != "" && c.Version == a.DesignVersion && c.Release != nil && !c.Release.Restricted && c.ConfigOwner != "" && !c.Offline && !c.BillingLocked && c.Release.Revision > 0 && validRelease(c.Release) {
		for _, p := range c.Release.Plans {
			if p.Hash == a.ServiceID && p.FeatureID == "cut.sfx."+a.Mode && (a.Mode == "text" || a.Mode == "video") && len(p.Rates) == 1 && p.Rates[0].FeatureID == p.FeatureID {
				return p, true
			}
		}
	}
	return catalog.ClientPlan{}, false
}

func (e *Engine) designInput(ctx context.Context, p *Project, a sfxInput) (cutjob.Input, error) {
	var in cutjob.Input
	if err := a.validate(p); err != nil {
		return in, err
	}
	// Bind the requested timecode, exact composite bytes, duration and user direction.
	// No paths, source names, original audio, project script or unrelated clips.
	data, _, err := e.sfxInputMedia(ctx, p, a)
	if err != nil {
		return in, err
	}
	if len(data) > 22<<20 || a.Mode == "video" && (len(data) == 0 || a.DurationUs < 4*Second) {
		return in, errors.New("静音视频需为 4–60 秒且不超过 22 MiB")
	}
	id := fmt.Sprintf("design-%d", a.StartUs)
	return cutjob.Input{Project: p.ID, Rev: p.Rev, Script: a.Prompt, SoundVideo: data,
		Sources: []cutjob.Source{{ID: id, Kind: a.Mode, Duration: a.DurationUs}},
		Clips:   []cutjob.Clip{{ID: id, Kind: a.Mode, MediaID: id, Duration: a.DurationUs}}}, nil
}

func (e *Engine) publishedSoundQuote(ctx context.Context, ss sfxSession, p *Project, a sfxInput, plan catalog.ClientPlan, dir string) (sfxQuote, error) {
	var q sfxQuote
	in, err := e.designInput(ctx, p, a)
	if err != nil {
		return q, err
	}
	version, features := ClientProfile()
	hash := cutjob.Hash(in)
	dimensions := planquote.Dimensions{DurationUs: a.DurationUs, SourceDurationUs: a.DurationUs, TimelineDurationUs: a.DurationUs}
	body := map[string]any{"projectId": p.ID, "projectRev": p.Rev, "soundDesign": true, "soundBatchSize": a.BatchSize, "hash": plan.Hash, "inputHash": hash,
		"characters": utf8.RuneCountInString(in.Script), "durationUs": a.DurationUs, "sourceDurationUs": a.DurationUs, "timelineDurationUs": a.DurationUs,
		"client": map[string]any{"version": version, "schema": 1, "features": features}}
	var price planquote.TaskQuote
	if !ss.matches(e.AI) {
		return q, ErrNeedLogin
	}
	if err = ss.postPath(ctx, "POST", "/task-quotes", body, &price); err != nil {
		return q, err
	}
	if !ss.matches(e.AI) || !e.AI.matchesRuntime(price) || price.Final < 0 || price.QuoteID == "" || len(price.RequestDigest) != 64 || plan.Pricing != nil && planquote.Validate(plan, dimensions, price) != nil || plan.Pricing == nil && (len(price.Lines) != 1 || price.Lines[0].FeatureID != plan.FeatureID || price.Lines[0].Final != price.Final) {
		return q, errors.New("声音方案报价与发布版本不一致")
	}
	q = sfxQuote{ID: price.QuoteID, Max: price.Final, Estimate: price.Final, Expires: mustJSON(price.ExpiresAt)}
	if !q.valid() {
		return q, errors.New("声音报价过期")
	}
	a.QuoteID = q.ID
	a.RequestID = ""
	rec := sfxRecord{Digest: sfxHash(a), Tracks: 1, Quote: q, Published: &designBinding{Feature: plan.FeatureID, InputHash: hash, Digest: price.RequestDigest, Rev: p.Rev}}
	path := filepath.Join(dir, "quote-"+sfxHash(q.ID)+".json")
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		return q, errors.New("重复报价标识")
	}
	return q, rec.save(path)
}

func (e *Engine) publishedSoundRun(ctx context.Context, ss sfxSession, p *Project, a sfxInput, rec *sfxRecord, created bool, dir, path, index string, jobPath func(string) string) (any, error) {
	b := rec.Published
	id := rec.Result.ID
	if created {
		if _, ok := a.soundPlan(e.AI.Catalog(false)); !ok {
			return nil, errChanged
		}
		in, err := e.designInput(ctx, p, a)
		if err != nil {
			return nil, err
		}
		now, err := e.GetProject(p.ID)
		if err != nil || now.Rev != a.Rev || !ss.matches(e.AI) || !rec.Quote.valid() || cutjob.Hash(in) != b.InputHash {
			return nil, errChanged
		}
		if err = (sfxRequestIndex{p.ID, rec.Quote.ID}).bind(index); err != nil {
			return nil, err
		}
		if err = rec.save(path); err != nil {
			return nil, err
		}
		var receipt struct {
			Task      string `json:"taskId"`
			Confirmed *int64 `json:"confirmedMicros"`
		}
		confirm := map[string]any{"quoteId": rec.Quote.ID, "requestId": rec.RequestID, "requestDigest": b.Digest, "acceptedMicros": rec.Quote.Max}
		if err = ss.postPath(ctx, "POST", "/task-confirmations", confirm, &receipt); err != nil {
			return nil, err
		}
		id = receipt.Task
		if id == "" || receipt.Confirmed == nil || *receipt.Confirmed != rec.Quote.Max {
			return nil, errors.New("积分冻结情况还没核对清楚，请先看「积分与账号」的明细")
		}
		rec.Result = sfxResult{ID: id, Status: "pending", Outputs: []sfxOutput{}}
		if err = rec.save(path); err != nil {
			return nil, err
		}
		if err = rec.save(jobPath(id)); err != nil {
			return nil, err
		}
		if !ss.matches(e.AI) {
			return nil, ErrNeedLogin
		}
		// One invocation per bound task. Lost responses are recovered by task ID only.
		var out cutjob.Output
		if err = ss.postPath(ctx, "POST", "/task-run", cutjob.Request{Task: id, Input: in}, &out); err == nil {
			if !b.matches(out, p.ID, id) {
				return nil, errChanged
			}
			b.ResultDigest = cutjob.Hash(out)
			if err = rec.save(path); err != nil {
				return nil, err
			}
		}
		return rec.Result, nil
	}
	if id == "" {
		return nil, errors.New("积分冻结情况还没核对清楚，先不要重复提交")
	}
	if rec.Result.Status == "ready" && rec.complete(p) || rec.Result.Status == "failed" {
		return rec.Result, nil
	}
	if b.ImportedRev == 0 {
		var out cutjob.Output
		if err := ss.postPath(ctx, "POST", "/task-result", map[string]string{"taskId": id}, &out); err != nil {
			return rec.soundProgress(ctx, ss, p.ID, path)
		}
		if !b.matches(out, p.ID, id) || b.ResultDigest != "" && b.ResultDigest != cutjob.Hash(out) || !ss.matches(e.AI) {
			return nil, errChanged
		}
		b.ResultDigest = cutjob.Hash(out)
		tracks, err := e.sfxImport(ctx, p.ID, dir, id, []sfxAudio{{Name: "声音设计", MIME: "audio/wav", Data: out.Result.Audio}})
		if err != nil {
			return nil, err
		}
		now, err := e.GetProject(p.ID)
		if err != nil || now.Rev <= b.Rev || now.FindMedia(tracks[0].MediaID) == nil {
			return nil, errChanged
		}
		b.ImportedRev = now.Rev
		rec.Result.Outputs = tracks
		if err = rec.save(path); err != nil {
			return nil, err
		}
	}
	if !ss.matches(e.AI) {
		return nil, ErrNeedLogin
	}
	var ack struct {
		Applied bool   `json:"applied"`
		Charged *int64 `json:"chargedMicros"`
	}
	if err := ss.postPath(ctx, "POST", "/task-applied", cutjob.Ack{Task: id, Project: p.ID, Rev: b.ImportedRev, Digest: b.ResultDigest}, &ack); err != nil || !ack.Applied {
		return nil, errors.New("素材已导入，正在确认扣费")
	}
	settled := rec.Quote.Max
	if ack.Charged != nil {
		if *ack.Charged < 0 || *ack.Charged > rec.Quote.Max {
			return nil, errors.New("扣费和你确认的金额对不上，请联系站长核对")
		}
		settled = *ack.Charged
	}
	rec.Result.Status = "ready"
	rec.Result.Settled = settled
	return rec.Result, rec.save(path)
}
func (b *designBinding) matches(out cutjob.Output, project, id string) bool {
	return out.Task == id && out.Project == project && out.Rev == b.Rev && out.InputHash == b.InputHash && out.Result.Feature == b.Feature && len(out.Result.Audio) > 0
}
func (rec *sfxRecord) soundProgress(ctx context.Context, ss sfxSession, project, path string) (any, error) {
	var after int64
	for {
		var feed struct {
			Events []catalog.CutEvent `json:"events"`
			Cursor int64              `json:"cursor"`
			More   bool               `json:"more"`
		}
		if err := ss.postPath(ctx, "GET", fmt.Sprintf("/task-progress?projectId=%s&after=%d", url.QueryEscape(project), after), nil, &feed); err != nil {
			return nil, err
		}
		for _, ev := range feed.Events {
			if ev.Task != rec.Result.ID || ev.Bill == nil || ev.State == "applied" {
				continue
			}
			if ev.Bill.Net < 0 || ev.Bill.Net > rec.Quote.Max {
				return nil, errors.New("声音任务结算金额异常")
			}
			rec.Result.Status = "failed"
			rec.Result.Settled = ev.Bill.Net
			rec.Result.Error = "任务已终止，请核对订单"
			return rec.Result, rec.save(path)
		}
		if !feed.More || feed.Cursor <= after {
			return rec.Result, nil
		}
		after = feed.Cursor
	}
}
