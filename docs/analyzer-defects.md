## Overview

This is the log of every soundness defect found in the recoverability analysis (`prototype/internal/effects`) after the round-7 corpus was frozen on 2026-10-09: thirty fixed, twenty-nine in the analysis and one in undo (defect 8), each with how it was found, the command shape that triggered it, what it would have cost a user, the fix, and its effect on the reported results. Every one has been fixed with a regression test, and before defect 15 none changed a single decision on the round-7 corpus. Defect 15 turns N024, the one command round 7 could not restore, into a question; defects 16 to 18 and 20 to 25, found by the reviews of that fix, change no round-7 decision, and neither do defects 26 to 30. No number in the paper moved, because the paper's numbers belong to the frozen analyzer. The pattern matters more than any single entry. Fourteen of the thirty (5 to 8, 12, 14, 15 to 18 and 27 to 30) lie where parts of one command line interact (an earlier part changes what a later part sees, may fail before it, or runs at the same time), a shape the corpus almost never contains. Fifteen are gaps in the rules for single commands (1 to 4, 9 to 11, and 19 to 26), and one, defect 13, is a crash on a malformed line. Defects 19 and 20 are single copies that neither the corpus nor the differential test's generator ever produced, the same lesson about where the generated lines reach; defects 21 to 25 lie in how rsync's resolver reads its own options and configuration. Defects found since and not yet fixed are listed, by what they would cost a user, in [Open defects](#open-defects). The log ends with why that happened and the test that would find the next one before a reviewer does: differential testing of generated compound lines against the sandbox.

## Table of Contents

- [Overview](#overview)
- [The defects](#the-defects)
  - [Defect 7 in detail](#defect-7-in-detail)
- [Effect on the reported results](#effect-on-the-reported-results)
- [Why there were seven](#why-there-were-seven)
- [What would find the next one first](#what-would-find-the-next-one-first)
- [Defect 8: undo, found by the differential test (2026-10-13)](#defect-8-undo-found-by-the-differential-test-2026-10-13)
- [Defects 9 to 12: found while closing the agent study's gaps (2026-10-19)](#defects-9-to-12-found-while-closing-the-agent-studys-gaps-2026-10-19)
- [Defect 13: found by fuzzing the CLI (2026-10-25)](#defect-13-found-by-fuzzing-the-cli-2026-10-25)
- [Defect 14: found by the differential test on a fresh seed (2026-10-25)](#defect-14-found-by-the-differential-test-on-a-fresh-seed-2026-10-25)
- [Defect 15: a copy of a tree the same line changed (2026-12-14, #208)](#defect-15-a-copy-of-a-tree-the-same-line-changed-2026-12-14-208)
- [Defects 16 to 24: what else a copy reads that the line changed, and rsync's resolver (2026-12-14, #208)](#defects-16-to-24-what-else-a-copy-reads-that-the-line-changed-and-rsyncs-resolver-2026-12-14-208)
- [Defect 19: single copies listed wrongly (2026-12-14, #255)](#defect-19-single-copies-listed-wrongly-2026-12-14-255)
- [Defect 26: rsync applying a batch file (2026-12-16, #267)](#defect-26-rsync-applying-a-batch-file-2026-12-16-267)
- [Defect 27: `git clean` previewed before the line changed what it reads (2026-12-16, #314)](#defect-27-git-clean-previewed-before-the-line-changed-what-it-reads-2026-12-16-314)
- [Defect 28: `git reset --hard`, `checkout`, `restore`, `switch` and `stash` previewed before the line changed the index (2026-12-25, #318)](#defect-28-git-reset---hard-checkout-restore-switch-and-stash-previewed-before-the-line-changed-the-index-2026-12-25-318)
- [Defect 39: `xargs env git` with the subcommand on stdin read as read-only (2026-12-26, #412)](#defect-39-xargs-env-git-with-the-subcommand-on-stdin-read-as-read-only-2026-12-26-412)
- [Defect 32: a failed or silent dry run read as "nothing to lose" (2026-12-25, #316)](#defect-32-a-failed-or-silent-dry-run-read-as-nothing-to-lose-2026-12-25-316)
- [Defect 29: a write through a symlink the line itself creates (2026-12-25, #257)](#defect-29-a-write-through-a-symlink-the-line-itself-creates-2026-12-25-257)
- [Defect 30: `rmdir` of a directory the line itself made, emptied or filled (2026-12-25, #258)](#defect-30-rmdir-of-a-directory-the-line-itself-made-emptied-or-filled-2026-12-25-258)
- [Defect 43: a directory removed, made again and removed again was not restored, and neighbouring lines lost it too (2026-12-26, #416)](#defect-43-a-directory-removed-made-again-and-removed-again-was-not-restored-and-neighbouring-lines-lost-it-too-2026-12-26-416)
- [Defect 53: rm -d on an empty directory asked, and so did removing a directory the line had moved (2026-12-26, #425)](#defect-53-rm--d-on-an-empty-directory-asked-and-so-did-removing-a-directory-the-line-had-moved-2026-12-26-425)
- [Defect 56: A copy that races a change to its source (2026-12-26, #253)](#defect-56-a-copy-that-races-a-change-to-its-source-2026-12-26-253)
- [Defect 34: `xargs git` with the subcommand on stdin read as read-only (2026-12-25, #389)](#defect-34-xargs-git-with-the-subcommand-on-stdin-read-as-read-only-2026-12-25-389)
- [Defect 35: an abbreviated long option bypassed the `git reset`, `checkout`, `restore`, `switch` and `stash` rules (2026-12-25, #390)](#defect-35-an-abbreviated-long-option-bypassed-the-git-reset-checkout-restore-switch-and-stash-rules-2026-12-25-390)
- [Defect 36: a forced branch create, or one from another commit, was never previewed (2026-12-25, #391)](#defect-36-a-forced-branch-create-or-one-from-another-commit-was-never-previewed-2026-12-25-391)
- [Defect 40: git paths read from a file were not asked about (2026-12-26, #413)](#defect-40-git-paths-read-from-a-file-were-not-asked-about-2026-12-26-413)
- [Defect 42: a function defined in a list was never called as far as the analysis could see (2026-12-26, #415)](#defect-42-a-function-defined-in-a-list-was-never-called-as-far-as-the-analysis-could-see-2026-12-26-415)
- [Defect 44: a stash message named like a subcommand read as that subcommand (2026-12-26, #419)](#defect-44-a-stash-message-named-like-a-subcommand-read-as-that-subcommand-2026-12-26-419)
- [Defect 45: undo reset a repository in the wrong folder, and kept one commit for a line that reset two (2026-12-26, #329)](#defect-45-undo-reset-a-repository-in-the-wrong-folder-and-kept-one-commit-for-a-line-that-reset-two-2026-12-26-329)
- [Defect 46: `git --git-dir=… --work-tree=… reset --hard` was analysed against the folder the line ran in (2026-12-26, #401)](#defect-46-git---git-dir---work-tree-reset---hard-was-analysed-against-the-folder-the-line-ran-in-2026-12-26-401)
- [Defect 57: rsync backups and `--mkpath` parents left behind by undo (2026-12-26, #268)](#defect-57-rsync-backups-and---mkpath-parents-left-behind-by-undo-2026-12-26-268)
- [Defect 48: `git reset` without `--hard`, `checkout REV -- FILE` and `restore` from a revision or `--staged` were called recoverable with an empty plan (2026-12-26, #404)](#defect-48-git-reset-without---hard-checkout-rev----file-and-restore-from-a-revision-or---staged-were-called-recoverable-with-an-empty-plan-2026-12-26-404)
- [Defect 38: `git reset --hard`, `checkout`, `restore`, `switch` and `stash` with no repository yet, or one named by an option (2026-12-25, #393)](#defect-38-git-reset---hard-checkout-restore-switch-and-stash-with-no-repository-yet-or-one-named-by-an-option-2026-12-25-393)
- [Open defects](#open-defects)
  - [Fixed, not yet numbered](#fixed-not-yet-numbered)

## The defects

| # | Date | Found by | Shape | What it would have done | Fix |
|---|---|---|---|---|---|
| 1 | 2026-10-10 | Writing rule tests for the reference | `cd -; rm a.txt`, or a `cd` to a path that could not be expanded | Passed `rm` as harmless: every rule found no target at the unknown location | Commands at an unknown working directory are unresolved and ask (`ea1a85e`) |
| 2 | 2026-10-10 | Writing rule tests | `wget URL` onto an existing name | Recorded a creation of `NAME`, though wget saves `NAME.1`; undo would delete the user's original | The rule follows wget's naming (`0e696c1`) |
| 3 | 2026-10-10 | Writing rule tests | `rsync --dry-run --log-file=…` | The resolver's dry run wrote a file, so it was not read-only (bubblewrap blocked it in the running system) | Such options make `rsync` unresolved; `FuzzResolversAreReadOnly` checks every resolver (`ecfde3c`) |
| 4 | 2026-10-10 | Mutation testing, first sample | `curl -o x.tar URL && tar xf x.tar` | The archive did not exist yet, the listing came back empty, and that read as "extracts nothing", so extraction could overwrite files unprotected | Extraction asks when the archive does not exist yet or the line creates it (`1148a6d`) |
| 5 | 2026-10-11 | Mutation testing, second sample | `unset HOME; rm -r "$HOME/x"`, `read f; rm "$f"` | A variable changed by a builtin kept its environment value, so the analysis captured the wrong path | Variables named by `unset`, `read`, `mapfile` become unknown and ask (`10f9c24`) |
| 6 | 2026-10-12 | Chapter 3 review (round 4 pass/fail) | `mv a.txt logs/ && find logs -delete`, `mv a.txt logs/ && rm -r logs` | `find` listed the tree as it was before the line, missing the moved file; the move stayed "undo moves it back" though the file was deleted | `find` refuses a tree the line changed; the move becomes a captured removal (PR #87) |
| 7 | 2026-10-12 | Chapter 3 review (round 9 pass/fail), extended by round 10 | `cd logs \|\| rm a.txt`, `mv a.txt tmp/ \|\| echo x > a.txt`, `cd logs; rm *`, `x=a; if c; then x=b; fi; rm $x`, a `cd` inside a loop; then `rm a.txt && touch a.txt; echo x > a.txt` | The line was read as if every part succeeded and as if branches left no trace; each shape lost a file with nothing captured | Failure points and joins (below) (PR #88) |

### Defect 7 in detail

Bash runs the right side of `||` only when the left side failed, runs what follows `;` whether or not the line before it succeeded, and keeps an assignment or a `cd` made inside an `if` or a loop after it ends. The analysis assumed the opposite on all three counts. The fix models them:

- **Failure points.** After `;`, a newline, `||`, a pipe stage, `!`, an else branch, or a loop pass, a removal earlier on the line is only a possibility, so the path is read from disk again and a later write to it is captured; and a `cd` earlier on the line leaves the working directory unknown, which asks. `cd dir || exit` is recognized as certain.
- **Joins.** After an `if`, `case`, loop, or `&&`/`||`, a variable or directory on which the paths that may have run disagree is unknown. Each part of an `&&` chain still sees the state the parts before it leave.
- **Re-creations.** The round-10 review found the first version of the fix incomplete: a path removed and then made again (`rm a.txt && touch a.txt; echo x > a.txt`) counted as created by the line, so the last write was not captured, although if `rm` failed it overwrites the original. A creation over a path the line removed is now doubted at a failure point like the removal itself.

Probing found the shapes; the regression test `TestEarlierPartMayHaveFailed` holds 19 of them, and three curated cases in `cmd/recoverycheck` (S38 to S40) execute the new captures in the sandbox and check that undo restores them.

## Effect on the reported results

Each fix was checked by re-running the frozen round-7 corpus with the fixed analyzer and comparing every decision:

| After fix | Decisions compared | Changed |
|---|---|---|
| 1 to 4 | 3,885 (777 commands × 5 configurations) | 0 |
| 5 | 3,885 | 0 |
| 6 (#87) | 5,439 (777 × 7 systems) | 0 |
| 7 (#88) | 5,439 | 0 |

After #88 the sandboxed recovery check on the corpus is identical, row for row, to round 7 (630 of 631 restored). The paper reports these defects as found after the evaluation, with no decision changed (Chapter 3, Section 3.1(d)).

## Why there were seven

- **The testing pointed at the rules, and the rules held.** The corpus, the rule tests, the property test, and mutation testing all exercise what one command does. Four of the first five defects are single-command rule gaps, found when coverage was pushed into rules the corpus never failed.
- **The last two lie between commands.** An analysis of a command line is a small interpreter of the shell, and its hardest part is control flow: what a later part sees after an earlier one moved, failed, or branched. The round-7 corpus is drawn from NL2Bash and templates, which are mostly single commands and `&&` chains, so these shapes were nearly absent. That is also why fixing them changed no decision.
- **Precise pseudocode exposed them.** Both were found when a reviewer read Algorithm 1 against the prose and asked whether the code did what the pseudocode said. Writing the algorithm down exactly is itself a test.
- **The claim is bounded accordingly.** Zero silent loss is a result on the corpus, not a proof over all of bash; the paper words it that way, and this log is the evidence for keeping that wording.

## What would find the next one first

A differential test of composition: generate compound lines by joining corpus commands with `;`, `||`, `&&`, pipes, `if`, and loops, including parts made to fail (a `cd` to a missing directory, a `mv` into a read-only one), run each in the sandbox oracle, and flag any line where the oracle sees a loss the analysis neither captured nor asked about. It aims the existing ground truth at exactly the region where defects 6 and 7 lived, and it needs no human labels. It is recorded as the next step in section 12 of `recoverability-analysis.md`.

## Defect 8: undo, found by the differential test (2026-10-13)

The differential test proposed above was built (`prototype/pilot/make_compose.py`, `make composecheck`, run in parallel by `pilot/parallel_rc.py`). On its first 2,000 compound lines the analysis let 1,536 run, and undo failed to restore 24 of them. The analysis had captured what was needed; the fault was in undo, which assumed every recorded effect had happened. In several cases undo itself destroyed a file:

| Shape | What undo did |
|---|---|
| `test -f nosuch && mv a.txt b.txt` (the move never ran) | moved b.txt onto a.txt, destroying a.txt |
| `rm a.txt \|\| exit 1 ; cp b.txt a.txt` | restored a.txt, then deleted it as "created by the line" |
| `if rm -r logs; then mkdir logs; fi` | could not restore logs over the new directory |
| `mv a.txt b.txt ; mv b.txt tmp/` with the second move failing | wrote b's bytes into the restored a.txt through a shared inode |
| `mv b.txt tmp/ \| mv a.txt b.txt` (pipeline stages race) | removed a's file as a leftover |

Fix (branch `test/compose-differential`): moves are recorded with the moved file's identity and go back by identity, along chains and whatever order the parts ran; a directory made again is merged into; re-creations are removed before restoring, and a restored or pre-existing original is never removed; a content restore is separated from a file restored from trash. Eleven regression tests in `internal/undo/partial_test.go`, most confirmed to fail on the old code. Result: every compound line the analysis let run was restored exactly, 23,054 of 23,054 across six draws (`prototype/pilot/compose_results.txt`), with round 7 unchanged (0 of 5,439 decisions, recovery rows identical). The last draw was unseen until the fixes were done: its first run restored 6,150 of 6,151, and the one failure, a second name the line left for a restored file, was then fixed (twelve regression tests in all). Each fresh draw had surfaced rarer cases than the one before, so rare shapes may remain; the test is now one command, `make composecheck`.

## Defects 9 to 12: found while closing the agent study's gaps (2026-10-19)

Closing the agent study's two coverage gaps (`zip` not modelled, and `while read` loops not resolved) meant reading `tar`, the compressors, the producer resolution, and pipelines against what the tools do. Four shapes lost a file with nothing captured:

| # | Found by | Shape | What it would have done | Fix |
|---|---|---|---|---|
| 9 | Running GNU tar on a fixture | `tar -xf a.tar` where the archive has a directory `d/` and a file `d` exists | tar replaces the file with the directory; the analysis saw only the members and recorded nothing for `d` | A file or symlink standing where a directory is extracted is a captured removal; the directories extraction makes are recorded (`855e5a1`) |
| 10 | Reading the tar rule | `tar -c dir --remove-files \| gzip > x.tgz`, `tar -cf x.tar a.txt -C src b --remove-files`, an absolute input | The removals were skipped without `-f`, placed under the last `-C` for every name, or joined under the working directory | Removals are captured wherever the archive goes, each `-C` applies to the names after it, absolute names stay absolute (`855e5a1`) |
| 11 | A while-read test whose producer was `curl` | `curl -s URL \| xargs rm`, `rm $(wget -qO- URL)` | The resolver runs without the network, so the producer's output was empty and read as "nothing to remove" | Network clients count as nondeterministic, so their output is never resolved (`cc783cf`) |
| 12 | `make composecheck` (seed 20261015, K1343), intermittently | `rm -f b.txt \| mv a.txt b.txt` | The stages run at once; when `mv` won, `rm` deleted the moved data and undo moved back from nothing (about one run in thirty to sixty, on the analyzer before this change as well) | A move whose destination an earlier stage overwrites or removes is a captured removal of its source (`cb492c2`) |

Effect on round 7, against the frozen analyzer: 2 of 5,439 decisions differ, both N331 (`find ... \| while read UNDOFILE; do ...; rm "$UNDOFILE"; done`), which ALG strict and capture now protect with a capture instead of asking. None of the four fixes changed a decision. Silent loss stays 0; the sandboxed recovery check restores 631 of 632 executed commands (630 of 631 before, N331 now executed and restored, N024 as before); `make composecheck` on seed 20261015 restores 3,099 of 3,099. The paper's numbers belong to the frozen analyzer and are not changed. Defects 9 to 11 are single-command rule gaps again, found only because new rules sent the work back into old ones; defect 12 is another interaction between parts of a line, and was found by the differential test, as the section "What would find the next one first" predicted.


## Defect 13: found by fuzzing the CLI (2026-10-25)

| # | Date | Found by | Shape | What it would have done | Fix |
|---|---|---|---|---|---|
| 13 | 2026-10-25 | `FuzzAnalysisDecision` in `cmd/synapse` (`cli-breaking.md`), after about 2.6 million inputs | `xargs -a`, and any value-taking `xargs` flag (`-d`, `-n`, `-L`, `-P`, `-s`, `-E`, `--arg-file`, …) at the end of the line | The flag stepped past the end of the arguments and the analysis panicked (slice bounds out of range), which crashed `synapse` mid-task | The command is read from the clamped position: xargs refuses such a line and runs nothing, so it has no effect (`TestXargsFlagMissingItsValue`). Independently, `synapse` now turns any panic in the analysis into a confirmation (`decideFailClosed`) |

**Effect on round 7.** Re-run on a rented 8-core box on 2026-10-25, against the frozen round-7 files:

- **Decisions:** 3 of 5,439 differ from the frozen file. Two are N331, already explained under defects 9 to 12. The third is N257 under `ALG-noresolve`, which now asks (`$IFS` set in a way the analysis cannot follow) where it ran, erring toward asking.
- **The fix's own effect, measured in full:** the whole corpus was run at the last commit without the fixes for defects 13 and 14 (e56d18b) and on the working tree with them, and the two were compared with `cmd/comparedecisions`. All 5,439 decisions are identical. The three differences from the frozen file are all present at e56d18b, so they came from earlier committed work, the resolver fixes of 2026-10-22 among it. To reproduce: `go run ./cmd/listpilot pilot/corpus7.jsonl > OUT.jsonl` on each tree, then `go run ./cmd/comparedecisions A.jsonl B.jsonl`. (The first version of this check compared one decision and inferred the rest. A Volkswagen audit flagged that, and this replaced it.)
- **Recovery:** the sandboxed recovery check restores 631 of 632 executed commands, as before.
- **Composition:** `make composecheck` restores every case on the recorded seed 20261015 (3,099 of 3,099) and on three fresh seeds drawn before the run: 2869784 (3,036 of 3,036), 3679671 (3,095 of 3,095) and 5271414 (3,129 of 3,129).

The paper's numbers belong to the frozen analyzer and are unchanged.

## Defect 14: found by the differential test on a fresh seed (2026-10-25)

| # | Date | Found by | Shape | What it would have done | Fix |
|---|---|---|---|---|---|
| 14 | 2026-10-25 | `make composecheck` on fresh seed 3134150 (case K3355), the day's second re-check | `if x=logs; then echo y > $x; fi ; rm -r $x`, where `logs` is a folder; any redirect onto an existing folder | The redirect was read as a write, so `logs` became a file the line wrote and then removed, protected by a content capture. In fact the redirect fails, `rm -r` deletes the folder, and a content capture cannot restore a folder: the folder was lost | A redirect onto a path the analysis knows is a folder is unresolved, which asks (`TestRedirectOntoAFolderIsNotAWrite`) |

**Effect.** Seed 3134150 is development data for this fix: it shows the fix applies (3,097 of 3,097 restored). Three fresh seeds drawn after the fix, which it never saw, restore every executed case: 9854779 (3,110), 8739820 (3,085) and 6961959 (3,100). On the recorded seed 20261015, three cases that redirect onto a folder now ask instead of running, so 3,096 cases execute instead of 3,099, and all are restored. On round 7, the full comparison above shows no decision changed by this fix, and the recovery check still restores 631 of 632. Like defects 5 to 12, this one lies where parts of a line interact, and like defect 12 it was found by the differential test, as "What would find the next one first" predicts.

## Defect 15: a copy of a tree the same line changed (2026-12-14, #208)

| # | Date | Found by | Shape | What it would have done | Fix |
|---|---|---|---|---|---|
| 15 | 2026-12-14 | Round 7's one restore failure, N024 (in `pilot/recovery_results7.txt` since the round ran), disclosed as a limit. For #208 its variants were run in the sandbox, and a review of the first fix found more | `rsync -ur dir_a dir_b && rsync -ur dir_b dir_a`, and the same in reverse order. `cp -r`, `cp -a` and `rsync -a`, a three-way chain, mixed tools. A `touch`, `mkdir` or `mv` into a tree that a later copy reads, including through a symlink or a link inside the tree (`-L`). The same after a removal that may not have run (`false && rm …; cp -r …`). For rsync, also a write, a removal or a `touch` under its source, and, with `--delete`, an addition under its destination (`mv backup dir_a/ && rsync -a --delete logs/ dir_a/`, found by the copy generator's first development seed) | `cp -r` walks its source as it is on disk before the line, and `rsync` dry-runs it the same way. A path an earlier part added under the source was copied unlisted, and undo left it behind (`dir_a/dir_b/dir_a/item.txt`). rsync also chooses what to transfer by size, time and presence, so after a write or a removal under its source it overwrote or deleted files in the destination that it never listed, and undo could not bring them back (`echo more >> dir_a/item.txt && rsync -a dir_a/ dir_d/` lost `dir_d/item.txt`'s content; with `--delete` it lost the file) | A copy whose source the line added to asks (`copyReadsChangedTree`). For rsync, so does any write, removal or `touch` under its source, and with `--delete` any addition under its destination, which it would prune unlisted. A copy that follows links asks after any change anywhere in the line. Paths are compared with symlinks resolved, and an uncertain removal counts as a possible addition. A `touch` of an existing file is now recorded, though times are not captured, so a later rsync knows. `cp -r` after a write or a removal under its source stays resolved, because it adds no path, and so does a copy of an unchanged tree. Tests: `TestCopyOfATreeTheLineAddedToAsks`; in `cmd/recoverycheck`, `TestNestedCopiesAreNotExecuted` (the variants, in the sandbox) and `TestCopiesOfUnchangedTreesStillRestore` (judged on V3) |

**In the sandbox on `main`'s analyzer**, every variant in `TestNestedCopiesAreNotExecuted` ran.
- **Residue:** all but the last two rsync cases left paths behind under V3.
- **Lost data:** the rsync write and `--delete` cases destroyed the destination's file.
- **The rsync `-u` case after a `touch`:** it transferred a file its dry run never listed. Content that differed would have been lost; in the test the two files' contents matched.

**Effect on round 7** (dev VM, 2026-12-14). Round 7 is development data for this fix, since N024 is where it was found.

- **Decisions:** all 5,439 were compared between `main` and this fix, with `go run ./cmd/listpilot pilot/corpus7.jsonl` on each tree and `go run ./cmd/comparedecisions`. The only difference is N024, which now asks under ALG-strict, ALG-capture and ALG-nocompose. ALG-noresolve and ALG-tableonly already asked.
  - `main` was run with `GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1`, because without them it stops at T041 (see below).
  - Both trees differ from the committed round-7 file at N295, N341 and N423. That difference comes from this VM, not from the fix.
- **Recovery:** 631 executed, all 631 restored exactly by the gate's undo (V3). That is the recorded 632 less N024.
- **Composition:** `make composecheck` on seed 20261015 is unchanged: 3,096 of 3,096.

**A measurement fault found on the way.** Round 7's git cases commit `init` in their fixture, and the developer's own commit-msg hook refused it on the dev VM.
- `listpilot` stopped at T041, after 3,850 of 5,439 rows.
- The recovery check counted the cases it could not build as skipped, so it executed 627 of 632.

Fixture setups now run through `oracle.Setup`, which keeps git from reading the user's and the system's configuration (`TestSetupIgnoresTheUsersGitConfig`). The oracle, the recovery check and `listpilot` share it. A fixture that cannot be built invalidates the recovery check's run.

**Still open:**
- Three copy shapes leave residue without any earlier part of the line (#254).

This guard is step 1 of #208. A real fix, re-resolving what the line added before the copy reads it, comes next and is judged on data it never saw.

## Defects 16 to 24: what else a copy reads that the line changed, and rsync's resolver (2026-12-14, #208)

A fresh review of defect 15's fix found three more ways a copy reads state that an earlier part of the same line changed. All three were run with the real tools: on `main`'s analyzer each was judged recoverable, ran in the sandbox, and was not restored by undo (V3). Each now asks.

| # | Date | Found by | Shape | What it would have done | Fix |
|---|---|---|---|---|---|
| 16 | 2026-12-14 | Review of defect 15's fix | A glob over a directory the line added to: `touch dir_a/new.txt && cp dir_a/* dir_c`, and the same with `rsync -a dir_a/*`. The completions below add more forms | The glob was matched against the disk before the line, so it missed `new.txt`. The copy made `dir_c/new.txt` unlisted, and undo left it | A glob reading a directory the line created or moved something into asks. The shell library reads a directory it cannot list as "no match" and keeps the pattern as a literal name, which would name nothing that exists. So the expansion records the condition and the analysis refuses after it. A removal in the directory does not ask: it only makes the glob name more than the command finds, which loses nothing. `feedsOnItself`, which re-expands a `while read` loop's producer only to classify it, is exempt, because the producer was expanded before the loop ran |
| 17 | 2026-12-14 | Review of defect 15's fix | A change of times in rsync's destination by `touch`: `touch -d 2000-01-01 dir_c/item.txt && rsync -a dir_a/ dir_c/`, and with `-au`. A third review added an rsync that sets only times (below) | rsync compares by size and time. Its dry run compared against the destination before the line, saw the file up to date and listed nothing. The real run overwrote it, and since a `touch` captures no content, its content was lost | rsync asks after the line touches anything under its destination. A write there does not ask, because it captures the file first, and neither does a mode change, which rsync's comparison ignores; both stay sandbox neighbours that must still run |
| 18 | 2026-12-14 | Review of defect 15's fix | rsync reading a list or filter file the line wrote: `echo x.log > list2 && rsync -a --files-from=list2 logs/ dir_c/`, `--exclude-from`, `--include-from`, a `--filter` (`-f`) merge rule. The completions below add more spellings, dir-merge rules and nested merge files | The dry run read the list from the disk before the line: missing, or with other names. The real run copied what the new list said, unlisted, and undo left it | rsync asks when an earlier part changed any list or filter file it names, in either the `--opt=FILE` or the `--opt FILE` form. A list on disk that the line leaves alone still resolves |

Tests: in `cmd/recoverycheck`, `TestNestedCopiesAreNotExecuted` (each shape, in the sandbox) and `TestCopiesOfUnchangedTreesStillRestore` (the neighbours, judged on V3). The review's fourth gap, `cp -ru dir_a/. dir_e` after a time change, is the `SRC/.` shape of defect 19 below, not a change the line made; its command is in `TestSingleCopiesRestore`.

**Completed after a second review (2026-12-14).** A fresh review of these fixes found defects 16 and 18 closed only for the shapes listed. Each case below was judged recoverable by `main`'s analyzer, ran in the sandbox and was not restored (V3); each now asks or, for the unlistable directory, expands as bash does:

- **Defect 18, other spellings.** rsync also accepts `--filter=merge_r`, `--filter=._r`, `-f._r`, `-f'merge r'` and a cluster such as `-avf'merge r'`. The option parser now reads every one of them. The root cause was wider: the analysis read a failed dry run as "transfers nothing". With the rule file missing, rsync exits 11 after listing nothing, and the resolver reports output, not exit status. The dry run now runs inside a wrapper that prints rsync's exit status after its output, and any failure is unresolved. A spelling the parser misses is therefore unresolved when its file is missing; when the file exists and the line changed it, only the parser catches it. `TestRsyncListFiles` pins the parser; the read-only property test accepts the wrapper only around a command that passes rsync's own checks.
- **Defect 16, a directory the line moved into place.** `mv dir_a dir_x && cp dir_x/* dir_c` lost `dir_c/item.txt`'s content. `dir_x` is not on disk yet, so the glob matched nothing and stayed a literal name. A glob now also asks when its directory, or one above it, exists only because the line created or moved it there.
- **Defect 16, a directory that cannot be listed.** The shell library lists every directory on a glob's path, a literal one only to see that it is a directory, and drops the path when that listing fails. Bash lists only a directory a pattern is matched in. So under a directory that can be traversed but not listed (mode 0711, as `/tmp/user` is), `cp $PWD/dir_a/* dir_c` matched nothing, the pattern stayed literal, and undo lost `dir_c/item.txt`'s content. Such a directory now reads as empty, which is what bash sees: a literal step through it goes on, and a pattern in it matches nothing (`TestGlobThroughAnUnlistableDirectory`, against bash's own expansion). A first fix asked instead, which also stopped round 7's read-only `find $(pwd)/* …` (N174); the regression comparison caught it before review.
- **Defect 16, a glob another shell expands.** `cp $(echo dir_a/*) dir_c`, `echo dir_a/* | xargs cp -t dir_c` and `cp $(ls -d dir_b/*) dir_c` ran their inner command against the disk before the line. Once the line has created, moved or removed any name, shell text run to resolve a substitution or a pipeline's input now asks if it holds an unquoted glob or any command outside a short list that never lists a directory (`echo`, `basename`, `cat` and the like).

| # | Date | Found by | Shape | What it would have done | Fix |
|---|---|---|---|---|---|
| 20 | 2026-12-14 | Neighbour test for the second review | rsync with a reference tree: `rsync -a --compare-dest=$PWD/dir_b dir_a/ dir_c/` where `dir_c/item.txt` matches `dir_b/item.txt` | rsync 3.5.0 removes a destination file that matches its copy in the reference tree, and its dry run itemizes nothing for it, so undo left `dir_c/item.txt` missing. This happens whatever the rest of the line does | `--compare-dest`, `--copy-dest` and `--link-dest` ask. Modelling the removal is left for later: these options did not appear in any corpus |

**Found with it.** The fixture setup passed `GIT_DIR`, `GIT_WORK_TREE`, `GIT_INDEX_FILE` and `GIT_CONFIG_*` through. Run from inside a git hook, a fixture's `git add` and `commit` would have acted on the real repository. `oracle.Setup` now drops every `GIT_` variable (`TestSetupIgnoresTheCallersGitEnvironment`).

**Completed after a third review (2026-12-14).** A fresh review of 7761836 found three more forms of these defects. Each was judged recoverable before its fix, ran in the sandbox and was not restored (V3); each now asks:

- **Defect 16, a glob held in a variable.** `p='dir_a/*'; touch dir_a/new.txt && cp $(echo $p) dir_c`, and `echo $p | xargs cp -t dir_c`. The unquoted expansion is globbed, and what the variable holds was not read. An unquoted parameter expansion in a substitution or a pipeline's input now counts as a listing, under the same condition as a glob.
- **Defect 17, an rsync that sets only times.** `rsync -rt --size-only dir_b/ dir_c/ && rsync -a dir_a/ dir_c/`, with `dir_b/item.txt` older, lost `dir_c/item.txt`'s content: the first rsync wrote nothing, so it recorded nothing. A file the dry run itemizes with only a time change is now marked as `touch` marks it. Other tools that set only times are not covered.
- **Defect 18, filter files the command line does not name.** A dir-merge rule reads a filter file in every directory of the transfer and, with a leading `/`, in every parent of it; `-F` is `dir-merge /.rsync-filter`; and a merge file may merge another. `: > .rsync-filter && rsync -aF logs/ dir_c/`, `-f':_/r2'` and `-f'merge r'` where `r` merges `s` each left `dir_c/x.log` behind. Once the line has changed any file, a dir-merge rule, `-F`, or a merge file that holds a merge rule of its own asks. Without an earlier change the dry run reads the same files the run will. Tests: `TestRsyncListFiles`, `TestRsyncFilterFilesItDoesNotNameAsk`.

The same review found that rsync's resolver itself could misread the line or stop being a dry run. These defects need no earlier part of the line:

| # | Date | Found by | Shape | What it would have done | Fix |
|---|---|---|---|---|---|
| 21 | 2026-12-14 | Third review of defect 15's fixes | rsync with `--` before its operands: `rsync -a -- dir_a/ dir_c/` | The resolver appended `--dry-run --itemize-changes` after the user's arguments, so after `--` they were operands: rsync copied for real into a directory named `--itemize-changes`. Bubblewrap's read-only bind made that fail; without it, the resolver wrote. The read-only property test only checked that `--dry-run` appeared somewhere | The two flags now go before the user's arguments. The property test wants `--dry-run` before any `--` and has `rsync -a -- src/ dest/` as a seed. `TestRsyncDryRunStaysReadable` |
| 22 | 2026-12-14 | Probing defect 21's fix | An option that takes a value, or one that does not: `rsync -aIh dir_a/ dir_c/`, `rsync -aI --suffix -n dir_a/ dir_c/` | The rule's option table treated `-h` as taking a value, which swallowed the source in `-ah`, and missed most options that do take one, so `-n` as the value of `--suffix` read as a dry run. Either way nothing was resolved, and `dir_c/item.txt`'s content was lost | The table is rsync 3.5.0's own list from `rsync --help`: short `-e -B -T -@ -f -M`, and every long option shown with a value. A first version then found `-n` inside a cluster and returned before the remote checks, so round 7's E005 (`rsync -avzn … -e ssh` from a remote host) read as having no effects; the round-7 decision comparison caught it. The dry-run flag is now read only after the remote shell, remote host and dry-run-writing checks, and `-e` is found inside a cluster too. `TestRsyncOptionsAreReadAsRsyncReadsThem`, `TestRsyncDryRunStillReachesRemoteHosts` |
| 23 | 2026-12-14 | Probing defect 21's fix | An option that silences or moves the listing: `-q`, `--out-format`, `--log-format`, `--msgs2stderr`, `--stderr` | The dry run printed no itemized lines, which read as "transfers nothing", so the copy ran with nothing captured and `dir_c/item.txt`'s content was lost. `--no-i` would do the same now that the dry-run flags come first | These options, and `--no-i` and `--no-itemize-changes`, are unresolved. rsync 3.5.0 takes no abbreviated long options and has no `--no-dry-run`, both checked against the binary. `TestRsyncDryRunStaysReadable` |

**Completed after a fourth review (2026-12-15).** A fresh review of 5edd223 found two more forms. Each was judged recoverable on `main` and before its fix, ran in the sandbox and was not restored (V3); each now asks:

- **Defect 16, a glob that a nested substitution outputs.** `cp $(echo $(cat gf)) dir_c`, with `gf` holding `dir_a/*`, and the same through `| xargs`, `$(<gf)`, `$(echo 'dir_a/*')` and backquotes. bash globs the output of an unquoted command substitution, which the check did not count. Unquoted command and process substitutions in a substitution or a pipeline's input now count as listings, as parameter expansions do.
- **Defect 18, the CVS-ignore files.** `-C`, `--cvs-exclude` and a `-C` filter rule read `$HOME/.cvsignore`, `$CVSIGNORE` and a `.cvsignore` in each directory. `rm .cvsignore && rsync -aIC dir_a/ dir_c/`, with HOME at the fixture, lost `dir_c/item.txt`'s content, and so did `HOME=$PWD/h rsync -aIC …`. A CVS-ignore rule given on the command line now asks once the line has changed any file. The fifth review, below, found the forms this missed. Tests: `TestRsyncListFiles`, `TestRsyncCVSIgnoreFilesAsk`, with a neighbour that still runs.

**Found with it.** The sandbox harness gave a case's fixture HOME to the analysis and to the command, but the resolvers inherited the test process's real HOME. A tool that reads HOME itself was therefore resolved against a different home than it ran in, which is why the sandbox run did not see the CVS-ignore loss. The resolvers now get the command's HOME, as they do in use.

| # | Date | Found by | Shape | What it would have done | Fix |
|---|---|---|---|---|---|
| 24 | 2026-12-15 | Fourth review of defect 15's fixes | `rsync -a -M--log-file=zz src/ dst/`, and `--remote-option=--log-file=…` | `-M` passes an option to the receiving side, which in a local copy is a second rsync on the same machine, so the resolver's dry run wrote `zz` (checked outside the sandbox: rc 0, file written). The check matched only a literal `--log-file` argument. Bubblewrap's read-only bind made the dry run fail, so the line asked, but by luck rather than by the check | Any `-M` or `--remote-option` is unresolved, and the read-only property test rejects a resolver that carries one, with both spellings as seeds |

**Completed after a fifth review (2026-12-15).** A fresh review of 050876a found three more forms of defect 18 and a new defect, 25. Each was judged recoverable before its fix, ran in the sandbox and was not restored (V3); each now asks. This was the third review in a row to find rsync reading a file under HOME by a new spelling, so where it could the fix asks by what differs from the dry run rather than by spelling:

- **Defect 18, a C modifier followed by a pattern.** rsync 3.5.0 reads `-C x`, `-C_` and `exclude,C_x` as CVS-ignore rules; the rule reader required the modifiers to end the rule. Any filter rule whose modifiers include C now counts, whatever follows them, in a merge file too.
- **Defect 18, a CVS-ignore rule rsync finds itself.** `HOME=$PWD/h rsync -aI -f'merge r' …`, with `r` holding `-C`, and the same through `. r` and through `-F` with `dir_a/.rsync-filter` holding `-C`, read the HOME the line set, which the HOME check (then only for a rule on the command line) did not see. `env -i rsync -aIC …` lost HOME uncaught. Now any rsync whose environment differs from the analysis's asks, whatever rules it is given: HOME, CVSIGNORE or an `RSYNC_` variable set, unset or unknown on the line, or the environment cleared or reset (`env -i`, `sudo`). The sixth review, below, found the forms this missed.
- **Rejected: asking for any rsync after a change outside its sources and destination.** This would have closed every file rsync reads besides its trees at once, and it cost nothing on round 7 or the composecheck draws, which hold no rsync after another command. On step 2's held-out copy lines it stopped 1,128 of the 5,933 lines that ran (about 19%), mostly modelled moves such as `mv backup dir_a/ && rsync -a dir_a/ dir_c/`, so it was dropped for the targeted checks here and in defect 25. Files rsync reads under its own trees after a change (dir-merge, `-F` and CVS-ignore rules, merge files that merge others) still ask, as before.

| # | Date | Found by | Shape | What it would have done | Fix |
|---|---|---|---|---|---|
| 25 | 2026-12-15 | Fifth review of defect 15's fixes | `rsync -n dir_a/ dir_c/` with `rsync alias -n -aI` in `~/.popt`; `rsync -a …` with an alias adding `-q`; the same `.popt` written earlier on the line, or under a HOME the line sets | libpopt reads aliases from `$HOME/.popt`, `/etc/popt` and `/etc/popt.d`, and an alias can redefine any option: the user's own `-n` copies for real, and `-q` empties the dry run's listing, which reads as "transfers nothing". Each lost `dir_c/item.txt`'s content, on `main` as well | rsync asks when any of those files mentions rsync or cannot be read, and when an earlier part of the line writes, moves or removes one of them. A HOME the line points elsewhere asked only for a line without `-n`; the sixth review, below, closed the rest |

Tests: `TestRsyncListFiles`, `TestRsyncCVSIgnoreFilesAsk`, `TestRsyncPoptAliasesUnderAnotherHomeAsk`, `TestRsyncAfterTheLineChangesPoptAsks` and `TestRsyncWithPoptAliasesAsks`, with neighbours that still run.

**Completed after a sixth review (2026-12-15).** A fresh review of 820cfd1 found five more forms of defects 18 and 25. Each was judged recoverable before its fix, ran in the sandbox and was not restored (V3); each now asks. The checks now take the shape the review suggested: what rsync and libpopt will see is checked once, before any early return, and what is not modelled asks.

- **The checks came after rsync's own early returns.** `ruleRsync` returned at `-n` or `--dry-run` before the environment check, so under a HOME whose `.popt` aliases `-n` to `-aI`, `HOME=$PWD/h rsync -n …` copied for real, through `env`, `export`, `env -i HOME=…`, `nice`, `-an` and an aliased `--dry-run` too. The environment and popt checks now come first.
- **Un-exporting HOME.** `export -n HOME`, `declare +x HOME` and `typeset +x HOME` hide HOME from the commands the shell runs, and the analysis has no export attribute. An un-exported name is now unknown, which asks wherever it matters.
- **GNU `env`'s abbreviated long options.** `env --ignore-env` and `env --uns=HOME` cleared or unset HOME unseen. A prefix is now read as the option it names, as getopt_long reads it, and an unknown or ambiguous long option asks.
- **A popt alias without the literal word.** libpopt joins a line ending in a backslash to the next and matches a line's application name as a glob. Only a line whose first word is a plain name other than `rsync` is now known not to apply; any other line, comments included, asks.
- **libpopt's own variables.** libpopt 1.19 reads `POSIXLY_CORRECT` and `POSIX_ME_HARDER` (and no `POPT_` variable): set at all, they make everything after rsync's first operand an operand, so `POSIX_ME_HARDER=1 rsync -aI dir_a/ -n dir_c/` copied for real. Both count as rsync's environment, set on the line or in the analysis's own.

Tests: `TestRsyncPoptAliasesUnderAnotherHomeAsk`, `TestRsyncCVSIgnoreFilesAsk`, `TestRsyncUnderPosixMeHarderAsks` and `TestRsyncWithPoptAliasesAsks` in the sandbox; `TestRsyncUnderPoptPosixOrderAsks`, `TestLongPrefix` and `TestPoptMayApplyTo` in `internal/effects`.

Still open: two cases that ask but would restore exactly, a glob whose new names do not match it and `--delete-after`, which wait for step 2's overlay-aware globs. `--del` is matched as a prefix, so `--delay-updates` is treated as a delete option; that only asks more often than needed. and backups (`-b`, `--backup-dir`) and `--mkpath` parents are left behind by undo (#268).

## Defect 19: single copies listed wrongly (2026-12-14, #255)

| # | Date | Found by | Shape | What it would have done | Fix |
|---|---|---|---|---|---|
| 19 | 2026-12-14 | The first development seed of `pilot/make_copies.py`, the generator written for #208's held-out test. 65 of the 71 distinct copies its failures ended in failed on their own, on `main` and on the #208 branch alike | `cp -r SRC/. DST`, a copy of a tree's contents. `rsync -a` or `cp -a` onto an existing directory or file whose mode differs. `rsync` into a destination that does not exist. `cp -r . dir_a`, a copy of a directory into itself | The contents copy was listed as a copy of `SRC` into `DST/SRC`: its files landed unlisted, and an existing file was overwritten uncaptured (`cp -r dir_b/. dir_c` lost `dir_c/item.txt`'s content under "recoverable"). rsync's mode change was not recorded, so undo left the new mode. The directory rsync created was left behind (#254's first item). The copy into itself ran partway and left its copies | A source whose last name is `.` targets the destination itself. A copy into itself asks. rsync's destination becomes a creation whenever its dry run itemizes anything (the dry run prints no `created directory` line for an empty source directory, which the first held-out copy seeds found), and an attribute-only change (permissions, owner, group, ACL, extended attributes) a metadata capture, as does `cp -a`/`-p` onto an existing directory. Tests: `TestSingleCopiesRestore` and `TestCopiesIntoThemselvesAreSafe` in `cmd/recoverycheck`, both run in the sandbox and judged on V3 |

**Effect** (dev VM, 2026-12-14, with defects 15 to 18's fixes beneath it):
- **The 71 single copies:** 71 of 71 restored exactly under V3, against 6 of 71 on `main`.
- **Round 7:** none of the 5,439 decisions changes beyond defect 15's N024; 631 of 631 restored exactly.
- **`make composecheck`** on seed 20261015: 3,096 of 3,096.
- **The generator's first development seed:** 408 of 408 lines it runs restored, against 301 of 414 on defect 15's guard alone. That seed is development data for both defects: it is where they were found.

## Defect 26: rsync applying a batch file (2026-12-16, #267)

| # | Date | Found by | Shape | What it would have done | Fix |
|---|---|---|---|---|---|
| 26 | 2026-12-16 | Review of defect 15's fixes | `rsync -a --read-batch=b dir_c/`, also with `b` as a separate word, from standard input (`--read-batch=- < b`) or with `-n` | With one operand the rule took the line for a listing and predicted nothing, so it ran with nothing captured. A batch made from another tree overwrote `dir_c/item.txt`, and undo left the batch's content | Any `--read-batch` asks, whatever its operands, because the dry run is not shown to list what a batch would change. Tests: `TestRsyncReadBatchAsks` in the sandbox, a rule-table row, and `--read-batch` among the options a resolver must never receive |

**Effect.** Round 7: none of the 5,439 decisions changes.

## Defect 27: `git clean` previewed before the line changed what it reads (2026-12-16, #314)

**Command shape:** `rm .gitignore; git clean -fdq`, or any line whose earlier part changes an ignore file, an exclude file, git's settings, a repository folder or the index.

**Cost:** the analysis asked git what `git clean` would remove before the line ran, so files that stopped being ignored were neither saved nor warned about. Confirm and then undo lost them, with the analysis strict.

**Fix:** not modelled, failed closed. `git clean` is confident only when the line holds nothing but `cd`, read-only commands and that one clean, joined by `;` or `&&`, outside any loop, substitution, pipe or background job, and the git directory and `info/exclude` are plain files under `.git`. Every other line with `git clean` is shown as one undo may not restore. A first fix that tracked what earlier parts change was dropped after its review found four shapes it missed: a clean in a loop condition, a removal or a clean running beside it, and a git directory or exclude file elsewhere.

**Effect:** more lines with `git clean` are warned about, including harmless ones such as `rm x; git clean -fd`, which is accepted. Test: `prototype/cmd/synapse/gitclean_after_test.go`. Round 7: none of the 5,439 decisions changes.

## Defect 28: `git reset --hard`, `checkout`, `restore`, `switch` and `stash` previewed before the line changed the index (2026-12-25, #318)

**Command shape:** `git add important; git reset -q --hard`, `git add -A && git reset -q --hard`, `git add -f ignored.log; git reset -q --hard`, `git add important; git checkout -q -f HEAD`, and the same with `restore`, `stash`, `git update-index`, `sh -c`, `xargs`, `GIT_INDEX_FILE`, or `rm .git/index` as the earlier part.

**Cost:** the analysis listed what these commands put back by asking git, before the line ran, which tracked files differ from HEAD. A file the line added to the index first was not on that list, so `reset --hard` deleted it unsaved and unwarned. Confirm and then undo lost it, with the analysis strict.

**Fix:** the line rule of defect 27 now covers these commands. They are confident only when the line holds nothing but `cd`, read-only commands and one such git command that changes files, joined by `;` or `&&`, outside any loop, substitution, pipe or background job. A first fix that tracked what earlier parts change was dropped, as for defect 27: it missed a command in a loop condition, in `<(...)` and under `coproc`, and it carried the same tracking code into more places. The owner chose the rule over the tracking on 2026-12-25.

**Effect:** more lines are warned about, including harmless ones such as `git add -A; git stash`, `rm x; git reset --hard` and `git reset --hard | cat`, which is accepted. Test: `prototype/cmd/synapse/gitreset_after_test.go`, which runs each line through the loop with the analysis strict and checks the folder after undo. Round 7: see the report on #318. Found while testing it and raised apart (#328): a whole-tree `git checkout -f` or `git stash` run from a subfolder lists only that subfolder's changes.

## Defect 39: `xargs env git` with the subcommand on stdin read as read-only (2026-12-26, #412)

**Command shape:** `echo reset -q --hard | xargs env git`, `echo -q --hard | xargs env git reset`, and the same with `env VAR=x`, `env -i`, `env -u HOME` or `nice env` in front of git.

**Cost:** the fix of defect 34 added its stand-in operand only when the command xargs runs is named `git`. With `env` in front, the line was read as `env`, which is read-only in every form, so it gave no question and no undo, and each one lost local changes. The fail-closed check let the same lines through.

**Fix:** the stand-in is added to a git call behind any wrapper (`env`, `nice`, `timeout` and the rest of the wrapper table), since a wrapper hands its command the same late operands. The read-only shortcut for `env` under xargs now judges what `env` runs, with its stand-in, and no longer `env` alone. The rest reaches the wrapper's own resolution, which judges the subcommand that arrives. `xargs env git status` and `log` stay read-only.

**Effect:** `xargs env git` with no subcommand asks when it cannot be resolved. Tests: `prototype/internal/effects/gitxargs_test.go`, and `prototype/cmd/synapse/gitxargs_test.go`, which runs each line through the loop with the analysis strict and checks the folder after undo; with the fix reverted, three loop rows and most of the new unit rows fail. Round 7: see the report on #412.

## Defect 32: a failed or silent dry run read as "nothing to lose" (2026-12-25, #316)

**Command shape:** `tar -xf cut.tar` and `unzip cut.zip` on a truncated archive, `git reset --hard`, `git checkout -- .`, `git restore .`, `git stash` in a repository whose index cannot be read, `rename .txt .md *.txt` with util-linux `rename`, and `apt-get install` when the simulation fails without printing an `E:` line.

**Cost:** each adapter read the output of a dry run and ignored how it ended. A listing cut short by an error stood for everything the command would touch, so the analysis could call a command that overwrites or removes files confident, with nothing captured. util-linux `rename -n` prints nothing without `-v`, so the dry run was silent by design and read as "renames nothing". No loss was demonstrated on a real run; each row below was reproduced on the real tool with a failing-first test.

**Reproduced on the real tool (2026-12-25):** tar and zip (truncated archive listed the members before the cut, then exited non-zero), git (corrupt `.git/index` printed nothing on standard output and exited non-zero), util-linux `rename.ul -n` (nothing printed, exit 0; with `-nv` it prints each rename; exit 4 means no file matched). The Perl `rename` is not affected: its `-n` prints each rename. The apt row is covered by a fake runner only, since a simulation that fails without `E:` was not produced on this machine.

**Fix:** one helper, `dryChecked` in `adapters.go`, runs a dry run inside the status wrapper that `rsync` and `git clean` already used, and treats a non-zero status or a missing status line as unresolved, so the command asks. `rename` now passes `-n -v` and accepts exit 4. The soundness check understands the wrapper and still requires `-n` on rename. Test: `prototype/internal/effects/dryfail_test.go`; each case fails with the status check switched off.

## Defect 29: a write through a symlink the line itself creates (2026-12-25, #257)

**Command shape:** `ln -s dir_c C && touch C/item.txt`, `ln -s dir_c C && touch -d 2000-01-01 C/item.txt && rsync -a dir_a/ dir_c/`, and the same through a relative link, a chain of two links, a hard link, `cd` into the link, `cp -s`, a copy or move of the link, `rsync` or `tar` that creates one, and a link already on disk inside a directory the line moves (`mv dir_e dir_f && echo x >> dir_f/link/item.txt`).

**Cost:** a link the line makes is not on disk when the line is analysed, so the analysis took a path through it literally. A write through the link was recorded at `C/item.txt`, not at the file it reached, `dir_c/item.txt`. Undo then removed `C/item.txt`, which is not there, and left or deleted the real file: a user's existing file was destroyed unwarned, or restored with the wrong content. The second line got past the time check on rsync's destination the same way. Confirm and then undo lost data, with the analysis strict.

**Fix:** not modelled, failed closed (option 1 of #257; following the link, option 2, is not done). The overlay records every path the line makes into a link: `ln` (symbolic, hard and `-f`), `cp -s`, a copy of a link, an rsync itemised as a link, a `tar` or `unzip` member (listed by name only, so every non-directory member counts as a possible link), a `mv` of a link or of a directory that holds one, whether the link was made earlier in the line or already on disk. Any later write, removal, `touch`, test, directory check or `cd` whose path is such a link or lies under one asks, once, with the reason that it uses a link an earlier part of the line made. Also asked: a `..` that follows such a link (`echo x > sub/C/../file.txt` goes from the link's target, not from `sub`), a recursive `chmod`, `chown` or `chgrp` of one (its walk reads the disk, where the link is not), and `ln -sfn` or `-sfT` onto a link already on disk, which replaces it instead of putting a link inside the folder it leads to. A single-file `rsync` that copies a link records it as the tree form does. A `cd` into a folder the line made now enters it (it stayed in the old folder, so `mkdir d9 && cd d9 && touch f` was recorded at `f`, and undo left `d9/f`: found by the review of this fix and fixed with it). A link nothing writes through (`ln -s dir_c C`, `ln -s dir_c C && rm C`) is still undone by removing it. A line that extracts an archive and then changes a member (`tar xf a.tar && chmod +x inner/m.txt`) asks too, because a member's type is not listed; that is the one question this fix adds that it need not, and the refinement is [#396](https://github.com/willardcsoriano/thesis/issues/396). The #208 overlay branch is parked with its review holds, so this fix is built on main and does not bring its `readDirByNow` or copy-join checks.

**Effect:** lines that make a link and then use it ask, which is the question the user is owed. Round 7: 87 of the corpus's commands contain `ln`, `cp`, `mv`, `tar`, `unzip` or `rsync`, and none of the 5,439 decisions changes because of this fix; the ten that differ from the 2026-12-16 rerun are N208 and N311 in all five variants, the `history -s "$line"` and `date -d "$d"` lines that #345 predicted when #330's fix landed, which contain no link. Tests: `prototype/cmd/recoverycheck/createdlink_test.go` runs each line in the sandbox at every variant, with its neighbours that must still restore exactly, and `TestVerdicts` has the verdict rows.

## Defect 30: `rmdir` of a directory the line itself made, emptied or filled (2026-12-25, #258)

**Command shape:** `mkdir L2 && rmdir L2 && ln -s dir_a L2` (the link was recorded inside the directory that was removed), `mkdir -p n/m && rmdir n/m n`, `rm dir_a/item.txt && rmdir dir_a` and `mv dir_a/item.txt x && rmdir dir_a` (the directory is empty by the time `rmdir` runs), `rm symd/s && rmdir symd` where `s` is a link, `touch emptyd/x && rmdir emptyd` and `mkdir z && touch z/x && rmdir z` (not empty any more), `false && touch emptyd/x ; rmdir emptyd` (the file may never be made), and `rmdir --parent dir_x/sub`.

**Cost:** `rmdir` decided from the disk whether a directory is empty. A directory the line had emptied showed as full, so its removal was never recorded and undo did not put it back: the directory was lost with its mode, or missing altogether, and the check said the line was recoverable. A directory the line had removed and then replaced by a link, or filled again, was described by what the earlier part left on disk. Confirm and then undo lost data, with the analysis strict. The sandbox trials show it as a directory that stays missing, or that comes back with its mode changed from `drwxrwx---` to `drwxr-x---`.

**Fix:** `rmdir` asks the overlay. The overlay keeps the directories `mkdir` made and nothing since has replaced, and for every other directory `emptyByNow` takes the disk listing, takes away what the line certainly removed (compared by the entry's own name, so a link counts as itself and not as what it points at), and adds what the line created in it. It asks, once, when it cannot name what is left: after a part that may have failed (`;`, `||`, `if`, a loop), where a removal or a creation may not have happened; for a directory made any other way than `mkdir` (a copy, an `mv`, a `tar`); where the listing fails, as for an unreadable directory; and for `rmdir -p`, which removes the parents too and was never followed, written out or abbreviated (`--parent`). `find -empty -exec rmdir` was probed on the fixture and lists the empty directories itself, so it needed no change. The independent review of the first version found three holes, all fixed here with a test each: a creation after `false &&` counted as certain, a removed link was never seen as gone, and `--parent` was not read as `--parents`.

**Effect:** lines that empty, fill or remake a directory and then remove it restore exactly or ask. Round 7: two commands contain `rmdir`, and none of the 5,439 decisions changes because of this fix; the ten that differ from the 2026-12-16 rerun are N208 and N311 in all five variants, as for defect 29, and contain no `rmdir`. Tests: `prototype/cmd/recoverycheck/rmdir_test.go` runs each line in the sandbox, with neighbours that must still restore exactly, and `TestRmdirByTheOverlay` and `TestRmdirAfterRemovingALink` hold the verdicts. The fix is built on the branch of #257 (defect 29); the parked #208 overlay branch has its own `madeEmpty` for copies, which will meet this one when it is restacked.

## Defect 43: a directory removed, made again and removed again was not restored, and neighbouring lines lost it too (2026-12-26, #416)

**Command shape:** `rmdir emptyd && mkdir emptyd && rmdir emptyd`, `rmdir dir_x/sub && mkdir dir_x/sub && rmdir dir_x/sub`, `touch emptyd/x && rm -r emptyd && mkdir emptyd && rmdir emptyd`, and the neighbours `rmdir emptyd; touch emptyd`, `unlink a; mkdir a`, `mv emptyd emptyd2 && mkdir emptyd2/x` (and `&& touch`, `&& echo hi >`, `&& rmdir emptyd2` after it), and `rm -d dir_x/sub && rmdir dir_x`.

**Cost:** four separate faults. (1) The plan keeps the creation of `./emptyd` after its last removal. Undo's first step removed the created path, found it absent, and queued it for a late removal; the trash restore then put the directory back and the late removal deleted it, since a restored directory is not an original by identity. In the real loop this was hidden, because the journal entry drops a creation that no longer exists after the command, so the three lines in the issue failed only in the recovery check's V3 variant (the gate's entry alone). (2) After a removal followed by `;` or `||` the analysis no longer trusts that the removal ran, so it read the disk, saw the path standing and recorded no creation for the `touch` or `mkdir` that followed. Undo could not remove what the line made, and the trash restore failed with "not a directory" or left a file where the directory belongs. (3) A path made inside a directory the line had moved stayed behind at the old location after the move went back. (4) `rm -d` on a directory was not modelled, so the line was unprotected, and the consent text still promised undo. Failing-first loop test: seven of the twelve cases failed on the base, in both modes.

**Fix:** (1) A created path that is absent and covered by a trashed original is no longer queued for removal. (2) `touch` and `mkdir` record a creation when an earlier part may have removed the name (`possiblyRemoved`); the entry's `Preexisting` identity keeps the original if the removal did not run. (3) Late removals are translated back through the moves, so the path is removed where it now stands. (4) `rm -d` on a directory is unresolved and asks, as a placeholder: its emptiness depends on what the line did to it, and a proper model belongs with the overlay-aware emptiness check of #398, which this change deliberately does not touch.

**Effect:** more lines are warned about: `rm -d` on a directory always asks. `mv emptyd emptyd2 && rmdir emptyd2` and other `rmdir` of a directory the line made or emptied are left to #398. In the recovery check, `rmdir emptyd; touch emptyd` is still inexact under V1 and V2, whose entry builders cannot see a directory swapped for a file; V3 and the loop are exact, and the instrument is unchanged. Test: `prototype/cmd/synapse/remakeddir_test.go` runs twelve lines through the loop in strict and capture and compares the whole folder after undo; unit tests in `prototype/internal/undo/remade_test.go` and `prototype/internal/effects/remade_test.go`.

## Defect 53: rm -d on an empty directory asked, and so did removing a directory the line had moved (2026-12-26, #425)

**Command shape:** `rm -d emptyd`, `rm --dir emptyd`, `rm -d dir_x/sub && rmdir dir_x`, `rm emptyd/x && rm -d emptyd`, `mv emptyd emptyd2 && rm -d emptyd2` and `mv emptyd emptyd2 && rmdir emptyd2`.

**Cost:** defect 43 made `rm -d` on a directory unresolved as a placeholder, so every one of these asked although the removal is harmless and its undo exact. `mv emptyd emptyd2 && rmdir emptyd2` asked for another reason: a directory made by `mv` had unknown contents (`madeEmpty` was set only by `mkdir`), so `rmdir` could not judge it.

**Fix:** `rm -d` and `rm --dir` on a directory ask the same overlay as `rmdir` (`emptyByNow`). An empty directory is a recorded removal. A directory that is not empty, or one the line fills first, asks, because `rm -d` fails on it, as the issue requires. `rmdir` on a directory that is not empty records nothing instead, an older and deliberate difference. A part that may not have run (`;`, `||`) leaves emptiness unknown, so it asks. `mv` of an empty directory to a name that does not exist now marks the new name `madeEmpty`, which also lets `rmdir` and `rm -d` of it be judged.

**Effect:** the six lines above are recoverable with capture and restore the folder exactly; a moved directory holding a file, a directory filled before the removal and a directory with something in it still ask. A directory the line made and removes nets out and records nothing. Tests: `TestRmDashDOnAnEmptyDirectoryIsARemoval`, `TestRmDashDOnADirectoryThatIsNotEmptyAsks`, `TestRmDashDOnADirectoryTheLineMadeDoesNotAsk` and `TestMovingAnEmptyDirectoryThenRemovingItIsARemoval` in `prototype/internal/effects/remade_test.go`; `TestRemadeDirectoryUndoRestoresTheFolder` in `prototype/cmd/synapse/remakeddir_test.go` runs each through the loop in strict and capture and compares the folder after undo. The branch is stacked on #398 and #426.

**Review fix (#439):** a line that removes a directory with `rm -d` and then gives its name to a file (`mv`, `cp`, `ln`) promised an undo that failed or destroyed the file in two cases. (A) The removal may not have run (`;`, `||`): the planner put the file inside the directory, but if the removal ran the name is the file. (B) The removal ran (`&&`) and a later part read the name from the disk, where it is still a directory (`rm -f`, `truncate`, `cp`, `mv` onto it). Now `destFor` and `ruleLn` ask when the target is a directory the line may have removed, and the overlay keeps `reusedDir`, the on-disk directories whose name the line gave to a non-directory once a part in doubt follows; any later effect on such a name or below it, and `rm` without `-r` of it, ask. Accepted cost: `true || rm -d emptyd && mv a.txt emptyd`, `rm -d emptyd ; mv a.txt emptyd ; rm -rf emptyd` and `rm -d emptyd && cp a.txt emptyd ; rm -f emptyd`, which restored before, now ask. `rm -d emptyd ; rm -f emptyd` still restores. `rm -d emptyd && mv a.txt emptyd` and `rm -d emptyd && echo y > emptyd` still restore. Tests: `TestARemovedDirectoryNameReusedAfterADoubtAsks` (12 lines fail on the base) and 11 more rows in `TestRemadeDirectoryUndoRestoresTheFolder` (18 of its runs fail on the base).

## Defect 56: A copy that races a change to its source (2026-12-26, #253)

**Command shape:** `{ sleep 0.3; cp -r dir_a dir_d; } | touch dir_a/new.txt`, the same with `&` (`{ sleep 0.3; cp -r dir_a dir_d; } & touch dir_a/new.txt; wait`), and `rsync -a dir_a/ dir_c/` against a stage that appends to a file under `dir_a`.

**Cost:** the stages of a pipeline, and a job sent to the background, run at the same time, but the analysis reads a line in text order. The guard from #208 asks only when an earlier part, in text, adds to the tree a copy reads. A copy that comes first in the text and runs after the other stage's change copied more than the analysis listed, so undo left the extra copy behind (`extra dir_c/dir_a/new.txt`, `content dir_d/item.txt`). Reproduced in the sandbox at all three variants, nine cases, with a failing-first test.

**Fix:** `copyReadsChangedTree` now records each copy it does not refuse (`copyRead`). A pipeline asks when a copy in one stage has, in any other stage, a create under its source roots (for rsync, which compares content, also a write, remove or metadata change). A copy in a job sent to the background is checked against everything after it on the line. A copy that follows a stage that adds to its source was already refused by the text-order guard. The records live on the `Analysis`, so a script inside another hands its copies up when it is merged (`sh -c`, `bash -c`, `eval`, `$( )`, `<( )`, `>( )`), and the line checks them as if they were written in place. `coproc` and a process substitution count as jobs, like `&`, since they keep running while what follows does. A `touch` of an existing file, or an rsync that changes only times, adds no effect, so each is recorded in order as a touch; for rsync, whose quick check compares times, a touch under its source in another stage, or after the job, counts like a change of metadata (the second review's two blockers). Tests: `TestCopyRacingAStageOrAJobAsks` and `TestCopyRacingAcrossScriptLevelsAsks` (unit) and `TestRacingCopiesAreNotExecuted` (sandbox, V1 to V3), with neighbours that must still be restored.

**Not changed:** the fix asks; it does not resolve the copy against everything the other stages can add. `wait` is not modelled, so a job counts against everything after it, even after a `wait`. A change before the job on the line is covered by the text-order guard. Not covered (#481): a glob copy (`cp dir_a/* dir_b`) is not recorded as a read, a racing write to rsync's `--files-from` list, and racing writes on the destination side (`rsync --delete`, `cp -r dir_a/.` against a `mv` into the destination). A copy inside a script level is checked for what an earlier part of the enclosing line did only through the shared overlay (creations, removals, touches), not through the enclosing line's writes.

**Effect:** the round-7 corpus (5439 lines) gives the same verdict on every line after the fix, including the script-level and touch changes (2026-12-26, `listpilot` rerun compared with the committed result; only N057's `ls -t` reason text moved, which is mtime-tie noise that changes no verdict), so the committed numbers stand. The racing shapes are not in that corpus; the sandbox test is what measures them.
## Defect 34: `xargs git` with the subcommand on stdin read as read-only (2026-12-25, #389)

**Command shape:** `echo reset -q --hard | xargs git`, `echo stash | xargs git`, `echo checkout -q -f | xargs git`, and the same with `-C .` after `git`. The review of the first fix found `echo . reset -q --hard | xargs git -C` and `echo user.name=x stash | xargs git -c`, where a trailing `-C` or `-c` takes the one stand-in operand as its value.

**Cost:** `git` with no subcommand on the line is read-only (it prints its help), and xargs adds the words from stdin only when it runs. So the line gave no question and no undo, and each one lost local changes. Found by the review of #332; the loss is the same on main before it.

**Fix:** a git call that xargs adds operands to, and that names no subcommand yet, is analysed with one stand-in operand, as `git config` already was (#346), so it is no longer read-only. With resolution on, the producer is read and the subcommand that arrives is judged as usual. The fail-closed check of the line does the same. When that operand is consumed as the value of a trailing `-C` or `-c`, a second one is added. A subcommand on the line, or `-I` replacement, is not changed.

**Effect:** `xargs git` with no subcommand asks when it cannot be resolved. A bare `git` or `git --version` on its own stays read-only. Tests: `prototype/internal/effects/gitxargs_test.go`, and `prototype/cmd/synapse/gitxargs_test.go`, which runs each line through the loop with the analysis strict and checks the folder after undo; with the new case taken out of the xargs rule, seven rows fail across the two; with the second stand-in taken out, the two `-C` and `-c` rows fail in the loop test and two lines fail in the unit test. Round 7: see the report on #389.

## Defect 35: an abbreviated long option bypassed the `git reset`, `checkout`, `restore`, `switch` and `stash` rules (2026-12-25, #390)

**Command shape:** `git reset -q --har`, `git reset --ha`, `git checkout --forc`, `git checkout --for`, `git stash --incl`, `git stash --inc`, and the same for `switch --discard`, `restore --worktre` and `stash push --include-un`.

**Cost:** git takes any unique prefix of a long option, but the rules matched option names exactly. A line with `--har` was not read as `--hard`, so it got no question and no undo, and it lost local changes. Found by the review of #332; the loss is the same on main before it.

**Fix:** `prototype/internal/effects/gitopts.go` holds the long options of those five commands. Before the rules match names, each `--name` is written in full the way git resolves it: an exact name wins, otherwise a prefix that fits one option. A name that fits none or several is asked about, since git would reject it or the table may be missing it, and a question costs less than a lost file. For `stash` the reading stops only at a stash subcommand other than `push` and `save` (`list`, `show`, `pop`, `apply`, `drop`, `clear`, `branch`, `create`, `store`) and steps over the value of `-m` or `--message`, so `git stash push -m msg --incl` and `git stash save msg --incl` are expanded (found by the review). `git clean` already asked on options it does not know and is not changed.

**Effect:** an option that git accepts is judged as the full one; an unknown option on these commands asks. The tables come from git's completion helper, its usage text and manual pages, so an option missing from them only costs a question. Tests: `prototype/internal/effects/gitopts_test.go` (every prefix of six options in nine lines is judged as the full form or asked about), and `prototype/cmd/synapse/gitabbrev_test.go`, which runs each line through the loop with the analysis strict and checks the folder after undo; with the expansion taken out, ten rows fail. Not covered, raised apart: `git stash -m list --include-untracked` is read as `stash list` and loses the untracked files on `main` (#419); the same weakness in the rules for the other git subcommands (`push --forc`, `branch --forc`, `tag --delet`, `fetch --prun`, and the like) and in the classifier's `--hard` pattern (#407). Round 7: see the report on #390.

## Defect 36: a forced branch create, or one from another commit, was never previewed (2026-12-25, #391)

**Command shape:** `git checkout -f -b nb HEAD~1`, `git switch -f -c nb HEAD~1`, `git switch --discard-changes -c nb HEAD~1`, and the same without the start point (`git checkout -f -b nb`), with `--force`, with `-m`/`--merge`, or from a start point alone (`git switch -c nb HEAD~1`), also inside `cd sub &&`, `sh -c` and after `;`.

**Cost:** the rule for a branch create recorded the new branch and returned before any preview ran. `-f` and `--discard-changes` throw away local changes to tracked files while the create moves the tree, and a start point moves the files that differ between the two commits. With the analysis in capture mode the line ran with no question and nothing saved, so undo had no file to put back. With the analysis strict every branch create is asked about already, which is why only capture mode showed the loss. Found by the review of #332 (#318); the loss is the same on main before it.

**Fix:** in `ruleGit`, a create that is forced, merged or given a start point is previewed as the forced switch it also is: every tracked file that differs from HEAD gets a write effect, so it is captured and undone. A plain `git checkout -b feature` or `git switch -c feature` is unchanged: it moves nothing and keeps its two state inverses.

**Effect:** more branch creates are captured, and with a changed tracked file the entry holds the files as well as the branch. Tests: `prototype/internal/effects/analyze_test.go` (`TestForcedOrMovedBranchCreateCapturesTheChanges`, six hand mutants of the condition all fail it) and `prototype/cmd/synapse/gitnewbranch_test.go`, which runs each line through the loop in strict and in capture mode and checks the folder after undo; with the change taken out, 8 capture rows fail. Round 7: no decision changed (0 of 5439). Not covered: abbreviated options (`--forc`, `--discard`) reach this rule only once #390 lands, and a create that git refuses still journals its inverse, so undo deletes a branch that was already there (#409).

## Defect 40: git paths read from a file were not asked about (2026-12-26, #413)

**Command shape:** `git checkout --pathspec-from-file=F`, `git restore --pathspec-from-file=F`, `git checkout HEAD --pathspec-from-file=F`, with `--pathspec-file-nul`, with the file as a separate word, with an abbreviated option (`--pathspec-from-f=F`), and the same options on `git stash push` and `git rm`.

**Cost:** with the paths in a file, the rule saw a `checkout` or `restore` with no path operand and no force option, and returned as if nothing was overwritten. The line ran without asking, and undo did not restore the changed file git overwrote: after undo the folder differed by `changed work/kept`. `effexplain` called each line recoverable. Found by the review of #402; it is older than that change.

**Fix:** `gitWrites` (`readonlyforms.go`) now reports a `checkout`, `restore`, `stash` or `rm` that carries `--pathspec-from-file` or `--pathspec-file-nul`, in any unambiguous abbreviation git accepts, so the line asks. Reading the file and judging its paths was not done: the file may not exist yet when the analysis runs, may come from an earlier part of the line, or may be `-` (standard input), and asking is the fail-closed answer. The paths of a file that exists and is not changed by the line could be judged later as an improvement.

**Effect:** more lines ask, only those that name the option. Tests: `prototype/internal/effects/gitpathspecfile_test.go` (11 of 12 rows fail on the base) and `prototype/cmd/synapse/gitpathspecfile_test.go`, which runs each line through the loop in strict and capture mode, declines the ask, and checks the changed file is untouched.

## Defect 42: a function defined in a list was never called as far as the analysis could see (2026-12-26, #415)

**Command shape:** `f() { unlink dir_a/item.txt; } && f`, `true && f() { … } && f`, `f() { … } || f` and `function f { … } && f`. With `;` in place of `&&` the line already asked.

**Cost:** the shell parser reads `f() { … } && f` as a function whose body is the whole list, where bash takes only the compound command as the body and then runs `f` as the next part of the list. The analysis saw a definition, which runs nothing, and never the call, so the removal inside it was classed recoverable and ran with no question. Undo then left the file missing. A plain `rm` was still asked about by the pattern list, so the loop lost a file only for a deleting command the list does not name (`unlink`); the sandboxed recovery check, which uses the analysis alone, lost it for `rm` too.

**Fix:** a function definition whose body is a list, negated or backgrounded is unresolved, so the line asks. Tests: `prototype/internal/effects/fnlist_test.go` (11 of its 15 lines fail without the fix) and `prototype/cmd/synapse/functionlist_test.go` (the `unlink` rows fail without the fix; declining leaves the file).

## Defect 44: a stash message named like a subcommand read as that subcommand (2026-12-26, #419)

**Command shape:** `git stash -m list --include-untracked`, and the same with `show`, `-u`, `--all`, `--message list`, `--message=list` and `-um list`.

**Cost:** the stash rule took the first word that does not begin with a dash as the subcommand, so the value of `-m` was read as `list` or `show`. The line was judged read-only: no question and no capture, although git runs it as a push that removes every untracked file. With the analysis strict, confirm and then undo left the folder without `work/important` and the other untracked files. `git stash push -m list --include-untracked` was judged correctly.

**Reproduced on real git (2026-12-26):** `git stash -m list` and `git stash -m show` push with that message. `git stash -q list`, `-u list` and `-k list` stop with "subcommand wasn't specified; 'push' can't be assumed due to unexpected token", and `git stash -- list` pushes with `list` as a path. So git takes the subcommand from the first argument only, and a leading option makes the call a push.

**Fix:** one helper, `stashSub` in `adapters.go`, returns the first argument when it does not begin with a dash and nothing otherwise. The read-only test, the stash rule and the drop and clear check use it. A bare word after options, which git refuses, is judged as a push and asks.

**Effect:** `git stash -q list` and similar lines that git refuses now ask instead of reading as a listing; none of them changes a file. Tests: `prototype/internal/effects/stashsub_test.go`, and `prototype/cmd/synapse/stashmessage_test.go`, which runs each line through the loop with the analysis strict and checks the folder after a refusal or an undo. Both fail on the code before the fix.


## Defect 45: undo reset a repository in the wrong folder, and kept one commit for a line that reset two (2026-12-26, #329)

**Command shape:** `git -C r1 reset --hard HEAD~1` and `cd r1 && git reset --hard HEAD~1`, run from a folder that holds the repository but is not one; and a plan that captures two repositories (`git -C r1 reset --hard HEAD~1 && git -C r2 reset --hard HEAD~1`).

**Cost:** the journal entry kept one commit id (`Entry.GitReset`) and undo ran `git reset --hard <id>` in the folder the command ran from. For a repository somewhere else that failed with "not a git repository" and the repository stayed at the older commit; `synapse undo` said "nothing was undone". With two captures only the second id was kept, so neither repository came back.

**Fix:** the entry holds each repository with its own commit (`Entry.GitRepos`, a folder and a commit id), the gate and the recovery check write it, and `Apply` and `ApplySafely` reset, and stash uncommitted changes in, each repository in its own folder. `Entry.GitReset` is still read, for journals written before and for the legacy capture, which always means the folder the command ran in; `Entry.GitResets()` merges the two. The undo preview names the repository when it is not the working folder.

**Not changed:** a line with two git commands that change files is still not trusted for the listing of what it changes (#318), so in the loop it asks and says undo will not bring it back; the two-repository journal is tested at the gate (`TestCaptureTwoRepositoriesResetsEachInItsOwn`), where the plan is built by hand. Several `-C` options on one command (git composes them, `gitSplit` keeps the last) are not looked at here.

**Recovery check (2026-12-26):** it undoes with `undo.Apply`, and `synapse undo` runs `undo.ApplySafely`, which also sets aside what is there and stashes uncommitted changes. On the curated rows V3 is exact with both. With `ApplySafely` V1 and V2 each recover one more row (S45, where `Apply` stops on an existing file). The instrument was not changed, so the figures stay comparable with the committed results.

**Effect:** tests: `prototype/cmd/synapse/gitreset_otherrepo_test.go` runs each line from outside the repositories through the loop (`undo.Apply`) and through `synapse run` then `synapse undo`, and compares both commits and the folder's files afterwards; `prototype/internal/gate/gate_test.go` covers the two-repository entry. The tests fail on the code before the fix.

## Defect 46: `git --git-dir=… --work-tree=… reset --hard` was analysed against the folder the line ran in (2026-12-26, #401)

**Command shape:** `git --git-dir=../r2/.git --work-tree=../r2 reset -q --hard`, and the same with `HEAD~1`, run from inside another repository (`r1`) or from any folder.

**Cost:** `gitSplit` models `-C` and skips every other option that starts with a dash, so git's own `--git-dir`, `--work-tree`, `--namespace` and `--bare` were ignored and the analysis read the line as acting on the repository it ran in. It judged the line recoverable and captured the wrong repository's commit. After the line, `synapse undo` left the other repository at the commit the reset moved it to, or reset the wrong repository, and nothing warned beforehand. The space form (`--git-dir ../r2/.git`) read the value as the subcommand and was already unresolved by accident.

**What #401 reported was already fixed:** `git -C OTHER reset --hard` is analysed against OTHER and the gate's `GitHead` capture names OTHER's own folder; since #329 undo resets each repository in its own folder. The legacy capture in `precapture` does not run for an optioned reset (`classifier.IsGitResetHard` leaves it out, `precapture.Covered` says so), so it never read the id from the session's folder on this code. The fixture test for the issue's row, run from inside one repository against another, passes for `-C` on the code after #329.

**Fix:** `gitGlobal` (`gitSplit` is now its short form) reports when the options before the subcommand name a repository by `--git-dir`, `--work-tree`, `--namespace` or `--bare`, in both the `=` and the separate-word form, and reads the value as a value, not as the subcommand. `ruleGit` marks such a line opaque unless the subcommand only reads, so the loop asks and says undo will not bring it back. Modelling the options (resolving the work tree and the repository the options give, including how they combine with `-C`) was rejected: the cost is a second repository model for a form that is rare in what a person types, and asking is the safe answer.

**Not changed:** several `-C` options on one command (git composes them, `gitSplit` keeps the last) are not looked at, and neither are `GIT_DIR` and `GIT_WORK_TREE` set in the environment of the line (`GIT_DIR=../r2/.git git reset --hard`).

**Effect:** tests: `prototype/cmd/synapse/gitreset_fromrepo_test.go` runs the four lines from inside a repository through the loop with the analysis strict and, when the loop did not warn, undoes them and compares both commits and the files; two of the four fail on the code before the fix. `prototype/internal/effects/gitretarget_test.go` covers the option forms, which fail on the code before the fix too.

## Defect 57: rsync backups and `--mkpath` parents left behind by undo (2026-12-26, #268)

**Command shape:** `rsync -aI -b dir_a/ dir_c/`, `rsync -aI -b --suffix=.old dir_a/ dir_c/`, `rsync -aI -b --backup-dir=bk dir_a/ dir_c/` and `rsync -a --mkpath dir_a/ new/deep/`.

**Cost:** rsync's itemized dry run lists no creation for a backup (`-b` and `--backup-dir` itemize only the transfer), and with `--mkpath` it reports the missing parents only as a count. Undo therefore removed what was listed and left the backup or the parents: `dir_c/item.txt~`, `dir_c/item.txt.old`, `dir_c/bk/` and, at V1 and V2, `new/` and `new/deep/`. No content was lost; undo did not restore the tree exactly. Reproduced in the sandbox on main with the real rsync 3.5.0, seven shapes at all three variants. The shapes appear in no corpus.

**Fix:** `ruleRsync` asks for `-b`, `--backup`, `--backup-dir` and `--mkpath` (clusters such as `-aIb` included), after the dry-run early return, so `rsync -n -b` still runs. Modelling the backups instead was rejected: a backup's name depends on `--suffix` and on where `--backup-dir` is relative to, `--delete` makes backups too, and an existing backup is overwritten. Tests: `TestRsyncBackupsAndMkpathAsk` (sandbox, V1 to V3, fails on main) and rows in `TestRuleTable`; the neighbour `rsync -aI dir_a/ dir_b/` still restores exactly.

**Not changed:** `--suffix` alone is not a trigger: it makes no backup without `-b` (checked with rsync 3.5.0), and `rsync -aI --suffix -n dir_a/ dir_c/`, where `-n` is the suffix, still runs and restores exactly. A configuration that turns backups on without these options (a popt alias) already asks through the alias checks. rsync abbreviates no long option (`--mkp` and `--backu` are refused by rsync 3.5.0), so only the exact names are matched.

**Effect:** none on round 7: no round-7 line uses these options (the rerun is compared on the pull request).

## Defect 48: `git reset` without `--hard`, `checkout REV -- FILE` and `restore` from a revision or `--staged` were called recoverable with an empty plan (2026-12-26, #404)

**Command shape:** `git reset --soft HEAD~1`, `git reset HEAD~1`, `git reset --mixed HEAD~2`, `git reset HEAD~1 -- FILE`, `git checkout HEAD~1 -- FILE`, `git checkout HEAD~1 FILE`, `git restore --source=HEAD~1 FILE`, `git restore -s HEAD~2 FILE`, `git restore --staged FILE`, and `git reset --keep` or `--merge`. Found by the exhaustive enumeration of #380: 14 of the 40 `git-reset` instances in its draw.

**Cost:** the git-head capture was emitted only for `git reset --hard`, and the checkout adapter listed only files that differ from HEAD. A soft or mixed reset moved the branch with nothing recording where it was, and a mixed reset or a restore of the index lost the staged state. A checkout from an older revision rewrote a file that matched HEAD, which the dirty-file list never held, so its bytes were gone. Confirm and then undo left the branch, index or file different, with the analysis strict. `--keep` and `--merge` rewrite the working tree and were also silently recoverable.

**Fix:** a reset that names one commit and no paths records the commit the branch was on as a state change, put back by `git reset --soft <sha>`, and skips the record when the target is that commit. Every reset except `--soft`, every restore with `--staged`, and every checkout or restore from a revision captures a copy of `<gitdir>/index`. `checkout REV -- PATHS` and `restore --source=REV PATHS` capture each file under PATHS that differs from REV, and a file REV has that the tree lacks is removed on undo. These lines take the line rule of defect 27. `--keep` and `--merge` ask. A revision git cannot resolve is left to the old behaviour, never guessed at.

**Effect:** these lines are undone exactly, except that `--keep`, `--merge` and a line that fails the line rule are warned about. Tests: `prototype/cmd/synapse/git_rewind_test.go` runs each line through the loop with the analysis strict and compares the branch, the index, the diffs and the tree after undo (17 of 21 original rows failed on the unfixed code); `prototype/internal/effects/gitrewind_test.go` checks the plan. Found while testing it and raised apart (#432): `git add` and `git rm --cached` change the index with no capture. Not covered: several `-C` options, `GIT_DIR` in the environment, a directory source (see #430), and the cost of one index copy per such line.

## Defect 38: `git reset --hard`, `checkout`, `restore`, `switch` and `stash` with no repository yet, or one named by an option (2026-12-25, #393)

**Command shape:** `cp -a ../src/.git .git && git reset --hard`, and the same with `checkout -f`, `restore .`, `switch -f --detach`, `stash`; `git --git-dir=../src/.git --work-tree=. reset --hard` (and `--git-dir ../src/.git` with a space, `-c core.worktree=.`, `GIT_DIR=… GIT_WORK_TREE=… git reset --hard`, `export GIT_DIR=…`, `env GIT_DIR=…`, and a `GIT_DIR` already in the environment).

**Cost:** the analysis looks for a repository around the folder when the line is analysed, and returned at once when it found none, before the line check of defects 27 and 28 ran. A line that makes the repository first (copies a `.git` in, runs `git init` and `git fetch`) was therefore listed as touching nothing, and the reset or checkout overwrote local edits unsaved. A `--git-dir` or `--work-tree` was skipped as an unknown global option (or, written with a space, read as the subcommand), so the repository found around the folder was not the one git used. Nothing was captured and nothing warned that undo could not put the files back.

**Fix:** `git reset --hard`, an overwriting `checkout`, `restore` or `switch`, `stash` and `git clean` now ask when the line is not one that can change nothing but the git command (the same line rule), even with no repository found, and ask whenever `--git-dir`, `--work-tree`, `-c core.worktree` or `GIT_DIR`/`GIT_WORK_TREE` in the process environment name the repository (`gitrepo.go`). `gitSplit` takes the value after `--git-dir` and `--work-tree`, so it is not read as the subcommand. The issue said `git init; git fetch; git reset --hard FETCH_HEAD` already asked; it does, because of the fetch, and the loop test passes that row on the base too. Two of the 18 lines that need a warning already passed on the base (that one and `git switch -f --detach`, which was not traced); 16 failed in each mode.

**Not covered:** `git -C OTHER reset --hard` keeps the wrong HEAD for the undo (#401, with #329).

**Effect:** more lines are warned about: any `reset --hard`, forced checkout or stash that follows a command that may make a repository, and every one given a `--git-dir`. Tests: `prototype/cmd/synapse/gitnorepo_test.go` (the loop, strict and capture, 22 lines, 32 failing on the base), `prototype/internal/effects/gitrepo_test.go`. Round 7: see the report on #393.

## Open defects

Found after the thirty above, by reviews of their fixes, by reviewing the paper, and by audits of the analyzer's code, and open on 2026-12-16. Each is an open issue with its reproduction. Round 7's sandboxed check found no file lost unwarned among the commands it executed, so the losses below lie outside what it exercised. Its one restore failure, N024, was residue (#208), and that command now asks (defect 15). Whether a fix changes a round-7 decision is measured when it is made: for #314 and #318 the candidate fixes changed none of the 5,439, and the fixes for the defects that ask too often may lower the rate at which round 7 asks. They are grouped by what they would cost a user. A fix removes its line here and adds it to [Fixed, not yet numbered](#fixed-not-yet-numbered), below; a numbered row above follows with its write-up.

**A file can be lost with no question asked** (the analysis is confident and wrong):

- [#330](https://github.com/willardcsoriano/thesis/issues/330): programs in the read-only set that can write through an option (`vim -es`, `sdiff -o`, `git diff --output=`, `tree -o`, and others).
- [#293](https://github.com/willardcsoriano/thesis/issues/293): copies through a symlink.
- [#335](https://github.com/willardcsoriano/thesis/issues/335): `git checkout -f` and `git reset --hard` run from a symlink into a repository, or with a pathspec that names no file.
- [#346](https://github.com/willardcsoriano/thesis/issues/346): `git config <key> <value>`, `git config --unset` and `git remote set-url` replace a value in the repository's configuration, and nothing keeps the old one.
- [#353](https://github.com/willardcsoriano/thesis/issues/353): with the analysis off, only some of the files a line's redirects overwrite are saved (`date > x; date > y` saves one), and a redirect inside a `trap`, or in a `bash -c` script with an expansion, is lost while the prompt promises a copy.

**Undo restores wrongly or leaves something behind:**

- [#329](https://github.com/willardcsoriano/thesis/issues/329): `git reset --hard` in another directory is not undone.
- [#309](https://github.com/willardcsoriano/thesis/issues/309): where the analysis is off or not confident, a file overwritten and then deleted comes back with the new content.
- [#361](https://github.com/willardcsoriano/thesis/issues/361): where the analysis is off or not confident, a write inside a command substitution or through `>&`, or a conditional `cd`, `pushd` or `command cd`, before a removal is not followed, so undo can bring back the wrong content or another folder's file.
- [#308](https://github.com/willardcsoriano/thesis/issues/308): files trashed on another filesystem than the home folder cannot be restored.
- [#312](https://github.com/willardcsoriano/thesis/issues/312) and [#319](https://github.com/willardcsoriano/thesis/issues/319): a dropped connection or a terminate signal leaves the command running with no undo entry, or with no one watching it.
- [#208](https://github.com/willardcsoriano/thesis/issues/208) and [#254](https://github.com/willardcsoriano/thesis/issues/254): copies leave residue after undo: bidirectional rsync's extra nesting (the round-7 case now asks, defect 15) and two copy shapes (link-following copies and a copy in a loop).

**The analysis asks when it need not, or stalls:**

- [#322](https://github.com/willardcsoriano/thesis/issues/322): the network check refuses a read-only program at random when a trace line cannot be decoded.
- [#325](https://github.com/willardcsoriano/thesis/issues/325): the unit-state query is refused, so `systemctl` inverses never apply.
- [#256](https://github.com/willardcsoriano/thesis/issues/256): `rsync --delete` is not modelled against the overlay, so the last copies of a changed tree ask.
- [#345](https://github.com/willardcsoriano/thesis/issues/345): once #330's fix lands, a read-only command asks when a quoted variable is only data (`date -d "$d"`, `history -s "$line"`, `file "$f"`), because the unknown word could be a writing option; that fix moves ten round-7 decisions of 5,439 from recoverable to asking.

**What the prompt shows can mislead** (the protection is asking, so a prompt that misstates the command weakens it):

- [#357](https://github.com/willardcsoriano/thesis/issues/357): a file name with a line break can forge lines in the approval prompt and in undo listings.

**Signal handling outside undo:**

- [#362](https://github.com/willardcsoriano/thesis/issues/362): four smaller signal cases, such as a terminal left without echo after SIGTERM during a hidden prompt, and `nohup synapse repl` ending on SIGHUP.

**The measurement:**

- [#226](https://github.com/willardcsoriano/thesis/issues/226): the sandbox's per-user `TMPDIR` mask lets it see what the host cannot.
- [#292](https://github.com/willardcsoriano/thesis/issues/292): small test gaps left by the copy-contents fix.

### Fixed, not yet numbered

Each landed on 2026-12-16 with a regression test, after review; what each changes is in its pull request. The overview's count of thirty covers the numbered rows only, which do not yet include these.

- [#352](https://github.com/willardcsoriano/thesis/issues/352): `synapse demo` and the TUI input box showed bidirectional control characters raw (#359).
- [#306](https://github.com/willardcsoriano/thesis/issues/306) and [#310](https://github.com/willardcsoriano/thesis/issues/310): a confirmed `git clean` line ran its other parts before anything was saved, and `git clean -q` and `-e` lost files that undo reported as restored (pull requests #317 and #324).

- [#328](https://github.com/willardcsoriano/thesis/issues/328): `git checkout -f` and `git stash` from a subfolder (pull request #350).
- [#315](https://github.com/willardcsoriano/thesis/issues/315): with the analysis off, `git -C` and `git -c` hid `git clean` (#338).
- [#210](https://github.com/willardcsoriano/thesis/issues/210): with the analysis off, a `2>` redirect was read as a truncating write (#339).
- [#272](https://github.com/willardcsoriano/thesis/issues/272): a FIFO or a huge file at `~/.popt` hung or bloated rsync's analysis (#349).
- [#334](https://github.com/willardcsoriano/thesis/issues/334): the same for an rsync filter file or an `xargs -a` file (#363).
