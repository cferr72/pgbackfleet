#!/usr/bin/env python3
"""Run one assertion-enabled Phase 6B nominal cohort with resumable artifacts."""

import argparse
import json
import os
from pathlib import Path
import subprocess
import sys
import time


def atomic_json(path, value):
    temporary = path.with_suffix(path.suffix + ".tmp")
    temporary.write_text(json.dumps(value, indent=2, sort_keys=True) + "\n", encoding="utf-8")
    temporary.replace(path)


def git_value(root, *args):
    return subprocess.check_output(["git", *args], cwd=root, text=True).strip()


def run_cohort(root, target_count, output_dir):
    seeds = list(range(20261220, 20261245, 6))
    commit = git_value(root, "rev-parse", "HEAD")
    dirty = git_value(root, "status", "--porcelain")
    if dirty:
        raise RuntimeError("acceptance requires a clean worktree so the recorded commit identifies the tested source")
    cohort = f"nominal-{target_count}"
    output_dir.mkdir(parents=True, exist_ok=True)
    artifact = output_dir / f"{cohort}.json"
    log_path = output_dir / f"{cohort}.log"
    previous = {}
    if artifact.exists():
        previous = json.loads(artifact.read_text(encoding="utf-8"))
        if previous.get("status") == "complete" and previous.get("commit") == commit:
            print(f"{cohort}: already complete for {commit}; skipping")
            return 0

    if previous.get("commit") == commit:
        record = previous
        completed = set(record.get("completed_seeds", []))
    else:
        record = {
            "schema_version": 1,
            "cohort": cohort,
            "commit": commit,
            "toolchain": subprocess.check_output(["go", "version"], cwd=root, text=True).strip(),
            "target_count": target_count,
            "seeds": seeds,
            "seed_definition": "nominal only: seed % 6 == 0; five fixed seeds from the Phase 6B evaluation range",
            "strategies": ["edf", "cadence-edf", "buffered-cadence-edf", "dependency-backward", "flexible-target", "local-repair"],
            "independent_checks": ["resource_capacity", "dependency_ordering", "release_times", "planning_horizon", "backup_windows", "blackouts", "repository_eligibility", "external_reservations", "effective_backup_types"],
            "started_at_unix": int(time.time()),
            "completed_seeds": [],
            "seed_results": {},
            "log": log_path.name,
        }
        completed = set()
    record["status"] = "running"
    record.pop("exit_code", None)
    record.pop("failed_seed", None)
    atomic_json(artifact, record)
    environment = os.environ.copy()
    environment.update({
        "PG_BACKFLEET_PHASE6B_NOMINAL_ACCEPTANCE": "1",
        "PG_BACKFLEET_PHASE6B_TARGETS": str(target_count),
    })
    log_mode = "a" if completed and log_path.exists() else "w"
    exit_code = 0
    with log_path.open(log_mode, encoding="utf-8") as log:
        for seed in seeds:
            if seed in completed:
                continue
            command = ["go", "test", "./internal/scheduler", "-run", "^TestPhase6BNominalAcceptance$", "-timeout=10m", "-count=1", "-v"]
            environment["PG_BACKFLEET_PHASE6B_SEED"] = str(seed)
            record["current_seed"] = seed
            record["last_command"] = command
            atomic_json(artifact, record)
            process = subprocess.Popen(command, cwd=root, env=environment, text=True, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
            for line in process.stdout:
                sys.stdout.write(line)
                log.write(line)
                log.flush()
            exit_code = process.wait()
            record["seed_results"][str(seed)] = {"exit_code": exit_code, "status": "complete" if exit_code == 0 else "failed"}
            if exit_code:
                record["failed_seed"] = seed
                break
            completed.add(seed)
            record["completed_seeds"] = [value for value in seeds if value in completed]
            atomic_json(artifact, record)
    record["finished_at_unix"] = int(time.time())
    record["exit_code"] = exit_code
    record["status"] = "complete" if exit_code == 0 and completed == set(seeds) else "failed"
    record.pop("current_seed", None)
    atomic_json(artifact, record)
    print(f"{cohort}: {record['status']} (exit {exit_code}); artifact {artifact}")
    return exit_code


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--targets", type=int, default=1000)
    parser.add_argument("--output-dir", type=Path, default=Path("reports/phase6b/cohorts"))
    args = parser.parse_args(argv)
    if args.targets <= 0:
        parser.error("--targets must be positive")
    root = Path(__file__).resolve().parents[1]
    output_dir = args.output_dir if args.output_dir.is_absolute() else root / args.output_dir
    try:
        return run_cohort(root, args.targets, output_dir)
    except (OSError, subprocess.CalledProcessError, json.JSONDecodeError) as error:
        print(f"acceptance runner failed: {error}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
