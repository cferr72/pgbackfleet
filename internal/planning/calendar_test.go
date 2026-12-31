package planning

import (
	"slices"
	"strings"
	"testing"
	"time"

	"pgbackfleet/internal/config"
	"pgbackfleet/internal/history"
	"pgbackfleet/internal/scheduler"
)

// The horizon covers Thursday 2026-12-31 to Wednesday 2027-01-06 in Vaduz.
var (
	calendarNow     = time.Date(2026, 12, 31, 11, 0, 0, 0, time.UTC)
	calendarHorizon = 6 * 24 * time.Hour
)

func calendarConfig(windows ...config.BackupWindow) config.Config {
	c := baseConfig()
	c.Policies["daily"] = config.Policy{FullMaxAge: "24h", FallbackDuration: "1h", TimeZone: "Europe/Vaduz"}
	c.Calendars = map[string]config.Calendar{
		"holidays": {Dates: []string{"2027-01-01", "2027-01-06"}, CompleteThrough: "2027-01-06"},
		"freeze":   {Dates: []string{"2027-01-04"}, CompleteThrough: "2027-12-31"},
	}
	c.BackupWindows = windows
	return c
}

func TestWindowsForAppliesWeekdaysAndCalendars(t *testing.T) {
	night := config.BackupWindow{Policy: "daily", Start: "22:00", End: "06:00"}
	with := func(days, except, only []string) config.BackupWindow {
		w := night
		w.Days, w.Except, w.Only = days, except, only
		return w
	}
	holidayDay := config.BackupWindow{Policy: "daily", Start: "08:00", End: "20:00", Only: []string{"holidays"}}
	for _, tc := range []struct {
		name    string
		windows []config.BackupWindow
		want    []string
	}{
		{"no keys", []config.BackupWindow{night}, []string{"12-31 22", "01-01 22", "01-02 22", "01-03 22", "01-04 22", "01-05 22"}},
		// Thursday's window reaches into the holiday and still applies.
		{"except", []config.BackupWindow{with(nil, []string{"holidays"}, nil)}, []string{"12-31 22", "01-02 22", "01-03 22", "01-04 22", "01-05 22"}},
		{"two except", []config.BackupWindow{with(nil, []string{"holidays", "freeze"}, nil)}, []string{"12-31 22", "01-02 22", "01-03 22", "01-05 22"}},
		{"only", []config.BackupWindow{holidayDay}, []string{"01-01 08", "01-06 08"}},
		{"two only", []config.BackupWindow{with(nil, nil, []string{"holidays", "freeze"})}, []string{"01-01 22", "01-04 22"}},
		{"days", []config.BackupWindow{with([]string{"sat", "sun"}, nil, nil)}, []string{"01-02 22", "01-03 22"}},
		{"days and except", []config.BackupWindow{with([]string{"thu", "fri", "mon"}, []string{"holidays"}, nil)}, []string{"12-31 22", "01-04 22"}},
		{"days and only", []config.BackupWindow{with([]string{"fri"}, nil, []string{"holidays"})}, []string{"01-01 22"}},
		{"windows add up", []config.BackupWindow{with([]string{"sat"}, nil, nil), holidayDay}, []string{"01-01 08", "01-02 22", "01-06 08"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			loc, err := time.LoadLocation("Europe/Vaduz")
			if err != nil {
				t.Fatal(err)
			}
			windows, err := windowsFor(calendarConfig(tc.windows...), "daily", loc, calendarNow, calendarHorizon)
			if err != nil {
				t.Fatal(err)
			}
			got := []string{}
			for _, w := range windows {
				got = append(got, w.Start.In(loc).Format("01-02 15"))
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("windows start at %v, want %v", got, tc.want)
			}
		})
	}
}

// 2026-03-29 is the Sunday on which 02:30 does not exist in Vaduz.
func TestWindowsForChecksLocalTimesOnlyOnApplicableDates(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Vaduz")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 3, 27, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		days    []string
		wantErr bool
	}{{[]string{"sat", "mon"}, false}, {[]string{"sat", "sun"}, true}} {
		c := calendarConfig(config.BackupWindow{Policy: "daily", Start: "02:30", End: "03:30", Days: tc.days})
		if _, err := windowsFor(c, "daily", loc, now, 72*time.Hour); (err != nil) != tc.wantErr {
			t.Errorf("days %v: error = %v, want error %t", tc.days, err, tc.wantErr)
		}
	}
}

// In Havana midnight does not exist on 2026-03-08: that Sunday starts at 01:00.
func TestWindowsForKeepsEveryDateWhenPlanningAtAMissingMidnight(t *testing.T) {
	loc, err := time.LoadLocation("America/Havana")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 3, 6, 0, 30, 0, 0, loc)
	c := calendarConfig(config.BackupWindow{Policy: "daily", Start: "12:00", End: "14:00", Days: []string{"sun"}})
	windows, err := windowsFor(c, "daily", loc, now, 96*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(windows) != 1 || !windows[0].Start.Equal(time.Date(2026, 3, 8, 12, 0, 0, 0, loc)) {
		t.Fatalf("windows = %+v, want Sunday 2026-03-08 12:00", windows)
	}
}

func TestBuildLeavesJobsUnscheduledWithoutAnApplicableWindow(t *testing.T) {
	c := calendarConfig(config.BackupWindow{Policy: "daily", Start: "22:00", End: "06:00", Days: []string{"wed"}})
	record := successfulRecord("east", "full", calendarNow.Add(-23*time.Hour), calendarNow)
	s, issues, err := Build(c, []history.Record{record}, calendarNow, 48*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	// An issue would make schedule validate fail, and there is no missing evidence.
	if len(issues) != 0 || len(s.Jobs) == 0 {
		t.Fatalf("issues=%+v jobs=%d", issues, len(s.Jobs))
	}
	for _, algorithm := range []scheduler.Algorithm{scheduler.EDF, scheduler.CadenceEDF, scheduler.BufferedCadenceEDF, scheduler.DependencyBackward, scheduler.FlexibleTarget, scheduler.LocalRepair, scheduler.FIFO, scheduler.LeastSlack} {
		plan, err := scheduler.Schedule(s, algorithm)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range plan.Decisions {
			if d.Scheduled || len(d.Reasons) == 0 {
				t.Errorf("%s: %s scheduled=%t start=%s reasons=%v", algorithm, d.JobID, d.Scheduled, d.Start, d.Reasons)
			}
		}
	}
}

func TestBuildReportsUnknownWhenACalendarEndsBeforeTheHorizon(t *testing.T) {
	window := config.BackupWindow{Policy: "daily", Start: "22:00", End: "06:00", Except: []string{"holidays"}}
	latest := config.Policy{LatestBackupMaxAge: "24h", FullSatisfiesLatest: true, FallbackDuration: "1h", TimeZone: "Europe/Vaduz"}
	// The horizon that ends at local midnight after the last covered date fits.
	covered := time.Date(2027, 1, 6, 23, 0, 0, 0, time.UTC).Sub(calendarNow)
	for _, tc := range []struct {
		name    string
		policy  *config.Policy
		horizon time.Duration
		age     time.Duration
		maxAge  string
		issues  int
	}{
		{"covered", nil, covered, 23 * time.Hour, "24h", 0},
		{"one minute more", nil, covered + time.Minute, 23 * time.Hour, "24h", 1},
		{"latest job", &latest, covered + time.Minute, 23 * time.Hour, "24h", 1},
		{"not due in the horizon", nil, covered + time.Minute, time.Hour, "720h", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := calendarConfig(window)
			policy := c.Policies["daily"]
			policy.FullMaxAge = tc.maxAge
			if tc.policy != nil {
				policy = *tc.policy
			}
			c.Policies["daily"] = policy
			s, issues, err := Build(c, []history.Record{successfulRecord("east", "full", calendarNow.Add(-tc.age), calendarNow)}, calendarNow, tc.horizon)
			if err != nil {
				t.Fatal(err)
			}
			if len(issues) != tc.issues {
				t.Fatalf("issues = %+v, want %d", issues, tc.issues)
			}
			if tc.issues > 0 && (issues[0].State != "UNKNOWN" || !strings.Contains(issues[0].Reason, `"holidays"`) || len(s.Jobs) != 0) {
				t.Fatalf("issue = %+v jobs = %d", issues[0], len(s.Jobs))
			}
		})
	}
}
