import importlib.util
import json
import pathlib
import tempfile
import unittest


ROOT = pathlib.Path(__file__).resolve().parents[1]


def load_module(name, path):
    spec = importlib.util.spec_from_file_location(name, ROOT / path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


collection = load_module("lab_check_collection", "lab/check-collection.py")
schedule = load_module("lab_check_schedule", "lab/check-schedule.py")


class LabReportTests(unittest.TestCase):
    def test_complete_transport_and_metadata_with_passing_policy(self):
        report = {
            "state": "PASS",
            "targets": [
                {"observations": [{"repository_id": "repo1"}, {"repository_id": "repo2"}]}
            ],
        }
        self.assertEqual(collection.classify(report, 2), (0, "transport=success metadata=normalized:2 policy=PASS"))

    def test_unknown_policy_is_distinct_from_transport_failure(self):
        report = {
            "state": "UNKNOWN",
            "targets": [{"observations": [{"repository_id": "repo1"}]}],
        }
        self.assertEqual(collection.classify(report, 1), (3, "transport=success metadata=normalized:1 policy=UNKNOWN"))

    def test_collection_error_and_missing_metadata_are_not_policy_only_unknown(self):
        failed = {
            "state": "UNKNOWN",
            "targets": [{"observations": []}],
            "collection_errors": [{"message": "timeout"}],
        }
        missing = {"state": "UNKNOWN", "targets": [{"observations": []}]}
        self.assertEqual(collection.classify(failed, 1)[0], 1)
        self.assertEqual(collection.classify(missing, 1)[0], 1)

    def test_project_scripts_have_no_workstation_go_path_and_run_advisory_schedule(self):
        scripts = (ROOT / "lab/run.sh").read_text() + (ROOT / "lab/negative-cases.sh").read_text()
        self.assertNotIn("/home/claudio", scripts)
        self.assertIn("system_identifier FROM pg_control_system()", scripts)
        self.assertIn("schedule recommend --config", scripts)
        self.assertIn("missing-generation.yaml", scripts)
        self.assertIn("invalid-configuration", scripts)

    def test_schedule_report_requires_a_decision(self):
        valid = {"schema_version": 2, "results": [{"plan": {"decisions": [{"scheduled": True}]}}]}
        empty = {"schema_version": 2, "results": [{"plan": {"decisions": None}}]}
        with tempfile.TemporaryDirectory() as temporary:
            path = pathlib.Path(temporary) / "schedule.json"
            path.write_text(json.dumps(valid), encoding="utf-8")
            self.assertEqual(schedule.main(["check-schedule.py", str(path)]), 0)
            path.write_text(json.dumps(empty), encoding="utf-8")
            self.assertEqual(schedule.main(["check-schedule.py", str(path)]), 1)


if __name__ == "__main__":
    unittest.main()
