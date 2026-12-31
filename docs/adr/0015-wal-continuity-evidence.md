# ADR 0015: WAL continuity as evidence

- Status: Accepted on 2026-12-31. Concerns open point OP-9.
- Context:
  - pgBackFleet shows the WAL range of each backup but does not check that the segments in it exist. Every view says that WAL continuity is not evaluated.
  - The only pgBackRest command it runs is `info`, which reports the lowest and highest segment of each archive and nothing in between.
  - A test in disposable containers removed one segment from the middle of an archive in a local repository, with pgBackRest 2.40, 2.45 and 2.60.2:

    | Command | Result with the segment missing |
    |---|---|
    | `info` | Output identical to the one before, byte for byte |
    | `verify` | Exit code 0, status `ok`, `missing: 0`; only the number of checked segments is lower |
    | `check` | Exit code 0. It also switched WAL and so archived a new segment, so it is not read-only |
    | `repo-ls --recurse` | The segment is absent from the list |

  - `verify` also reads the content of all files, which is far more work than a list of names.
- Decision:
  1. Read the names of the archived segments with `pgbackrest repo-ls archive/<stanza> --recurse --output=json`, for one repository at a time, through the same fixed-argument adapter, timeout and output limit as `info`. This becomes the second allowed pgBackRest command. There is still no generic command method.
  2. The check is off by default and requested explicitly for one collection (`collect --wal`). On object storage, listing costs requests and time, and a restricted SSH wrapper must be extended to allow the command.
  3. Evaluate two ranges for each backup:
     - **Backup range**: from its first to its last WAL segment, both from `info`. A backup needs all of them to be consistent.
     - **Following range**: from its last segment to the first gap, or to the newest segment on the same timeline.
  4. Report each range as one of:

     | State | Meaning |
     |---|---|
     | `PRESENT` | A file name exists for every segment |
     | `GAP` | At least one segment is absent; the first absent segment and their number are given |
     | `UNKNOWN` | It could not be evaluated; the reason is given |

  5. `PRESENT` says that names exist. It does not say that files are intact, that a restore works or that PITR is possible. PITR stays `UNKNOWN` and recovery stays not demonstrated.
  6. A gap in a following range is reported as a fact, not as an error. pgBackRest removes WAL between older backups on purpose when `repo-retention-archive` is set.
  7. The segment size decides which name comes next, and `info` does not report it. A new optional target key `wal_segment_size` defaults to 16 MiB. A segment name that is impossible for the configured size makes the result `UNKNOWN`.
  8. Only one timeline is followed. When a newer timeline exists, the range ends at the last segment of the timeline of the backup, and the report says so. The fork point is in the history file, whose content is not read.
  9. `info` runs before and after the list. If the backups or the lowest segment changed in between, for example through an `expire`, the result is `UNKNOWN`.
  10. Files ending in `.partial`, `.backup` and `.history` are not segments. Two files for one segment make the range that contains it `UNKNOWN`.
  11. The first version reports the result in the collection output and `explain`. It does not store it in the history database, and it does not change policy states or schedules.
- Rejected:
  - `info` alone: it cannot show a gap.
  - `verify`: it does not report the gap as an error, and it reads the whole repository.
  - `check`: it changes the archive.
  - Reading the repository directly: it would need storage credentials and a copy of the pgBackRest layout rules for each storage type.
  - Restore tests: they need space, a server and write access, and stay out of scope.
- Consequences:
  - The rule in [security and limitations](../security-and-limitations.md) that no archive scan is made changes, and must be updated with the implementation.
  - `repo-ls` is documented as an administration command, and no compatibility promise for its output is known. Unexpected output must give `UNKNOWN`. The [pair campaign](../compatibility-matrix.md#pair-campaign) must cover it.
  - One segment takes about 150 bytes of JSON, so the 16 MiB output limit is reached at roughly 110,000 segments, or 1.7 TiB of WAL before compression. Beyond the limit the result is `UNKNOWN`. Text output is shorter and can be chosen if this limit matters.
  - With a wrong `wal_segment_size`, a gap can be reported that does not exist. A real gap is not hidden when the configured size is the real one or smaller.
- Not verified: object storage, encrypted repositories, a separate repository host, asynchronous archiving, archives with several timelines, segment sizes other than 16 MiB, and the time needed for large archives.
- Tests: no gap, a gap in each range, a gap across a log file boundary, each segment size, several timelines, duplicate segments, ignored files, an `expire` during the check, output over the limit, an unsupported command, and identical output without `--wal`.
