from pathlib import Path
import unittest


ROOT = Path(__file__).resolve().parents[1]


class Phase7TransportLabTest(unittest.TestCase):
    def test_disposable_compose_declares_eight_distinct_pinned_endpoint_ports(self):
        compose = (ROOT / "lab/phase7-ssh.yaml").read_text()
        ports = [f"127.0.0.1:{port}:22" for port in range(2230, 2238)]
        self.assertEqual(compose.count("build: {context: ., dockerfile: Dockerfile"), 1)
        self.assertEqual(compose.count("ports:"), 8)
        for endpoint in range(8):
            self.assertIn(f"emu{endpoint:02d}:", compose)
        for port in ports:
            self.assertIn(port, compose)
        self.assertIn("phase7-repository: {name: lab_shared-repository, external: true}", compose)

    def test_controlled_wrapper_has_emulated_failures_and_bounded_payload_case(self):
        wrapper = (ROOT / "lab/controlled-pgbackrest.sh").read_text()
        for mode in ("intermittent", "malformed", "oversized", "error"):
            self.assertIn(mode, wrapper)
        self.assertIn("16777217", wrapper)
        self.assertIn("/lab/response.json", wrapper)
        self.assertIn("slow) delay_ms=$((delay_ms + 400))", wrapper)


if __name__ == "__main__":
    unittest.main()
