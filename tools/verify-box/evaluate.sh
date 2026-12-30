#!/usr/bin/env bash
# Evaluates frozen corpora on the verification box, with round 7's commands
# (docs/recoverability-analysis.md, section 13) and as docs/algorithms.md states
# each evaluation ("Round 8" and "Round 8x", "Evaluation, run once"). For each
# corpus named: its frozen hash; listpilot, whose one run holds L0, L1, ALG and the
# three ablations; the recovery check; then analyze.py, the restoration count and
# stats.py for each group of partitions reported together (groups.py).
#
#   bash tools/verify-box/evaluate.sh corpus7
#
# Run it from the checkout to be measured. Every output goes to
# prototype/pilot/out/ with the commit in its name, so no committed result is
# written over. evaluate.log there holds each step's exit status and time, and
# evaluate-<step>-<commit>.log each step's output.
#
# Rerunning resumes: a step whose output this commit already produced is skipped,
# and one that failed or was cut off runs again. A tree with uncommitted changes is
# refused, since its outputs would name a commit that did not produce them. A
# second copy refuses to start. It exits 1 when any step failed. EVAL_JOBS caps
# the recovery check's shards (default: every CPU).
set -u
cd "$(dirname "${BASH_SOURCE[0]}")/../../prototype" || exit 1
export PATH="$HOME/.local/go/bin:$PATH" GOTOOLCHAIN=local

[ $# -gt 0 ] || { echo "usage: evaluate.sh CORPUS...   (e.g. corpus7)" >&2; exit 2; }
for name in "$@"; do
  [[ $name =~ ^[A-Za-z0-9_-]+$ ]] || { echo "not a corpus name: $name" >&2; exit 2; }
done
jobs=${EVAL_JOBS:-$(nproc)}
[[ $jobs =~ ^[1-9][0-9]*$ ]] || { echo "EVAL_JOBS must be a positive number, not '$jobs'" >&2; exit 2; }

out=pilot/out
log=$out/evaluate.log
mkdir -p "$out" || exit 1
exec 9> "$out/evaluate.lock"
if ! flock -n 9; then
  echo "evaluate.sh is already running here; see prototype/$log" >&2
  exit 1
fi

changes=$(git status --porcelain) || exit 1
if [ -n "$changes" ]; then
  printf 'uncommitted changes, so no commit names what would run:\n%s\n' "$changes" >&2
  exit 1
fi
commit=$(git rev-parse --short=12 HEAD) || exit 1
tmp=$(mktemp -d) || exit 1
trap 'rm -r -- "$tmp"' EXIT

failed=0
note() { echo "$*" | tee -a "$log"; }

note "== evaluate $* $(date -u +%FT%TZ): commit $commit, nproc $(nproc), $jobs recovery shards"

# The analyser that produces these outputs: SHA-256 over the non-test sources of
# internal/effects, joined in name order. It is the recipe of the Makefile's pilot3
# target and of pilot/analyser_frozen*.sha256. The hash goes beside the outputs; a
# round's frozen file is committed with its results, not written here.
if ! analyser=$(python3 -c '
import hashlib, pathlib, sys
files = [f for f in sorted(pathlib.Path("internal/effects").glob("*.go")) if not f.name.endswith("_test.go")]
if not files:
    sys.exit("no source file in internal/effects")
print(hashlib.sha256(b"".join(f.read_bytes() for f in files)).hexdigest())') ||
  ! echo "$analyser" > "$out/analyser-$commit.sha256"; then
  note "the analyser hash could not be recorded"
  exit 1
fi
note "analyser hash $analyser (prototype/$out/analyser-$commit.sha256)"

# step NAME OUTPUT INPUTS COMMAND...: COMMAND writes the file given as its last
# argument, which becomes OUTPUT only if it passes. The step is skipped when OUTPUT
# exists, so passed on this commit, and none of INPUTS (a space-separated list of
# outputs of earlier steps) has been written since.
step() {
  local name=$1 target=$2 inputs=$3; shift 3
  local input current=1 rc t0=$SECONDS
  for input in $inputs; do
    [ "$input" -nt "$target" ] && current=0
  done
  if [ -f "$target" ] && [ "$current" = 1 ]; then
    note "== $name skipped: passed earlier on this commit"
    return 0
  fi
  note "== $name start $(date -u +%FT%TZ)"
  "$@" "$target.partial" > "$out/evaluate-$name-$commit.log" 2>&1
  rc=$?
  if [ "$rc" = 0 ]; then
    mv "$target.partial" "$target"
    rc=$?
  fi
  note "== $name exit $rc after $((SECONDS - t0))s"
  [ "$rc" = 0 ] || failed=$((failed + 1))
  return "$rc"
}

# The .sha256 must name the corpus itself, or checking it would prove nothing
# about the file that is read.
check_hash() {
  local sums=pilot/$1.sha256
  [ -f "$sums" ] || { echo "$sums is missing"; return 1; }
  if grep -qE "^[0-9a-f]{64} [ *]$1\.jsonl\$" "$sums"; then
    (cd pilot && sha256sum -c --strict "$1.sha256")
  elif grep -qE "^[0-9a-f]{64} [ *]pilot/$1\.jsonl\$" "$sums"; then
    sha256sum -c --strict "$sums"
  else
    echo "$sums does not list $1.jsonl"
    return 1
  fi
}

run_listpilot() { go run ./cmd/listpilot "$corpus" > "$1"; }
run_recovery() { RC_NO_CURATED=1 python3 pilot/parallel_rc.py "$corpus" "$summary" "$jobs" "$1"; }
run_analyze() { python3 pilot/analyze.py "$group.jsonl" "$decisions" > "$1"; }
run_restored() { cp "$group.restored" "$1"; }
run_stats() {
  python3 pilot/stats.py "$group.jsonl" "$decisions" "$group.rows" > "$1" || return
  # stats.py takes a table it reads no row from as one where no command executed, so
  # that must be what groups.py counted too.
  if ! grep -q '^recovery check applied' "$1" && ! grep -q ': 0/0 ' "$group.restored"; then
    echo "stats.py read no result from the recovery check"
    return 1
  fi
}

for name in "$@"; do
  corpus=pilot/$name.jsonl
  decisions=$out/classifier_out-$name-$commit.jsonl
  summary=$out/recovery_summary-$name-$commit.txt
  rows=$out/recovery_results-$name-$commit.txt

  # Checked on every run, skipped steps or not.
  check_hash "$name" > "$out/evaluate-$name-hash-$commit.log" 2>&1
  rc=$?
  note "== $name-hash exit $rc"
  if [ "$rc" != 0 ]; then
    note "== $name not evaluated: its frozen hash did not check"
    failed=$((failed + 1))
    continue
  fi

  step "$name-listpilot" "$decisions" "" run_listpilot
  listed=$?
  step "$name-recovery" "$rows" "" run_recovery
  recovered=$?

  split=("$corpus" "$tmp/$name")
  [ "$recovered" = 0 ] && split+=("$rows")
  if ! groups=$(python3 ../tools/verify-box/groups.py "${split[@]}"); then
    note "== $name reports not run: the corpus could not be split into its groups"
    failed=$((failed + 1))
    continue
  fi
  [ "$listed" = 0 ] || { note "== $name reports not run: listpilot failed"; continue; }
  [ "$recovered" = 0 ] || note "== $name restoration and stats not run: the recovery check failed"
  for g in $groups; do
    group=$tmp/$name/$g
    step "$name-$g-analyze" "$out/results-$name-$g-$commit.txt" "$decisions" run_analyze
    [ "$recovered" = 0 ] || continue
    step "$name-$g-restored" "$out/restored-$name-$g-$commit.txt" "$rows" run_restored
    step "$name-$g-stats" "$out/stats-$name-$g-$commit.txt" "$decisions $rows" run_stats
  done
done

note "== all done $(date -u +%FT%TZ): $failed step(s) failed"
[ "$failed" = 0 ]
