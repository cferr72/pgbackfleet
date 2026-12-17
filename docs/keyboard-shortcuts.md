# Keyboard shortcuts

F1–F8 and 1–8 always switch among Fleet, Backups, Scheduler, Resources, History, Policy, PITR and Diagnostics. The active screen stays highlighted in the fixed footer at every supported width.

| Key | Action |
|---|---|
| Up/down or j/k | Move within the focused table, selector, filter, findings list, or detail viewport |
| Page Up/Page Down | Move by a viewport page |
| Home/End | Move to the first/last item or detail scroll boundary |
| Tab/Shift-Tab | Move focus between real controls on the active screen |
| Enter | Open the selected detail/control; Scheduler selects a job explanation; Resources opens a related job |
| Escape | Leave search/detail or return to Fleet |
| `/` | Start screen-local search on Fleet, History or Diagnostics; Enter applies it |
| `s` | Cycle Fleet sort order |
| `g` | Cycle Fleet grouping by host, site, cluster, repository, policy, criticality or resource group |
| `h` | Recalculate Scheduler/Resources horizon: 24h, 7d, 30d |
| `a` | Toggle History between selected and all fleet evidence |
| `f` | Cycle History backup type filter |
| `v` | Cycle Diagnostics severity filter |
| Left/right | Scroll the Scheduler/Resources timeline or horizontal table content |
| `r` | Refresh when live collection is enabled |
| Ctrl-C | Cancel live collection or an active schedule calculation |
| `T` | Cycle Dark, Light and Monochrome themes |
| `?` | Show contextual help |
| `q` | Quit |

Focus order is screen-local. Scheduler starts on strategy selection, then moves to job timeline, selected-job details and validation findings. Resources cycles resource list, strategy and related jobs. Diagnostics cycles severity, results, details and search.
