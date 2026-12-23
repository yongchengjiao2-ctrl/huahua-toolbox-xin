package configdraft

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/planquote"
	"log"
	"time"
)

func (s Service) flag(t membership.CutTaskBinding, reason string) {
	if err := s.Prices.Registry.FlagCut(t.TaskID, t.UserID, reason); err != nil {
		log.Print("剪辑对账登记失败 ", t.TaskID)
	}
}

// Only skip a verified ledger after both durable writes have succeeded.
// This cache belongs to one sweep loop and is discarded on restart.
func (s Service) StartCutRecovery() {
	s.Prices.Gateway.BindRuntime(func(uid string) bool {
		return s.cutAccess(uid, s.Prices.Members.PricingAccount(uid, time.Now())).Allowed
	}, func() { s.RecoverCuts(time.Now(), false) })
	s.Prices.Gateway.BindSkillUsage(s.Prices.Registry, s.Prices.Members)
	verified := map[string]string{}
	s.Prices.Registry.RunCutRecovery(func(now time.Time, boot bool) {
		s.recoverCuts(now, boot, verified)
	})
}
func (s Service) RecoverCuts(now time.Time, boot bool) {
	s.recoverCuts(now, boot, nil)
}
func (s Service) recoverCuts(now time.Time, boot bool, verified map[string]string) {
	for _, t := range s.Prices.Members.CutBindings() {
		if t.Settlement.LedgerID != "" && verified[t.TaskID] == t.Settlement.LedgerID {
			continue
		}
		if err := s.reconcile(t, now, boot); err != nil {
			log.Print("剪辑结算待复核 ", t.TaskID)
		} else if verified != nil && t.Settlement.LedgerID != "" {
			verified[t.TaskID] = t.Settlement.LedgerID
		}
	}
}

// appliedRevision accepts what a delivery may report. A multi-turn plan runs
// many steps and planning may record notes, so any later revision is genuine.
func appliedRevision(t membership.CutTaskBinding, e catalog.CutEvent, rev int64) bool {
	if e.Turns > 0 && t.FeatureID == agentFeature {
		return rev > t.ProjectRev
	}
	return validAppliedRevision(t, rev)
}

func (s Service) ReconcileCut(uid, id string) error {
	t, ok := s.Prices.Members.CutTask(uid, id)
	if !ok {
		return ErrTask
	}
	return s.reconcile(t, time.Now(), false)
}

// SQLite owns delivery, the wallet owns the final posting. Replay each boundary
// independently so a restart never has to repeat a provider call.
func (s Service) reconcile(t membership.CutTaskBinding, now time.Time, boot bool) (err error) {
	reg := s.Prices.Registry
	id, uid := t.TaskID, t.UserID
	defer func() {
		if err != nil {
			s.flag(t, "结算或流水同步异常")
		}
	}()
	e, err := reg.CutCheckpoint(id, uid, t.ConfigHash, t.ProjectID, t.FeatureID, t.Final)
	if err != nil {
		return err
	}
	if t.Settlement.LedgerID != "" && t.Settlement.Outcome != e.State {
		return ErrTask
	}
	if e.Bill != nil {
		if t.Settlement.LedgerID == "" {
			t, _ = s.Prices.Members.CutTask(uid, id)
		}
		if t.Settlement.LedgerID != e.Bill.Ledger || t.Settlement.Outcome != e.State || t.Settlement.Charged != e.Bill.Net || t.Settlement.Released != e.Bill.Released {
			return ErrTask
		}
		return nil
	}
	stop := ""
	if (e.State == "confirmed" || e.State == "running" || e.State == "queued" || e.State == "ready") && (t.RuntimeRev != 0 || s.Prices.Gateway != nil) && !s.TaskAllowed(t) {
		stop = "interrupted"
	} else {
		switch e.State {
		case "confirmed":
			if now.Sub(t.ConfirmedAt) < 30*time.Minute {
				return nil
			}
			stop = "timed_out"
		case "queued", "running":
			if e.Turns > 0 {
				// Between turns nothing runs here. The desktop resumes after a
				// restart of either side, only an abandoned task expires.
				if now.Sub(e.Idle()) < agentIdle {
					return nil
				}
				stop = "timed_out"
			} else if boot {
				stop = "interrupted"
			} else if now.Sub(time.UnixMilli(e.Started)) >= 15*time.Minute {
				stop = "timed_out"
			} else {
				return nil
			}
		case "ready":
			if now.Sub(time.UnixMilli(e.At)) < 24*time.Hour {
				return nil
			}
			stop = "expired"
		case "applied":
			if e.Feature != t.FeatureID || !appliedRevision(t, e, e.Applied) || e.Digest == "" || e.Total != e.Done || (e.Total > 0 && e.Micros != t.Final) {
				return ErrTask
			}
		case "failed", "cancelled", "expired", "timed_out", "interrupted":
		default:
			return ErrTask
		}
	}
	if stop != "" {
		if err = reg.StopStaleCut(id, uid, e.State, stop); err == catalog.ErrConflict {
			return nil
		} else if err != nil {
			return err
		}
		e.State = stop
	}
	reason := ""
	switch e.State {
	case "timed_out", "expired", "interrupted":
		reason = "超时或中断，核对交付及渠道成本"
	case "failed", "cancelled":
		if e.Done > 0 {
			reason = "部分完成，核对渠道成本"
		} else if e.Step != "" {
			reason = "模型调用没有交付结果，请核对费用"
		}
	}
	if reason != "" {
		if err = reg.FlagCut(id, uid, reason); err != nil {
			return err
		}
	}
	var bill membership.CutSettlement
	if e.State == "applied" && (e.Feature == "cut.tts" || e.Feature == "cut.sfx.text" || e.Feature == "cut.sfx.video") {
		full, ok := s.Prices.Members.CutTask(uid, id)
		var price TaskPrice
		if !ok || fmt.Sprintf("%x", sha256.Sum256([]byte(full.PriceJSON))) != t.RequestDigest || json.Unmarshal([]byte(full.PriceJSON), &price) != nil {
			return ErrTask
		}
		if price.Retail == nil || price.Retail.Unit != "second" {
			bill, err = s.Prices.Members.FinalizeCut(uid, id, e.State)
		} else {
			if len(price.Lines) == 0 || e.AudioUs > price.Lines[0].DurationUs {
				return ErrTask
			}
			net, calcErr := planquote.AudioCharge(price.Retail.SecondMicros, e.AudioUs)
			if t.RuntimeMode == "test" {
				net = 0
			}
			if calcErr != nil || net > t.Final {
				return ErrTask
			}
			bill, err = s.Prices.Members.FinalizeAudioCut(uid, id, net, e.AudioUs)
		}
	} else {
		bill, err = s.Prices.Members.FinalizeCut(uid, id, e.State)
	}
	if err != nil {
		return err
	}
	return reg.PublishCutBill(id, uid, e.State, catalog.CutBill{Ledger: bill.LedgerID, Net: bill.Charged, Released: bill.Released, At: bill.At.UnixMilli()})
}
