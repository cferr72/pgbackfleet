# Disposable metadata experiment log

**Date:** 2026-12-16. **Container image:** `postgres:19.0` (Debian 13, pulled/preexisting image digest recorded during environment inspection: `sha256:4ea94de574c17f0372722806c949757050fbb1cd7648410fe45d6bba275cc00e`). **Installed package:** pgBackRest `2.60.1-1.pgdg13+1`; `pgbackrest --version` returned `pgBackRest 2.60.1`. **PostgreSQL:** 19.0, disposable PGDATA `/tmp/pgdata`, 16MiB WAL segment size, port 55432. **Repositories:** fresh `/tmp/repo1`, `/tmp/repo2`; only `experiments/metadata/out` was bind-mounted to the research workspace. Container `--rm`; no access to other containers or data.

Actual command sequence (run as postgres unless package install): `initdb --wal-segsize=16`; enable WAL archiving with a pgBackRest archive command; `stanza-create`; create/populate synthetic table; `backup --repo=1 --type=full --expire-auto=n`; mutate rows; differential and incremental backup with `--expire-auto=n`; `info --repo=1 --output=json`; `verify --repo=1`; full backup with `--repo=2 --expire-auto=n`; `info --output=json` across repositories. All completed successfully.

Captured output: `out/version.txt`, `out/info-repo1.json`, `out/info-all.json`, `out/info-summary.json`, `out/initdb.log`, `out/archive-config.log`. Actual JSON fields include `name`, `repo[].key/status`, `db[].system-id/version/repo-key`, `backup[].type/label/prior/reference/lsn/archive/timestamp/error/info/backrest.version`, `archive[].id/min/max`, and lock status. Full/diff/incr chain showed `prior=null`, full label as diff parent, then diff label as incremental parent; repo key associates backup with target repository. `info` contains per-repository status, but range endpoints alone do not enumerate every segment.

Earlier disposable attempts stopped at (1) invalid double-quote config syntax, (2) `ALTER SYSTEM` disallowed in a multi-statement transaction, and (3) pgBackRest trying default PostgreSQL port 5432. Each was corrected; every failed container used `--rm` and wrote no PGDATA outside its disposable filesystem. We did not simulate a failed backup, WAL gap or timeline change. `verify` success was observed for repo1, but no restore was attempted; therefore no VERIFIED PITR outcome.


## Additional disposable capture: PostgreSQL 17 / pgBackRest 2.58.0

**Date:** 2026-12-16. **Image:** local `pgbackrest-postgres:latest`, digest `sha256:47c5edf433e730ecccc215a153d85304ee198ca6dc0bee5a08645b9cc3478f30`; PostgreSQL `17.10-1.pgdg13+1`; pgBackRest `2.58.0`; 16MiB WAL segments. The image was already present locally. A `docker run --rm --network none --user postgres` container had no host mounts and was discarded after capture.

The isolated experiment initialized a fresh cluster, configured a repository and archive command, ran stanza-create and one full backup inside the disposable container, then captured `info --output=json` to `out/info-pg17-pgbackrest-2.58.0.json`. No restore ran. Product code does not contain or call stanza-create or backup.

An initial attempt had malformed PostgreSQL quoting and a subsequent attempt omitted `archive_mode`; both failed inside removed containers and produced no fixture. The corrected run captured one full backup with `database.id=1`, `system-id=7719934268734152720`, PostgreSQL major 17, pgBackRest 2.58.0, valid archive endpoints, timestamp, sizes, null prior/reference, and status code 0.

A separate disposable run confirmed that `--log-level-file=off --log-level-console=off` still emits JSON for `info --output=json` (838 bytes in that sample). This verifies output is not silenced by the adapter's logging override. The adapter uses the same command path; a fake-process test covers argv and separate streams. The binary still has not been run against a host config or an actual repository.
