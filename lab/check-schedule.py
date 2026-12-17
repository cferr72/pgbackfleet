#!/usr/bin/env python3
"""Require a configured advisory recommendation with at least one decision."""

import json
import sys


def main(argv):
    if len(argv) != 2:
        print("usage: check-schedule.py REPORT", file=sys.stderr)
        return 1
    try:
        with open(argv[1], encoding="utf-8") as source:
            report = json.load(source)
        results = report.get("results") or []
        decisions = [decision for result in results for decision in (result.get("plan") or {}).get("decisions") or []]
        if report.get("schema_version") != 2 or not results or not decisions:
            raise ValueError("configured advisory schedule contains no plan decisions")
    except (OSError, ValueError, json.JSONDecodeError) as error:
        print(f"advisory schedule invalid: {error}", file=sys.stderr)
        return 1
    scheduled = sum(decision.get("scheduled") is True for decision in decisions)
    print(f"configured advisory schedule decisions={len(decisions)} scheduled={scheduled}")
    return 0 if scheduled else 1


if __name__ == "__main__":
    raise SystemExit(main(sys.argv))
