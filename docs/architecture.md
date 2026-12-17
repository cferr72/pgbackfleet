# Architecture

```mermaid
flowchart LR
  Y[Versioned fleet YAML] --> V[Strict config validation]
  V --> C[Explicit collection service]
  C --> L[Local pgBackRest info adapter]
  C --> S[OpenSSH strict-host-key adapter]
  L --> N[Metadata normalization]
  S --> N
  F[Offline fixture] --> N
  N --> P[Policy evidence]
  N --> H[(SQLite history, opt-in writes)]
  H --> E[Repository-scoped duration estimates]
  V --> B[Configured scenario builder]
  E --> B
  B --> EDF[EDF scheduler]
  EDF --> SIM[Execution admission simulation]
  P --> T[TUI and CLI]
  H --> T
  EDF --> T
  SIM --> T
```

Live collection is explicitly selected through `collect` or `tui --live`. TUI startup without this flag performs no network operation. Collection output is normalized before policy evaluation; a failed refresh can retain a previous observation with a stale marker. History inspection uses SQLite read-only mode; ingestion is a distinct, explicit operation. The scheduler consumes explicit capacities, policy deadlines and duration evidence. Synthetic scenarios are used by the demo and synthetic comparison commands only.
