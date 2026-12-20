package main

import (
	"context"
	"fmt"
	"sync"
	"time"

	"noduno/internal/actions"
	"noduno/internal/capabilities"
	"noduno/internal/operations"
	"noduno/internal/protocol"
)

type bulkState = operations.State

const (
	statePending     bulkState = operations.StatePending
	stateValidating  bulkState = operations.StateValidating
	stateQueued      bulkState = operations.StateQueued
	stateRunning     bulkState = operations.StateRunning
	stateSucceeded   bulkState = operations.StateSucceeded
	stateFailed      bulkState = operations.StateFailed
	stateTimedOut    bulkState = operations.StateTimedOut
	stateCancelled   bulkState = operations.StateCancelled
	stateSkipped     bulkState = operations.StateSkipped
	stateUnsupported bulkState = operations.StateUnsupported
)

type bulkHandler func(ctx context.Context, b *dashboard, d protocol.Device, params map[string]string) (string, error)

type bulkAction struct {
	actions.ActionDef
	Handler bulkHandler
}

type bulkTargetResult struct {
	Device   protocol.Device
	State    bulkState
	Message  string
	Output   string
	Started  time.Time
	Duration time.Duration
	Attempts int
}

type bulkCounts struct {
	Total, Succeeded, Failed, Running, Pending, Skipped, Unsupported int
}

type bulkJob struct {
	ID       string
	Action   bulkAction
	Params   map[string]string
	Started  time.Time
	Finished time.Time
	Results  []*bulkTargetResult

	mu       sync.Mutex
	cancel   context.CancelFunc
	onUpdate func()
}

func (j *bulkJob) counts() bulkCounts {
	j.mu.Lock()
	defer j.mu.Unlock()
	c := bulkCounts{Total: len(j.Results)}
	for _, r := range j.Results {
		switch r.State {
		case stateSucceeded:
			c.Succeeded++
		case stateFailed, stateTimedOut, stateCancelled:
			c.Failed++
		case stateRunning:
			c.Running++
		case statePending, stateValidating, stateQueued:
			c.Pending++
		case stateSkipped:
			c.Skipped++
		case stateUnsupported:
			c.Unsupported++
		}
	}
	return c
}

func (j *bulkJob) overallStatus() string {
	c := j.counts()
	if c.Running > 0 || c.Pending > 0 {
		return fmt.Sprintf("Running (%d/%d done)", c.Succeeded+c.Failed+c.Skipped+c.Unsupported, c.Total)
	}
	if c.Failed == 0 && c.Unsupported == 0 && c.Skipped == 0 {
		return fmt.Sprintf("Succeeded (%d/%d)", c.Succeeded, c.Total)
	}
	if c.Succeeded == 0 && c.Failed > 0 {
		return fmt.Sprintf("Failed (%d failed)", c.Failed)
	}
	return fmt.Sprintf("Partial (%d ok, %d failed, %d skipped/unsupported)", c.Succeeded, c.Failed, c.Skipped+c.Unsupported)
}

func (j *bulkJob) Cancel() {
	j.mu.Lock()
	fn := j.cancel
	j.mu.Unlock()
	if fn != nil {
		fn()
	}
}

type bulkEngine struct {
	mu          sync.Mutex
	jobs        []*bulkJob
	concurrency int
	onChange    func()
}

func newBulkEngine() *bulkEngine {
	return &bulkEngine{concurrency: 6}
}

func (e *bulkEngine) validateTarget(b *dashboard, a bulkAction, d protocol.Device) (bulkState, string) {
	if a.RequireManage && !b.canManageDevice(d) {
		return stateSkipped, "Operator permission required"
	}
	if a.RequireOnline && !d.Online {
		return stateSkipped, "Device offline"
	}
	if a.RequiredCapability != "" {
		if !d.Online {
			return stateSkipped, "Device offline"
		}
		var caps []string
		if d.Report != nil {
			caps = d.Report.Capabilities
		}
		if ok, reason := capabilities.CheckCompatibility(a.RequiredCapability, d.OS, caps); !ok {
			return stateUnsupported, reason
		}
	}
	return stateQueued, "Queued"
}

func (e *bulkEngine) Start(b *dashboard, a bulkAction, targets []protocol.Device, params map[string]string) *bulkJob {
	cp := map[string]string{}
	for k, v := range params {
		cp[k] = v
	}
	results := make([]*bulkTargetResult, len(targets))
	for i, d := range targets {
		st, msg := e.validateTarget(b, a, d)
		results[i] = &bulkTargetResult{Device: d, State: st, Message: msg}
	}
	job := &bulkJob{
		ID:      protocol.NewID()[:8],
		Action:  a,
		Params:  cp,
		Started: time.Now(),
		Results: results,
	}
	e.mu.Lock()
	e.jobs = append([]*bulkJob{job}, e.jobs...)
	if len(e.jobs) > 50 {
		e.jobs = e.jobs[:50]
	}
	cb := e.onChange
	e.mu.Unlock()
	if cb != nil {
		cb()
	}
	e.executeTargets(b, job, results)
	return job
}

func (e *bulkEngine) RetryFailed(b *dashboard, job *bulkJob) {
	var retry []*bulkTargetResult
	job.mu.Lock()
	for _, r := range job.Results {
		if r.State == stateFailed || r.State == stateTimedOut || r.State == stateCancelled {
			st, msg := e.validateTarget(b, job.Action, r.Device)
			r.State = st
			r.Message = msg
			if st == stateQueued {
				retry = append(retry, r)
			}
		}
	}
	job.Finished = time.Time{}
	job.mu.Unlock()
	if len(retry) > 0 {
		e.executeTargets(b, job, retry)
	}
}

func (e *bulkEngine) executeTargets(b *dashboard, job *bulkJob, targets []*bulkTargetResult) {
	ctx, cancel := context.WithCancel(context.Background())
	job.mu.Lock()
	job.cancel = cancel
	job.mu.Unlock()

	notify := func() {
		job.mu.Lock()
		u := job.onUpdate
		job.mu.Unlock()
		if u != nil {
			u()
		}
		e.mu.Lock()
		c := e.onChange
		e.mu.Unlock()
		if c != nil {
			c()
		}
	}

	go func() {
		defer cancel()
		sem := make(chan struct{}, max(1, e.concurrency))
		var wg sync.WaitGroup
		for _, r := range targets {
			job.mu.Lock()
			st := r.State
			job.mu.Unlock()
			if st != stateQueued {
				continue
			}
			wg.Add(1)
			go func(res *bulkTargetResult) {
				defer wg.Done()
				select {
				case sem <- struct{}{}:
					defer func() { <-sem }()
				case <-ctx.Done():
					job.mu.Lock()
					res.State = stateCancelled
					res.Message = "Cancelled"
					job.mu.Unlock()
					notify()
					return
				}

				timeout := job.Action.Timeout()
				maxAttempts := max(1, job.Action.Retries+1)
				start := time.Now()
				job.mu.Lock()
				res.State = stateRunning
				res.Started = start
				res.Message = "Executing…"
				job.mu.Unlock()
				notify()

				var out string
				var err error
				for attempt := 1; attempt <= maxAttempts; attempt++ {
					job.mu.Lock()
					res.Attempts = attempt
					job.mu.Unlock()
					tctx, tcancel := context.WithTimeout(ctx, timeout)
					out, err = job.Action.Handler(tctx, b, res.Device, job.Params)
					tcancel()
					if err == nil || ctx.Err() != nil {
						break
					}
					if attempt < maxAttempts {
						select {
						case <-ctx.Done():
						case <-time.After(time.Second):
						}
					}
				}

				job.mu.Lock()
				res.Duration = time.Since(start)
				res.Output = out
				switch {
				case ctx.Err() != nil:
					res.State = stateCancelled
					res.Message = "Cancelled"
				case err != nil && err == context.DeadlineExceeded:
					res.State = stateTimedOut
					res.Message = "Timed out"
				case err != nil:
					res.State = stateFailed
					res.Message = err.Error()
				default:
					res.State = stateSucceeded
					if out != "" && len(out) <= 120 {
						res.Message = out
					} else {
						res.Message = "Completed"
					}
				}
				job.mu.Unlock()
				notify()
			}(r)
		}
		wg.Wait()
		job.mu.Lock()
		job.Finished = time.Now()
		job.mu.Unlock()
		notify()
	}()
}
