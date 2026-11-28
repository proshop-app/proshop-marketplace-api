#!/usr/bin/env python3
"""Prepare the closed dictionaries needed to publish taxonomy in local dev."""

import json
import sys
from pathlib import Path

source = Path(sys.argv[1])
destination = Path(sys.argv[2])
reference = Path(__file__).resolve().parents[1] / "deploy/reference"
bootstrap = json.loads((reference / "bootstrap.json").read_text(encoding="utf-8"))
existing = {entry["code"] for entry in bootstrap["dictionaries"]}
existing.update(entry.name for entry in reference.iterdir() if entry.is_dir())

package = json.loads(source.read_text(encoding="utf-8"))
for dictionary in package["dictionaries"]:
    if dictionary["kind"] != "closed" or dictionary["code"] in existing:
        continue
    for entry in dictionary["entries"]:
        if entry.get("status", "candidate") == "candidate":
            entry["status"] = "confirmed"

destination.parent.mkdir(parents=True, exist_ok=True)
destination.write_text(json.dumps(package, ensure_ascii=False), encoding="utf-8")
