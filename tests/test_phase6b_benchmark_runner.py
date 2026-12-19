import importlib.util
import json
from pathlib import Path
import tempfile
import unittest
from unittest import mock


ROOT = Path(__file__).resolve().parents[1]
SPEC = importlib.util.spec_from_file_location("phase6b_runner", ROOT / "scripts/run-phase6b-acceptance.py")
RUNNER = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(RUNNER)


class Phase6BAcceptanceRunnerTests(unittest.TestCase):
    def test_artifact_records_commit_seed_strategy_and_validation_contract(self):
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory)
            popen = mock.Mock()
            popen.stdout = iter(["PASS TestPhase6BNominalAcceptance\n"])
            popen.wait.return_value = 0
            git_value = lambda root, *args: "" if args == ("status", "--porcelain") else "a" * 40
            with mock.patch.object(RUNNER, "git_value", side_effect=git_value), mock.patch.object(RUNNER.subprocess, "check_output", return_value="go version go1.27.5 linux/amd64\n"), mock.patch.object(RUNNER.subprocess, "Popen", return_value=popen):
                self.assertEqual(RUNNER.run_cohort(ROOT, 1000, output), 0)
            artifact = json.loads((output / "nominal-1000.json").read_text())
            self.assertEqual(artifact["status"], "complete")
            self.assertEqual(artifact["commit"], "a" * 40)
            self.assertEqual(len(artifact["seeds"]), 5)
            self.assertEqual(artifact["completed_seeds"], artifact["seeds"])
            self.assertIn("effective_backup_types", artifact["independent_checks"])
            self.assertEqual(artifact["exit_code"], 0)

    def test_completed_same_commit_cohort_is_resumed_without_rerun(self):
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory)
            (output / "nominal-1000.json").write_text(json.dumps({"status": "complete", "commit": "b" * 40}))
            git_value = lambda root, *args: "" if args == ("status", "--porcelain") else "b" * 40
            with mock.patch.object(RUNNER, "git_value", side_effect=git_value), mock.patch.object(RUNNER.subprocess, "Popen") as popen:
                self.assertEqual(RUNNER.run_cohort(ROOT, 1000, output), 0)
                popen.assert_not_called()

    def test_incomplete_cohort_resumes_only_missing_seed_checkpoints(self):
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory)
            first = 20261220
            (output / "nominal-1000.json").write_text(json.dumps({
                "status": "running", "commit": "d" * 40, "completed_seeds": [first],
                "seeds": [first, 20261226, 20261232, 20261238, 20261244],
                "seed_results": {str(first): {"status": "complete", "exit_code": 0}},
            }))
            popen = mock.Mock()
            popen.stdout = iter([])
            popen.wait.return_value = 0
            git_value = lambda root, *args: "" if args == ("status", "--porcelain") else "d" * 40
            with mock.patch.object(RUNNER, "git_value", side_effect=git_value), mock.patch.object(RUNNER.subprocess, "Popen", return_value=popen) as start:
                self.assertEqual(RUNNER.run_cohort(ROOT, 1000, output), 0)
            self.assertEqual(start.call_count, 4)
            artifact = json.loads((output / "nominal-1000.json").read_text())
            self.assertEqual(artifact["status"], "complete")
            self.assertEqual(artifact["completed_seeds"], artifact["seeds"])

    def test_dirty_worktree_cannot_be_labeled_with_head_commit(self):
        with tempfile.TemporaryDirectory() as directory, mock.patch.object(
            RUNNER, "git_value", side_effect=lambda root, *args: "modified" if args == ("status", "--porcelain") else "c" * 40
        ):
            with self.assertRaisesRegex(RuntimeError, "clean worktree"):
                RUNNER.run_cohort(ROOT, 1000, Path(directory))


if __name__ == "__main__":
    unittest.main()
