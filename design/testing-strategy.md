# Testing strategy (future product)

| Layer | Coverage |
|---|---|
| Unit/property | Policy and backup-chain semantics; role/resource admission; time zones/windows/DST; stable schedule explanation; `pgBackRest info` fixtures v2.55–2.60; malformed/unknown JSON; resource invariants and random job graphs |
| Integration | Disposable PostgreSQL 15–19 + representative pgBackRest releases; one/multiple stanzas, repos, hosts, host/repo shared groups, full/diff/incr, archive and lock behavior; no live-system fixture |
| PITR | Continuous archive, deleted segment, timeline switch/history absent, backup dependency expires, wrong segment size, encrypted/inaccessible object; candidate restore in disposable target proves only exact tested target |
| Fault injection | SIGKILL daemon at every transition; SQLite crash/reopen; remote success with lost response, timeout before dispatch, SSH partition, stale lease, external backup/cron arrival, failover, repository full, unreadable log/rotated inode |
| Security | Fuzz YAML/JSON/log parser; argv injection; malicious paths/host labels; no secrets in logs/state; key/host mismatch; socket auth; permissions; audit tamper check |
| Scale | 10/100/1,000/10,000 synthetic jobs with deterministic seeds; measure scheduler latency, deadline misses, utilization, fairness, resource violations; include infeasible and ±runtime-error scenarios |

Future product release targets PostgreSQL 15,16,17,18,19 and current pgBackRest 2.60.1 plus a bounded prior set; exact support determined by CI availability. Do not claim compatibility solely from parsing current JSON. Patroni scenarios require leader switch during backup, role change and unknown outcome. Test against containers/VMs built only from public images/config and random data.
