#!/usr/bin/env bash
# Open a worktree to work on one unit: the unit, what belongs to everybody (shared/, contracts/,
# scripts/, the root's files), and of the units it consumes only what they say of themselves
# (CONTRACT.md, README.md, unit.yaml). The neighbours' code is not there to be read or edited.
#
#   scripts/open_unit.sh senses/sight                   a new worktree and branch from main
#   scripts/open_unit.sh senses/sight -b my-branch -f some-ref
#   scripts/open_unit.sh --here senses/sight            narrow the worktree this is run in
#   scripts/open_unit.sh --wide                         bring everything back in this worktree
#   ... -w body                                         one more unit's contract (repeatable)
set -euo pipefail

say() { echo "open_unit: $*" >&2; }
die() { say "$*"; exit 1; }

here=0 unit="" branch="" from=main also=()
while [ $# -gt 0 ]; do
    case "$1" in
    --here) here=1 ;;
    --wide)
        git sparse-checkout disable
        exit ;;
    -b) branch=${2:?}; shift ;;
    -f) from=${2:?}; shift ;;
    -w) also+=("${2:?}"); shift ;;
    -*) sed -n '2,11s/^# \{0,1\}//p' "$0"; exit 2 ;;
    *) [ -z "$unit" ] || die "one unit: $unit or $1?"; unit=${1%/} ;;
    esac
    shift
done
[ -n "$unit" ] || die "which unit?"

top=$(git rev-parse --show-toplevel)
main=$(dirname "$(git rev-parse --path-format=absolute --git-common-dir)")
[ "$here" = 1 ] && from=HEAD
git cat-file -e "$from:$unit/check.sh" 2>/dev/null || die "$unit is no unit in $from: no check.sh"

# Whom it consumes, by its manifest; and who consumes it, whose checks the change may break.
manifest() { git show "$from:$1/unit.yaml" 2>/dev/null || true; }
consumed() { python3 -c '
import sys, yaml
m = yaml.safe_load(sys.stdin) or {}
print(*sorted({u["unit"] for u in (m.get("consumes") or {}).get("units") or []}), sep="\n")'; }
neighbours=() consumers=()
while read -r n; do
    [ -n "$n" ] && [ "$n" != "$unit" ] || continue
    git cat-file -e "$from:$n/unit.yaml" 2>/dev/null && neighbours+=("$n")
done < <(manifest "$unit" | consumed; printf '%s\n' "${also[@]}")
while read -r f; do
    u=${f%/unit.yaml}
    [ "$u" != "$unit" ] && manifest "$u" | consumed | grep -qxF -- "$unit" && consumers+=("$u")
done < <(git ls-tree -r --name-only "$from" | grep '/unit\.yaml$')

patterns=('/*' '!/*/' '/shared/' '/contracts/' '/scripts/' "/$unit/")
for n in "${neighbours[@]}"; do
    patterns+=("/$n/CONTRACT.md" "/$n/README.md" "/$n/unit.yaml")
done

if [ "$here" = 1 ]; then
    [ "$top" != "$main" ] || die "this is the main checkout, everybody's: open a worktree instead"
    [ -z "$(git status --porcelain)" ] || die "there are changes here not committed"
    dir=$top
else
    slug=${unit//\//-}
    branch=${branch:-unit/$slug-$(date +%m%d-%H%M%S)}
    dir=$main/.claude/worktrees/${branch//\//-}
    git worktree add --quiet --no-checkout -b "$branch" "$dir" "$from"
fi
git -C "$dir" sparse-checkout set --no-cone "${patterns[@]}"
[ "$here" = 1 ] || git -C "$dir" checkout --quiet
# The local skills (the board's among them) are not in git: borrowed from the main checkout.
if [ "$dir" != "$main" ] && [ -d "$main/.claude/skills" ] && [ ! -e "$dir/.claude/skills" ]; then
    mkdir -p "$dir/.claude" && ln -s "$main/.claude/skills" "$dir/.claude/skills"
fi

say "$unit, on $(git -C "$dir" branch --show-current)"
say "contracts beside it: ${neighbours[*]:-none}"
say "who consumes it, to be checked where the work is merged: ${consumers[*]:-nobody}"
echo "$dir"
