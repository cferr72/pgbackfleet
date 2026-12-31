package app

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"pgbackfleet/internal/config"
	"pgbackfleet/internal/metadata"
	"pgbackfleet/internal/pgbr"
	"pgbackfleet/internal/policy"
	"pgbackfleet/internal/walcheck"
)

type liveTask struct {
	target config.Target
	repo   config.Repository
}
type liveResult struct {
	task         liveTask
	raw          []byte
	observations []metadata.Observation
	err          error
	ingestErr    error
	wal          *walcheck.Report
	startedAt    time.Time
	completedAt  time.Time
}

func collectLive(ctx context.Context, c config.Config, targets []config.Target, opt Options, now time.Time) (Report, error) {
	tasks := []liveTask{}
	for _, t := range targets {
		for _, r := range t.Repositories {
			if opt.Repository != "" && r.ID != opt.Repository {
				continue
			}
			tasks = append(tasks, liveTask{t, r})
		}
	}
	maxWorkers := opt.MaxConcurrency
	if maxWorkers <= 0 {
		maxWorkers = 4
	}
	if maxWorkers > len(tasks) {
		maxWorkers = len(tasks)
	}
	if maxWorkers < 1 {
		maxWorkers = 1
	}
	perHost := opt.PerHostConcurrency
	if perHost <= 0 {
		perHost = 1
	}
	hosts := map[string]config.Host{}
	for _, h := range c.Hosts {
		hosts[h.ID] = h
	}
	queues := map[string][]liveTask{}
	hostOrder := []string{}
	for _, t := range targets {
		if _, ok := queues[t.HostID]; !ok {
			hostOrder = append(hostOrder, t.HostID)
		}
		queues[t.HostID] = []liveTask{}
	}
	for _, task := range tasks {
		queues[task.target.HostID] = append(queues[task.target.HostID], task)
	}
	work := make(chan liveTask, maxWorkers)
	results := make(chan liveResult, maxWorkers)
	completed := 0
	var wg sync.WaitGroup
	for i := 0; i < maxWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for task := range work {
				started := time.Now().UTC()
				host := hosts[task.target.HostID]
				raw, err := collectOne(ctx, host, task.target, task.repo, opt)
				result := liveResult{task: task, raw: raw, err: err, startedAt: started, completedAt: time.Now().UTC()}
				if err == nil && opt.WALContinuity {
					report := checkWAL(ctx, host, task.target, task.repo, raw, opt)
					result.wal = &report
				}
				results <- result
			}
		}()
	}
	type key struct{ target, repo string }
	got := map[key]liveResult{}
	inFlight, rr := 0, 0
	activeByHost := map[string]int{}
	remaining := len(tasks)
	for remaining > 0 || inFlight > 0 {
		dispatched := false
		if ctx.Err() == nil && inFlight < maxWorkers && remaining > 0 {
			for n := 0; n < len(hostOrder); n++ {
				i := (rr + n) % len(hostOrder)
				hostID := hostOrder[i]
				if len(queues[hostID]) == 0 || activeByHost[hostID] >= perHost {
					continue
				}
				task := queues[hostID][0]
				queues[hostID] = queues[hostID][1:]
				activeByHost[hostID]++
				work <- task
				inFlight++
				remaining--
				rr = (i + 1) % len(hostOrder)
				dispatched = true
				break
			}
		}
		if dispatched {
			continue
		}
		if inFlight > 0 {
			x := <-results
			inFlight--
			activeByHost[x.task.target.HostID]--
			if x.err == nil {
				x = normalizeLiveResult(ctx, x, opt)
			} else {
				// SSH adapters may return capped stdout together with an error. The
				// bytes are not evidence and should not remain live for the fleet pass.
				x.raw = nil
			}
			got[key{x.task.target.ID, x.task.repo.ID}] = x
			completed++
			if opt.OnProgress != nil {
				opt.OnProgress(Progress{Completed: completed, Total: len(tasks), TargetID: x.task.target.ID, RepositoryID: x.task.repo.ID, Err: x.err})
			}
			continue
		}
		if ctx.Err() != nil {
			for _, hostID := range hostOrder {
				for _, task := range queues[hostID] {
					got[key{task.target.ID, task.repo.ID}] = liveResult{task: task, err: ctx.Err()}
					completed++
					if opt.OnProgress != nil {
						opt.OnProgress(Progress{Completed: completed, Total: len(tasks), TargetID: task.target.ID, RepositoryID: task.repo.ID, Err: ctx.Err()})
					}
				}
			}
			remaining = 0
		}
	}
	close(work)
	wg.Wait()
	reportNow := time.Now().UTC()
	report := Report{SchemaVersion: 1, FleetID: c.Fleet.ID, GeneratedAt: reportNow, State: policy.Pass}
	if ctx.Err() != nil {
		report.Cancelled = true
	}
	for _, target := range targets {
		for _, cl := range c.Clusters {
			if cl.ID == target.ClusterID {
				target.ClusterCriticality = cl.Criticality
				if target.SystemID == "" {
					target.SystemID = cl.SystemID
				}
				break
			}
		}
		tr := TargetReport{Target: target, State: policy.Unknown}
		for _, repo := range target.Repositories {
			if opt.Repository != "" && repo.ID != opt.Repository {
				continue
			}
			x, ok := got[key{target.ID, repo.ID}]
			if !ok {
				x = liveResult{task: liveTask{target, repo}, err: errors.New("collection cancelled")}
			}
			if x.err != nil {
				report.CollectionErrors = append(report.CollectionErrors, collectionError(target, repo, x, safeError(x.err)))
				if old := opt.PreviousObservations[target.ID+"/"+repo.ID]; len(old) > 0 {
					tr.Observations = append(tr.Observations, old...)
					tr.StaleRepositories = append(tr.StaleRepositories, repo.ID)
				}
				continue
			}
			if x.ingestErr != nil {
				report.CollectionErrors = append(report.CollectionErrors, CollectionError{TargetID: target.ID, RepositoryID: repo.ID, Message: "history ingestion failed"})
			}
			if x.wal != nil {
				tr.WALContinuity = append(tr.WALContinuity, *x.wal)
			}
			for _, o := range x.observations {
				o.CollectionStartedAt = x.startedAt
				o.CollectionCompletedAt = x.completedAt
				o.CollectionDuration = x.completedAt.Sub(x.startedAt)
				o.CollectionOutcome = "success"
				o.SourceID = collectionSourceID(target, repo, x)
				tr.Observations = append(tr.Observations, o)
			}
		}
		tr.Assessments = policy.Evaluate(target, c.Policies[target.Policy], tr.Observations, reportNow)
		tr.State = aggregate(tr.Assessments)
		report.Targets = append(report.Targets, tr)
		if rank(tr.State) > rank(report.State) {
			report.State = tr.State
		}
	}
	if len(report.CollectionErrors) > 0 && report.State != policy.Fail {
		report.State = policy.Unknown
	}
	return report, nil
}

// normalizeLiveResult converts one completed response before it is retained in
// the fleet result map. Raw payload storage is bounded by active workers and
// their result buffer, rather than by the total fleet size.
func normalizeLiveResult(ctx context.Context, x liveResult, opt Options) liveResult {
	observed := x.completedAt
	if observed.IsZero() {
		observed = time.Now().UTC()
	}
	if configured, ok := opt.ObservedAtByTarget[x.task.target.ID]; ok {
		observed = configured
	}
	obs, err := metadata.Normalize(x.raw, withRepository(x.task.target, x.task.repo), observed)
	if err != nil {
		x.raw = nil
		x.err = err
		return x
	}
	for _, o := range obs {
		if o.RepositoryID == x.task.repo.ID {
			x.observations = append(x.observations, o)
		}
	}
	if opt.OnCollected != nil {
		x.ingestErr = opt.OnCollected(ctx, x.task.target, x.task.repo, x.raw, observed)
	}
	x.raw = nil
	return x
}

func collectionSourceID(t config.Target, r config.Repository, x liveResult) string {
	return fmt.Sprintf("%s/%s/%s", t.ID, r.ID, x.completedAt.Format(time.RFC3339Nano))
}

func collectionError(t config.Target, r config.Repository, x liveResult, message string) CollectionError {
	return CollectionError{TargetID: t.ID, RepositoryID: r.ID, Message: message, StartedAt: x.startedAt, CompletedAt: x.completedAt, Duration: x.completedAt.Sub(x.startedAt), SourceID: collectionSourceID(t, r, x), Outcome: "error"}
}

// checkWAL lists the archive and reads info again, so that a change made in the
// meantime is noticed. A failure makes the result UNKNOWN; it is not a collection
// error, because the metadata was collected.
func checkWAL(ctx context.Context, h config.Host, t config.Target, r config.Repository, before []byte, opt Options) walcheck.Report {
	size, err := t.WALSegmentBytes()
	var report walcheck.Report
	var list, after []byte
	if err == nil {
		list, err = runReadOnly(ctx, h, t, r, opt, true)
	}
	if err == nil {
		after, err = collectOne(ctx, h, t, r, opt)
	}
	if err != nil {
		report = walcheck.NotEvaluated(t.Stanza, r.Index, size, before, "the check did not complete: "+safeError(err))
	} else {
		report = walcheck.Evaluate(t.Stanza, r.Index, size, before, list, after)
	}
	report.RepositoryID = r.ID
	return report
}

func collectOne(ctx context.Context, h config.Host, t config.Target, r config.Repository, opt Options) ([]byte, error) {
	return runReadOnly(ctx, h, t, r, opt, false)
}

// runReadOnly runs info, or the archive list, with the configured retries.
func runReadOnly(ctx context.Context, h config.Host, t config.Target, r config.Repository, opt Options, listArchive bool) ([]byte, error) {
	attempts := opt.Retries
	if attempts < 0 {
		attempts = 0
	}
	if attempts > 3 {
		attempts = 3
	}
	for attempt := 0; ; attempt++ {
		var out pgbr.Result
		var err error
		timeout := opt.TargetTimeout
		if h.Transport == "ssh" {
			adapter := pgbr.SSHAdapter{Binary: opt.SSHBinary, Timeout: timeout}
			if listArchive {
				out, err = adapter.ListArchive(ctx, h, t, r)
			} else {
				out, err = adapter.Info(ctx, h, t, r)
			}
		} else if h.Transport == "" || h.Transport == "local" {
			t.Executable = ""
			adapter := pgbr.Adapter{Timeout: timeout}
			if listArchive {
				out, err = adapter.ListArchive(ctx, t, r)
			} else {
				out, err = adapter.Info(ctx, t, r)
			}
		} else {
			return nil, fmt.Errorf("unsupported execution transport")
		}
		if err == nil {
			return out.Stdout, nil
		}
		if attempt >= attempts || ctx.Err() != nil {
			return nil, err
		}
		delay := time.Duration(1<<attempt) * 100 * time.Millisecond
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}
