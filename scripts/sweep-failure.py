#!/usr/bin/env python3
"""Pass one named, reproducible Linux test to the bisect job."""

import json
import os
import re
import subprocess

env = os.environ
root = f"repos/{env['GITHUB_REPOSITORY']}/actions"


def api(path):
    return subprocess.check_output(["gh", "api", f"{root}/{path}"]).decode(errors="replace")


def target(job):
    name = job["name"].split(" / ")[-1]
    tagged = name in ("differential (app)", "differential (session)", "differential (rest)")
    if not (tagged or name == "go test ./..." or name in ("go test (internal/app)", "go test (internal/session)")
            or name.startswith("e2e-tui (shard ")):
        return
    log = api(f"jobs/{job['id']}/logs")
    failure = re.search(r"--- FAIL: (Test[A-Za-z0-9_]+)(?:/|\s)", log)
    if not failure:
        return
    test = failure[1]
    if name.startswith("e2e-tui"):
        return test, "e2e/tui", "real"
    if name.startswith("go test ("):
        return test, name[9:-1], "native"
    if name in ("differential (app)", "differential (session)"):
        return test, "internal/" + name[14:-1], "ghostty"
    package = re.search(
        r"\bFAIL\s+github.com/Gaurav-Gosain/tuios/([A-Za-z0-9_/-]+)\s",
        log[failure.end():],
    )
    if tagged:
        vt = re.search(r"\bFAIL\s+tuios[.]dev/(vt(?:/[A-Za-z0-9_/-]+)?)\s", log[failure.end():])
        if vt and (not package or vt.start() < package.start()):
            return test, vt[1], "ghostty"
    if package:
        return test, package[1], "ghostty" if tagged else "native"


run = f"runs/{env['GITHUB_RUN_ID']}/attempts/{env['GITHUB_RUN_ATTEMPT']}"
for job in json.loads(api(f"{run}/jobs?per_page=100"))["jobs"]:
    if job["conclusion"] != "failure":
        continue
    pair = target(job)
    if pair:
        with open(env["GITHUB_ENV"], "a") as output:
            print(f"TEST_NAME={pair[0]}\nTEST_DIR={pair[1]}\nTEST_BACKEND={pair[2]}", file=output)
        break
else:
    with open(env["GITHUB_STEP_SUMMARY"], "a") as output:
        print("No supported test failed by name. Inspect the failed jobs.", file=output)
