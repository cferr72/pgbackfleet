import pathlib
import unittest


ROOT = pathlib.Path(__file__).resolve().parents[1]


class ToolchainContractTests(unittest.TestCase):
    def test_declared_minimum_matches_ci_and_lab_messages(self):
        go_mod = (ROOT / "go.mod").read_text()
        ci = (ROOT / ".github/workflows/ci.yml").read_text()
        lab_run = (ROOT / "lab/run.sh").read_text()
        lab_negative = (ROOT / "lab/negative-cases.sh").read_text()
        self.assertIn("go 1.26.12", go_mod)
        self.assertIn("go-version: '1.27.5'", ci)
        self.assertIn("Go 1.26.12+ is required", lab_run)
        self.assertIn("Go 1.26.12+ is required", lab_negative)


if __name__ == "__main__":
    unittest.main()
