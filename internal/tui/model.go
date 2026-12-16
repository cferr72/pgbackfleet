package tui

import (
	"fmt"
	"os"
	"sort"
	"strings"
)

// FleetRow is the presentation projection used by the TUI; it does not expose
// executable pgBackRest actions or infrastructure handles.
type FleetRow struct{ Host, Site, Cluster, Stanza, Repository, PG, Latest, Chain, Policy, Freshness, Criticality string }
type Model struct {
	Rows                          []FleetRow
	Screen                        string
	Cursor, Width, Height, Offset int
	Filter, Sort, Group           string
	Help, Quit, Color             bool
	Horizon                       string
}

func New(rows []FleetRow) Model {
	return Model{Rows: append([]FleetRow(nil), rows...), Screen: "Fleet", Width: 120, Height: 40, Sort: "host", Group: "host", Horizon: "24h", Color: os.Getenv("NO_COLOR") == ""}
}
func (m Model) Visible() []FleetRow {
	rows := make([]FleetRow, 0, len(m.Rows))
	q := strings.ToLower(m.Filter)
	for _, r := range m.Rows {
		if q == "" || strings.Contains(strings.ToLower(strings.Join([]string{r.Host, r.Site, r.Cluster, r.Stanza, r.Repository, r.Policy, r.Criticality, r.Chain, r.Freshness}, " ")), q) {
			rows = append(rows, r)
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		switch m.Sort {
		case "cluster":
			return a.Cluster < b.Cluster
		case "repository":
			return a.Repository < b.Repository
		case "policy":
			return a.Policy < b.Policy
		default:
			return a.Host < b.Host
		}
	})
	return rows
}
func (m *Model) UpdateKey(key string) {
	switch key {
	case "q":
		m.Quit = true
	case "?":
		m.Help = !m.Help
	case "j", "down":
		m.Cursor++
	case "k", "up":
		if m.Cursor > 0 {
			m.Cursor--
		}
	case "right":
		m.Offset += 12
	case "left":
		if m.Offset > 0 {
			m.Offset -= 12
		}
	case "1", "F1":
		m.Screen = "Fleet"
	case "2", "F2":
		m.Screen = "Backups"
	case "3", "F3":
		m.Screen = "Scheduler"
	case "4", "F4":
		m.Screen = "Resources"
	case "5", "F5":
		m.Screen = "History"
	case "6", "F6":
		m.Screen = "Policy"
	case "7", "F7":
		m.Screen = "PITR"
	case "8", "F8":
		m.Screen = "Diagnostics"
	case "s":
		switch m.Sort {
		case "host":
			m.Sort = "cluster"
		case "cluster":
			m.Sort = "repository"
		case "repository":
			m.Sort = "policy"
		default:
			m.Sort = "host"
		}
		m.Cursor = 0
	case "g":
		switch m.Group {
		case "host":
			m.Group = "site"
		case "site":
			m.Group = "cluster"
		case "cluster":
			m.Group = "repository"
		case "repository":
			m.Group = "policy"
		case "policy":
			m.Group = "criticality"
		case "criticality":
			m.Group = "resource group"
		default:
			m.Group = "host"
		}
	case "h":
		switch m.Horizon {
		case "24h":
			m.Horizon = "7d"
		case "7d":
			m.Horizon = "30d"
		default:
			m.Horizon = "24h"
		}
	}
	rows := m.Visible()
	if m.Cursor >= len(rows) {
		m.Cursor = max(0, len(rows)-1)
	}
}
func (m Model) View() string {
	var b strings.Builder
	title := "pgBackFleet 0.4.0-dev  |  SYNTHETIC DEMO"
	if len(m.Rows) == 0 {
		title = "pgBackFleet 0.4.0-dev  |  CONFIGURED OFFLINE OBSERVATIONS"
	}
	if strings.HasPrefix(m.Filter, "\x00") {
		m.Filter = ""
	}
	b.WriteString(title + "\n")
	b.WriteString("Fleet  Backups  Scheduler  Resources  History  Policy  PITR  Diagnostics\n")
	b.WriteString(strings.Repeat("─", max(20, m.Width)) + "\n")
	b.WriteString("SCREEN: " + m.Screen)
	if m.Filter != "" {
		b.WriteString("   filter: " + m.Filter)
	}
	b.WriteString("   group: " + m.Group + "   sort: " + m.Sort + "\n")
	switch m.Screen {
	case "Fleet":
		b.WriteString("HOST       CLUSTER      STANZA      REPO      PG       LATEST       CHAIN          POLICY    FRESHNESS\n")
		rows := m.Visible()
		limit := max(1, m.Height-9)
		for i := 0; i < len(rows) && i < limit; i++ {
			r := rows[i]
			mark := " "
			if i == m.Cursor {
				mark = ">"
			}
			line := fmt.Sprintf("%s%-10s %-12s %-10s %-9s %-8s %-12s %-14s %-8s %s", mark, r.Host, r.Cluster, r.Stanza, r.Repository, r.PG, r.Latest, r.Chain, r.Policy, r.Freshness)
			if m.Offset < len(line) {
				line = line[m.Offset:]
			}
			if len(line) > m.Width {
				line = line[:m.Width]
			}
			b.WriteString(line + "\n")
		}
		if len(rows) == 0 {
			b.WriteString("No observations match. Missing evidence is UNKNOWN, never healthy.\n")
		}
		b.WriteString(fmt.Sprintf("\n%d clusters shown   Horizontal offset %d   Current row is advisory metadata only.\n", len(rows), m.Offset))
	case "Detail":
		rows := m.Visible()
		if len(rows) > 0 {
			r := rows[min(m.Cursor, len(rows)-1)]
			b.WriteString(fmt.Sprintf("Cluster %s / host %s / site %s\nRepository %s · PostgreSQL %s · stanza %s\nLatest backup: %s\nChain: %s · policy: %s · observation: %s\nPress Esc to return. Missing evidence is UNKNOWN.\n", r.Cluster, r.Host, r.Site, r.Repository, r.PG, r.Stanza, r.Latest, r.Chain, r.Policy, r.Freshness))
		}
	case "Backups":
		b.WriteString("Backup labels, type, start/stop, duration, DB/repo size, archive IDs and scoped references.\nDependency tree:  FULL 20261210-020000F\n                 └─ DIFF 20261211-020000D\n                    ├─ INCR 20261211-080000I\n                    └─ INCR 20261211-140000I\nReferences are repository scoped. Metadata consistency does not establish recoverability.\n")
	case "Scheduler":
		b.WriteString("SIMULATION ONLY · no schedule execution\nHorizon: " + m.Horizon + "  Strategy: EDF with simulated runtime resource admission\nPlanned starts differ from simulated actual starts; token limits are configured assumptions.\nRequired jobs: FULL / DIFF / INCR    Priorities and deadlines from advisory policy inputs\nOverlapping cron: conflicts   Staggered cron: static   Resource-aware EDF: plan   EDF + simulated admission: overrun-aware\nDelayed jobs, infeasible obligations, policy violations and recommendation explanations appear here.\n")
	case "Resources":
		b.WriteString("Configured token capacities and planned use (not measured bandwidth, CPU or IOPS)\nHOST / EXECUTION HOST / CLUSTER / REPOSITORY / STORAGE GROUP / NETWORK GROUP / EXTERNAL RESERVED\nBottlenecks and saturated periods are synthetic planning assumptions; select a resource to inspect consumers.\n")
	case "History":
		b.WriteString("SQLite history · provenance · observed/imported timestamps · source ID · estimator · sample count\nDuration and size trends: ▂▃▅▆▃   uncertainty: HIGH (synthetic evidence)\nSynthetic and measured history stay explicitly labeled. Filter: cluster / repository / type.\n")
	case "Policy":
		b.WriteString("Policy requirements: repository, FULL / DIFF / INCR freshness, latest freshness, observation freshness.\nSubstitution: configured FULL/DIFF/INCR-satisfies-latest flags only. Upcoming deadlines and violations remain inspectable.\n")
	case "PITR":
		b.WriteString("WAL continuity: NOT EVALUATED\nRepository integrity: NOT VERIFIED\nRecovery demonstrated: NO\nPITR coverage: UNKNOWN\nMetadata ranges and timelines are reported as evidence only; extrema do not prove continuity.\n")
	case "Diagnostics":
		b.WriteString("Collection failures · stale observations · metadata/reference errors · identity conflicts\nPolicy violations · missing config/history · infeasible schedules · invalid simulation inputs\nNo pgBackRest log evidence is fabricated.\n")
	}
	if m.Help {
		b.WriteString("\nHELP: 1-8/F1-F8 screens  ↑/↓ or j/k move  / search  s sort  g grouping  h horizon  ←/→ scroll  ? help  q quit\n")
	}
	b.WriteString("\nF1 Fleet F2 Backups F3 Scheduler F4 Resources F5 History F6 Policy F7 PITR F8 Diagnostics   ? Help   q Quit\nREAD ONLY · OFFLINE FIRST · NO OPERATIONAL ACTIONS\n")
	if !m.Color {
		return b.String()
	}
	return "\x1b[36m" + b.String() + "\x1b[0m"
}
func DemoRows(n int) []FleetRow {
	rows := make([]FleetRow, n)
	for i := range rows {
		freshness := "fresh"
		chain := "CONSISTENT"
		policy := "PASS"
		if i%17 == 0 {
			freshness = "STALE"
		}
		if i%23 == 0 {
			chain = "UNKNOWN"
		}
		if i%19 == 0 {
			policy = "FAIL"
		}
		rows[i] = FleetRow{Host: fmt.Sprintf("db%02d", i%20+1), Site: fmt.Sprintf("site-%d", i%4+1), Cluster: fmt.Sprintf("cluster-%03d", i+1), Stanza: fmt.Sprintf("pg-%03d", i+1), Repository: fmt.Sprintf("repo-%d", i%3+1), PG: fmt.Sprintf("%d", 15+i%5), Latest: fmt.Sprintf("%dh", (i%72)+1), Chain: chain, Policy: policy, Freshness: freshness, Criticality: []string{"high", "medium", "low"}[i%3]}
	}
	return rows
}
