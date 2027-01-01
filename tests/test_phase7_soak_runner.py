import importlib.util
import json
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch


ROOT = Path(__file__).resolve().parents[1]
SPEC = importlib.util.spec_from_file_location("phase7_soak", ROOT / "scripts/phase7-soak.py")
SOAK = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(SOAK)


class Phase7SoakRunnerTest(unittest.TestCase):
    def test_runs_final_cycle_when_deadline_passes_during_interval(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            state = root / "state"
            state.mkdir()
            (state / "run.json").write_text(json.dumps({"active_seconds": 3599}))
            database = root / "history.sqlite"
            database.touch()
            clock = iter([0, 2, 2, 2])
            def fake_run(command, stdout, stderr):
                if str(stdout).endswith('-schedule.json'):
                    stdout.write_text(json.dumps({"results": [{"plan": {}}]}))
                return 0, {}
            with patch.object(SOAK.time, "time", side_effect=lambda: next(clock)), \
                 patch.object(SOAK.time, "monotonic", return_value=0), \
                 patch.object(SOAK, "check_schedule", return_value={}), \
                 patch.object(SOAK, "check_independent_validation"), \
                 patch.object(SOAK, "run_logged", side_effect=fake_run):
                self.assertEqual(SOAK.run_soak(root / "binary", root / "normal", root / "fault", database, state, 1, 0), 0)
            records = [json.loads(line) for line in (state / "checkpoints.jsonl").read_text().splitlines()]
            self.assertEqual([r["checkpoint_hours"] for r in records if r["kind"] == "checkpoint"], [1])
            self.assertGreaterEqual(records[-1]["actual_elapsed_seconds"], 3600)

    def test_independent_validation_distinguishes_policy_and_hard_findings(self):
        with tempfile.TemporaryDirectory() as temporary:
            path = Path(temporary) / "validation.json"
            path.write_text(json.dumps({"violations": [{"code": "projected_policy_interval"}]}))
            SOAK.check_independent_validation(path, 2, {"policy_interval_findings": 1})
            path.write_text(json.dumps({"violations": [{"code": "window_violation"}]}))
            with self.assertRaisesRegex(ValueError, "hard"):
                SOAK.check_independent_validation(path, 2, {"policy_interval_findings": 0})

    def test_schedule_audit_requires_complete_recurring_jobs_and_classifies_findings(self):
        report = {"schema_version": 2, "results": [{"algorithm": "edf", "metrics": {"required_jobs": 2, "scheduled_jobs": 2}, "plan": {"decisions": [{"scheduled": True, "occurrence": 1}, {"scheduled": True, "occurrence": 2}], "validation": [{"code": "projected_policy_interval"}]}}]}
        with tempfile.TemporaryDirectory() as temporary:
            path = Path(temporary) / "schedule.json"
            def audit():
                path.write_text(json.dumps(report))
                return SOAK.check_schedule(path, minimum_jobs=2, minimum_recurring=1)
            self.assertEqual(audit()["policy_interval_findings"], 1)
            report["results"][0]["plan"]["validation"].append({"code": "window_violation"})
            with self.assertRaisesRegex(ValueError, "hard-constraint"):
                audit()
            report["results"][0]["plan"]["validation"] = []
            report["results"][0]["plan"]["decisions"].pop()
            with self.assertRaisesRegex(ValueError, "incomplete"):
                audit()
            report["results"][0]["plan"]["decisions"] = []
            with self.assertRaisesRegex(ValueError, "empty"):
                audit()

    def test_target_count_scales_the_required_jobs(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            args = (root / "binary", root / "normal", root / "fault", root / "db", root / "state")

            def run_logged(command, *_):
                return (3 if str(root / "fault") in command else 0), {}

            with patch.object(SOAK, "run_logged", side_effect=run_logged), \
                 patch.object(SOAK, "CHECKPOINT_HOURS", (0,)), \
                 patch.object(SOAK, "check_schedule", side_effect=ValueError("stop here")) as audit:
                with self.assertRaises(RuntimeError):
                    SOAK.run_soak(*args, duration_hours=0, interval_seconds=0, targets=500)
            self.assertEqual(audit.call_args.args[1:], (4000, 3000))
            self.assertEqual(json.loads((root / "state" / "run.json").read_text())["targets"], 500)

    def test_records_the_write_ahead_log_and_stops_when_it_is_not_reclaimed(self):
        for size, passes in ((0, True), (SOAK.MAX_WAL_BYTES + 1, False)):
            with self.subTest(size=size), tempfile.TemporaryDirectory() as directory:
                root = Path(directory)
                with (root / "db-wal").open("wb") as stream:
                    stream.truncate(size)
                args = (root / "binary", root / "normal", root / "fault", root / "db", root / "state")

                def run_logged(command, stdout, *_):
                    if str(stdout).endswith("-schedule.json"):
                        stdout.write_text(json.dumps({"results": [{"plan": {}}]}))
                    return 0, {}

                with patch.object(SOAK, "run_logged", side_effect=run_logged), \
                     patch.object(SOAK, "CHECKPOINT_HOURS", (0,)), \
                     patch.object(SOAK, "check_schedule", return_value={}), \
                     patch.object(SOAK, "check_independent_validation"):
                    if passes:
                        self.assertEqual(SOAK.run_soak(*args, duration_hours=0, interval_seconds=0), 0)
                    else:
                        with self.assertRaisesRegex(RuntimeError, "write-ahead log"):
                            SOAK.run_soak(*args, duration_hours=0, interval_seconds=0)
                row = json.loads((root / "state" / "checkpoints.jsonl").read_text().splitlines()[0])
                self.assertEqual(row["wal_bytes"], size)

    def test_restart_cycle_counter_ignores_checkpoint_records(self):
        with tempfile.TemporaryDirectory() as temporary:
            rows = Path(temporary) / "checkpoints.jsonl"
            rows.write_text('\n'.join(json.dumps(row) for row in (
                {"kind": "cycle", "cycle": 1},
                {"kind": "checkpoint", "checkpoint_hours": 1},
                {"kind": "cycle", "cycle": 2},
            )))
            self.assertEqual(SOAK.completed_cycles(rows), 2)

    def test_failed_schedule_does_not_record_a_checkpoint(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            state = root / "state"
            state.mkdir()
            (state / "run.json").write_text(json.dumps({"active_seconds": 3599}))
            database = root / "history.sqlite"
            database.touch()
            clock = iter([0, 2, 2, 2])
            with patch.object(SOAK.time, "time", side_effect=lambda: next(clock)), \
                 patch.object(SOAK.time, "monotonic", return_value=0), \
                 patch.object(SOAK, "check_schedule", side_effect=ValueError("empty")), \
                 patch.object(SOAK, "run_logged", return_value=(0, {})):
                with self.assertRaisesRegex(RuntimeError, "empty"):
                    SOAK.run_soak(root / "binary", root / "normal", root / "fault", database, state, 1, 0)
            records = [json.loads(line) for line in (state / "checkpoints.jsonl").read_text().splitlines()]
            self.assertEqual([r["kind"] for r in records], ["cycle"])

    def test_zero_duration_initializes_restart_state_without_claiming_checkpoints(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            args = (root / "binary", root / "normal.yaml", root / "fault.yaml", root / "history.sqlite", root / "state")
            self.assertEqual(SOAK.run_soak(*args, duration_hours=0, interval_seconds=0), 0)
            first = json.loads((root / "state/run.json").read_text())
            self.assertEqual(SOAK.run_soak(*args, duration_hours=0, interval_seconds=0), 0)
            second = json.loads((root / "state/run.json").read_text())
            self.assertEqual(first["started_at"], second["started_at"])
            self.assertEqual(second["active_seconds"], 0)
            self.assertFalse((root / "state/checkpoints.jsonl").exists())

    def test_process_probe_reports_current_process_resources(self):
        values = SOAK.read_proc(__import__("os").getpid())
        self.assertIsNotNone(values)
        self.assertGreater(values[0], 0)
        self.assertGreater(values[1], 0)
        self.assertGreaterEqual(values[2], 1)
        self.assertGreaterEqual(values[3], 0)

    def test_process_probes_handle_proc_entries_that_exit_during_read(self):
        with patch.object(Path, "read_text", side_effect=ProcessLookupError):
            self.assertIsNone(SOAK.read_proc(1234))
        with patch.object(Path, "read_bytes", side_effect=ProcessLookupError):
            self.assertEqual(SOAK.process_snapshot(), (0, 0))


if __name__ == "__main__":
    unittest.main()
