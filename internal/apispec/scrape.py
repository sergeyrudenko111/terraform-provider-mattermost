#!/usr/bin/env python3
"""Rebuild the endpoint inventory from Mattermost's own OpenAPI sources.

The inventory is checked in, so this only needs running when a new Mattermost
release is being caught up with:

    git clone --depth 1 --filter=blob:none --sparse \
        https://github.com/mattermost/mattermost.git /tmp/mm
    git -C /tmp/mm sparse-checkout set api
    python3 internal/apispec/scrape.py /tmp/mm/api/v4/source

It needs PyYAML, which the check itself does not.
"""

import json
import os
import sys

# These two files describe the shapes the operations use, not operations.
NOT_OPERATIONS = {"definitions.yaml", "introduction.yaml"}

METHODS = {"get", "post", "put", "patch", "delete", "head", "options"}


def scrape(source_dir):
    """Return every operation the OpenAPI sources describe."""
    import yaml  # imported here so the check itself needs no dependency

    rows = []

    for filename in sorted(os.listdir(source_dir)):
        if not filename.endswith(".yaml") or filename in NOT_OPERATIONS:
            continue

        with open(os.path.join(source_dir, filename), encoding="utf-8") as handle:
            document = yaml.safe_load(handle)

        if not isinstance(document, dict):
            continue

        for path, item in document.items():
            if not path.startswith("/") or not isinstance(item, dict):
                continue

            for method, operation in item.items():
                if method.lower() not in METHODS or not isinstance(operation, dict):
                    continue

                rows.append(
                    {
                        "file": filename[: -len(".yaml")],
                        "path": path,
                        "method": method.upper(),
                        "op": operation.get("operationId", ""),
                        "summary": (operation.get("summary") or "").strip(),
                    }
                )

    return rows


def main():
    if len(sys.argv) != 2:
        print(__doc__, file=sys.stderr)
        return 2

    here = os.path.dirname(os.path.abspath(__file__))
    rows = scrape(sys.argv[1])

    with open(os.path.join(here, "endpoints.json"), "w", encoding="utf-8") as handle:
        json.dump(rows, handle, indent=0)
        handle.write("\n")

    by_file = {}
    for row in rows:
        by_file.setdefault(row["file"], []).append(row)

    with open(os.path.join(here, "endpoints.txt"), "w", encoding="utf-8") as handle:
        for name in sorted(by_file):
            handle.write(f"==== {name} ====\n")
            for row in sorted(by_file[name], key=lambda r: (r["path"], r["method"])):
                handle.write(f"{row['method']:6s} {row['path']:70s} {row['op']}\n")

    print(f"scraped {len(rows)} operations from {sys.argv[1]}")

    return 0


if __name__ == "__main__":
    sys.exit(main())
