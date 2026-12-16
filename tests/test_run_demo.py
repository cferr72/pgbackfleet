import os
import subprocess
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]

class DemoLauncherTest(unittest.TestCase):
    def test_launcher_is_executable_valid_shell_and_builds_offline_demo(self):
        launcher = ROOT / "run-demo.sh"
        self.assertTrue(os.access(launcher, os.X_OK))
        subprocess.run(["sh", "-n", str(launcher)], check=True)
        source = launcher.read_text()
        self.assertIn("go build -o pgbackfleet ./cmd/pgbackfleet", source)
        self.assertIn('exec ./pgbackfleet tui --demo "$@"', source)

if __name__ == "__main__":
    unittest.main()
