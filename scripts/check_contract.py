#!/usr/bin/env python3
"""Hold a unit's CONTRACT.md to contracts/README.md: small, of now, its sections where
they are cited.

- words: at most BOUND, a table's bars not counted, or the unit's own number in
  contract_ceilings.txt. A ceiling only goes down: it is never over the one at the point
  this branch left main, no unit is added, and once the contract is SLACK under its
  ceiling the ceiling must follow.
- history: no revisions, task handles or "before this it was".
- citations: every `CONTRACT §2.3` names a section that is there, in the unit's own files
  and, for this unit's contract, in everybody's.

    python3 scripts/check_contract.py                  # every contract
    python3 scripts/check_contract.py senses/hearing   # one, by path
    python3 ../../scripts/check_contract.py .          # from inside a unit
"""

import os
import re
import subprocess
import sys

ROOT = os.path.normpath(os.path.join(os.path.dirname(os.path.abspath(__file__)), ".."))
CEILINGS = "scripts/contract_ceilings.txt"
BOUND = 2000
SLACK = 50

HISTORY = [
    (r"\b[Rr]evisions? \d+", "a revision"),
    (r"\b(?:UNIT|BOT|LAB|ACC)-\d+", "a task's handle"),
    (r"(?i)^#+ .*\b(?:changes|changelog|history|revisions)\b", "a section of history"),
    (r"(?i)\b(?:used to (?:be|have|do)|as it was before|was (?:removed|renamed|added)|"
     r"(?:since|before|until) (?:version|v)\s?\d)", "what was before"),
    (r"(?i)(?:,|;|:) (?:as )?before[,.;)]", "what was before"),
]
CITE = re.compile(r"([\w/`'\]\[.()-]+\s+)?(?:CONTRACT(?:\.md)?[`)\]]*|\bC[1-9]),?\s*\(?§\s?(\d+(?:\.\d+)*)")


def git(*args):
    p = subprocess.run(["git", "-C", ROOT, *args], capture_output=True, text=True)
    return p.stdout if p.returncode == 0 else None


def parse(text):
    out = {}
    for line in (text or "").splitlines():
        line = line.split("#")[0].split()
        if line:
            out[line[0]] = int(line[1])
    return out


def ceilings():
    """The ceilings as they are, and as they were where this branch left main."""
    with open(os.path.join(ROOT, CEILINGS), encoding="utf-8") as f:
        now = parse(f.read())
    for main in ("main", "origin/main"):
        base = git("merge-base", "HEAD", main)
        if base:
            was = git("show", f"{base.strip()}:{CEILINGS}")
            return now, parse(was) if was is not None else None
    return now, None


def contracts():
    listed = git("ls-files", "--cached", "--others", "--exclude-standard", "--", "*CONTRACT.md") or ""
    return sorted(os.path.dirname(p) for p in listed.split())


def sections(text):
    return set(re.findall(r"^#+ (\d+(?:\.\d+)*)", text, re.M))


def cited(units):
    """(who cites, line, whose contract, section) over the index, so that a neighbour a
    sparse checkout leaves out is read too; files that are here are read as they are."""
    names = {}
    for u in units:
        names.setdefault(u.split("/")[-1], u)
    hits = git("grep", "--cached", "-lIE", "-e", "CONTRACT|C[1-9] §") or ""
    for path in hits.splitlines():
        if path.startswith(("contracts/", "scripts/")):
            continue
        full = os.path.join(ROOT, path)
        if os.path.isfile(full):
            with open(full, encoding="utf-8") as f:
                text = f.read()
        else:
            text = git("show", f":{path}") or ""
        own = next((u for u in sorted(units, key=len, reverse=True) if path.startswith(u + "/")), None)
        for m in CITE.finditer(text):
            words = re.findall(r"\w+", (m.group(1) or "").replace("CONTRACT", ""))
            words = [w for w in words if w not in ("s", "md")]
            whose = names.get(words[-1], own) if words else own
            if whose:
                yield path, text.count("\n", 0, m.start()) + 1, whose, m.group(2)


def check(unit, all_cites=None):
    """What is wrong with the unit's contract; nothing when it has none."""
    path = os.path.join(ROOT, unit, "CONTRACT.md")
    if not os.path.isfile(path):
        return []
    with open(path, encoding="utf-8") as f:
        text = f.read()
    errs = []

    words = sum(any(c.isalnum() for c in w) for w in text.split())
    now, was = ceilings()
    top = now.get(unit, BOUND)
    if words > top:
        errs.append(f"contract: {words} words, {top} at most: see contracts/README.md")
    elif unit in now and words <= BOUND:
        errs.append(f"contract: {words} words, within {BOUND}: take {unit} out of {CEILINGS}")
    elif unit in now and words < top - SLACK:
        errs.append(f"contract: {words} words: lower its ceiling in {CEILINGS} from {top}")
    if was is not None and unit in now and now[unit] > was.get(unit, BOUND):
        errs.append(f"contract: its ceiling went up, {was.get(unit, BOUND)} to {now[unit]}: it only goes down")

    for n, line in enumerate(text.splitlines(), 1):
        for pattern, what in HISTORY:
            m = re.search(pattern, line)
            if m:
                errs.append(f"contract: line {n} tells {what}: {m.group(0).strip()!r}")

    units = contracts()
    for where, n, whose, section in all_cites if all_cites is not None else cited(units):
        if whose == unit:
            if section not in sections(text):
                errs.append(f"contract: {where}:{n} cites §{section}, which is not there")
        elif where.startswith(unit + "/"):
            other = os.path.join(ROOT, whose, "CONTRACT.md")
            if os.path.isfile(other):
                with open(other, encoding="utf-8") as f:
                    if section not in sections(f.read()):
                        errs.append(f"contract: {where}:{n} cites {whose} §{section}, which is not there")
    return errs


def main(argv):
    targets = [os.path.relpath(os.path.abspath(a), ROOT) if a.startswith(".") else a.rstrip("/") for a in argv]
    bad = 0
    cites = list(cited(contracts()))
    for unit in targets or contracts():
        errs = check(unit, cites)
        print(f"{unit}: {'ok' if not errs else f'{len(errs)} problem(s)'}")
        for e in errs:
            print(f"  {e}")
        bad |= bool(errs)
    return bad


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
