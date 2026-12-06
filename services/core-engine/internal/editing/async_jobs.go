package editing

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

// ============================================================================
// Multi-Tenant Async Batch Job Registry (Progress, Logs, Result, Cancellation)
// ============================================================================

type EditingAsyncJob struct {
	ID          string    `json:"id"`
	OwnerUserID string    `json:"ownerUserId"`
	Kind        string    `json:"kind"`   // first_frame | border_scan | workflow | roughcut | smart_mix | flexible_split
	Status      string    `json:"status"` // queued | running | completed | failed | cancelled
	Progress    int       `json:"progress"`
	Stage       string    `json:"stage"`
	CurrentItem string    `json:"currentItem,omitempty"`
	DoneItems   int       `json:"doneItems"`
	TotalItems  int       `json:"totalItems"`
	Logs        []string  `json:"logs,omitempty"`
	Result      any       `json:"result,omitempty"`
	Error       string    `json:"error,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`

	cancel context.CancelFunc
}

type asyncJobRegistry struct {
	mu   sync.Mutex
	jobs map[string]*EditingAsyncJob
}

var (
	serviceJobRegMu sync.Mutex
	serviceJobRegs  = make(map[*Service]*asyncJobRegistry)
)

func (s *Service) jobRegistry() *asyncJobRegistry {
	serviceJobRegMu.Lock()
	defer serviceJobRegMu.Unlock()
	reg, ok := serviceJobRegs[s]
	if !ok {
		reg = &asyncJobRegistry{jobs: make(map[string]*EditingAsyncJob)}
		serviceJobRegs[s] = reg
	}
	return reg
}

func (s *Service) StartAsyncJob(userID, kind, initialStage string, runner func(ctx context.Context, update func(progress int, stage, currentItem string, done, total int, logLine string)) (any, error)) (*EditingAsyncJob, error) {
	if _, err := s.sandbox.UserRoot(userID); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	now := time.Now()
	job := &EditingAsyncJob{
		ID:          "ejob_" + newHexID(7),
		OwnerUserID: userID,
		Kind:        strings.TrimSpace(kind),
		Status:      "running",
		Progress:    0,
		Stage:       defaultText(initialStage, "正在启动任务…"),
		Logs:        []string{},
		CreatedAt:   now,
		UpdatedAt:   now,
		cancel:      cancel,
	}

	reg := s.jobRegistry()
	reg.mu.Lock()
	// Keep registry bounded to latest 100 jobs
	if len(reg.jobs) >= 100 {
		var oldestID string
		var oldestTime time.Time
		for id, j := range reg.jobs {
			if j.Status != "running" && (oldestID == "" || j.UpdatedAt.Before(oldestTime)) {
				oldestID = id
				oldestTime = j.UpdatedAt
			}
		}
		if oldestID != "" {
			delete(reg.jobs, oldestID)
		}
	}
	reg.jobs[job.ID] = job
	snap := cloneAsyncJob(job)
	reg.mu.Unlock()

	updateFn := func(progress int, stage, currentItem string, done, total int, logLine string) {
		reg.mu.Lock()
		defer reg.mu.Unlock()
		if progress >= 0 {
			if progress > 100 {
				progress = 100
			}
			job.Progress = progress
		}
		if strings.TrimSpace(stage) != "" {
			job.Stage = stage
		}
		if currentItem != "" {
			job.CurrentItem = currentItem
		}
		if total > 0 {
			job.TotalItems = total
		}
		if done >= 0 {
			job.DoneItems = done
		}
		if strings.TrimSpace(logLine) != "" {
			job.Logs = append(job.Logs, logLine)
			if len(job.Logs) > 200 {
				job.Logs = job.Logs[len(job.Logs)-200:]
			}
		}
		job.UpdatedAt = time.Now()
	}

	go func() {
		defer cancel()
		res, err := runner(ctx, updateFn)
		reg.mu.Lock()
		defer reg.mu.Unlock()
		job.UpdatedAt = time.Now()
		if errors.Is(err, context.Canceled) || ctx.Err() == context.Canceled {
			job.Status = "cancelled"
			job.Stage = "任务已手动取消"
			if err != nil {
				job.Error = err.Error()
			}
			return
		}
		if err != nil {
			job.Status = "failed"
			job.Error = err.Error()
			job.Stage = "任务执行失败"
			return
		}
		job.Status = "completed"
		job.Progress = 100
		job.Stage = "任务已完成"
		job.Result = res
	}()

	return snap, nil
}

func (s *Service) GetAsyncJob(userID, jobID string) (*EditingAsyncJob, error) {
	if _, err := s.sandbox.UserRoot(userID); err != nil {
		return nil, err
	}
	reg := s.jobRegistry()
	reg.mu.Lock()
	defer reg.mu.Unlock()
	job, ok := reg.jobs[strings.TrimSpace(jobID)]
	if !ok {
		return nil, ErrProjectNotFound
	}
	if job.OwnerUserID != userID {
		return nil, ErrProjectForbidden
	}
	return cloneAsyncJob(job), nil
}

func (s *Service) ListAsyncJobs(userID, kind string) ([]*EditingAsyncJob, error) {
	if _, err := s.sandbox.UserRoot(userID); err != nil {
		return nil, err
	}
	reg := s.jobRegistry()
	reg.mu.Lock()
	defer reg.mu.Unlock()
	wantKind := strings.TrimSpace(kind)
	var out []*EditingAsyncJob
	for _, j := range reg.jobs {
		if j.OwnerUserID != userID {
			continue
		}
		if wantKind != "" && j.Kind != wantKind {
			continue
		}
		out = append(out, cloneAsyncJob(j))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (s *Service) CancelAsyncJob(userID, jobID string) (*EditingAsyncJob, error) {
	if _, err := s.sandbox.UserRoot(userID); err != nil {
		return nil, err
	}
	reg := s.jobRegistry()
	reg.mu.Lock()
	defer reg.mu.Unlock()
	job, ok := reg.jobs[strings.TrimSpace(jobID)]
	if !ok {
		return nil, ErrProjectNotFound
	}
	if job.OwnerUserID != userID {
		return nil, ErrProjectForbidden
	}
	if job.cancel != nil && job.Status == "running" {
		job.cancel()
		job.Status = "cancelled"
		job.Stage = "正在中止任务…"
		job.UpdatedAt = time.Now()
	}
	return cloneAsyncJob(job), nil
}

func cloneAsyncJob(j *EditingAsyncJob) *EditingAsyncJob {
	cp := *j
	cp.cancel = nil
	if len(j.Logs) > 0 {
		cp.Logs = make([]string, len(j.Logs))
		copy(cp.Logs, j.Logs)
	}
	return &cp
}
