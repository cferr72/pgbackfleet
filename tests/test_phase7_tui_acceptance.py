import importlib.util
import os
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
SPEC = importlib.util.spec_from_file_location("phase7_tui", ROOT / "scripts/phase7-tui-acceptance.py")
TUI = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(TUI)
GO = shutil.which("go")

TRACEBACK = """SIGQUIT: quit
PC=0x1 m=0 sigcode=0

goroutine 0 gp=0x1 m=0 mp=0x2 [idle]:
runtime.futex()

goroutine 1 gp=0xc000002380 m=nil [select, 2 minutes]:
main.main()

goroutine 34 [chan receive]:
created by example.com/pkg.(*T).Run in goroutine 1
goroutine 35 [select]:
created by example.com/pkg.(*T).Run in goroutine 1
"""


class Phase7TuiAcceptanceTest(unittest.TestCase):
    def test_percentile_uses_the_nearest_rank(self):
        self.assertEqual(TUI.percentile([float(value) for value in range(1, 41)], 0.95), 38.0)
        self.assertEqual(TUI.percentile([7.0], 0.95), 7.0)
        with self.assertRaises(ValueError):
            TUI.percentile([], 0.95)

    def test_status_line_is_the_newest_one_and_not_a_panel_title(self):
        text = TUI.plain("FLEET   group host · sort host ↑   · collecting 3/500   · focus table\r\n SCHEDULER · ADVISORY · NO EXECUTION\r\n".encode() + b"\x1b[2;1H\x1b[0m" + "FLEET   group host · sort host ↑   · focus table\x1b[K\r\n".encode())
        self.assertEqual(TUI.last_context(text), "FLEET   group host · sort host ↑   · focus table")
        cut = "FLEET   group host · sort host ↑   · collecting 3/500   · live refresh cancelled; retained obs"
        self.assertEqual(TUI.last_context(cut + "\r\n"), cut)
        self.assertIsNone(TUI.last_context(cut), "an incomplete line must not be read")
        self.assertIsNone(TUI.last_context(" SCHEDULER · ADVISORY · NO EXECUTION"))

    def test_goroutines_are_counted_in_a_runtime_traceback(self):
        self.assertEqual(TUI.count_goroutines(TRACEBACK), 4)
        self.assertEqual(TUI.goroutine_origins(TRACEBACK), {"example.com/pkg.(*T).Run": 2})
        self.assertEqual(TUI.count_goroutines("exit status 2"), 0)

    def test_child_processes_are_counted_until_they_end(self):
        with subprocess.Popen(["sleep", "30"]) as child:
            self.assertGreaterEqual(TUI.child_processes(os.getpid()), 1)
            child.kill()
        self.assertEqual(TUI.child_processes(os.getpid()), 0)

    @unittest.skipUnless(GO, "Go toolchain is unavailable")
    def test_navigation_is_measured_on_the_demo_fleet(self):
        with tempfile.TemporaryDirectory() as temporary:
            binary = Path(temporary) / "pgbackfleet"
            subprocess.run([GO, "build", "-trimpath", "-o", str(binary), "./cmd/pgbackfleet"], cwd=ROOT, check=True)
            result = TUI.measure_navigation(binary, ["--demo"], 1)
        self.assertEqual(result["switches"], 8)
        self.assertEqual(result["focus_changes"], 2 * TUI.FOCUS_CHANGES)
        self.assertEqual(result["exit_code"], 0)
        self.assertGreater(result["p95_ms"], 0)


if __name__ == "__main__":
    unittest.main()
