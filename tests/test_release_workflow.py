import pathlib
import re
import subprocess
import tempfile
import unittest


ROOT = pathlib.Path(__file__).resolve().parents[1]
WORKFLOWS = ROOT / ".github/workflows"
SCRIPT = ROOT / "scripts/build-release.sh"


def jobs(text):
    """Split a workflow into job blocks by their two-space indentation."""
    body = text.split("\njobs:\n", 1)[1]
    parts = re.split(r"(?m)^  ([a-z][a-z-]*):\n", body)
    return dict(zip(parts[1::2], parts[2::2]))


class ReleaseWorkflowTests(unittest.TestCase):
    def setUp(self):
        self.text = (WORKFLOWS / "release.yml").read_text()
        self.jobs = jobs(self.text)

    def test_actions_are_pinned_to_commits(self):
        for path in WORKFLOWS.glob("*.yml"):
            for reference in re.findall(r"uses: (\S+)", path.read_text()):
                self.assertRegex(reference, r"@[0-9a-f]{40}$", path.name)

    def test_job_names_do_not_collide_with_ci(self):
        ci = jobs((WORKFLOWS / "ci.yml").read_text())
        self.assertIn("test", ci)
        self.assertEqual(set(ci) & set(self.jobs), set())

    def test_each_write_permission_belongs_to_one_job(self):
        self.assertIn("\npermissions: {}\n", self.text)
        owners = {
            permission: [name for name, body in self.jobs.items() if f"{permission}: write" in body]
            for permission in ("id-token", "attestations", "contents")
        }
        self.assertEqual(owners, {"id-token": ["sign"], "attestations": ["sign"], "contents": ["draft"]})

    def test_privileged_jobs_run_only_for_tags_and_never_check_out_code(self):
        for name in ("sign", "draft"):
            self.assertIn("if: github.event_name == 'push'", self.jobs[name])
            self.assertNotIn("actions/checkout", self.jobs[name])
        self.assertIn("--draft", self.jobs["draft"])

    def test_version_is_defined_once(self):
        version = re.compile(r"\d+\.\d+\.\d+-alpha\.\d+")
        found = [
            path.relative_to(ROOT).as_posix()
            for folder in ("cmd", "internal")
            for path in sorted((ROOT / folder).rglob("*.go"))
            for _ in version.findall(path.read_text())
        ]
        self.assertEqual(found, ["internal/version/version.go"])

    def test_workflow_reads_the_version_the_code_declares(self):
        command = re.search(r'version="v\$\((sed .*)\)"', self.jobs["build"]).group(1)
        result = subprocess.run(command, shell=True, cwd=ROOT, capture_output=True, text=True, check=True)
        self.assertRegex(result.stdout.strip(), r"^\d+\.\d+\.\d+(-[0-9A-Za-z.]+)?$")
        self.assertIn("'internal/version/version.go'", self.text)

    def test_build_script_rejects_a_version_the_code_does_not_declare(self):
        for version in ("v99.0.0", "not-a-version"):
            with tempfile.TemporaryDirectory() as output:
                result = subprocess.run(
                    [str(SCRIPT), version, output], capture_output=True, text=True
                )
                self.assertNotEqual(result.returncode, 0)
                self.assertEqual(list(pathlib.Path(output).iterdir()), [])


if __name__ == "__main__":
    unittest.main()
