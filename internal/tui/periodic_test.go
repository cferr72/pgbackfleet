package tui

import (
	"pgbackfleet/internal/app"
	"strings"
	"testing"
	"time"
)

func TestPeriodicRefreshIsOptInBackedOffAndNeverOverlaps(t *testing.T) {
	interval := 2 * time.Minute
	m := Model{LiveEnabled: true, RefreshInterval: interval, RefreshTimerID: 3, RefreshFailures: 2}
	cmd := m.schedulePeriodicRefresh()
	if cmd == nil || m.RefreshTimerID != 4 || m.NextRefreshAt.Before(time.Now().Add(3*interval)) {
		t.Fatalf("failure backoff/timer state missing: id=%d next=%s", m.RefreshTimerID, m.NextRefreshAt)
	}
	m.Refreshing, m.RefreshTaskID = true, 12
	updated, next := m.Update(periodicRefreshMsg{id: m.RefreshTimerID})
	m = updated.(Model)
	if next == nil || !m.Refreshing || m.RefreshTaskID != 12 {
		t.Fatalf("periodic timer overlapped active refresh: refreshing=%v task=%d", m.Refreshing, m.RefreshTaskID)
	}
	if strings.Contains(m.View(), "last refresh never") == false || strings.Contains(m.View(), "next refresh pending") {
		t.Fatal("last/next refresh times are not visible")
	}
}

func TestPeriodicRefreshBackoffCountsPartialCollectionFailure(t *testing.T) {
	failed := app.Report{CollectionErrors: []app.CollectionError{{TargetID: "t1", Outcome: "error"}}}
	if !refreshReportFailed(failed) {
		t.Fatal("partial collection failure must count toward periodic backoff")
	}
	if refreshReportFailed(app.Report{State: "PASS"}) {
		t.Fatal("successful complete refresh must not trigger backoff")
	}
}
