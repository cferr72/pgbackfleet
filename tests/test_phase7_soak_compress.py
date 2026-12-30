import fcntl
import importlib.util
import json
import shutil
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest import mock

SCRIPT = Path(__file__).resolve().parents[1] / "scripts" / "phase7-soak-compress.py"
SPEC = importlib.util.spec_from_file_location("phase7_soak_compress", SCRIPT)
compress = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(compress)


@unittest.skipUnless(shutil.which("zstd"), "zstd is not installed")
class SoakCompressTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.state = Path(temp.name)
        self.cycles = self.state / "cycles"
        self.cycles.mkdir()

    def export(self, cycle):
        path = self.cycles / f"cycle-{cycle:05d}-reader.json"
        path.write_text(json.dumps({"cycle": cycle}))
        return path

    def record(self, *cycles, tail=""):
        rows = [json.dumps({"kind": "cycle", "cycle": n}) + "\n" for n in cycles]
        (self.state / "checkpoints.jsonl").write_text("".join(rows) + tail)

    def test_only_finished_reader_exports_are_compressed(self):
        first, running = self.export(1), self.export(2)
        schedule = self.cycles / "cycle-00001-schedule.json"
        schedule.write_text("{}")
        self.record(1, tail='{"kind": "cycle", "cyc')
        self.assertEqual(compress.compress_finished(self.state), (1, 0))
        self.assertFalse(first.exists())
        self.assertTrue(running.exists())
        self.assertTrue(schedule.exists())
        restored = subprocess.run(["zstd", "-dcq", f"{first}.zst"], check=True, capture_output=True).stdout
        self.assertEqual(json.loads(restored), {"cycle": 1})
        self.assertEqual(compress.compress_finished(self.state), (0, 0))

    def test_partial_archive_is_replaced(self):
        path = self.export(1)
        archive = Path(f"{path}.zst")
        archive.write_bytes(b"partial")
        self.record(1)
        self.assertEqual(compress.compress_finished(self.state), (1, 0))
        subprocess.run(["zstd", "-tq", str(archive)], check=True)

    def test_failure_keeps_export_and_is_reported(self):
        path = self.export(1)
        self.record(1)
        failure = subprocess.CompletedProcess([], 1, "", "disk full")
        with mock.patch.object(compress.subprocess, "run", return_value=failure):
            self.assertEqual(compress.watch(self.state, 0), 1)
        self.assertTrue(path.exists())

    def test_runner_lock_is_detected(self):
        self.assertFalse(compress.runner_active(self.state))
        with (self.state / "runner.lock").open("a+") as lock:
            fcntl.flock(lock, fcntl.LOCK_EX)
            self.assertTrue(compress.runner_active(self.state))
        self.assertFalse(compress.runner_active(self.state))

    def test_watch_runs_until_runner_stops(self):
        self.record(1)
        self.export(1)

        def next_cycle(_seconds):
            self.export(2)
            self.record(1, 2)

        with mock.patch.object(compress, "runner_active", side_effect=[True, False]), \
                mock.patch.object(compress.time, "sleep", side_effect=next_cycle) as sleep:
            self.assertEqual(compress.watch(self.state, 5), 0)
        sleep.assert_called_once_with(5)
        self.assertEqual(list(self.cycles.glob("*.json")), [])
        self.assertEqual(len(list(self.cycles.glob("*.zst"))), 2)

    def test_missing_state_dir_is_an_error(self):
        result = subprocess.run([sys.executable, str(SCRIPT), "--state-dir", str(self.state / "none")], capture_output=True, text=True)
        self.assertEqual(result.returncode, 2)


if __name__ == "__main__":
    unittest.main()
