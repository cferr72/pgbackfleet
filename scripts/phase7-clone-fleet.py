#!/usr/bin/env python3
"""Build a larger synthetic fleet by cloning a collected one.

Every target, cluster, repository and observation is copied once per extra lane with the
suffix -qN. Hosts and resource groups are shared, so the clones compete for the same
capacity. All lanes have identical times and sizes: the result has the size of a large
fleet, not its variety. The source database is opened read-only.
"""

from __future__ import annotations

import argparse
import copy
import json
import os
import sqlite3
from pathlib import Path

TABLES = ("schema_migrations", "fleets", "targets", "cluster_generations", "repositories", "metadata_observations", "backups", "backup_observations")
SUFFIXED = {"target_id", "cluster_id", "repository_id", "observation_id"}


def clone_config(config: dict, factor: int) -> dict:
    """Return the configuration with factor copies of each cluster and target."""
    if factor < 1:
        raise ValueError("factor must be at least 1")
    result = copy.deepcopy(config)
    for lane in range(1, factor):
        suffix = f"-q{lane}"
        for cluster in copy.deepcopy(config["clusters"]):
            cluster["id"] += suffix
            result["clusters"].append(cluster)
        for target in copy.deepcopy(config["targets"]):
            target["id"] += suffix
            target["cluster_id"] += suffix
            for repository in target["repositories"]:
                repository["id"] += suffix
            result["targets"].append(target)
    return result


def suffixed_payload(payload: str, suffix: str) -> str:
    """Rename the identifiers in a stored observation, at any depth."""
    value = json.loads(payload)

    def rename(node):
        if isinstance(node, dict):
            for key, item in node.items():
                if key in SUFFIXED and isinstance(item, str):
                    node[key] = item + suffix
                else:
                    rename(item)
        elif isinstance(node, list):
            for item in node:
                rename(item)

    rename(value)
    if "id" in value:
        value["id"] += suffix
    return json.dumps(value, separators=(",", ":"), ensure_ascii=False)


def clone_history(source: Path, destination: Path, factor: int) -> dict[str, int]:
    """Copy the history with factor lanes into a new database; return its row counts."""
    if factor < 1:
        raise ValueError("factor must be at least 1")
    os.close(os.open(destination, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600))
    connection = sqlite3.connect(destination, uri=True, isolation_level=None)
    try:
        connection.create_function("suffixed_payload", 2, suffixed_payload, deterministic=True)
        connection.execute("PRAGMA journal_mode=OFF")
        connection.execute("PRAGMA synchronous=OFF")
        connection.execute("ATTACH ? AS source", (f"file:{source.resolve()}?mode=ro",))
        schema = connection.execute("SELECT type, sql FROM source.sqlite_master WHERE sql IS NOT NULL ORDER BY type = 'index'").fetchall()
        for kind, sql in schema:
            if kind == "table":
                connection.execute(sql)
        connection.execute("BEGIN")
        for table in TABLES:
            columns = [row[1] for row in connection.execute(f"PRAGMA source.table_info({table})")]
            for lane in range(factor if SUFFIXED & set(columns) else 1):
                suffix = f"-q{lane}" if lane else ""
                values = []
                for column in columns:
                    if lane and column in SUFFIXED:
                        values.append(f"{column} || '{suffix}'")
                    elif lane and column == "payload_json":
                        values.append(f"suffixed_payload(payload_json, '{suffix}')")
                    else:
                        values.append(column)
                connection.execute(f"INSERT INTO main.{table}({','.join(columns)}) SELECT {','.join(values)} FROM source.{table}")
        connection.execute("COMMIT")
        for kind, sql in schema:
            if kind == "index":
                connection.execute(sql)
        version = connection.execute("PRAGMA source.user_version").fetchone()[0]
        connection.execute(f"PRAGMA user_version={int(version)}")
        if connection.execute("PRAGMA main.foreign_key_check").fetchone():
            raise RuntimeError("the cloned history has broken references")
        connection.execute("PRAGMA main.journal_mode=WAL")
        return {table: connection.execute(f"SELECT count(*) FROM main.{table}").fetchone()[0] for table in TABLES}
    finally:
        connection.close()


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--config", type=Path, required=True)
    parser.add_argument("--history", type=Path, required=True)
    parser.add_argument("--factor", type=int, required=True)
    parser.add_argument("--output-config", type=Path, required=True)
    parser.add_argument("--output-history", type=Path, required=True)
    args = parser.parse_args()
    import yaml  # only the command needs PyYAML
    config = clone_config(yaml.safe_load(args.config.read_text()), args.factor)
    counts = clone_history(args.history, args.output_history, args.factor)
    args.output_config.write_text(json.dumps(config, indent=2) + "\n")
    print(json.dumps({"targets": len(config["targets"]), "rows": counts}, indent=1))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
