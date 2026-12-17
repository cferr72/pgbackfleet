package tui

import (
	"context"
	tea "github.com/charmbracelet/bubbletea"
	"sync"
	"time"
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
	d := m.Dataset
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
