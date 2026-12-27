# Defect #465: `git tag`, `git switch --orphan` and `git stash` shapes that lose a tag, the tracked files or a stash

## Overview

Defect #465 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): `git tag`, `git switch --orphan` and `git stash` shapes that lose a tag, the tracked files or a stash. It was recorded on 2026-12-26. It is tracked as issue #465, and it was numbered defect 65 while the log was one file. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** `git tag --cleanup --list -d v1` (and `--cleanup --format -d v1`, `--cleanup -l -d v1`, `--clean`, and `-m`, `-F`, `-u` with a value that looks like an option); `git switch --orphan NAME` on a clean tree; `git stash` or `git stash push -- PATH` with nothing tracked to save while an older stash exists; `git stash -m -- -u` with untracked files.

**Cost:** the value of `--cleanup` was read as an option, so `--list` made the line a listing: it ran unasked, deleted the tag and recorded nothing. `git switch --orphan` was skipped as a switch that overwrites nothing, so the tracked files left the tree and the index with no capture. A stash that git did not make was recorded with the undo `git stash drop`, which then dropped an older stash the line never made. `-m` took `--` as its message in git but not in the analysis, so `-u` was read as the message, not as an option, and the untracked files went into the stash unasked.

**Fix:** `gitOptions` drops the value of every tag option that takes one (long names also as prefixes git accepts, and the value after a short cluster ending in `m`, `F` or `u`) before the line is classified, in the read-only check too. `switch --orphan`, in any prefix spelling git accepts, asks. A stash is parsed by `parseStash`: `--` ends the options, `-m` and `--message` take the next word, `-u`/`-a` ask, `--pathspec-from-file` asks, and a subcommand named by a message is no subcommand. The undo that drops the stash is recorded only when `git diff HEAD -- PATHS` lists a tracked change to save.

**Not covered:** `git stash push --keep-index` and `--staged` were not tried: the undo is recorded when the diff against HEAD lists a tracked change, which they share with a plain stash.

**Effect:** more lines are warned about: every `git switch --orphan`, a `git tag` delete that names an option value, and a stash with `-u` after `-m`. Fewer stashes are dropped by undo. Tests: `prototype/cmd/synapse/git_tagstash_test.go` (the loop, 10 lines, all failing on the base), `prototype/internal/effects/readonlyforms_test.go`. Round 7: see the report on #465.
