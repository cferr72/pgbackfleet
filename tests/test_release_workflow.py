import os
import pathlib
import re
import shutil
import subprocess
import tarfile
import tempfile
import unittest


ROOT = pathlib.Path(__file__).resolve().parents[1]
WORKFLOWS = ROOT / ".github/workflows"
SCRIPT = ROOT / "scripts/build-release.sh"


def jobs(text):
    """Split a workflow into job blocks by their two-space indentation."""
    body = text.split("\njobs:\n", 1)[1]
    parts = re.split(r"(?m)^  ([a-z][a-z0-9-]*):\n", body)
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

    def test_build_script_packages_each_architecture(self):
        with tempfile.TemporaryDirectory() as folder:
            base = pathlib.Path(folder)
            repo, tools, output = base / "repo", base / "tools", base / "dist"
            (repo / "scripts").mkdir(parents=True)
            shutil.copy(SCRIPT, repo / "scripts")
            (repo / "internal/version").mkdir(parents=True)
            (repo / "internal/version/version.go").write_text('const Version = "1.2.3"\n')
            (repo / "LICENSE").write_text("license\n")
            (repo / "THIRD_PARTY_LICENSES").mkdir()
            (repo / "THIRD_PARTY_LICENSES/notice").write_text("notice\n")
            # A stand-in compiler: the "binary" records the platform it was built for.
            tools.mkdir()
            (tools / "go").write_text(
                "#!/usr/bin/env bash\n"
                'if [ "$1" = version ]; then echo "go version test"; exit; fi\n'
                'while [ "$1" != -o ]; do shift; done\n'
                'echo "$GOOS/$GOARCH cgo=$CGO_ENABLED" > "$2"\n'
            )
            (tools / "go").chmod(0o755)
            env = dict(os.environ, PATH=f"{tools}{os.pathsep}{os.environ['PATH']}")
            git = ["git", "-c", "user.name=test", "-c", "user.email=test@example.invalid",
                   "-c", "commit.gpgsign=false"]
            for command in (["init", "-q"], ["add", "."], ["commit", "-q", "-m", "test"]):
                subprocess.run(git + command, cwd=repo, check=True)
            subprocess.run(
                [str(repo / "scripts/build-release.sh"), "v1.2.3", str(output)],
                env=env, capture_output=True, text=True, check=True,
            )
            archives = [f"pgbackfleet-v1.2.3-linux-{arch}.tar.gz" for arch in ("amd64", "arm64")]
            expected = archives + ["pgbackfleet-v1.2.3-source.tar.gz"]
            self.assertEqual(sorted(p.name for p in output.iterdir()), sorted(expected + ["SHA256SUMS"]))
            sums = (output / "SHA256SUMS").read_text().splitlines()
            self.assertEqual([line.split()[1] for line in sums], expected)
            for arch, name in zip(("amd64", "arm64"), archives):
                with tarfile.open(output / name) as archive:
                    root = "pgbackfleet-v1.2.3/"
                    self.assertEqual(
                        archive.extractfile(root + "pgbackfleet").read().decode(),
                        f"linux/{arch} cgo=0\n",
                    )
                    readme = archive.extractfile(root + "README.txt").read().decode()
                    self.assertIn(f"Linux {arch}\n", readme)
                    self.assertIn(root + "THIRD_PARTY_LICENSES/notice", archive.getnames())

    def test_nothing_is_signed_before_tests_and_binaries_ran_on_each_architecture(self):
        runners = "os: [ubuntu-latest, ubuntu-24.04-arm]"
        for name in ("release-test", "run-binary"):
            self.assertIn(runners, self.jobs[name])
            self.assertIn("runs-on: ${{ matrix.os }}", self.jobs[name])
        self.assertIn("needs: [release-test, run-binary]", self.jobs["sign"])
        self.assertIn("needs: build", self.jobs["run-binary"])

    def test_ci_tests_arm64_and_keeps_the_required_check_name(self):
        ci = jobs((WORKFLOWS / "ci.yml").read_text())
        self.assertIn("runs-on: ubuntu-latest", ci["test"])
        self.assertIn("runs-on: ubuntu-24.04-arm", ci["test-arm64"])
        steps = [body.split("steps:\n", 1)[1].strip() for body in (ci["test"], ci["test-arm64"])]
        self.assertEqual(steps[0], steps[1])


if __name__ == "__main__":
    unittest.main()
