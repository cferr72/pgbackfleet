import copy
import importlib.util
import pathlib
import unittest


ROOT = pathlib.Path(__file__).resolve().parents[1]
spec = importlib.util.spec_from_file_location("compat_matrix", ROOT / "lab/compat-matrix.py")
compat = importlib.util.module_from_spec(spec)
spec.loader.exec_module(compat)


def backup(kind):
    value = {field: "VALUE" for field in compat.VALUE_FIELDS}
    value.update(type=kind, error=False, identity_state="SUFFICIENT", system_id="42", pg_version="17")
    if kind != "full":
        value.update(prior_backup_id="p", dependency_ids=["p"])
    return value


def complete_report():
    return {"targets": [{"observations": [
        {"repo_index": index, "repository_code": 0, "chain_state": "CONSISTENT",
         "backups": [backup(kind) for kind in kinds]}
        for index, kinds in compat.EXPECTED_TYPES.items()
    ]}]}


class CompatMatrixTests(unittest.TestCase):
    def test_complete_report_has_no_problems(self):
        self.assertEqual(compat.check_report(complete_report(), "17", "42"), [])

    def test_each_difference_is_reported(self):
        def first(report):
            return report["targets"][0]["observations"][0]

        changes = {
            "collection error": lambda r: r.update(collection_errors=["x"]),
            "expected [1, 2]": lambda r: r["targets"][0]["observations"].pop(),
            "repository_code=None": lambda r: first(r).pop("repository_code"),
            "chain_state=UNKNOWN": lambda r: first(r).update(chain_state="UNKNOWN"),
            "backup types": lambda r: first(r)["backups"].pop(),
            "error=None": lambda r: first(r)["backups"][0].pop("error"),
            "identity_state=UNKNOWN": lambda r: first(r)["backups"][0].update(identity_state="UNKNOWN"),
            "system_id=7": lambda r: first(r)["backups"][0].update(system_id="7"),
            "pg_version=16": lambda r: first(r)["backups"][0].update(pg_version="16"),
            "prior backup": lambda r: first(r)["backups"][1].pop("prior_backup_id"),
            "dependencies": lambda r: first(r)["backups"][2].pop("dependency_ids"),
        }
        for field in compat.VALUE_FIELDS:
            changes[f"{field}=MISSING"] = lambda r, f=field: first(r)["backups"][0].update({f: "MISSING"})
        for expected, change in changes.items():
            with self.subTest(expected):
                report = copy.deepcopy(complete_report())
                change(report)
                problems = compat.check_report(report, "17", "42")
                self.assertEqual(len(problems), 1, problems)
                self.assertIn(expected, problems[0])

    def test_wal_check_finds_only_the_removed_segment(self):
        def report(state="PRESENT", **gap):
            def backups(index):
                return [{"label": str(n), "backup_range": {"state": "PRESENT", "first": f"S{n}"},
                         "following_range": {"state": "PRESENT"}} for n, _ in enumerate(compat.EXPECTED_TYPES[index])]
            made = {"targets": [{"wal_continuity": [
                {"repository_index": index, "backups": backups(index)} for index in compat.EXPECTED_TYPES]}]}
            made["targets"][0]["wal_continuity"][0]["backups"][0]["following_range"] = {"state": state, **gap}
            return made

        gap = {"state": "GAP", "first_missing": "S1", "missing": 1}
        self.assertEqual(compat.check_wal(report()), [])
        self.assertEqual(compat.removable_segment(report()), "S1")
        self.assertEqual(compat.check_wal(report(**gap), "S1"), [])
        self.assertTrue(compat.check_wal(report(**gap)))
        self.assertTrue(compat.check_wal(report(**gap), "S2"))
        self.assertTrue(compat.check_wal(report(), "S1"))
        self.assertTrue(compat.check_wal(report("UNKNOWN"), "S1"))
        self.assertTrue(compat.check_wal({}))

    def test_empty_report_is_not_a_pass(self):
        self.assertTrue(compat.check_report({}, "17", "42"))

    def test_only_scheduled_decisions_count(self):
        plan = {"results": [{"plan": {"decisions": [{"scheduled": True}, {"scheduled": False}]}}, {"plan": None}]}
        self.assertEqual(compat.scheduled_jobs(plan), 1)
        self.assertEqual(compat.scheduled_jobs({}), 0)

    def test_pairs_are_unique_and_selectable(self):
        names = [compat.pair_name(*pair) for pair in compat.PAIRS]
        self.assertEqual(len(names), len(set(names)))
        self.assertEqual(compat.select(compat.PAIRS, ["pg17-br2.58.0"]), [("17", "2.58.0-1.pgdg12+1")])
        with self.assertRaisesRegex(ValueError, "pg9-br1"):
            compat.select(compat.PAIRS, ["pg9-br1"])

    def test_failure_detail_prefers_the_package_error(self):
        log = "#5 1.2 E: Unable to correct problems\n" + "RUN apt-get install\n" * 100
        self.assertEqual(compat.failure_detail(log), "E: Unable to correct problems")
        self.assertEqual(compat.failure_detail("first\nlast\n"), "first\nlast")
        self.assertEqual(len(compat.failure_detail("x" * 5000)), 800)

    def test_failed_step_is_kept_for_its_pair(self):
        def broken(*_):
            raise RuntimeError("no such package")

        self.assertEqual(compat.attempt(broken, ("17", "1-1")), (None, "no such package"))


if __name__ == "__main__":
    unittest.main()
