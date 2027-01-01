#!/bin/bash
set -euo pipefail

# The same shape as the Go modules' check.sh: an executor's only report is this
# output, and a second format to read is a second thing to get wrong.
#
# Standard library only, on purpose. The executor's image (.devcontainer) has
# python3 and nothing else — no pytest, no fastapi, no torch — and a gate that
# needs a pip install there needs the network too.

PASS=0
FAIL=0
ERRORS=""

run() {
  local label="$1"; shift
  if output=$("$@" 2>&1); then
    echo "  ✓ $label"
    PASS=$((PASS + 1))
  else
    echo "  ✗ $label"
    ERRORS="$ERRORS\n--- $label ---\n$output"
    FAIL=$((FAIL + 1))
  fi
}

# Every .py in the module, not only server.py: a helper split out for testing
# is exactly the file that would otherwise go unchecked. ast.parse, not
# py_compile: py_compile writes __pycache__ even under -B, and that lands in
# the diff an executor publishes.
compile_all() {
  find . -name "*.py" -not -path "*/__pycache__/*" -print0 \
    | xargs -0 -r python3 -c 'import ast, sys
for f in sys.argv[1:]:
    ast.parse(open(f, encoding="utf-8").read(), f)'
}

run "compile" compile_all

run "start.sh parses" sh -n start.sh

# unit.yaml against the code: env, the HTTP door.
run "unit" python3 ../../../scripts/check_unit.py .

# unittest, discovered from test_*.py anywhere in the module. A test that
# imports server.py imports its runtime dependencies too and fails here — keep
# the logic under test in a file that imports only the standard library.
# $(…) rather than `find | grep -q`: under pipefail an early-exiting grep can
# SIGPIPE find and turn "tests exist" into "skip the tests".
if [ -n "$(find . -name "test_*.py" -not -path "*/__pycache__/*")" ]; then
  run "test" env PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s . -p "test_*.py"
  # Discovery does not go down into a directory that is no package.
  run "test compare" env PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s compare -p "test_*.py"
fi

echo ""
if [ "$FAIL" -gt 0 ]; then
  printf "%b\n" "$ERRORS"
  echo "FAIL ($PASS passed, $FAIL failed)"
  exit 1
fi
echo "OK ($PASS checks)"

# What this gate does NOT prove: that the image starts, or what its vectors are
# worth. showcase/ does the first, compare/ the second.
