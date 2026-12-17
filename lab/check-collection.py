#!/usr/bin/env python3
"""Classify a pgBackFleet --json collection report without hiding exit states."""

import json
import sys


def classify(report, expected_repositories):
    targets = report.get("targets")
    if not isinstance(targets, list) or not targets:
        raise ValueError("collection report contains no targets")
    errors = report.get("collection_errors", [])
    if errors:
        return 1, "transport=failed metadata=not-complete policy=UNKNOWN"

    observations = [observation for target in targets for observation in target.get("observations", [])]
    if len(observations) != expected_repositories:
        return 1, f"transport=success metadata=incomplete:{len(observations)}/{expected_repositories} policy=UNKNOWN"
    if any(not observation.get("repository_id") for observation in observations):
        return 1, "transport=success metadata=invalid policy=UNKNOWN"

    state = report.get("state", "UNKNOWN")
    result = f"transport=success metadata=normalized:{len(observations)} policy={state}"
    if state in ("PASS", "WARNING"):
        return 0, result
    if state == "FAIL":
        return 2, result
    return 3, result


def main(argv):
    if len(argv) != 3:
        print("usage: check-collection.py REPORT EXPECTED_REPOSITORIES", file=sys.stderr)
        return 1
    try:
        expected = int(argv[2])
        if expected <= 0:
            raise ValueError("expected repository count must be positive")
        with open(argv[1], encoding="utf-8") as source:
            report = json.load(source)
        code, result = classify(report, expected)
    except (OSError, ValueError, json.JSONDecodeError) as error:
        print(f"collection report invalid: {error}", file=sys.stderr)
        return 1
    print(result)
    return code


if __name__ == "__main__":
    raise SystemExit(main(sys.argv))
