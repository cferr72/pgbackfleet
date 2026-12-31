#!/usr/bin/env python3
"""Run the fixed Phase 7 LAN, Regional, and Degraded OpenSSH matrix."""

from __future__ import annotations

import argparse
import json
import os
import subprocess
import sys
import time
from datetime import datetime, timezone
from pathlib import Path

PROFILES = (("LAN", 1, 16 << 10), ("Regional", 25, 64 << 10), ("Degraded", 100, 256 << 10))
FLEET_SIZES = (250, 50, 100, 500, 1000)
CONCURRENCY = ((4, 1), (4, 2), (16, 1), (16, 2))
SYSTEM_ID = "7719908104412958852"


def payload_of_size(fixture: list[dict], size: int) -> bytes:
    """Pad an explicitly labeled emulated pgBackRest response to an exact size."""
    value = json.loads(json.dumps(fixture))
    stanza = value[0]
    stanza["name"] = "main"
    stanza["phase7_emulation"] = {"postgres_version": "17.x-emulated", "pgbackrest_version": "2.60.1-response-emulator"}
    for database in stanza.get("db", []):
        database["system-id"] = int(SYSTEM_ID)
    stanza["phase7_padding"] = ""
    raw = json.dumps(value, separators=(",", ":")).encode()
    if len(raw) > size:
        raise ValueError(f"fixture base is {len(raw)} bytes, larger than profile size {size}")
    stanza["phase7_padding"] = "x" * (size - len(raw))
    output = json.dumps(value, separators=(",", ":")).encode()
    if len(output) != size:
        raise AssertionError(f"emulator response is {len(output)} bytes, expected {size}")
    return output


def fleet_config(target_count: int, known_hosts: Path) -> dict:
    hosts, resources, clusters, targets = [], {f"shared-repo-{i}": {"capacity": 2, "kind": "storage", "physical_id": f"shared-repo-{i}"} for i in range(4)}, [], []
    for host_index in range(8):
        hosts.append({"id": f"emu{host_index:02d}", "kind": "execution", "address": "127.0.0.1", "transport": "ssh", "user": "pgbackfleet", "port": 2230 + host_index, "known_hosts_file": str(known_hosts.resolve()), "resource_groups": [f"host-{host_index:02d}"]})
        resources[f"host-{host_index:02d}"] = {"capacity": 1, "kind": "host", "physical_id": f"host-{host_index:02d}"}
    for index in range(target_count):
        host = index % 8
        target_id, cluster_id = f"target-{index:04d}", f"cluster-{index:04d}"
        clusters.append({"id": cluster_id, "host_id": f"emu{host:02d}", "postgres_host_id": f"emu{host:02d}", "system_id": SYSTEM_ID, "criticality": "normal"})
        targets.append({"id": target_id, "execution_host": f"emu{host:02d}", "cluster_id": cluster_id, "stanza": "main", "config_path": "/etc/pgbackrest/pgbackrest.conf", "policy": "emulated", "system_id": SYSTEM_ID, "repositories": [{"id": f"{target_id}-repo1", "pgbackrest_index": 1, "physical_id": f"shared-repo-{index % 4}", "resource_groups": [f"shared-repo-{index % 4}"]}, {"id": f"{target_id}-repo2", "pgbackrest_index": 2, "physical_id": f"shared-repo-{(index + 2) % 4}", "resource_groups": [f"shared-repo-{(index + 2) % 4}"]}]})
    return {"schema_version": 2, "fleet": {"id": f"phase7-ssh-emulator-{target_count}"}, "hosts": hosts, "clusters": clusters, "targets": targets, "policies": {"emulated": {"full_max_age": "168h", "observation_max_age": "48h", "time_zone": "UTC", "estimator": "p90", "fallback_duration": "30m"}}, "resources": resources}


def profile_fault_map(profile: str) -> str:
    return "emu06=intermittent\nemu07=slow\n" if profile == "Degraded" else ""


def serialize_fleet_config(config: dict) -> str:
    """Write JSON, which is valid YAML 1.2 and needs no PyYAML dependency."""
    return json.dumps(config, indent=2) + "\n"


def sample_process(pid: int) -> tuple[int, int, int, float] | None:
    root = Path(f"/proc/{pid}")
    try:
        status = (root / "status").read_text().splitlines()
        rss = int(next(line for line in status if line.startswith("VmRSS:")).split()[1]) * 1024
        threads = int(next(line for line in status if line.startswith("Threads:")).split()[1])
        fields = (root / "stat").read_text().split()
        cpu = (int(fields[13]) + int(fields[14])) / os.sysconf("SC_CLK_TCK")
        return rss, len(list((root / "fd").iterdir())), threads, cpu
    except (FileNotFoundError, PermissionError, ProcessLookupError, StopIteration, ValueError, IndexError):
        return None


def collect_observation_durations(report_path: Path) -> list[int]:
    report = json.loads(report_path.read_text())
    values = []
    for target in report.get("targets", []):
        for observation in target.get("observations") or []:
            duration = observation.get("collection_duration_ns")
            if isinstance(duration, int):
                values.append(duration)
    return values


def run_one(binary: Path, config_path: Path, target_count: int, global_limit: int, host_limit: int, output_path: Path) -> dict:
    command = [str(binary), "collect", "--config", str(config_path), "--max-concurrency", str(global_limit), "--per-host-concurrency", str(host_limit), "--target-timeout", "10s", "--json"]
    started = time.monotonic()
    with output_path.open("wb") as output:
        proc = subprocess.Popen(command, stdout=output, stderr=subprocess.DEVNULL, close_fds=True)
        peak_rss = peak_fds = peak_threads = peak_ssh = cpu = 0
        while proc.poll() is None:
            sample = sample_process(proc.pid)
            if sample:
                rss, fds, threads, cpu_seconds = sample
                peak_rss, peak_fds, peak_threads, cpu = max(peak_rss, rss), max(peak_fds, fds), max(peak_threads, threads), max(cpu, cpu_seconds)
            ssh = 0
            for entry in Path("/proc").iterdir():
                if not entry.name.isdigit():
                    continue
                try:
                    argv = (entry / "cmdline").read_bytes().split(b"\0")
                    if argv and Path(argv[0].decode(errors="ignore")).name == "ssh":
                        ssh += 1
                except (FileNotFoundError, PermissionError, ProcessLookupError):
                    pass
            peak_ssh = max(peak_ssh, ssh)
            time.sleep(0.02)
        exit_code = proc.wait()
    wall = time.monotonic() - started
    durations = collect_observation_durations(output_path)
    connection = [max(0, value - configured_delay_ns) for value in durations]
    connection.sort()
    p95 = connection[int(.95 * (len(connection) - 1))] / 1e6 if connection else None
    median = connection[len(connection) // 2] / 1e6 if connection else None
    return {"targets": target_count, "repositories_per_target": 2, "ssh_operations_expected": target_count * 2, "ssh_successful_observations": len(durations), "global_concurrency": global_limit, "per_host_concurrency": host_limit, "exit_code": exit_code, "wall_seconds": wall, "ssh_command_ms_minus_configured_server_delay_median": median, "ssh_command_ms_minus_configured_server_delay_p95": p95, "peak_rss_bytes": peak_rss, "peak_fds": peak_fds, "peak_threads": peak_threads, "peak_ssh_processes": peak_ssh, "cpu_seconds": cpu}


configured_delay_ns = 0


def run_campaign(binary: Path, state_dir: Path, known_hosts: Path, response_path: Path, delay_path: Path, fault_path: Path, fixture_path: Path, report_path: Path, profiles: list[str] | None = None, fleet_sizes: list[int] | None = None) -> int:
    global configured_delay_ns
    state_dir.mkdir(parents=True, exist_ok=True)
    fixture = json.loads(fixture_path.read_text())
    report_path.parent.mkdir(parents=True, exist_ok=True)
    records = []
    completed = set()
    if report_path.exists():
        for line in report_path.read_text().splitlines():
            try:
                prior = json.loads(line)
                completed.add((prior["profile"], prior["targets"], prior["global_concurrency"], prior["per_host_concurrency"]))
                records.append(prior)
            except (ValueError, KeyError):
                continue
    for profile, delay_ms, payload_size in PROFILES:
        if profiles and profile not in profiles:
            continue
        response_path.write_bytes(payload_of_size(fixture, payload_size))
        delay_path.write_text(f"{delay_ms}\n")
        fault_path.write_text(profile_fault_map(profile))
        configured_delay_ns = delay_ms * 1_000_000
        for target_count in FLEET_SIZES:
            if fleet_sizes and target_count not in fleet_sizes:
                continue
            config_path = state_dir / f"{profile.lower()}-{target_count}.yaml"
            config_path.write_text(serialize_fleet_config(fleet_config(target_count, known_hosts)))
            for global_limit, host_limit in CONCURRENCY:
                name = f"{profile.lower()}-{target_count}-global{global_limit}-host{host_limit}"
                if (profile, target_count, global_limit, host_limit) in completed:
                    continue
                output = state_dir / f"{name}.json"
                result = run_one(binary, config_path, target_count, global_limit, host_limit, output)
                record = {"profile": profile, "configured_server_delay_ms": delay_ms, "payload_bytes_per_response": payload_size, "emulated_versions": {"postgres": "17.x-emulated", "pgbackrest": "2.60.1-response-emulator"}, **result}
                records.append(record)
                completed.add((profile, target_count, global_limit, host_limit))
                with report_path.open("a") as stream:
                    stream.write(json.dumps(record, sort_keys=True) + "\n")
                    stream.flush()
                    os.fsync(stream.fileno())
                print(json.dumps(record, sort_keys=True), flush=True)
    (state_dir / "completed.json").write_text(json.dumps({"runs": records, "count": len(records)}, indent=2) + "\n")
    return 0


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, required=True)
    parser.add_argument("--state-dir", type=Path, default=Path("lab/state/phase7-transport"))
    parser.add_argument("--known-hosts", type=Path, default=Path("lab/state/phase7-known-hosts"))
    parser.add_argument("--response", type=Path, default=Path("lab/state/phase7-response.json"))
    parser.add_argument("--delay", type=Path, default=Path("lab/state/phase7-delay-ms"))
    parser.add_argument("--fault-map", type=Path, default=Path("lab/state/phase7-fault-map"))
    parser.add_argument("--fixture", type=Path, default=Path("testdata/fixtures/default.json"))
    parser.add_argument("--report", type=Path, default=Path("reports/phase7-ssh-matrix.jsonl"))
    parser.add_argument("--profile", action="append", choices=[name for name, _, _ in PROFILES], help="run only this profile; repeatable (default: all)")
    parser.add_argument("--targets", action="append", type=int, choices=sorted(FLEET_SIZES), help="run only this fleet size; repeatable (default: all)")
    args = parser.parse_args()
    return run_campaign(args.binary.resolve(), args.state_dir.resolve(), args.known_hosts.resolve(), args.response.resolve(), args.delay.resolve(), args.fault_map.resolve(), args.fixture.resolve(), args.report.resolve(), args.profile, args.targets)


if __name__ == "__main__":
    raise SystemExit(main())
