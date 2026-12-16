# Effort and maintenance estimates

Estimates assume one experienced PostgreSQL DBA who is learning or using Go, a focused single Linux distribution, public PostgreSQL/pgBackRest packages, no proprietary integration and no external product team. Ranges include design, implementation, docs and required tests; ±40% uncertainty before prototype acceptance.

| Scope | Engineering hours | Solo calendar time at 10h/week | Ongoing hours/year |
|---|---:|---:|---:|
| Read-only adapter + inventory + policy evaluator + CLI/JSON | 250–400 | 6–10 months | 120–220 |
| Add persistent history, evidence freshness, TUI | +120–220 | +3–6 months | +80–150 |
| Add scheduler simulator and Recommend mode | +180–300 | +4–8 months | +100–180 |
| Safe local execution / reconciliation | +250–400 | +6–10 months | +140–240 |
| Remote SSH, external jobs, security and enterprise hardening | +350–600 | +9–15 months | +180–350 |
| **Enterprise-grade cumulative** | **1,150–1,920** | **~2.2–3.7 years at 10 h/week** | **~620–1,140** |

The executive estimate 1,000–1,700h / 300–600h per year is a narrower solo-maintenance target excluding broad platform adapters, multi-node HA and full enterprise support; a production-quality product at the broader tested matrix may exceed it. This is a meaningful risk. If only nights/weekends are available, choose a 100–180h research simulator or an upstream contribution rather than a daemon.

Primary cost drivers: compatibility fixtures and CI across PG15–19 and pgBackRest releases; remote protocol/topology; uncertain job outcomes; test infrastructure; support/security responses; repository scans; OS packaging; TUI behavior; real-world policy variation. Community support and release engineering not included precisely.
