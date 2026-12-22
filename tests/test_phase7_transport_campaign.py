import importlib.util
import json
import tempfile
import unittest
from unittest.mock import patch
from pathlib import Path


ROOT = Path(__file__).resolve().parents[1]
SPEC = importlib.util.spec_from_file_location("phase7_transport", ROOT / "scripts/phase7-transport-campaign.py")
TRANSPORT = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(TRANSPORT)


class Phase7TransportCampaignTest(unittest.TestCase):
    def test_mandatory_250_target_profiles_run_before_larger_fleets(self):
        self.assertEqual(TRANSPORT.FLEET_SIZES, (250, 50, 100, 500, 1000))

    def test_slow_and_interrupted_hosts_are_only_injected_in_degraded_profile(self):
        self.assertEqual(TRANSPORT.profile_fault_map("LAN"), "")
        self.assertEqual(TRANSPORT.profile_fault_map("Regional"), "")
        self.assertEqual(TRANSPORT.profile_fault_map("Degraded"), "emu06=intermittent\nemu07=slow\n")

    def test_fixed_profile_matrix_and_response_sizes(self):
        self.assertEqual([(name, delay, size) for name, delay, size in TRANSPORT.PROFILES], [("LAN", 1, 16384), ("Regional", 25, 65536), ("Degraded", 100, 262144)])
        for _, _, size in TRANSPORT.PROFILES:
            fixture = json.loads((ROOT / "testdata/fixtures/default.json").read_text())
            payload = TRANSPORT.payload_of_size(fixture, size)
            self.assertEqual(len(payload), size)
            self.assertIn(b"response-emulator", payload)

    def test_each_generated_fleet_uses_eight_pinned_hosts_and_two_repositories(self):
        config = TRANSPORT.fleet_config(250, ROOT / "lab/state/phase7-known-hosts")
        self.assertEqual(len(config["hosts"]), 8)
        self.assertEqual(len(config["clusters"]), 250)
        self.assertEqual(len(config["targets"]), 250)
        self.assertEqual({host["port"] for host in config["hosts"]}, set(range(2230, 2238)))
        self.assertTrue(all(host["known_hosts_file"].endswith("phase7-known-hosts") for host in config["hosts"]))
        self.assertTrue(all(len(target["repositories"]) == 2 for target in config["targets"]))
        physical_repositories = {repo["physical_id"] for target in config["targets"] for repo in target["repositories"]}
        self.assertEqual(physical_repositories, {f"shared-repo-{index}" for index in range(4)})
        self.assertEqual({repo["physical_id"] for repo in config["targets"][0]["repositories"]}, {"shared-repo-0", "shared-repo-2"})

    def test_generated_yaml_uses_dependency_free_json_syntax(self):
        config = TRANSPORT.fleet_config(2, ROOT / "lab/state/phase7-known-hosts")
        serialized = TRANSPORT.serialize_fleet_config(config)
        self.assertEqual(json.loads(serialized), config)

    def test_resource_sampler_handles_processes_that_exit_during_proc_scan(self):
        self.assertIsNone(TRANSPORT.sample_process(2_147_483_647))

    def test_resource_sampler_handles_proc_race(self):
        with patch.object(Path, "read_text", side_effect=ProcessLookupError):
            self.assertIsNone(TRANSPORT.sample_process(1234))

    def test_failed_collection_rows_without_observations_are_counted_as_zero(self):
        with tempfile.TemporaryDirectory() as temporary:
            report = Path(temporary) / "report.json"
            report.write_text(json.dumps({"targets": [{"observations": None}]}))
            self.assertEqual(TRANSPORT.collect_observation_durations(report), [])


if __name__ == "__main__":
    unittest.main()
