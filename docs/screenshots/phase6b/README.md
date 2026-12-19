# Phase 6 alpha.3 PTY captures

These raw ANSI terminal captures were recorded from the alpha.3 candidate
binary running the 50-cluster synthetic demo in a 120×40 pseudo-terminal.

- [`fleet-alpha3-120x40.ansi`](fleet-alpha3-120x40.ansi) shows the synthetic,
  read-only Fleet screen.
- [`flexible-target-alpha3-120x40.ansi`](flexible-target-alpha3-120x40.ansi)
  records F3 navigation into Scheduler and keyboard selection of the
  experimental flexible-target profile. It shows advisory planning only; the
  interactive runtime-admission simulation remains available only for EDF.

The flexible-target profile describes its 80% policy-interval target and
experimental coverage/deadline-risk tradeoff. It does not claim a completion
guarantee or execute backup or restore operations.
