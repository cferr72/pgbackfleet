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
)

type liveTask struct {
	target config.Target
	repo   config.Repository
}
type liveResult struct {
	task liveTask
	raw  []byte
	err  error
}

func collectLive(ctx context.Context, c config.Config, targets []config.Target, opt Options, now time.Time) (Report, error) {
	tasks := []liveTask{}
	for _, t := range targets {
		for _, r := range t.Repositories {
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
	semaphores := map[string]chan struct{}{}
	for _, t := range targets {
		if semaphores[t.HostID] == nil {
			semaphores[t.HostID] = make(chan struct{}, perHost)
		}
	}
	work := make(chan liveTask, len(tasks))
	for _, x := range tasks {
		work <- x
	}
	close(work)
	results := make(chan liveResult, len(tasks))
	var callbackMu sync.Mutex
	completed := 0
	var wg sync.WaitGroup
	for i := 0; i < maxWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for task := range work {
				select {
				case semaphores[task.target.HostID] <- struct{}{}:
				case <-ctx.Done():
					results <- liveResult{task: task, err: ctx.Err()}
					continue
				}
				raw, err := collectOne(ctx, hosts[task.target.HostID], task.target, task.repo, opt)
				<-semaphores[task.target.HostID]
				results <- liveResult{task: task, raw: raw, err: err}
				if opt.OnProgress != nil {
					callbackMu.Lock()
					completed++
					opt.OnProgress(Progress{Completed: completed, Total: len(tasks), TargetID: task.target.ID, RepositoryID: task.repo.ID, Err: err})
					callbackMu.Unlock()
				}
			}
		}()
	}
	go func() { wg.Wait(); close(results) }()
	type key struct{ target, repo string }
	got := map[key]liveResult{}
	for x := range results {
		got[key{x.task.target.ID, x.task.repo.ID}] = x
	}
	report := Report{SchemaVersion: 1, FleetID: c.Fleet.ID, GeneratedAt: now.UTC(), State: policy.Pass}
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
			x, ok := got[key{target.ID, repo.ID}]
			if !ok {
				x = liveResult{task: liveTask{target, repo}, err: errors.New("collection cancelled")}
			}
			if x.err != nil {
				report.CollectionErrors = append(report.CollectionErrors, CollectionError{TargetID: target.ID, RepositoryID: repo.ID, Message: safeError(x.err)})
				if old := opt.PreviousObservations[target.ID+"/"+repo.ID]; len(old) > 0 {
					tr.Observations = append(tr.Observations, old...)
					tr.StaleRepositories = append(tr.StaleRepositories, repo.ID)
				}
				continue
			}
			observed := now
			if v, ok := opt.ObservedAtByTarget[target.ID]; ok {
				observed = v
			}
			obs, err := metadata.Normalize(x.raw, withRepository(target, repo), observed)
			if err != nil {
				report.CollectionErrors = append(report.CollectionErrors, CollectionError{TargetID: target.ID, RepositoryID: repo.ID, Message: safeError(err)})
				if old := opt.PreviousObservations[target.ID+"/"+repo.ID]; len(old) > 0 {
					tr.Observations = append(tr.Observations, old...)
					tr.StaleRepositories = append(tr.StaleRepositories, repo.ID)
				}
				continue
			}
			if opt.OnCollected != nil {
				if ingestErr := opt.OnCollected(target, repo, x.raw, observed); ingestErr != nil {
					report.CollectionErrors = append(report.CollectionErrors, CollectionError{TargetID: target.ID, RepositoryID: repo.ID, Message: "history ingestion failed"})
				}
			}
			for _, o := range obs {
				if o.RepositoryID == repo.ID {
					tr.Observations = append(tr.Observations, o)
				}
			}
		}
		tr.Assessments = policy.Evaluate(target, c.Policies[target.Policy], tr.Observations, now)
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

func collectOne(ctx context.Context, h config.Host, t config.Target, r config.Repository, opt Options) ([]byte, error) {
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
			out, err = (pgbr.SSHAdapter{Binary: opt.SSHBinary, Timeout: timeout}).Info(ctx, h, t, r)
		} else if h.Transport == "" || h.Transport == "local" {
			t.Executable = ""
			out, err = (pgbr.Adapter{Timeout: timeout}).Info(ctx, t, r)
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
