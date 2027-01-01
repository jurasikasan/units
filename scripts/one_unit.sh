#!/usr/bin/env bash
# A commit changes the code of one unit. A change across a boundary is agreed in the contract
# and made in each unit by its own commit: two units changed in one are two units that know
# each other's insides.
#
#   scripts/one_unit.sh message FILE     the commit being made (scripts/hooks/commit-msg)
#   scripts/one_unit.sh commits REV...   commits already made (scripts/hooks/pre-push)
#
# A unit is a directory with a check.sh. Not counted: shared/, which is nobody's; documents
# (*.md), a contract's citations among them; a merge. An edit that is truly of the whole repository
# says so in its message, where whoever reads the history sees it:
#
#   Across-units: <why this cannot be a commit for each>
set -euo pipefail

units_in() { # paths on stdin; $1: a file naming every check.sh there is
    awk -F/ '
        NR == FNR { sub(/\/?check\.sh$/, ""); if ($0 != "" && $0 != "shared") unit[$0] = 1; next }
        /\.md$/ { next }
        { dir = $0
          while (sub(/\/[^\/]*$/, "", dir)) if (dir in unit) { print dir; break } }
    ' "$1" - | sort -u
}

judge() { # $1: what it is, $2: its message, $3: the units it touches
    local n
    n=$(grep -c . <<<"$3" || true)
    [ "$n" -le 1 ] && return 0
    grep -qE '^Across-units: *[^ ]' <<<"$2" && return 0
    {
        echo "one unit a commit: $1 changes the code of $n:"
        sed 's/^/  /' <<<"$3"
        echo "Commit each on its own (git commit -- <unit>). If the edit is of the whole repository,"
        echo "say why in the message, on a line of its own:  Across-units: <why>"
    } >&2
    return 1
}

checks=$(mktemp)
trap 'rm -f "$checks"' EXIT
mode=${1:?message FILE, or commits REV...}
shift
case "$mode" in
message)
    # A merge brings what was committed already, each by this rule.
    [ -e "$(git rev-parse --git-path MERGE_HEAD)" ] && exit 0
    git ls-files -- 'check.sh' '*/check.sh' >"$checks"
    judge "this commit" "$(grep -v '^#' "$1" || true)" "$(git diff --cached --name-only --no-renames | units_in "$checks")"
    ;;
commits)
    bad=0
    for c in "$@"; do
        # The rule binds what was written under it.
        git cat-file -e "$c:scripts/one_unit.sh" 2>/dev/null || continue
        [ "$(git rev-list --no-walk --count --merges "$c")" = 0 ] || continue
        git ls-tree -r --name-only "$c" | grep -E '(^|/)check\.sh$' >"$checks" || true
        judge "$(git log -1 --format='%h %s' "$c")" "$(git log -1 --format=%B "$c")" \
            "$(git diff-tree --root --no-commit-id --no-renames --name-only -r "$c" | units_in "$checks")" || bad=1
    done
    exit "$bad"
    ;;
*) echo "one_unit.sh: $mode?" >&2; exit 2 ;;
esac
