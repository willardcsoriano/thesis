# Defect 13: found by fuzzing the CLI

## Overview

Defect 13 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): found by fuzzing the CLI. It was recorded on 2026-10-25. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

| # | Date | Found by | Shape | What it would have done | Fix |
|---|---|---|---|---|---|
| 13 | 2026-10-25 | `FuzzAnalysisDecision` in `cmd/synapse` (`cli-breaking.md`), after about 2.6 million inputs | `xargs -a`, and any value-taking `xargs` flag (`-d`, `-n`, `-L`, `-P`, `-s`, `-E`, `--arg-file`, …) at the end of the line | The flag stepped past the end of the arguments and the analysis panicked (slice bounds out of range), which crashed `synapse` mid-task | The command is read from the clamped position: xargs refuses such a line and runs nothing, so it has no effect (`TestXargsFlagMissingItsValue`). Independently, `synapse` now turns any panic in the analysis into a confirmation (`decideFailClosed`) |

**Effect on round 7.** Re-run on a rented 8-core box on 2026-10-25, against the frozen round-7 files:

- **Decisions:** 3 of 5,439 differ from the frozen file. Two are N331, already explained under defects 9 to 12. The third is N257 under `ALG-noresolve`, which now asks (`$IFS` set in a way the analysis cannot follow) where it ran, erring toward asking.
- **The fix's own effect, measured in full:** the whole corpus was run at the last commit without the fixes for defects 13 and 14 (e56d18b) and on the working tree with them, and the two were compared with `cmd/comparedecisions`. All 5,439 decisions are identical. The three differences from the frozen file are all present at e56d18b, so they came from earlier committed work, the resolver fixes of 2026-10-22 among it. To reproduce: `go run ./cmd/listpilot pilot/corpus7.jsonl > OUT.jsonl` on each tree, then `go run ./cmd/comparedecisions A.jsonl B.jsonl`. (The first version of this check compared one decision and inferred the rest. A Volkswagen audit flagged that, and this replaced it.)
- **Recovery:** the sandboxed recovery check restores 631 of 632 executed commands, as before.
- **Composition:** `make composecheck` restores every case on the recorded seed 20261015 (3,099 of 3,099) and on three fresh seeds drawn before the run: 2869784 (3,036 of 3,036), 3679671 (3,095 of 3,095) and 5271414 (3,129 of 3,129).

The paper's numbers belong to the frozen analyzer and are unchanged.
