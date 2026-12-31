# Disposable SSH integration lab

This lab uses only local Docker containers and a Docker named volume. It builds PostgreSQL 15 and 17 Debian containers with the newest packaged pgBackRest and OpenSSH, creates two normal SSH endpoints and one deliberately slow endpoint, uses one shared physical repository volume with two logical repositories per host, seeds one stanza/backup per PostgreSQL instance and repository, pins the generated host keys, then runs `pgBackFleet collect` through SSH.

No production or employer infrastructure is contacted. `run.sh` creates throwaway keys and files under ignored `lab/state/`. Its `stanza-create` and `backup` commands run only inside these disposable containers to create test metadata. The pgBackFleet product still exposes only `pgbackrest info --output=json`.

```sh
./lab/run.sh
./lab/negative-cases.sh
```

`negative-cases.sh` exercises unreachable host, public-key authentication failure, host-key mismatch, a slow `pgbackrest info` wrapper with a one-second configured timeout, one invalid repository selector while other repositories remain collectable, and invalid JSON. Output caps and argument injection are tested by Go adapter tests. For a live schedule/history check, `run.sh` can be followed by:

```sh
ssh-add lab/state/id_ed25519
./pgbackfleet collect --config lab/state/fleet.yaml --ingest-history --history-db lab/state/history.sqlite
./pgbackfleet schedule recommend --config lab/state/fleet.yaml --history lab/state/history.sqlite
```

The key is only a disposable lab credential. Do not copy it into a real SSH agent. Stop and remove the containers and volume with `cd lab && docker compose down -v`; remove ignored local state with `rm -rf state` from this directory.

## Compatibility pairs

```sh
python3 lab/compat-matrix.py
python3 lab/compat-matrix.py --pair pg17-br2.58.0
```

`compat-matrix.py` tests the PostgreSQL and pgBackRest pairs listed at the top of the script, four at a time. Each pair gets its own container with an exact pgBackRest package version from the PostgreSQL package archive. The script makes a full, a differential and an incremental backup in repository 1 and a full backup in repository 2, collects them with `pgbackfleet collect` over SSH, checks each normalized field against the container, removes one WAL segment and checks that `collect --wal` names it, and requires a plan with scheduled jobs from the collected history. It is separate from `run.sh`: it uses other containers and random local ports, and `docker compose down` does not affect it.

Results and the raw `info` responses are in the ignored `lab/state/compat/`. Each run overwrites `results.json`. Containers are removed at the end of each pair; the `pgbackfleet-compat:pg*-br*` images stay for the next run. The first run downloads the images and packages and can take many minutes on a slow connection; with the images built, three pairs take about 25 seconds.
