#!/usr/bin/env python3
"""Compress reader exports of finished Phase 7 soak cycles while the runner works.

Only cycles already recorded in checkpoints.jsonl are touched. Start this after
the runner: it exits with a last pass once the runner releases runner.lock.
"""

from __future__ import annotations

import argparse
import fcntl
import json
import subprocess
import sys
import time
from pathlib import Path


def finished_cycles(rows_path: Path) -> list[int]:
    """Return recorded cycle numbers, ignoring a partially written last line."""
    try:
        lines = rows_path.read_text().splitlines()
    except FileNotFoundError:
        return []
    cycles = []
    for line in lines:
        try:
            row = json.loads(line)
            if row["kind"] == "cycle":
                cycles.append(int(row["cycle"]))
        except (ValueError, KeyError, TypeError):
            continue
    return cycles


def compress_finished(state_dir: Path) -> tuple[int, int]:
    """Compress pending exports; return (compressed, failed). zstd keeps the source on failure."""
    done = failed = 0
    for cycle in finished_cycles(state_dir / "checkpoints.jsonl"):
        export = state_dir / "cycles" / f"cycle-{cycle:05d}-reader.json"
        if not export.is_file():
            continue
        # -f replaces a partial .zst left by an interrupted run.
        result = subprocess.run(["zstd", "-3", "-q", "-f", "--rm", str(export)], capture_output=True, text=True)
        if result.returncode == 0:
            done += 1
        else:
            failed += 1
            print(f"phase7-soak-compress: {export.name}: {result.stderr.strip()}", file=sys.stderr, flush=True)
    return done, failed


def runner_active(state_dir: Path) -> bool:
    try:
        with (state_dir / "runner.lock").open("r") as lock:
            # A shared lock only probes; it is dropped when the file closes.
            fcntl.flock(lock, fcntl.LOCK_SH | fcntl.LOCK_NB)
    except BlockingIOError:
        return True
    except FileNotFoundError:
        return False
    return False


def watch(state_dir: Path, interval_seconds: float) -> int:
    while True:
        # Probe before the pass, so the last pass sees every row the runner wrote.
        active = runner_active(state_dir)
        done, failed = compress_finished(state_dir)
        if done:
            print(f"compressed {done} export(s)", flush=True)
        if not active:
            return 1 if failed else 0
        time.sleep(interval_seconds)


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--state-dir", type=Path, required=True)
    parser.add_argument("--interval-seconds", type=float, default=60)
    args = parser.parse_args()
    if not args.state_dir.is_dir():
        parser.error("--state-dir does not exist; start the soak runner first")
    return watch(args.state_dir.resolve(), args.interval_seconds)


if __name__ == "__main__":
    raise SystemExit(main())
