#!/usr/bin/env python3
"""Deterministic synthetic non-preemptive backup scheduler comparison."""
from __future__ import annotations

import argparse
import csv
import heapq
import random
import time
from dataclasses import dataclass
from pathlib import Path


@dataclass(frozen=True)
class Job:
    id: str
    release: int
    deadline: int
    duration: int  # estimated duration used for admission
    priority: int
    resources: tuple[str, ...]
    actual_duration: int | None = None


@dataclass(frozen=True)
class Result:
    algorithm: str
    duration_error_pct: int
    schedule: tuple[tuple[str, int, int], ...]
    latency_ms: float
    missed_deadlines: int
    completion: int
    max_concurrency: int
    resource_conflicts: int
    starvation: int
    utilization: float
    repo_utilization: float


def make_jobs(n: int, seed: int, duration_error_pct: int = 0) -> list[Job]:
    """Create synthetic jobs; duration_error_pct perturbs actual runtime only."""
    rng = random.Random(seed)
    hosts = [f"host-{i}" for i in range(max(3, min(100, n // 5 + 1)))]
    repos = [f"repo-{i}" for i in range(max(1, min(10, n // 100 + 1)))]
    jobs = []
    for i in range(n):
        release = rng.randrange(0, max(5, n // 10))
        estimate = rng.randint(1, 5)
        slack = rng.randint(3, 80)
        resources = (
            "global",
            hosts[i % len(hosts)],
            repos[(i * 7) % len(repos)],
            f"storage-{i % 4}",
            f"network-{i % 2}",
        )
        if duration_error_pct:
            sign = rng.choice((-1, 1))
            actual = max(1, round(estimate * (1 + sign * duration_error_pct / 100)))
        else:
            actual = estimate
        jobs.append(
            Job(
                f"j{i:05}",
                release,
                release + estimate + slack,
                estimate,
                rng.randint(1, 100),
                resources,
                actual,
            )
        )
    return jobs


def capacity(resource: str) -> int:
    if resource == "global":
        return 6
    if resource.startswith("repo-"):
        return 3
    if resource.startswith("network-"):
        return 2
    if resource.startswith("storage-"):
        return 2
    return 1


def _key(algorithm: str, job: Job) -> tuple:
    if algorithm in ("fixed", "fifo"):
        return (job.release, job.id)
    if algorithm == "edf":
        return (job.deadline, job.release, job.id)
    if algorithm == "least_slack":
        return (job.deadline - job.release - job.duration, job.deadline, job.id)
    if algorithm == "weighted_priority":
        return (-job.priority, job.deadline, job.release, job.id)
    raise ValueError(f"unknown algorithm: {algorithm}")


def _count_conflicts(schedule, by_id: dict[str, Job]) -> int:
    events_by_resource: dict[str, dict[int, int]] = {}
    for job_id, start, _estimated_end in schedule:
        job = by_id[job_id]
        actual_end = start + (job.actual_duration or job.duration)
        for resource in job.resources:
            events = events_by_resource.setdefault(resource, {})
            events[start] = events.get(start, 0) + 1
            events[actual_end] = events.get(actual_end, 0) - 1

    conflicts = 0
    for resource, events in events_by_resource.items():
        active = 0
        for instant in sorted(events):
            active += events[instant]
            conflicts += max(0, active - capacity(resource))
    return conflicts


def run(jobs: list[Job], algorithm: str, duration_error_pct: int = 0) -> Result:
    started = time.perf_counter()
    pending = sorted(jobs, key=lambda job: _key(algorithm, job))
    schedule = []

    if algorithm == "fixed":
        # Deliberately unsafe baseline: start on each fixed release slot and ignore capacity.
        for job in pending:
            schedule.append((job.id, job.release, job.release + job.duration))
    else:
        # Conservative earliest-fit lane heuristic. It does not fill gaps in a lane.
        lanes: dict[str, list[int]] = {}
        for job in pending:
            selected = []
            earliest = job.release
            for resource in job.resources:
                lane_heap = lanes.setdefault(resource, [0] * capacity(resource))
                heapq.heapify(lane_heap)
                free_at = heapq.heappop(lane_heap)
                selected.append((lane_heap, free_at))
                earliest = max(earliest, free_at)
            estimated_end = earliest + job.duration
            for lane_heap, _free_at in selected:
                heapq.heappush(lane_heap, estimated_end)
            schedule.append((job.id, earliest, estimated_end))

    elapsed = (time.perf_counter() - started) * 1000
    by_id = {job.id: job for job in jobs}
    actual_ends = [start + (by_id[job_id].actual_duration or by_id[job_id].duration)
                   for job_id, start, _ in schedule]
    missed = sum(
        end > by_id[job_id].deadline
        for (job_id, _, _), end in zip(schedule, actual_ends)
    )
    events = {}
    for (job_id, start, _), actual_end in zip(schedule, actual_ends):
        events[start] = events.get(start, 0) + 1
        events[actual_end] = events.get(actual_end, 0) - 1
    active = maximum = 0
    for instant in sorted(events):
        active += events[instant]
        maximum = max(maximum, active)

    conflicts = _count_conflicts(schedule, by_id)
    starvation = sum(
        start - by_id[job_id].release > 200
        for job_id, start, _ in schedule
    )
    finish = max(actual_ends, default=0)
    busy = sum(job.actual_duration or job.duration for job in jobs)
    global_capacity = capacity("global")
    utilization = busy / max(1, finish * global_capacity)
    repos = sorted({resource for job in jobs for resource in job.resources
                    if resource.startswith("repo-")})
    repo_busy = sum(
        job.actual_duration or job.duration
        for job in jobs
        for resource in job.resources
        if resource.startswith("repo-")
    )
    repo_capacity_time = finish * sum(capacity(repo) for repo in repos)
    repo_utilization = repo_busy / max(1, repo_capacity_time)
    return Result(
        algorithm, duration_error_pct, tuple(schedule), elapsed, missed, finish,
        maximum, conflicts, starvation, utilization, repo_utilization,
    )


def write_csv(results: list[Result], path: Path) -> None:
    with path.open("w", newline="") as stream:
        writer = csv.writer(stream)
        writer.writerow([
            "algorithm", "duration_error_pct", "latency_ms", "missed_deadlines",
            "completion", "max_concurrency", "resource_conflicts",
            "starvation_over_200", "global_utilization", "repository_utilization",
        ])
        for result in results:
            writer.writerow([
                result.algorithm, result.duration_error_pct,
                f"{result.latency_ms:.3f}", result.missed_deadlines,
                result.completion, result.max_concurrency, result.resource_conflicts,
                result.starvation, f"{result.utilization:.4f}",
                f"{result.repo_utilization:.4f}",
            ])


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("--jobs", type=int, nargs="+", default=[10, 100, 1000, 10000])
    parser.add_argument("--seed", type=int, default=20261216)
    parser.add_argument("--output", type=Path, default=Path("scheduler-results.csv"))
    args = parser.parse_args()
    results = []
    for count in args.jobs:
        for error_pct in (0, 25, 50, 100):
            for algorithm in ("fixed", "fifo", "edf", "least_slack", "weighted_priority"):
                jobs = make_jobs(count, args.seed, error_pct)
                result = run(jobs, algorithm, error_pct)
                results.append(result)
                print(
                    f"jobs={count} error={error_pct:+d}% {algorithm}: "
                    f"latency={result.latency_ms:.2f}ms misses={result.missed_deadlines} "
                    f"conflicts={result.resource_conflicts} completion={result.completion} "
                    f"max_concurrency={result.max_concurrency} repo_util={result.repo_utilization:.3f}"
                )
    write_csv(results, args.output)
    print(f"wrote {len(results)} results to {args.output}")


if __name__ == "__main__":
    main()
