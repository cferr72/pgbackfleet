package tui

import (
	"context"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"pgbackfleet/internal/app"
	"pgbackfleet/internal/history"
	"pgbackfleet/internal/metadata"
)

type taskRegistry struct {
	mu      sync.Mutex
	next    uint64
	closed  bool
	cancels map[uint64]context.CancelFunc
	started map[uint64]bool
	wg      sync.WaitGroup
}

func newTaskRegistry() *taskRegistry {
	return &taskRegistry{cancels: map[uint64]context.CancelFunc{}, started: map[uint64]bool{}}
}
func (r *taskRegistry) start() (uint64, context.Context, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return 0, nil, false
	}
	r.next++
	id := r.next
	ctx, cancel := context.WithCancel(context.Background())
	r.cancels[id] = cancel
	return id, ctx, true
}
func (r *taskRegistry) begin(id uint64) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || r.cancels[id] == nil {
		return false
	}
	r.started[id] = true
	r.wg.Add(1)
	return true
}
func (r *taskRegistry) finish(id uint64) {
	r.mu.Lock()
	cancel := r.cancels[id]
	delete(r.cancels, id)
	started := r.started[id]
	delete(r.started, id)
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if started {
		r.wg.Done()
	}
}
func (r *taskRegistry) cancel(id uint64) {
	if r == nil {
		return
	}
	r.mu.Lock()
	c := r.cancels[id]
	r.mu.Unlock()
	if c != nil {
		c()
	}
}
func (r *taskRegistry) shutdown() {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.closed = true
	for _, c := range r.cancels {
		c()
	}
	r.mu.Unlock()
	r.wg.Wait()
}

type scheduleResultMsg struct {
	id       uint64
	snapshot ScheduleSnapshot
	err      error
}

type startLiveRefreshMsg struct{}
type historyCheckResultMsg struct{ issues []string }
type periodicRefreshMsg struct{ id uint64 }
type liveRefreshResultMsg struct {
	id     uint64
	report app.Report
	err    error
}
type liveRefreshProgressMsg struct {
	id       uint64
	progress app.Progress
}

// checkHistory runs the integrity check of the loaded history. It is a task, so
// quitting interrupts it before the database is closed.
func (m Model) checkHistory() tea.Cmd {
	if m.Dataset == nil || !m.Dataset.HistoryCheckPending || m.tasks == nil {
		return nil
	}
	tasks, store := m.tasks, m.Dataset.Store
	return func() tea.Msg {
		id, ctx, ok := tasks.start()
		if !ok {
			return nil
		}
		defer tasks.finish(id)
		if !tasks.begin(id) {
			return nil
		}
		issues := historyIssues(ctx, store)
		if ctx.Err() != nil {
			return nil
		}
		return historyCheckResultMsg{issues: issues}
	}
}

// updateDiagnostics collects the diagnostics of the current data and plan again.
func (m *Model) updateDiagnostics() {
	m.Dataset.Diagnostics = collectDiagnostics(m.Dataset, nil)
	m.Diagnostics = append([]Diagnostic(nil), m.Dataset.Diagnostics...)
	m.Diagnostics = append(m.Diagnostics, collectDiagnostics(nil, m.Schedule)...)
}

func (m *Model) beginRefresh() tea.Cmd {
	if !m.LiveEnabled || m.Dataset == nil || m.Dataset.Synthetic {
		m.RefreshError = "live refresh requires configured fleet mode and explicit --live"
		return nil
	}
	if m.tasks == nil {
		m.tasks = newTaskRegistry()
	}
	if m.RefreshTaskID != 0 || m.Refreshing {
		return nil
	}
	id, ctx, ok := m.tasks.start()
	if !ok {
		return nil
	}
	m.RefreshID, m.RefreshTaskID, m.refreshContext = id, id, ctx
	m.refreshEvents = make(chan app.Progress, 64)
	m.Refreshing, m.RefreshError, m.RefreshCompleted = true, "", 0
	m.RefreshTotal = 0
	for _, t := range m.Dataset.Config.Targets {
		m.RefreshTotal += len(t.Repositories)
	}
	d, ch := m.Dataset, m.refreshEvents
	previous := map[string][]metadata.Observation{}
	for _, tr := range d.Report.Targets {
		for _, o := range tr.Observations {
			key := tr.Target.ID + "/" + o.RepositoryID
			previous[key] = append(previous[key], o)
		}
	}
	run := func() tea.Msg {
		defer m.tasks.finish(id)
		if !m.tasks.begin(id) {
			return liveRefreshResultMsg{id: id, err: context.Canceled}
		}
		report, err := app.BuildContext(ctx, d.Config, app.Options{Live: true, MaxConcurrency: 4, PerHostConcurrency: 1, PreviousObservations: previous, OnProgress: func(p app.Progress) {
			select {
			case ch <- p:
			case <-ctx.Done():
			}
		}}, time.Now().UTC())
		return liveRefreshResultMsg{id: id, report: report, err: err}
	}
	return tea.Batch(run, watchLiveProgress(id, ctx, ch))
}

func (m *Model) schedulePeriodicRefresh() tea.Cmd {
	if !m.LiveEnabled || m.RefreshInterval <= 0 {
		return nil
	}
	delay := m.RefreshInterval
	if m.RefreshFailures > 0 {
		factor := 1 << min(m.RefreshFailures, 6)
		delay *= time.Duration(factor)
		if delay > time.Hour {
			delay = time.Hour
		}
	}
	m.RefreshTimerID++
	id := m.RefreshTimerID
	m.NextRefreshAt = time.Now().UTC().Add(delay)
	return tea.Tick(delay, func(time.Time) tea.Msg { return periodicRefreshMsg{id: id} })
}

func watchLiveProgress(id uint64, ctx context.Context, ch <-chan app.Progress) tea.Cmd {
	return func() tea.Msg {
		select {
		case <-ctx.Done():
			return liveRefreshProgressMsg{id: id}
		case p := <-ch:
			return liveRefreshProgressMsg{id: id, progress: p}
		}
	}
}

func (m *Model) beginSchedule() tea.Cmd {
	if m.Dataset == nil {
		return nil
	}
	if m.tasks == nil {
		m.tasks = newTaskRegistry()
	}
	m.cancelSchedule()
	id, ctx, ok := m.tasks.start()
	if !ok {
		return nil
	}
	m.Generation = id
	m.Calculating = true
	m.CalcError = ""
	m.Schedule = nil
	calc := *m.Dataset
	calc.Records = append([]history.Record(nil), m.Dataset.Records...)
	d := &calc
	h := horizonDuration(m.Horizon)
	return func() tea.Msg {
		defer m.tasks.finish(id)
		if !m.tasks.begin(id) {
			return scheduleResultMsg{id: id, err: context.Canceled}
		}
		snap, err := Calculate(ctx, d, h)
		snap.Generation = id
		return scheduleResultMsg{id, snap, err}
	}
}
func (m *Model) cancelSchedule() {
	if m.Calculating && m.tasks != nil {
		m.tasks.cancel(m.Generation)
		m.Generation++
		m.Calculating = false
		m.Schedule = nil
	}
}

func (m *Model) cancelRefresh() {
	if !m.Refreshing {
		return
	}
	if m.tasks != nil && m.RefreshTaskID != 0 {
		m.tasks.cancel(m.RefreshTaskID)
	}
	m.RefreshID = 0
	m.RefreshTaskID = 0
	m.Refreshing = false
	if m.Dataset != nil {
		for i := range m.Dataset.Report.Targets {
			tr := &m.Dataset.Report.Targets[i]
			if len(tr.Observations) == 0 {
				continue
			}
			tr.StaleRepositories = nil
			for _, o := range tr.Observations {
				tr.StaleRepositories = append(tr.StaleRepositories, o.RepositoryID)
			}
		}
		m.Rows = projectFleet(m.Dataset)
	}
}
func horizonDuration(s string) time.Duration {
	switch s {
	case "7d":
		return 7 * 24 * time.Hour
	case "30d":
		return 30 * 24 * time.Hour
	default:
		return 24 * time.Hour
	}
}
