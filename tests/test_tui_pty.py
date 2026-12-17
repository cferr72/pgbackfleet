import os
import pty
import shutil
import fcntl
import signal
import struct
import subprocess
import tempfile
import termios
import time
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
GO = shutil.which("go")


class TuiPtyTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        if not GO:
            raise unittest.SkipTest("Go toolchain is unavailable")
        cls.temp = tempfile.TemporaryDirectory()
        cls.binary = Path(cls.temp.name) / "pgbackfleet"
        subprocess.run([GO, "build", "-trimpath", "-o", str(cls.binary), "./cmd/pgbackfleet"], cwd=ROOT, check=True)

    @classmethod
    def tearDownClass(cls):
        cls.temp.cleanup()

    def test_copied_binary_launches_demo_without_source_tree_and_keys_change_domain_selection(self):
        with tempfile.TemporaryDirectory() as elsewhere:
            copied = Path(elsewhere) / "fleet-console"
            shutil.copy2(self.binary, copied)
            master, slave = pty.openpty()
            env = dict(os.environ, TERM="xterm-256color", NO_COLOR="1")
            proc = subprocess.Popen(
                [str(copied), "tui", "--demo", "--clusters", "50"],
                cwd=elsewhere, stdin=slave, stdout=slave, stderr=slave, env=env,
                close_fds=True,
            )
            os.close(slave)
            output = bytearray()
            try:
                deadline = time.monotonic() + 30
                while b"SYNTHETIC DATA" not in output and time.monotonic() < deadline:
                    self._read(master, output, 0.2)
                self.assertIn(b"SYNTHETIC DATA", output, "copied binary did not launch embedded demo")

                os.write(master, b"\r")
                self._collect(master, output, b"Repository repo-1", 5)
                os.write(master, b"\x1b")
                self._collect(master, output, b"FLEET", 3)
                os.write(master, b"j\r")
                self._collect(master, output, b"Repository repo-2", 5)
                self.assertIn(b"Target target-cluster-001", output)
                self.assertIn(b"Repository repo-1", output)
                self.assertIn(b"Repository repo-2", output)
            finally:
                if proc.poll() is None:
                    os.write(master, b"q")
                    try:
                        proc.wait(timeout=5)
                    except subprocess.TimeoutExpired:
                        proc.terminate()
                        proc.wait(timeout=5)
                os.close(master)

    def test_live_resize_reflows_navigation_without_restarting(self):
        master, slave = pty.openpty()
        fcntl.ioctl(slave, termios.TIOCSWINSZ, struct.pack("HHHH", 40, 120, 0, 0))
        env = dict(os.environ, TERM="xterm-256color", NO_COLOR="1")
        proc = subprocess.Popen(
            [str(self.binary), "tui", "--demo", "--clusters", "50"],
            cwd=ROOT, stdin=slave, stdout=slave, stderr=slave, env=env,
            close_fds=True,
        )
        os.close(slave)
        output = bytearray()
        try:
            self._collect(master, output, b"F3 Scheduler", 30)
            fcntl.ioctl(master, termios.TIOCSWINSZ, struct.pack("HHHH", 24, 80, 0, 0))
            os.kill(proc.pid, signal.SIGWINCH)
            self._collect(master, output, b"F3 Sched", 5)
            tail = output[output.rfind(b"F3 Sched"):]
            self.assertIn(b"READ ONLY", tail)
        finally:
            if proc.poll() is None:
                os.write(master, b"q")
                try:
                    proc.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    proc.terminate()
                    proc.wait(timeout=5)
            os.close(master)

    @staticmethod
    def _read(fd, output, timeout):
        import select
        ready, _, _ = select.select([fd], [], [], timeout)
        if ready:
            try:
                output.extend(os.read(fd, 65536))
            except OSError:
                pass

    def _collect(self, fd, output, marker, timeout):
        deadline = time.monotonic() + timeout
        start = len(output)
        while marker not in output[start:] and time.monotonic() < deadline:
            self._read(fd, output, 0.1)
        self.assertIn(marker, output[start:], f"PTY did not display {marker!r} after keyboard input")


if __name__ == "__main__":
    unittest.main()
