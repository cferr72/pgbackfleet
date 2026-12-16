# TUI user guide

Launch an empty UNKNOWN-evidence view without arguments using `pgbackfleet tui`. Launch the synthetic offline fleet with `pgbackfleet tui --demo` or a 250-cluster fleet with `pgbackfleet tui --demo --clusters 250`. For configured inventory, use `pgbackfleet tui --config /path/to/fleet.yaml`. Configuration mode does not read fixtures, contact hosts, access repositories, or open SQLite; absent observations are UNKNOWN.

The Fleet screen shows explicitly labeled synthetic host, site, cluster, stanza, repository, PostgreSQL generation, latest-observation placeholder, chain status, policy status and freshness. Select a row with arrows or `j`/`k`, then Enter for the metadata detail projection. `/` begins a text filter; Enter accepts it and Escape cancels. `s` cycles sort keys, `g` cycles grouping labels, and left/right scroll horizontally. Search matches host, site, cluster, repository, policy, criticality and evidence status.

The other screens are navigation-ready Phase 4 review surfaces. Scheduler/resource/history views clearly identify simulation assumptions and unavailable data. They do not run a scheduler against infrastructure or collect history. The PITR screen always prints the four required unknown-evidence statements. Diagnostics does not invent pgBackRest logs.

The interface uses Bubble Tea's terminal event loop and size events. `NO_COLOR` disables ANSI colors. It requires a real interactive terminal; redirected stdin/stdout is not a supported full-screen session. Narrow terminals retain horizontal scrolling; very narrow text may be truncated by the terminal.
