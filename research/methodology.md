# Methodology

- Snapshot date: **2026-12-16 UTC**; current PostgreSQL stable major is 19, released 2026-11-19. Compatibility targets 15–19 mean current supported majors, not tested by this research.
- Evidence classes: `D` direct official behavior/docs; `S` pinned source/tests inspected; `C` competitor/vendor documentation; `U` user/community report; `I` inference; `H` unverified hypothesis. Every conclusion should retain one class.
- GitHub source claims cite immutable 40-character commits in `data/repositories.csv`; repositories were selected by relevant capability, not star count. No repository count was inflated with forks. Exact metadata is not recorded where an API response was unavailable.
- Current docs and repository pages can change. Source observations are tied to commit SHA; release/status observations are dated.
- Feature matrix uses `Implemented`, `Tested`, `Documented`, `Partial`, `Absent`, `Unknown`. `Absent` is only used where explicit docs/source indicate absence; `Unknown` means it was not proven.
- Competitor checks include native PostgreSQL, pgBackRest, Barman, monitoring, operators and generic schedulers. The relevant substitution question is total workflow, not whether a competitor has a product named “scheduler”.
- Synthetic environments only: 3/5/1, 20/50/3 and 100/250/10 hosts/clusters/repos, with fictitious shared resources and policies. No employer systems or data were accessed.
- No issues, pull requests, packages, or maintainer messages were created.
