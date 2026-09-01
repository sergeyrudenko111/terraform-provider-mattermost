#!/usr/bin/env python3
"""Check the provider against the documented Mattermost API surface.

Every operation in `endpoints.json` has to be classified in
`classification.json`, and every classification has to be a real one: a
resource or data source has to name its target, and an endpoint that is not
surfaced has to give a reason. A Mattermost release that adds endpoints makes
this fail until somebody has said, in writing, what the new ones are.

The other half of the reconciliation — that the targets named here are the
resources and data sources the provider actually offers, and that every
resource and data source is named by some endpoint — is checked in Go, by
TestAPIClassificationMatchesProvider, which can ask the provider directly
instead of guessing from its source.
"""

import json
import os
import sys

# The classes an operation may be given. The reasons live in classify.py,
# beside the rules that assign them.
KINDS = {
    "resource": "managed by a Terraform resource",
    "datasource": "read by a Terraform data source",
    "internal": "used by the provider without being surfaced",
    "not-configuration": "not configuration, and not a fit for a Terraform plan",
    "client-only": "reachable through the embedded Client4, not surfaced",
}


def load(path):
    """Read one of the JSON files beside this script."""
    here = os.path.dirname(os.path.abspath(__file__))

    with open(os.path.join(here, path), encoding="utf-8") as handle:
        return json.load(handle)


def main():
    endpoints = load("endpoints.json")
    classification = load("classification.json")

    problems = []

    # 1. every endpoint classified, and classified as something real
    for row in endpoints:
        key = f"{row['method']} {row['path']}"

        entry = classification.get(key)
        if entry is None:
            problems.append(
                f"{key} ({row['op']}) is not classified. Add a rule to "
                f"classify.py saying what it is, then re-run it."
            )
            continue

        if entry["kind"] not in KINDS:
            problems.append(f"{key} has unknown class {entry['kind']!r}")

        if entry["kind"] in ("resource", "datasource") and not entry.get("target"):
            problems.append(f"{key} is a {entry['kind']} but names no target")

        if entry["kind"] in ("not-configuration", "client-only") and not entry.get("reason"):
            problems.append(f"{key} is {entry['kind']} but gives no reason")

    counts = {}
    for entry in classification.values():
        counts[entry["kind"]] = counts.get(entry["kind"], 0) + 1

    total = len(endpoints)
    print(f"{total} documented operations")
    for kind in sorted(counts, key=lambda k: -counts[k]):
        share = 100.0 * counts[kind] / total
        print(f"  {counts[kind]:4d}  {kind:<18} {share:5.1f}%  {KINDS.get(kind, '')}")

    # An endpoint may back more than one resource or data source, so a target
    # is stored as a comma-separated list.
    claimed = set()
    for entry in classification.values():
        for name in entry.get("target", "").split(","):
            if name.strip():
                claimed.add(name.strip())

    surfaced = counts.get("resource", 0) + counts.get("datasource", 0)
    print(f"\n{surfaced} operations surfaced by {len(claimed)} resources and data sources")

    if problems:
        print(f"\n{len(problems)} problem(s):", file=sys.stderr)
        for problem in problems:
            print(f"  {problem}", file=sys.stderr)

        return 1

    print("\nevery documented operation is accounted for")

    return 0


if __name__ == "__main__":
    sys.exit(main())
