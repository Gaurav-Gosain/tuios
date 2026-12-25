#!/usr/bin/env python3
"""List tests whose code or named helpers invoke the Go toolchain.

This controls cache restoration only. It never selects tests.
"""
from pathlib import Path
import re

# Follow named calls, including a test's local closures, to a fixed point.
# A shared method name can give a false positive. A missed call still has
# the runner's Go installation and can download its dependencies.
calls = {}
uses_go = set()
for path in Path("e2e/tui").glob("*_test.go"):
    for name, body in re.findall(
        r"^func (?:\([^\n]+?\) )?(\w+)\(.*?\{(.*?)(?=^\})",
        path.read_text(), re.M | re.S,
    ):
        calls.setdefault(name, set()).update(re.findall(r"\b(\w+)\(", body))
        if re.search(r'"go"\s*,\s*"(?:build|test|run|list|install|generate|env)"|\bgoBuild\(', body):
            uses_go.add(name)
while True:
    more = {name for name, deps in calls.items() if deps & uses_go}
    if more <= uses_go:
        break
    uses_go.update(more)
for name in sorted(uses_go):
    if name.startswith("Test"):
        print(name)
