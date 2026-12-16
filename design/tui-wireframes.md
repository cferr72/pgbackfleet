# TUI sketches

The TUI is a local Unix-socket client; collection/scheduling continue under systemd without it. Keep a minimum 80×24 layout, horizontal scrolling/column selection and plain CLI/JSON equivalents. Avoid running remote scans synchronously in a draw loop.

```text
Fleet  Hosts  Policies  PITR  Logs  Capacity  History           Observe
STATE HOST/CLUSTER STANZA REPO PG  FULL AGE DIFF AGE INCR AGE POLICY WAL  NEXT
WARN  db-a/ledger  ledger r1   19  2d        5h       8h        OK     OK   20:00
?     db-b/cards   cards  r2   17  8d        —        —         RISK   ?    --

Selected: db-b/cards   evidence 14:02Z   next action: inspect repository
Keys: / filter  Enter details  e explain  r refresh  q quit  ? help
```

```text
Schedule: 2 running / 6 limit                 snapshot 14:02Z
JOB        STATE        START ETA DURATION DUE IN  RESOURCE HOLD / REASON
full:a     RUNNING      13:42 14:50 68m      —     storage-a, repo-1
incr:b     DELAYED      14:10 14:24 14m      2h    shares network-b with full:a
```

All times timezone-aware; distinguish stale data from failures. Show evidence source, age and confidence on detail pane. Destructive commands remain absent. Match pgms only as a visual reference; verify GPL constraints before any code reuse.
