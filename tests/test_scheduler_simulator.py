import sys
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).parents[1] / "experiments" / "scheduler"))
import simulate


class SchedulerSimulatorTests(unittest.TestCase):
    def test_seed_is_deterministic(self):
        self.assertEqual(simulate.make_jobs(25, 7), simulate.make_jobs(25, 7))

    def test_capacity_aware_heuristics_respect_estimated_runtime_constraints(self):
        jobs = simulate.make_jobs(100, 17)
        for algorithm in ("fifo", "edf", "least_slack", "weighted_priority"):
            result = simulate.run(jobs, algorithm)
            self.assertEqual(result.resource_conflicts, 0)
            self.assertEqual(len(result.schedule), len(jobs))
            self.assertGreaterEqual(result.max_concurrency, 1)
            self.assertGreaterEqual(result.repo_utilization, 0)

    def test_fixed_baseline_can_violate_resource_constraints(self):
        result = simulate.run(simulate.make_jobs(100, 17), "fixed")
        self.assertGreater(result.resource_conflicts, 0)

    def test_runtime_underestimate_can_cause_real_conflicts(self):
        jobs = [
            simulate.Job("a", 0, 100, 2, 1, ("global", "host-1", "repo-1"), 8),
            simulate.Job("b", 1, 100, 2, 1, ("global", "host-1", "repo-1"), 8),
        ]
        result = simulate.run(jobs, "fifo", duration_error_pct=100)
        self.assertGreater(result.resource_conflicts, 0)

    def test_infeasible_job_is_reported_as_deadline_miss(self):
        job = simulate.Job("long", 0, 2, 5, 1, ("host-1",))
        result = simulate.run([job], "edf")
        self.assertEqual(result.missed_deadlines, 1)

    def test_unknown_algorithm_rejected(self):
        with self.assertRaises(ValueError):
            simulate.run(simulate.make_jobs(1, 1), "optimal")


if __name__ == "__main__":
    unittest.main()
