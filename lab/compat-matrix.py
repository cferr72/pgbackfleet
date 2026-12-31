#!/usr/bin/env python3
"""Test PostgreSQL and pgBackRest pairs over live SSH in disposable containers.

For each pair: build an image, create a full, differential and incremental
backup in repository 1 and a full backup in repository 2, collect them with
pgbackfleet over SSH, check every normalized field, remove one WAL segment and
require `collect --wal` to name it, and require a plan from the collected history. Only containers started by this run are removed.
"""

import argparse
import concurrent.futures
import json
import os
import pathlib
import re
import subprocess
import sys
import time


LAB = pathlib.Path(__file__).resolve().parent
STANZA = "compat"
EXPECTED_TYPES = {1: ["full", "diff", "incr"], 2: ["full"]}

# PostgreSQL major, pgBackRest Debian package version.
PAIRS = [
    ("14", "2.60.2-1.pgdg12+1"),
    ("15", "2.60.2-1.pgdg12+1"),
    ("16", "2.60.2-1.pgdg12+1"),
    ("17", "2.60.2-1.pgdg12+1"),
    ("18", "2.60.2-1.pgdg12+1"),
    ("19", "2.60.2-1.pgdg12+1"),
    ("16", "2.60.1-1.pgdg12+1"),
    ("18", "2.60.1-1.pgdg12+1"),
    ("19", "2.60.1-1.pgdg12+1"),
    ("17", "2.58.0-1.pgdg12+1"),
    ("17", "2.55.1-1.pgdg120+1"),
    ("16", "2.50-1.pgdg120+1"),
    ("15", "2.45-1.pgdg120+1"),
    ("15", "2.42-1.pgdg120+1"),
    ("14", "2.40-3.pgdg120+1"),
]

# Fields that must be present in every collected backup.
VALUE_FIELDS = (
    "type_state", "label_state", "start_state", "stop_state", "size_state",
    "repository_size_state", "repository_delta_state", "error_state",
    "archive_start_state", "archive_stop_state",
)


def pair_name(major, package):
    return f"pg{major}-br{package.split('-')[0]}"


def check_report(report, major, system_id):
    """Return the list of differences from a complete collection."""
    problems = [f"collection error: {error}" for error in report.get("collection_errors") or []]
    targets = report.get("targets") or []
    observations = {o.get("repo_index"): o for t in targets for o in t.get("observations") or []}
    if sorted(observations, key=str) != sorted(EXPECTED_TYPES, key=str):
        problems.append(f"repositories {sorted(observations, key=str)}, expected {sorted(EXPECTED_TYPES)}")
    for index, expected in EXPECTED_TYPES.items():
        observation = observations.get(index)
        if observation is None:
            continue
        where = f"repo{index}"
        if observation.get("repository_code") != 0:
            problems.append(f"{where}: repository_code={observation.get('repository_code')}")
        if observation.get("chain_state") != "CONSISTENT":
            problems.append(f"{where}: chain_state={observation.get('chain_state')}")
        backups = observation.get("backups") or []
        types = [backup.get("type") for backup in backups]
        if types != expected:
            problems.append(f"{where}: backup types {types}, expected {expected}")
        for backup in backups:
            name = f"{where} {backup.get('type')}"
            for field in VALUE_FIELDS:
                if backup.get(field) != "VALUE":
                    problems.append(f"{name}: {field}={backup.get(field)}")
            if backup.get("error") is not False:
                problems.append(f"{name}: error={backup.get('error')}")
            if backup.get("identity_state") != "SUFFICIENT":
                problems.append(f"{name}: identity_state={backup.get('identity_state')}")
            if backup.get("system_id") != system_id:
                problems.append(f"{name}: system_id={backup.get('system_id')}, expected {system_id}")
            if backup.get("pg_version") != major:
                problems.append(f"{name}: pg_version={backup.get('pg_version')}, expected {major}")
            if backup.get("type") in ("diff", "incr"):
                if not backup.get("prior_backup_id"):
                    problems.append(f"{name}: prior backup not resolved")
                if not backup.get("dependency_ids"):
                    problems.append(f"{name}: dependencies not resolved")
    return problems


def check_wal(report, missing=None):
    """Return the differences from a complete archive, or from one without the
    segment `missing` in repository 1."""
    problems = []
    checks = {w.get("repository_index"): w for t in report.get("targets") or [] for w in t.get("wal_continuity") or []}
    if sorted(checks, key=str) != sorted(EXPECTED_TYPES, key=str):
        problems.append(f"WAL checked in repositories {sorted(checks, key=str)}, expected {sorted(EXPECTED_TYPES)}")
    for index, check in checks.items():
        backups = check.get("backups") or []
        if len(backups) != len(EXPECTED_TYPES.get(index, [])):
            problems.append(f"repo{index}: WAL checked for {len(backups)} backups")
        gaps = set()
        for backup in backups:
            for key in ("backup_range", "following_range"):
                result = backup.get(key) or {}
                if result.get("state") == "GAP" and index == 1 and missing:
                    gaps.add((result.get("first_missing"), result.get("missing")))
                elif result.get("state") != "PRESENT":
                    problems.append(f"repo{index} {backup.get('label')}: {key}={result}")
        if index == 1 and missing and gaps != {(missing, 1)}:
            problems.append(f"repo1: gaps {sorted(gaps, key=str)}, expected {missing}")
    return problems


def removable_segment(report):
    """Return a segment of repository 1 that a backup needs and that is neither
    the first nor the last one of the archive."""
    backups = [b for t in report["targets"] for w in t["wal_continuity"] if w["repository_index"] == 1
               for b in w["backups"]]
    return backups[1]["backup_range"]["first"]


def scheduled_jobs(plan):
    """Count scheduled decisions in a recommendation report."""
    return sum(
        decision.get("scheduled") is True
        for result in plan.get("results") or []
        for decision in (result.get("plan") or {}).get("decisions") or []
    )


def failure_detail(output):
    """Return the apt errors of a failed command, or the end of its output."""
    errors = re.findall(r"(?:^|\s)(E: .+)", output)
    return "\n".join(errors) or output.strip()[-800:]


def run(args, timeout=120, env=None, check=True):
    done = subprocess.run(
        [str(a) for a in args], capture_output=True, text=True, timeout=timeout, env=env, stdin=subprocess.DEVNULL
    )
    if check and done.returncode != 0:
        detail = failure_detail(done.stderr or done.stdout)
        raise RuntimeError(f"{' '.join(str(a) for a in args[:4])} exited {done.returncode}: {detail}")
    return done


def build(major, package):
    image = f"pgbackfleet-compat:{pair_name(major, package)}"
    run(
        ["docker", "build", "-q", "-t", image, "--build-arg", f"POSTGRES_VERSION={major}",
         "--build-arg", f"PGBACKREST_PACKAGE={package}", LAB],
        timeout=900,
    )
    return image


def fleet_yaml(port, known_hosts, system_id):
    return f"""schema_version: 2
fleet: {{id: compat}}
hosts:
  - {{id: host, kind: execution, address: 127.0.0.1, transport: ssh, user: pgbackfleet, port: {port}, known_hosts_file: "{known_hosts}", resource_groups: [storage]}}
clusters:
  - {{id: cluster, host_id: host, postgres_host_id: host, system_id: "{system_id}", criticality: high}}
targets:
  - id: target
    execution_host: host
    cluster_id: cluster
    stanza: {STANZA}
    config_path: /etc/pgbackrest/pgbackrest.conf
    policy: lab-policy
    repositories:
      - {{id: repo-a, pgbackrest_index: 1, physical_id: storage, resource_groups: [storage]}}
      - {{id: repo-b, pgbackrest_index: 2, physical_id: storage, resource_groups: [storage]}}
policies: {{lab-policy: {{full_max_age: 168h, observation_max_age: 48h, time_zone: UTC, estimator: p90, fallback_duration: 30m}}}}
resources:
  storage: {{capacity: 2, kind: storage, physical_id: storage}}
"""


def test_pair(major, package, image, binary, state, env):
    name = pair_name(major, package)
    work = state / name
    work.mkdir(parents=True, exist_ok=True)
    for old in work.iterdir():
        old.unlink()
    data = next(
        value.split("=", 1)[1]
        for value in json.loads(run(["docker", "image", "inspect", image]).stdout)[0]["Config"]["Env"]
        if value.startswith("PGDATA=")
    )
    conf = work / "pgbackrest.conf"
    conf.write_text(
        "[global]\n"
        "repo1-path=/repo/compat/repo1\nrepo2-path=/repo/compat/repo2\n"
        "repo1-retention-full=2\nrepo2-retention-full=2\nstart-fast=y\n"
        "log-level-file=off\nlog-level-console=off\nlog-level-stderr=error\n"
        f"[{STANZA}]\npg1-path={data}\n",
        encoding="utf-8",
    )
    conf.chmod(0o644)
    container = f"pgbackfleet-compat-{os.getpid()}-{name}"
    result = {"pair": name, "postgresql_major": major, "pgbackrest_package": package}
    try:
        run(["docker", "run", "-d", "--rm", "--name", container, "-p", "127.0.0.1::22",
             "-e", "POSTGRES_HOST_AUTH_METHOD=trust", "-e", "LAB_ID=compat", "-e", f"LAB_STANZA={STANZA}",
             "-v", f"{state / 'id_ed25519.pub'}:/lab/authorized_keys:ro",
             "-v", f"{conf}:/etc/pgbackrest/pgbackrest.conf:ro", image])

        def inside(*args, user="postgres"):
            return run(["docker", "exec", "-u", user, container, *args]).stdout.strip()

        # The image starts a temporary server during initialization, on the
        # socket only. TCP answers only when the final server is up.
        deadline = time.monotonic() + 60
        while run(["docker", "exec", container, "pg_isready", "-h", "127.0.0.1", "-U", "postgres"], check=False).returncode:
            if time.monotonic() > deadline:
                raise RuntimeError("PostgreSQL did not become ready")
            time.sleep(0.5)
        result["postgresql"] = inside("postgres", "--version").removeprefix("postgres (PostgreSQL) ")
        result["pgbackrest"] = inside("pgbackrest", "version").removeprefix("pgBackRest ")
        if result["pgbackrest"] != package.split("-")[0]:
            raise RuntimeError(f"image has pgBackRest {result['pgbackrest']}")
        system_id = inside("psql", "-U", "postgres", "-Atqc", "SELECT system_identifier FROM pg_control_system()")
        inside("pgbackrest", f"--stanza={STANZA}", "stanza-create")
        for repo, types in EXPECTED_TYPES.items():
            for backup_type in types:
                inside("pgbackrest", f"--stanza={STANZA}", f"--repo={repo}", f"--type={backup_type}", "backup")

        port = run(["docker", "port", container, "22/tcp"]).stdout.strip().rsplit(":", 1)[1]
        known_hosts = work / "known_hosts"
        host_key = inside("cat", "/etc/ssh/ssh_host_ed25519_key.pub", user="root")
        known_hosts.write_text(f"[127.0.0.1]:{port} {host_key}\n", encoding="utf-8")
        known_hosts.chmod(0o600)
        config = work / "fleet.yaml"
        config.write_text(fleet_yaml(port, known_hosts, system_id), encoding="utf-8")
        # The raw response, for diagnosis. The report under test comes from SSH.
        (work / "info.json").write_text(
            inside("pgbackrest", f"--stanza={STANZA}", "info", "--output=json"), encoding="utf-8")

        history = work / "history.sqlite"
        collected = run([binary, "collect", "--config", config, "--ingest-history", "--history-db", history, "--json"],
                        env=env, check=False)
        (work / "collect.json").write_text(collected.stdout, encoding="utf-8")
        result["collect_exit"] = collected.returncode
        try:
            report = json.loads(collected.stdout)
        except json.JSONDecodeError:
            raise RuntimeError(f"collect exited {collected.returncode}: {collected.stderr.strip()[-800:]}") from None
        result["policy_state"] = report.get("state")
        problems = check_report(report, major, system_id)
        if collected.returncode != 0:
            problems.append(f"collect exited {collected.returncode}")
        def collect_wal(name):
            text = run([binary, "collect", "--config", config, "--wal", "--json"], env=env, check=False).stdout
            (work / name).write_text(text, encoding="utf-8")
            return json.loads(text)

        complete = collect_wal("collect-wal.json")
        problems += check_wal(complete)
        segment = removable_segment(complete)
        inside("find", f"/repo/compat/repo1/archive/{STANZA}", "-name", f"{segment}-*", "-delete")
        problems += check_wal(collect_wal("collect-wal-gap.json"), segment)
        planned = run([binary, "schedule", "recommend", "--config", config, "--history", history,
                       "--horizon", "30d", "--format", "json"], env=env)
        (work / "schedule.json").write_text(planned.stdout, encoding="utf-8")
        result["scheduled_jobs"] = scheduled_jobs(json.loads(planned.stdout))
        if not result["scheduled_jobs"]:
            problems.append("no job scheduled from the collected history")
        result["problems"] = problems
    except (RuntimeError, OSError, ValueError, subprocess.TimeoutExpired) as error:
        result["problems"] = result.get("problems", []) + [str(error)]
    finally:
        # --rm removes the anonymous data volume together with the container.
        run(["docker", "stop", "-t", "5", container], check=False)
    result["result"] = "FAIL" if result["problems"] else "PASS"
    return result


def attempt(work, pair):
    """Run one step for one pair; an error fails that pair, not the campaign."""
    try:
        return work(*pair), None
    except (RuntimeError, OSError, subprocess.TimeoutExpired) as error:
        return None, str(error)


def select(pairs, wanted):
    if not wanted:
        return pairs
    names = {pair_name(*pair) for pair in pairs}
    unknown = sorted(set(wanted) - names)
    if unknown:
        raise ValueError(f"unknown pair {', '.join(unknown)}; known: {', '.join(sorted(names))}")
    return [pair for pair in pairs if pair_name(*pair) in wanted]


def start_agent(key):
    output = run(["ssh-agent", "-s"]).stdout
    env = dict(os.environ)
    env.update(re.findall(r"(SSH_AUTH_SOCK|SSH_AGENT_PID)=([^;]+);", output))
    run(["ssh-add", "-q", key], env=env)
    return env


def main(argv):
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--pair", action="append", default=[], help="test only this pair, for example pg17-br2.58.0; repeatable")
    parser.add_argument("--jobs", type=int, default=4, help="pairs tested at the same time (default 4)")
    options = parser.parse_args(argv)
    try:
        pairs = select(PAIRS, options.pair)
        if options.jobs < 1:
            raise ValueError("--jobs must be positive")
    except ValueError as error:
        parser.error(str(error))

    state = LAB / "state" / "compat"
    state.mkdir(parents=True, exist_ok=True)
    state.chmod(0o700)
    key = state / "id_ed25519"
    if not key.exists():
        run(["ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key])
    binary = state / "pgbackfleet"
    run([os.environ.get("GO", "go"), "-C", LAB.parent, "build", "-trimpath", "-o", binary, "./cmd/pgbackfleet"], timeout=600)

    env = start_agent(key)
    try:
        with concurrent.futures.ThreadPoolExecutor(options.jobs) as pool:
            def complete(pair):
                image, error = attempt(build, pair)
                if error is None:
                    outcome, error = attempt(lambda *p: test_pair(*p, image, binary, state, env), pair)
                if error is not None:
                    outcome = {"pair": pair_name(*pair), "postgresql_major": pair[0],
                               "pgbackrest_package": pair[1], "problems": [error], "result": "FAIL"}
                print(f"{outcome['result']} {outcome['pair']} {'; '.join(outcome['problems'])}".rstrip(), flush=True)
                return outcome
            results = list(pool.map(complete, pairs))
    finally:
        run(["ssh-agent", "-k"], env=env, check=False)
    (state / "results.json").write_text(json.dumps(results, indent=2) + "\n", encoding="utf-8")
    failed = sum(result["result"] != "PASS" for result in results)
    print(f"pairs={len(results)} failed={failed} results={state / 'results.json'}")
    return 1 if failed else 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
