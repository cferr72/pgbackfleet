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
            with patch.object(SOAK.time, "time", side_effect=lambda: next(clock)), \
                 patch.object(SOAK.time, "monotonic", return_value=0), \
                 patch.object(SOAK, "run_logged", return_value=(0, {})):
                self.assertEqual(SOAK.run_soak(root / "binary", root / "normal", root / "fault", database, state, 1, 0), 0)
            records = [json.loads(line) for line in (state / "checkpoints.jsonl").read_text().splitlines()]
            self.assertEqual([r["checkpoint_hours"] for r in records if r["kind"] == "checkpoint"], [1])
            self.assertGreaterEqual(records[-1]["actual_elapsed_seconds"], 3600)

    def test_restart_cycle_counter_ignores_checkpoint_records(self):
        with tempfile.TemporaryDirectory() as temporary:
            rows = Path(temporary) / "checkpoints.jsonl"
            rows.write_text('\n'.join(json.dumps(row) for row in (
                {"kind": "cycle", "cycle": 1},
                {"kind": "checkpoint", "checkpoint_hours": 1},
                {"kind": "cycle", "cycle": 2},
            )))
            self.assertEqual(SOAK.completed_cycles(rows), 2)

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
