import importlib.util
import json
import sqlite3
import tempfile
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[1]
SPEC = importlib.util.spec_from_file_location("phase7_clone_fleet", ROOT / "scripts/phase7-clone-fleet.py")
CLONE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(CLONE)

SCHEMA = """
CREATE TABLE schema_migrations(version INTEGER PRIMARY KEY);
CREATE TABLE fleets(fleet_id TEXT PRIMARY KEY);
CREATE TABLE targets(fleet_id TEXT, target_id TEXT, cluster_id TEXT, PRIMARY KEY(fleet_id,target_id), FOREIGN KEY(fleet_id) REFERENCES fleets(fleet_id));
CREATE TABLE cluster_generations(cluster_id TEXT PRIMARY KEY);
CREATE TABLE repositories(repository_id TEXT PRIMARY KEY);
CREATE TABLE metadata_observations(observation_id TEXT PRIMARY KEY, target_id TEXT, repository_id TEXT, payload_json TEXT);
CREATE TABLE backups(cluster_id TEXT, repository_id TEXT, backup_id TEXT, PRIMARY KEY(cluster_id,repository_id,backup_id));
CREATE TABLE backup_observations(observation_id TEXT REFERENCES metadata_observations(observation_id), cluster_id TEXT, backup_id TEXT, PRIMARY KEY(observation_id,backup_id));
CREATE INDEX lookup ON backup_observations(cluster_id);
INSERT INTO schema_migrations VALUES (1);
INSERT INTO fleets VALUES ('f');
INSERT INTO targets VALUES ('f','t','c');
INSERT INTO cluster_generations VALUES ('c');
INSERT INTO repositories VALUES ('r');
INSERT INTO metadata_observations VALUES ('o','t','r','{"id":"o","target_id":"t","host_id":"h","backups":[{"id":"b","observation_id":"o"}]}');
INSERT INTO backups VALUES ('c','r','b');
INSERT INTO backup_observations VALUES ('o','c','b');
"""


class Phase7CloneFleetTest(unittest.TestCase):
    def test_config_clones_share_hosts_and_have_their_own_identifiers(self):
        config = {"hosts": [{"id": "h"}], "clusters": [{"id": "c", "host_id": "h"}], "targets": [{"id": "t", "cluster_id": "c", "execution_host": "h", "repositories": [{"id": "r", "physical_id": "p"}]}]}
        result = CLONE.clone_config(config, 3)
        self.assertEqual([target["id"] for target in result["targets"]], ["t", "t-q1", "t-q2"])
        self.assertEqual(result["targets"][2], {"id": "t-q2", "cluster_id": "c-q2", "execution_host": "h", "repositories": [{"id": "r-q2", "physical_id": "p"}]})
        self.assertEqual([cluster["id"] for cluster in result["clusters"]], ["c", "c-q1", "c-q2"])
        self.assertEqual(result["hosts"], config["hosts"])
        self.assertEqual(len(config["targets"]), 1)

    def test_payload_identifiers_are_renamed_at_any_depth(self):
        payload = json.loads(CLONE.suffixed_payload('{"id":"o","target_id":"t","host_id":"h","backups":[{"id":"b","observation_id":"o"}]}', "-q1"))
        self.assertEqual(payload, {"id": "o-q1", "target_id": "t-q1", "host_id": "h", "backups": [{"id": "b", "observation_id": "o-q1"}]})

    def test_history_is_multiplied_and_the_source_is_unchanged(self):
        with tempfile.TemporaryDirectory() as temporary:
            source, destination = Path(temporary) / "source.sqlite", Path(temporary) / "clone.sqlite"
            connection = sqlite3.connect(source)
            connection.executescript(SCHEMA)
            connection.close()
            before = source.read_bytes()
            counts = CLONE.clone_history(source, destination, 4)
            self.assertEqual(counts, {"schema_migrations": 1, "fleets": 1, "targets": 4, "cluster_generations": 4, "repositories": 4, "metadata_observations": 4, "backups": 4, "backup_observations": 4})
            self.assertEqual(source.read_bytes(), before)
            # pgbackfleet refuses a history that other users can read.
            self.assertEqual(destination.stat().st_mode & 0o777, 0o600)
            connection = sqlite3.connect(destination)
            self.assertEqual(connection.execute("SELECT observation_id, cluster_id, backup_id FROM backup_observations ORDER BY 1").fetchall()[1], ("o-q1", "c-q1", "b"))
            self.assertEqual(connection.execute("SELECT count(*) FROM sqlite_master WHERE name='lookup'").fetchone()[0], 1)
            self.assertEqual(connection.execute("PRAGMA journal_mode").fetchone()[0], "wal")
            self.assertEqual(connection.execute("PRAGMA integrity_check").fetchone()[0], "ok")
            connection.close()
            with self.assertRaises(FileExistsError):
                CLONE.clone_history(source, destination, 2)


if __name__ == "__main__":
    unittest.main()
