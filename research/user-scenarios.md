# Synthetic user scenarios

All names, hosts, schedules and policies are fictitious. These environments represent research targets, not employer configurations.

## Small: one DBA

- 3 Linux hosts, 5 clusters/stanzas, one repository, existing cron/systemd timers.
- Needs: last successful full/diff/incr, WAL freshness, config/repo drift, next backup and explanation in one terminal view.
- Main risk: introducing a daemon is more work than cron. Observe mode has value only if it detects policy drift and missing evidence without asking for write access.

## Medium: shared platform

- 20 hosts, 50 clusters/stanzas, three repositories, multiple DBAs and automation owners.
- Synthetic group layout: storage A used by 12 hosts, storage B by 8; network egress A shared by 18 clusters; repository R1 shared by 25 clusters.
- Needs: avoid overlap, enforce criticality/windows, reconcile several existing timers, retain audit of decisions, show who owns resource labels.
- Main risk: host-only limits miss shared SAN/network contention and uncoordinated backup invocations.

## Enterprise: multi-site

- 100 hosts, 250 clusters, 10 repositories, multiple sites, shared NAS/object storage/WAN, Patroni and multiple scheduling platforms.
- Example policies: critical systems with 7d full, 24h diff, 5m RPO intent, 30d retention target; lower tier with wider windows. These are illustrative and do not establish recovery guarantees.
- Needs: site/network/storage resource groups, repo-specific evidence, RBAC and audit export, stale source visibility, HA membership changes, bounded collection cost, staged onboarding.
- Main risk: a central scheduler adds blast radius, secret exposure and duplicate-run risk; not viable without ownership/fencing across all schedulers.

## User and adoption gates

1. DBA can reconcile reported status to source command/repo evidence.
2. Platform team can explicitly map shared resource groups; unknown groups remain unknown.
3. Security team approves read-only credential model before daemon access.
4. Existing schedule owners agree to an Observe/Recommend trial without disabling jobs.
5. Mode C is rejected until shared invocation control, lease behavior and outcome reconciliation pass fault tests.
