#!/usr/bin/env python3
"""Restart-aware lab soak, 250 targets by default; all inputs must point at disposable lab state."""

from __future__ import annotations

import argparse
import fcntl
import json
import os
import subprocess
import sys
import threading
import time
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime, timezone
from pathlib import Path

CHECKPOINT_HOURS = (1, 4, 8, 12, 24)
# Least number of jobs per target in a 30-day plan of the lab configuration.
JOBS_PER_TARGET, RECURRING_PER_TARGET = 8, 6
# No process uses the history after a cycle, so its write-ahead log must be small.
MAX_WAL_BYTES = 64 * 1024 * 1024


def utc_now() -> str:
    return datetime.now(timezone.utc).isoformat()


def read_proc(pid: int) -> tuple[int, int, int, int] | None:
    """Return RSS bytes, fd count, thread count, and CPU seconds for one process."""
    base = Path(f"/proc/{pid}")
    try:
        status = (base / "status").read_text()
        rss = next(int(line.split()[1]) * 1024 for line in status.splitlines() if line.startswith("VmRSS:"))
        threads = next(int(line.split()[1]) for line in status.splitlines() if line.startswith("Threads:"))
        ticks = os.sysconf("SC_CLK_TCK")
        fields = (base / "stat").read_text().split()
        cpu = (int(fields[13]) + int(fields[14])) / ticks
        return rss, len(list((base / "fd").iterdir())), threads, cpu
    except (FileNotFoundError, PermissionError, ProcessLookupError, StopIteration, ValueError, IndexError):
        return None


def process_snapshot() -> tuple[int, int]:
    """Count pgbackfleet and system SSH processes visible to this user."""
    fleet, ssh = 0, 0
    for entry in Path("/proc").iterdir():
        if not entry.name.isdigit():
            continue
        try:
            argv = (entry / "cmdline").read_bytes().split(b"\0")
        except (FileNotFoundError, PermissionError, ProcessLookupError):
            continue
        program = Path(argv[0].decode(errors="ignore")).name if argv and argv[0] else ""
        if program == "pgbackfleet":
            fleet += 1
        if program == "ssh" and b"-T" in argv:
            ssh += 1
    return fleet, ssh


def completed_cycles(rows_path: Path) -> int:
    if not rows_path.exists():
        return 0
    count = 0
    for line in rows_path.read_text().splitlines():
        try:
            count += json.loads(line).get("kind") == "cycle"
        except (ValueError, TypeError):
            continue
    return count


def check_schedule(path: Path, minimum_jobs: int = 2000, minimum_recurring: int = 1500) -> dict:
    """Audit populated EDF output and separate policy projections from hard failures."""
    report = json.loads(path.read_text())
    results = report.get("results") or []
    if report.get("schema_version") != 2 or len(results) != 1:
        raise ValueError("expected one configured schedule result")
    result = results[0]
    plan, metrics = result["plan"], result["metrics"]
    decisions = plan.get("decisions") or []
    required, scheduled = metrics["required_jobs"], metrics["scheduled_jobs"]
    recurring = sum(d.get("occurrence", 0) > 1 for d in decisions)
    if (result.get("algorithm") != "edf" or required < minimum_jobs or
            scheduled != required or len(decisions) != required or
            sum(d.get("scheduled") is True for d in decisions) != required or
            recurring < minimum_recurring or result.get("issues")):
        raise ValueError("schedule is empty, incomplete, or lacks recurring obligations")
    findings = plan.get("validation") or []
    policy = [v for v in findings if v.get("code") == "projected_policy_interval"]
    hard = [v for v in findings if v.get("code") != "projected_policy_interval"]
    if hard:
        raise ValueError(f"schedule has {len(hard)} hard-constraint violations")
    return {"required_jobs": required, "scheduled_jobs": scheduled,
            "recurring_jobs": recurring, "policy_interval_findings": len(policy),
            "hard_constraint_violations": 0}


def check_independent_validation(path: Path, code: int, audit: dict) -> None:
    report = json.loads(path.read_text())
    findings = report["violations"] or []
    policy = [v for v in findings if v.get("code") == "projected_policy_interval"]
    hard = [v for v in findings if v.get("code") != "projected_policy_interval"]
    if hard or len(policy) != audit["policy_interval_findings"] or code != (2 if findings else 0):
        raise ValueError("independent schedule validation disagrees or found hard violations")


def run_logged(command: list[str], stdout: Path, stderr: Path) -> tuple[int, dict[str, float | int]]:
    """Run and sample RSS, CPU, threads, descriptors, and SSH child counts."""
    with stdout.open("wb") as out, stderr.open("wb") as err:
        process = subprocess.Popen(command, stdout=out, stderr=err, close_fds=True)
        peak_rss = peak_fds = peak_threads = peak_ssh = peak_fleet = 0
        cpu_seconds = 0.0
        while process.poll() is None:
            sample = read_proc(process.pid)
            if sample:
                rss, fds, threads, cpu = sample
                peak_rss, peak_fds = max(peak_rss, rss), max(peak_fds, fds)
                peak_threads, cpu_seconds = max(peak_threads, threads), max(cpu_seconds, cpu)
            fleet_count, ssh_count = process_snapshot()
            peak_fleet, peak_ssh = max(peak_fleet, fleet_count), max(peak_ssh, ssh_count)
            time.sleep(0.2)
        code = process.wait()
    return code, {"peak_rss_bytes": peak_rss, "peak_fds": peak_fds, "peak_threads": peak_threads, "cpu_seconds": cpu_seconds, "peak_pgbackfleet_processes": peak_fleet, "peak_ssh_processes": peak_ssh}


def run_soak(binary: Path, config: Path, fault_config: Path, database: Path, state_dir: Path, duration_hours: float, interval_seconds: int, targets: int = 250) -> int:
    state_dir.mkdir(parents=True, exist_ok=True)
    lock_path = state_dir / "runner.lock"
    with lock_path.open("a+") as lock:
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            raise RuntimeError("another Phase 7 soak runner already holds the state lock")
        meta_path = state_dir / "run.json"
        if meta_path.exists():
            meta = json.loads(meta_path.read_text())
            active_base = float(meta.get("active_seconds", 0))
        else:
            active_base = 0.0
            meta = {"started_at": utc_now(), "duration_hours": duration_hours, "active_seconds": 0.0, "targets": targets, "database": str(database), "config": str(config)}
        process_started = time.time()
        meta.update({"runner_pid": os.getpid(), "last_resumed_at": utc_now()})
        meta_path.write_text(json.dumps(meta, indent=2) + "\n")
        log_dir = state_dir / "cycles"
        log_dir.mkdir(exist_ok=True)
        rows_path = state_dir / "checkpoints.jsonl"
        recorded = set()
        if rows_path.exists():
            for line in rows_path.read_text().splitlines():
                try:
                    row = json.loads(line)
                    if row.get("kind") == "checkpoint":
                        recorded.add(row["checkpoint_hours"])
                except (ValueError, KeyError):
                    continue
        cycle = completed_cycles(rows_path)
        required = {hours for hours in CHECKPOINT_HOURS if hours <= duration_hours}
        while active_base + time.time() - process_started < duration_hours * 3600 or not required.issubset(recorded):
            cycle += 1
            prefix = log_dir / f"cycle-{cycle:05d}"
            failing = cycle % 10 == 0
            chosen_config = fault_config if failing else config
            command = [str(binary), "collect", "--config", str(chosen_config), "--ingest-history", "--history-db", str(database), "--max-concurrency", "4", "--per-host-concurrency", "1", "--target-timeout", "10s", "--json"]
            started_cycle = time.monotonic()
            with ThreadPoolExecutor(max_workers=1) as pool:
                reader = pool.submit(run_logged, [str(binary), "history", "export", "--database", str(database), "--output", str(prefix) + "-reader.json"], Path(str(prefix) + "-reader.out"), Path(str(prefix) + "-reader.err"))
                code, metrics = run_logged(command, Path(str(prefix) + ".json"), Path(str(prefix) + ".err"))
                reader_code, reader_metrics = reader.result()
            schedule_path = Path(str(prefix) + "-schedule.json")
            schedule_code, schedule_metrics = run_logged([str(binary), "schedule", "recommend", "--config", str(config), "--history", str(database), "--horizon", "30d", "--format", "json"], schedule_path, Path(str(prefix) + "-schedule.err"))
            validation_code, validation_metrics = -1, {}
            schedule_error = None
            try:
                schedule_audit = check_schedule(schedule_path, JOBS_PER_TARGET * targets, RECURRING_PER_TARGET * targets)
                plan_path = Path(str(prefix) + "-plan.json")
                plan_path.write_text(json.dumps(json.loads(schedule_path.read_text())["results"][0]["plan"]))
                validation_path = Path(str(prefix) + "-validation.json")
                validation_code, validation_metrics = run_logged([str(binary), "schedule", "validate", "--config", str(config), "--history", str(database), "--horizon", "30d", "--plan", str(plan_path), "--format", "json"], validation_path, Path(str(prefix) + "-validation.err"))
                check_independent_validation(validation_path, validation_code, schedule_audit)
            except (OSError, ValueError, KeyError, TypeError) as exc:
                schedule_audit, schedule_error = None, str(exc)
            check_code, check_metrics = run_logged([str(binary), "history", "check", "--database", str(database)], Path(str(prefix) + "-integrity.out"), Path(str(prefix) + "-integrity.err"))
            elapsed = active_base + time.time() - process_started
            row = {"kind": "cycle", "cycle": cycle, "at": utc_now(), "elapsed_seconds": elapsed, "collection_seconds": time.monotonic() - started_cycle, "controlled_failure": failing, "collection_exit": code, "reader_exit": reader_code, "schedule_exit": schedule_code, "integrity_exit": check_code, "collection": metrics, "reader": reader_metrics, "schedule": schedule_metrics, "integrity": check_metrics, "database_bytes": database.stat().st_size if database.exists() else 0}
            wal = Path(str(database) + "-wal")
            row["wal_bytes"] = wal.stat().st_size if wal.exists() else 0
            row.update({"schedule_audit": schedule_audit, "schedule_error": schedule_error,
                        "validation_exit": validation_code, "validation": validation_metrics})
            with rows_path.open("a") as stream:
                stream.write(json.dumps(row, sort_keys=True) + "\n")
                stream.flush()
                os.fsync(stream.fileno())
            meta["active_seconds"] = elapsed
            meta["last_checkpoint_at"] = utc_now()
            meta_path.write_text(json.dumps(meta, indent=2) + "\n")
            print(json.dumps(row, sort_keys=True), flush=True)
            if (code != (3 if failing else 0) or reader_code != 0 or schedule_code != 0 or
                    check_code != 0 or schedule_error):
                raise RuntimeError(f"cycle {cycle} failed acceptance checks: {schedule_error or 'unexpected command exit'}")
            if row["wal_bytes"] > MAX_WAL_BYTES:
                raise RuntimeError(f"cycle {cycle} left a write-ahead log of {row['wal_bytes']} bytes")
            for hours in CHECKPOINT_HOURS:
                if elapsed >= hours * 3600 and hours not in recorded:
                    checkpoint = {"kind": "checkpoint", "checkpoint_hours": hours, "actual_elapsed_seconds": elapsed, "at": utc_now(), "cycle": cycle, "database_bytes": row["database_bytes"], "last_cycle_status": row}
                    with rows_path.open("a") as stream:
                        stream.write(json.dumps(checkpoint, sort_keys=True) + "\n")
                        stream.flush()
                        os.fsync(stream.fileno())
                    recorded.add(hours)
            remaining = interval_seconds - (time.monotonic() - started_cycle)
            if remaining > 0:
                time.sleep(remaining)
        return 0


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, default=Path("lab/state/pgbackfleet"))
    parser.add_argument("--config", type=Path, default=Path("lab/state/phase7-soak.yaml"))
    parser.add_argument("--fault-config", type=Path, default=Path("lab/state/phase7-soak-fault.yaml"))
    parser.add_argument("--database", type=Path, default=Path("lab/state/phase7-soak.sqlite"))
    parser.add_argument("--state-dir", type=Path, default=Path("lab/state/soak-250"))
    parser.add_argument("--duration-hours", type=float, default=24)
    parser.add_argument("--interval-seconds", type=int, default=300)
    parser.add_argument("--targets", type=int, default=250, help="number of targets in the configuration")
    args = parser.parse_args()
    if args.targets < 1:
        parser.error("--targets must be at least 1")
    try:
        return run_soak(args.binary.resolve(), args.config.resolve(), args.fault_config.resolve(), args.database.resolve(), args.state_dir.resolve(), args.duration_hours, args.interval_seconds, args.targets)
    except (OSError, RuntimeError, ValueError, KeyError) as exc:
        print(f"phase7-soak: {exc}", file=sys.stderr)
        return 2


if __name__ == "__main__":
    raise SystemExit(main())
