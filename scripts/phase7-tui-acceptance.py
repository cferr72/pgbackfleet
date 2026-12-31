#!/usr/bin/env python3
"""Measure the Phase 7 TUI criteria on a real pseudo-terminal.

navigation  latency from a key press to the new screen, and to a new focus once a plan is shown
cancel      latency from Ctrl-C to the visible message, and to the end of the SSH processes
growth      goroutines, resident memory and open files after few and after many refreshes

The tool only reads: it starts the TUI, sends keys and reads the screen. Goroutines are
counted in the traceback that the Go runtime writes on SIGQUIT, which ends the TUI.
"""

from __future__ import annotations

import argparse
import fcntl
import json
import math
import os
import pty
import re
import select
import signal
import struct
import subprocess
import tempfile
import termios
import time
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

SCREENS = (("2", "BACKUPS"), ("3", "SCHEDULER"), ("4", "RESOURCES"), ("5", "HISTORY"), ("6", "POLICY"), ("7", "PITR"), ("8", "DIAGNOSTICS"), ("1", "FLEET"))
ESCAPES = re.compile(r"\x1b\[[0-9;?]*[A-Za-z]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b.")
# A long status line is cut at the terminal width, so only its start and the line end are fixed.
CONTEXT = re.compile(r"((?:%s)   (?:group|horizon|/|·)[^\r\n]*)[\r\n]" % "|".join(name for _, name in SCREENS))
GOROUTINE = re.compile(r"^goroutine \d+ (?:gp=\S+ m=\S+ (?:mp=\S+ )?)?\[", re.MULTILINE)
CREATED_BY = re.compile(r"^created by (\S+)", re.MULTILINE)
FOCUS_CHANGES = 5
CANCELLED = "live refresh cancelled"


def percentile(values: list[float], fraction: float) -> float:
    """Nearest-rank percentile."""
    if not values:
        raise ValueError("no values")
    ordered = sorted(values)
    return ordered[max(0, math.ceil(fraction * len(ordered)) - 1)]


def plain(data: bytes) -> str:
    return ESCAPES.sub("", data.decode("utf-8", errors="replace"))


def last_context(text: str) -> str | None:
    """Return the newest status line; the renderer writes a changed line completely."""
    found = CONTEXT.findall(text)
    return found[-1] if found else None


def count_goroutines(traceback: str) -> int:
    return len(GOROUTINE.findall(traceback))


def goroutine_origins(traceback: str) -> dict[str, int]:
    origins: dict[str, int] = {}
    for name in CREATED_BY.findall(traceback):
        origins[name] = origins.get(name, 0) + 1
    return dict(sorted(origins.items()))


def child_processes(pid: int) -> int:
    children: set[str] = set()
    for path in Path(f"/proc/{pid}/task").glob("*/children"):
        try:
            children.update(path.read_text().split())
        except (FileNotFoundError, ProcessLookupError):
            continue
    return len(children)


class Session:
    def __init__(self, binary: Path, arguments: list[str], stderr):
        self.master, slave = pty.openpty()
        fcntl.ioctl(slave, termios.TIOCSWINSZ, struct.pack("HHHH", 40, 120, 0, 0))
        env = dict(os.environ, TERM="xterm-256color", NO_COLOR="1", GOTRACEBACK="all")
        self.process = subprocess.Popen([str(binary), "tui", *arguments], stdin=slave, stdout=slave, stderr=stderr, env=env, close_fds=True)
        os.close(slave)
        self.output = bytearray()

    def read(self, timeout: float) -> bool:
        if not select.select([self.master], [], [], timeout)[0]:
            return False
        try:
            data = os.read(self.master, 65536)
        except OSError:
            return False
        self.output.extend(data)
        return bool(data)

    def drain(self, quiet: float) -> None:
        while self.read(quiet):
            pass

    def send(self, key: str) -> None:
        os.write(self.master, key.encode())

    def wait(self, accept, timeout: float, what: str) -> float:
        """Wait until the output written from now on is accepted; return milliseconds."""
        started, start = time.monotonic(), len(self.output)
        while True:
            if accept(plain(bytes(self.output[start:]))):
                return (time.monotonic() - started) * 1000
            if time.monotonic() - started > timeout:
                raise TimeoutError(f"no {what} after {timeout:.0f} s")
            if self.process.poll() is not None:
                raise RuntimeError(f"TUI ended with {self.process.returncode} while waiting for {what}")
            self.read(0.05)

    def wait_context(self, accept, timeout: float, what: str) -> float:
        def check(text: str) -> bool:
            line = last_context(text)
            return line is not None and accept(line)
        return self.wait(check, timeout, what)

    def resources(self) -> dict[str, int]:
        root = Path(f"/proc/{self.process.pid}")
        rss = next(line for line in (root / "status").read_text().splitlines() if line.startswith("VmRSS:"))
        return {"rss_bytes": int(rss.split()[1]) * 1024, "open_files": len(list((root / "fd").iterdir()))}

    def close(self) -> None:
        if self.process.poll() is None:
            self.process.terminate()
            try:
                self.process.wait(timeout=10)
            except subprocess.TimeoutExpired:
                self.process.kill()
                self.process.wait()
        os.close(self.master)


def measure_navigation(binary: Path, arguments: list[str], rounds: int, horizon_keys: str = "") -> dict:
    with tempfile.TemporaryFile() as stderr:
        started = time.monotonic()
        session = Session(binary, arguments, stderr)
        try:
            session.wait_context(lambda line: line.startswith("FLEET"), 120, "first screen")
            startup = time.monotonic() - started
            session.drain(0.5)
            for key in horizon_keys:
                session.send(key)
                session.drain(0.5)
            latency: dict[str, list[float]] = {name: [] for _, name in SCREENS}
            schedule, focus = [], []
            for _ in range(rounds):
                for key, name in SCREENS:
                    session.send(key)
                    latency[name].append(session.wait_context(lambda line: line.startswith(name + "   "), 30, name))
                    if name in ("SCHEDULER", "RESOURCES"):
                        line = last_context(plain(bytes(session.output)))
                        if line and "calculating" in line:
                            schedule.append(session.wait_context(lambda text: "calculating" not in text, 120, "schedule"))
                            session.drain(0.2)
                        # A plan that is still current is shown without a new calculation.
                        for _ in range(FOCUS_CHANGES):
                            session.send("\t")
                            focus.append(session.wait_context(lambda text: "focus" in text, 30, "focus change"))
                            session.drain(0.1)
                    session.drain(0.1)
            switches = [value for item in latency.values() for value in item]
            values = switches + focus
            result = {"startup_seconds": startup, "switches": len(switches), "focus_changes": len(focus), "focus_change_ms": focus, "p95_ms": percentile(values, 0.95), "max_ms": max(values), "median_ms": percentile(values, 0.5), "latency_ms": latency, "schedule_ready_ms": schedule, **session.resources()}
            session.send("q")
            result["exit_code"] = session.process.wait(timeout=10)
            return result
        finally:
            session.close()


def refresh_and_cancel(session: Session, first: bool) -> dict[str, float]:
    if not first:
        session.send("r")
    session.wait_context(lambda line: re.search(r"collecting [1-9]\d*/", line) is not None, 60, "refresh progress")
    running = child_processes(session.process.pid)
    started = time.monotonic()
    session.send("\x03")
    visible = session.wait_context(lambda line: CANCELLED in line, 30, "cancellation message")
    # The screen clears its progress at once, so it does not show when the work has ended.
    while child_processes(session.process.pid):
        if time.monotonic() - started > 60:
            raise TimeoutError("SSH processes still running 60 s after the cancellation")
        time.sleep(0.002)
    return {"visible_ms": visible, "ended_ms": (time.monotonic() - started) * 1000, "ssh_processes": running}


def measure_cancel(binary: Path, arguments: list[str], cycles: int) -> dict:
    with tempfile.TemporaryFile() as stderr:
        session = Session(binary, arguments, stderr)
        try:
            runs = [refresh_and_cancel(session, index == 0) for index in range(cycles)]
            return {"cycles": cycles, "visible_max_ms": max(run["visible_ms"] for run in runs), "ended_max_ms": max(run["ended_ms"] for run in runs), "runs": runs}
        finally:
            session.close()


def growth_sample(binary: Path, arguments: list[str], cycles: int, cancel: bool) -> dict:
    with tempfile.TemporaryFile() as stderr:
        session = Session(binary, arguments, stderr)
        try:
            for index in range(cycles):
                if cancel:
                    refresh_and_cancel(session, index == 0)
                    continue
                if index:
                    session.send("r")
                session.wait_context(lambda line: "collecting" in line, 30, "refresh start")
                session.wait_context(lambda line: "collecting" not in line, 120, "refresh end")
            session.drain(2)
            sample = session.resources()
            session.process.send_signal(signal.SIGQUIT)
            session.process.wait(timeout=20)
            stderr.seek(0)
            traceback = stderr.read().decode(errors="replace")
            goroutines = count_goroutines(traceback)
            if not goroutines:
                raise RuntimeError("no goroutine traceback after SIGQUIT")
            return {"refreshes": cycles, "goroutines": goroutines, "origins": goroutine_origins(traceback), **sample}
        finally:
            session.close()


def measure_growth(binary: Path, arguments: list[str], few: int, many: int, cancel: bool) -> dict:
    with ThreadPoolExecutor(2) as pool:
        first = pool.submit(growth_sample, binary, arguments, few, cancel)
        second = pool.submit(growth_sample, binary, arguments, many, cancel)
        return {"cancelled": cancel, "few": first.result(), "many": second.result()}


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--binary", type=Path, required=True)
    parser.add_argument("--report", type=Path, required=True, help="JSON file; the result is stored under --label")
    parser.add_argument("--label", required=True)
    commands = parser.add_subparsers(dest="command", required=True)
    navigation = commands.add_parser("navigation")
    navigation.add_argument("--rounds", type=int, default=5)
    navigation.add_argument("--horizon-keys", default="", help="keys sent before the measurement, for example 3hh for a 30-day horizon")
    cancel = commands.add_parser("cancel")
    cancel.add_argument("--cycles", type=int, default=10)
    growth = commands.add_parser("growth")
    growth.add_argument("--few", type=int, default=2)
    growth.add_argument("--many", type=int, default=30)
    growth.add_argument("--cancel", action="store_true", help="cancel each refresh instead of letting it finish")
    for command in (navigation, cancel, growth):
        command.add_argument("arguments", nargs=argparse.REMAINDER, help="TUI arguments after --")
    args = parser.parse_args()
    binary = args.binary.resolve()
    arguments = [item for index, item in enumerate(args.arguments) if index or item != "--"]
    if args.command == "navigation":
        result = measure_navigation(binary, arguments, args.rounds, args.horizon_keys)
    elif args.command == "cancel":
        result = measure_cancel(binary, arguments, args.cycles)
    else:
        result = measure_growth(binary, arguments, args.few, args.many, args.cancel)
    report = json.loads(args.report.read_text()) if args.report.exists() else {}
    report[args.label] = result
    args.report.parent.mkdir(parents=True, exist_ok=True)
    args.report.write_text(json.dumps(report, indent=1, sort_keys=True) + "\n")
    print(json.dumps({args.label: {key: value for key, value in result.items() if key not in ("latency_ms", "focus_change_ms", "runs")}}, indent=1))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
