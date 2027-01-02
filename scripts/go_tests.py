#!/usr/bin/env python3
"""Run `go test` and hold it to having tested: a skipped test is a failure.

    python3 ../scripts/go_tests.py [--may-skip TestName]... [go test arguments]

`go test` says ok of a package whose every test was skipped for want of a Redis, a Postgres or
ffmpeg. A unit's check.sh runs its tests through this, so that it cannot: whatever skips is named
with its reason and the run fails. --may-skip is for a test nobody can run here (one that needs a
live model); it is named in the output all the same.
"""
import json
import subprocess
import sys


def main(argv):
    may_skip = set()
    while argv[:1] == ["--may-skip"]:
        if len(argv) < 2:
            sys.exit("go_tests.py: --may-skip which test?")
        may_skip.add(argv[1])
        argv = argv[2:]

    said, ended, packages = {}, {}, {}
    p = subprocess.Popen(["go", "test", "-json", *argv], stdout=subprocess.PIPE, text=True, errors="replace")
    for line in p.stdout:
        try:
            e = json.loads(line)
        except ValueError:  # not test2json's: what go itself had to say
            print(line, end="")
            continue
        key = e.get("Package", e.get("ImportPath", "")), e.get("Test", "")
        if e["Action"] in ("output", "build-output"):
            said.setdefault(key, []).append(e["Output"])
        elif e["Action"] in ("pass", "fail", "skip"):
            (ended if key[1] else packages)[key] = e["Action"]
        elif e["Action"] == "build-fail":
            packages[key] = "fail"
    code = p.wait()

    # A test cut short by a panic or the timeout never ended: its output is the one to read.
    bad = [k for k in said if k[1] and ended.get(k) in ("fail", None)]
    bad += [k for k, a in packages.items() if a == "fail"]
    for k in bad:
        print("".join(said.get(k, [])), end="")

    top = {k: a for k, a in ended.items() if "/" not in k[1]}
    run = sum(a != "skip" for a in top.values())
    refused = 0
    for k, a in sorted(ended.items()):
        if a != "skip":
            continue
        allowed = k[1].split("/")[0] in may_skip
        refused += not allowed
        why = " ".join(s.strip() for s in said.get(k, []) if not s.startswith(("=== ", "--- ", "    --- ")))
        print(f"{'skipped' if allowed else 'SKIPPED, so not tested'}: {k[1]} ({k[0]}): {why}")
    print(f"{run} tests run, {len(top) - run} skipped")
    if run == 0:
        print("no test ran")
    return code or int(refused > 0 or run == 0)


sys.exit(main(sys.argv[1:]))
