package cut

import (
	"context"
	"errors"
	"time"
)

// A proposal can outlive the login or test window which created it. Recheck
// the same uncharged availability endpoint before committing a dialog plan.
func (e *Engine) dialogMayRun(id string) error {
	e.mu.Lock()
	base := context.Background()
	owner := ""
	if p := e.plans[id]; p != nil {
		owner = p.dialogOwner
		if p.directContext != nil {
			base = p.directContext
		}
	}
	e.mu.Unlock()
	if owner == "" {
		return nil
	}
	login, err := e.AI.currentDialogLogin()
	if err != nil || login.owner() != owner {
		return errors.New("工具箱账号已切换，请重新发送指令")
	}
	return e.checkDialogAccess(base, login)
}

// Local instructions don't call an inference model. They still use exactly
// the same tester/entitlement check as applying a server-generated plan.
func (e *Engine) checkDialogAccess(base context.Context, login soundSession) error {
	_, err := e.readDialogAccess(base, login)
	return err
}
func (e *Engine) readDialogAccess(base context.Context, login soundSession) (dialogAvailability, error) {
	ctx, cancel := context.WithTimeout(base, 9*time.Second)
	defer cancel()
	var status dialogAvailability
	if err := e.AI.dialogRequest(ctx, login, nil, &status); err != nil {
		return status, err
	}
	if !status.Ready {
		return status, errors.New("该账号的对话改片权限已变更，请刷新后重试")
	}
	return status, nil
}

func (e *Engine) enqueueDialogExport(plan *EditPlan, project *Project, deferred ...ExportOptions) {
	var id string
	var err error
	opts := deferred
	if len(opts) == 0 {
		opts = planExports(plan)
	}
	if len(opts) != 1 || e.Export == nil || !e.FFmpeg.Available {
		err = errors.New("无法启动导出，请检查本机导出组件")
	} else {
		var job *ExportJob
		job, err = e.Export.enqueueSnapshot(project, plan.Source, opts[0])
		if err == nil {
			id = job.ID
		}
	}
	e.mu.Lock()
	plan.ExportJobID = id
	if err != nil {
		plan.ExportError = err.Error()
		if len(plan.Steps) == 1 {
			plan.Status = "failed"
			plan.Error = err.Error()
			plan.Steps[0].Status = "failed"
			plan.Steps[0].Error = err.Error()
		}
	}
	e.mu.Unlock()
	e.publishPlan(plan.ID, plan.ProjectID)
}

func dialogResolution(value string) string {
	if value == "" || value == "source" {
		return "工程分辨率"
	}
	return value + "P"
}

// "仅应用" keeps the requested export as a separate, one-shot choice. The
// confirmed render must belong to the same owner and the committed edit.
func (e *Engine) confirmDialogExport(id string) error {
	if err := e.dialogMayRun(id); err != nil {
		return err
	}
	e.mu.Lock()
	plan := e.plans[id]
	if plan == nil || plan.Status != "done" || plan.ExportLater == "" || plan.deferred == nil || plan.dialogOwner == "" {
		e.mu.Unlock()
		return errors.New("该方案没有待确认的导出任务")
	}
	p := e.projects[plan.ProjectID]
	if p == nil || plan.Undone || p.Rev != plan.deferredRev || e.planRun[plan.ProjectID] != nil {
		e.mu.Unlock()
		return errors.New("时间线已变化，请重新发送导出指令")
	}
	saved := cloneProject(p)
	opts := *plan.deferred
	plan.DialogExport = true
	plan.ExportLater = ""
	plan.deferred = nil
	e.mu.Unlock()
	e.enqueueDialogExport(plan, saved, opts)
	return nil
}
