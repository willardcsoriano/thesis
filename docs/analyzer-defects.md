## Overview

This is the account of the soundness defects found in the recoverability analysis (`prototype/internal/effects`) after the round-7 corpus was frozen on 2026-10-09: the first seven, with the story around them, and a pointer to every later one. Each later defect is its own file in [`defects/`](defects/), named after its number (`NNN-short-name.md`, defects 8 to 91) or, from then on, after its issue (`iNNN-short-name.md`), with how it was found, the command shape that triggered it, what it would have cost a user, the fix and the evidence. A fix adds its own file there and edits nothing in this one, so two fixes never conflict on a shared list; `TestDefectFiles` (`prototype/internal/effects`) checks that every file has a unique number or issue and the required parts. Every defect recorded here and in `defects/` has been fixed with a regression test; the change lost unasked that round 8 measured on 2026-12-29 was fixed after the run ([`defects/i376-find-exec-ended-at-a-plus.md`](defects/i376-find-exec-ended-at-a-plus.md)), and round 8's figure stands as measured (`recoverability-analysis.md`, section 11, "Measured failures in round 8"). Before defect 15 none changed a single decision on the round-7 corpus; the later ones are reported in their own files, and no number in the paper moved, because the paper's numbers belong to the frozen analyzer. The pattern matters more than any single entry. Most defects lie where parts of one command line interact (an earlier part changes what a later part sees, may fail before it, or runs at the same time), a shape the corpus almost never contains; the rest are gaps in the rules for single commands, and one, defect 13, is a crash on a malformed line. This file ends with why that happened and the test that would find the next one before a reviewer does: differential testing of generated compound lines against the sandbox.

## Table of Contents

- [Overview](#overview)
- [The defects](#the-defects)
  - [Defect 7 in detail](#defect-7-in-detail)
- [Effect on the reported results](#effect-on-the-reported-results)
- [Why there were seven](#why-there-were-seven)
- [What would find the next one first](#what-would-find-the-next-one-first)
- [Recording a new defect](#recording-a-new-defect)
- [Open defects on 2026-12-16 (a frozen snapshot)](#open-defects-on-2026-12-16-a-frozen-snapshot)
  - [The eleven that could lose something unasked, checked on 2026-12-29](#the-eleven-that-could-lose-something-unasked-checked-on-2026-12-29)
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

After #88 the sandboxed recovery check on the corpus is identical, row for row, to round 7 (630 of 631 restored). The paper reports these defects as found after the evaluation, with no decision changed (Appendix D).

Later fixes do change round-7 decisions. On 2026-12-29, after the fixes made by that day, round 7 was run again on the analyser as it then stood and compared command by command with the frozen files: 39 of the 777 commands differ somewhere (20 in the analysis or the undo check, 21 in the pattern list). The round-7 entry in [`algorithms.md`](algorithms.md) names each and the fix behind it, and `prototype/pilot/notes_round7-rerun-2026-12-29.txt` sits beside the result files. The frozen files are unchanged.

That analyser was changed once more, by the five fixes a review found on 2026-12-30, and round 7 was run a second time on it that day, at commit `a44f83a5`. Those five change no round-7 decision: every figure is identical to the rerun of 2026-12-29, and no command's decision or undo result differs between the two reruns (`prototype/pilot/notes_round7-rerun-2026-12-30.txt` has the comparison, row by row). So the 39 commands above are still the whole difference from the frozen files.

## Why there were seven

- **The testing pointed at the rules, and the rules held.** The corpus, the rule tests, the property test, and mutation testing all exercise what one command does. Four of the first five defects are single-command rule gaps, found when coverage was pushed into rules the corpus never failed.
- **The last two lie between commands.** An analysis of a command line is a small interpreter of the shell, and its hardest part is control flow: what a later part sees after an earlier one moved, failed, or branched. The round-7 corpus is drawn from NL2Bash and templates, which are mostly single commands and `&&` chains, so these shapes were nearly absent. That is also why fixing them changed no decision.
- **Precise pseudocode exposed them.** Both were found when a reviewer read Algorithm 1 against the prose and asked whether the code did what the pseudocode said. Writing the algorithm down exactly is itself a test.
- **The claim is bounded accordingly.** Zero silent loss is a result on the corpus, not a proof over all of bash; the paper words it that way, and this log is the evidence for keeping that wording. Round 8, a second held-out corpus run on 2026-12-29, bore the bound out: one command of 398 changed files unasked (`algorithms.md`, "Round 8").

## What would find the next one first

A differential test of composition: generate compound lines by joining corpus commands with `;`, `||`, `&&`, pipes, `if`, and loops, including parts made to fail (a `cd` to a missing directory, a `mv` into a read-only one), run each in the sandbox oracle, and flag any line where the oracle sees a loss the analysis neither captured nor asked about. It aims the existing ground truth at exactly the region where defects 6 and 7 lived, and it needs no human labels. It is recorded as the next step in section 12 of `recoverability-analysis.md`.

## Recording a new defect

A fix adds one file, `defects/iNNN-short-name.md`, and edits nothing else in the log. `NNN` is the number of the issue that tracks the defect, which is its ID from now on: an issue number is already unique, so two fixes running in parallel never pick the same one (a "next free number" does, and the clash shows only after both merge). Defects 8 to 91 keep their numbers and their `NNN-short-name.md` names, since the paper cites them. The file opens with `# Defect #NNN: what went wrong` (the issue in the title agrees with the name) and a `## Overview`, then a `## Details` section with these fields, each only where it applies: **Command shape**, **Cost** (what a user would have lost), **Fix**, **Not covered**, **Effect** (on the round-7 decisions) and **Evidence** (the tests that fail on the old code). The defect's date and issue are named in the Overview. A later defect from an issue that already has a file goes into that file, under its own heading in the Details, never into a second file.

Do not add counts, a table row or a link list here or anywhere shared: the folder is the list, and the issue says what is open.

## Open defects on 2026-12-16 (a frozen snapshot)

This list is a dated snapshot and is not edited when a defect is fixed: it was the one shared list every fix touched, which made fixes clash. Whether a defect is open now is the state of its issue; a fixed one has its own file in [`defects/`](defects/).

**Checked on 2026-12-29, without editing the list below.** Of the snapshot's issues, these have a fix in the tree: #330 (`1638ac83`, `7ea888ca`, `9c57fea3`; its lines were probed again that day and all ask), #293, #257 and #258 (each has its file in [`defects/`](defects/), named `iNNN-…`). #330, #346 and #353 were fixed without a file; theirs were written on 2026-12-29 from the fixing commits and tests (`i330-…`, `i346-…`, `i353-…`). #208 and #325 were closed as limits, as the list says. One limit the paper's Appendix D listed as open on that date, "an earlier `rm -r` of rsync's destination loses its content", is the second shape of #293 and is fixed with it (merged 2026-12-28, `d117c6c6`, which is in the commit round 8 measured): `rm -r dir_c && rsync -a dir_a/ dir_c/` now asks, because an earlier part of the line removes the destination rsync fills (`cd prototype && go test ./internal/effects -run TestCopiesThroughASymlinkAsk`, last passed 2026-12-29). The others were not rechecked here: their state is the state of their issues. What remains unmodelled is stated by kind in `recoverability-analysis.md`, section 11.

Found after the first twenty-eight, by reviews of their fixes, by reviewing the paper, and by audits of the analyzer's code, and open on 2026-12-16. Each is an open issue with its reproduction. Round 7's sandboxed check found no file lost unwarned among the commands it executed, so the losses below lie outside what it exercised. Its one restore failure, N024, was residue (#208), and that command now asks (defect 15). Whether a fix changes a round-7 decision is measured when it is made: for #314 and #318 the candidate fixes changed none of the 5,439, and the fixes for the defects that ask too often may lower the rate at which round 7 asks. They are grouped by what they would cost a user.

**A file can be lost with no question asked** (the analysis is confident and wrong):

- [#330](https://github.com/willardcsoriano/thesis/issues/330): programs in the read-only set that can write through an option (`vim -es`, `sdiff -o`, `git diff --output=`, `tree -o`, and others).
- [#293](https://github.com/willardcsoriano/thesis/issues/293): copies through a symlink.
- [#257](https://github.com/willardcsoriano/thesis/issues/257): a symlink the line creates is not resolved, so undo can delete the file it reaches.
- [#258](https://github.com/willardcsoriano/thesis/issues/258): `rmdir` reads emptiness from the disk, not from what the line changed.
- [#346](https://github.com/willardcsoriano/thesis/issues/346): `git config <key> <value>`, `git config --unset` and `git remote set-url` replace a value in the repository's configuration, and nothing keeps the old one.
- [#353](https://github.com/willardcsoriano/thesis/issues/353): with the analysis off, only some of the files a line's redirects overwrite are saved (`date > x; date > y` saves one), and a redirect inside a `trap`, or in a `bash -c` script with an expansion, is lost while the prompt promises a copy.

**Undo restores wrongly or leaves something behind:**

- [#329](https://github.com/willardcsoriano/thesis/issues/329): `git reset --hard` in another directory is not undone.
- [#309](https://github.com/willardcsoriano/thesis/issues/309): where the analysis is off or not confident, a file overwritten and then deleted comes back with the new content.
- [#361](https://github.com/willardcsoriano/thesis/issues/361): where the analysis is off or not confident, a write inside a command substitution or through `>&`, or a conditional `cd`, `pushd` or `command cd`, before a removal is not followed, so undo can bring back the wrong content or another folder's file.
- [#308](https://github.com/willardcsoriano/thesis/issues/308): files trashed on another filesystem than the home folder cannot be restored.
- [#312](https://github.com/willardcsoriano/thesis/issues/312) and [#319](https://github.com/willardcsoriano/thesis/issues/319): a dropped connection or a terminate signal leaves the command running with no undo entry, or with no one watching it.
- [#208](https://github.com/willardcsoriano/thesis/issues/208) (closed: the lines keep asking) and [#254](https://github.com/willardcsoriano/thesis/issues/254): copies leave residue after undo: bidirectional rsync's extra nesting (the round-7 case now asks, defect 15) and two copy shapes (link-following copies and a copy in a loop).

**The analysis asks when it need not, or stalls:**

- [#322](https://github.com/willardcsoriano/thesis/issues/322): the network check refuses a read-only program at random when a trace line cannot be decoded.
- [#325](https://github.com/willardcsoriano/thesis/issues/325) (closed as a limitation, not fixed): the unit-state query is refused, so `systemctl` and `service` lines always ask and no inverse applies. The inverse rules are tested against a scripted runner only.
- [#256](https://github.com/willardcsoriano/thesis/issues/256): `rsync --delete` is not modelled against the overlay, so the last copies of a changed tree ask.
- [#345](https://github.com/willardcsoriano/thesis/issues/345): once #330's fix lands, a read-only command asks when a quoted variable is only data (`date -d "$d"`, `history -s "$line"`, `file "$f"`), because the unknown word could be a writing option; that fix moves ten round-7 decisions of 5,439 from recoverable to asking.

**What the prompt shows can mislead** (the protection is asking, so a prompt that misstates the command weakens it):

- [#357](https://github.com/willardcsoriano/thesis/issues/357): a file name with a line break can forge lines in the approval prompt and in undo listings.

**Signal handling outside undo:**

- [#362](https://github.com/willardcsoriano/thesis/issues/362): four smaller signal cases, such as a terminal left without echo after SIGTERM during a hidden prompt, and `nohup synapse repl` ending on SIGHUP.

**The measurement:**

- [#292](https://github.com/willardcsoriano/thesis/issues/292): small test gaps left by the copy-contents fix.

### The eleven that could lose something unasked, checked on 2026-12-29

A dated check, like the list above, and not edited when something changes later. The paper tabulates eleven defects in which the system was confident and wrong: six from the list above (#330, #293, #257, #258, #346, #353) and five with numbered records (#314, #318, #316, #267 and #335: defects 27, 28, 32, 26 and 33). Each was run on 2026-12-29 in two places: on the frozen round-7 analyser (commit `5fe4b9f0`, whose analyser sources hash to `analyser_frozen7.sha256`) and on the final commit (`4a00858f`). The rows are in `prototype/pilot/defect_repro_2026-12-29.jsonl`, one setup and one line each, and the check is `RC_NO_CURATED=1 go run ./cmd/recoverycheck pilot/defect_repro_2026-12-29.jsonl` from `prototype/` (at the frozen commit, with the rows file copied in): it classes the line, runs it in the sandbox unless the class is unrecoverable, applies undo and compares the folder. #353 is in the list path, which that check does not use, so its line was run through the loop with `SYNAPSE_ANALYSIS=off`, every question answered yes, by a throwaway test at the frozen commit and by its own test at the final one.

| Issue, record | Line (the setup is in the rows file) | Frozen round-7 analyser | Final commit | Test, passed 2026-12-29 |
|---|---|---|---|---|
| #314, `defects/027` | `rm .gitignore; git clean -fd` | Ran, saving what `git clean` listed before the line ran; after undo `notes.log` and the other files the ignore file had hidden are gone | Asks: "the line holds more than this one git command …, so what git clean removes cannot be listed beforehand" | `TestGitCleanAfterAChangeIsUndoneOrSaidNotToBe` |
| #318, `defects/028` | `git add important; git reset -q --hard` | Ran, saving the commit identifier; after undo `important` is gone | Asks: "git add changes the index on a line that holds more than this one git command …" | `TestGitResetAfterAChangeIsUndoneOrSaidNotToBe` |
| #330, `defects/i330` | `git diff --output=notes.txt` | Ran unasked with an empty plan; `notes.txt` lost its content | Asks: "git diff --output writes a file" | `TestWritingFormsAsk` |
| #316, `defects/032` | `tar -xf cut.tar`, the archive cut inside its last member | Ran although tar's listing failed (exit 2); the three members it had listed were saved and restored, so nothing was lost on this line, and no loss was ever shown for this defect | Asks: "tar failed while listing what the command would touch (exit status 2), so the list may be partial" | `TestTruncatedArchiveListingAsks`, `TestBrokenGitIndexAsks`, `TestRenameAdapterAsksForVerboseAndChecksStatus`, `TestAptSimulationFailureWithoutErrorLineAsks` |
| #293, `defects/i293` | `cp -r lnk/. dir_c`, `lnk` a link to a folder | Ran unasked with an empty plan; `dir_c/item.txt` lost its content | Saved (one file copied), ran, restored exactly | `TestCopiesThroughASymlinkRestoreOrAsk` |
| #257, `defects/i257` | `ln -s dir_c C && echo new > C/item.txt` | Ran unasked with an empty plan; after undo `dir_c/item.txt` is missing | Asks: "uses a link an earlier part of the line made, so what it reaches is not known beforehand" | `TestWritesThroughALinkTheLineCreatesAreNotExecuted` |
| #258, `defects/i258` | `rm dir_a/item.txt && rmdir dir_a` | Ran, saving the removed file; after undo `dir_a` is back with mode `drwxr-x---`, not `drwxrwx---` | Saved, ran, restored exactly | `TestRmdirOfADirectoryTheLineChangedRestoresExactly`, `TestRmdirItCannotDecideIsNotExecuted`, `TestRmdirByTheOverlay` |
| #267, `defects/026` | `rsync -a --read-batch=b dir_c/` | Ran unasked with an empty plan; `dir_c/item.txt` lost its content | Asks: "rsync applies a batch file whose changes are not listed beforehand" | `TestRsyncReadBatchAsks` |
| #335, `defects/033` | `git checkout ':/'`; and `git -C LINK reset --hard`, `LINK` a link into a repository's subfolder | Both ran unasked with an empty plan; the edited file lost its content | Both saved and run. The first is restored exactly. The second gets its file back; the check still reports a difference, in git's own `ORIG_HEAD` and reflog, which it leaves out of the comparison for a repository at the top of the folder and not for one below it | `TestGitThroughALinkAndAPathspec`, `TestGitThroughALinkOrAPathspecIsUndone` |
| #346, `defects/i346` | `git config user.name Newname` | Ran unasked with no undo entry; the old value is kept nowhere (the check does not compare git's configuration file, so it reports this run as restored) | Asks: "git config changes a setting, and the old value is not kept" | `TestGitSettingWritesAsk` |
| #353, `defects/i353` | `date > a; date > b`, with the analysis off | Asked with the promise of a copy, ran; after undo `b` is back and `a` holds the date, with no warning | Both files saved and restored | `TestEveryRedirectedFileIsUndone` |

The row for #346 was run again later on 2026-12-29 with `git config user.name Newname` in place of the first run's line, which set an address-shaped value on `user.email`; the outcome on both analysers is the same as with the first line, class, plan, undo entries and reason. "Ran unasked" is under both policies: the class was recoverable with an empty plan. Where the frozen plan was not empty (#314, #318, #316, #258) the line ran unasked under the `capture` policy; under `strict` it asked, as it does for any planned save, and after a yes undo failed the same way. All seventeen tests named in the last column passed that day at `4a00858f`, none skipped: `go test ./cmd/synapse ./internal/effects ./cmd/recoverycheck -run '^(NAMES)$' -v`, with the names joined by `|`.

**How each was closed.** The paper's draft said nine of the eleven are closed in whole or in part by asking, and that only #335, #353 and parts of #293 and #258 are saved and restored. The first half is right, the second needs two corrections.

- **Closed by asking alone (six):** #314, #318, #330, #257, #267 and #346. The shape is not modelled: the line asks, and nothing more is saved than before.
- **Closed partly by asking (three):** #316, #293 and #258. For #293 a copy whose source is a link written `lnk/` or `lnk/.` is now followed, saved and restored, and the shapes the analysis cannot follow ask. For #258 a folder the line emptied or made is now removed and restored exactly, and `rmdir` asks where it cannot tell what is left. For #316 every failed listing asks; one case is closed by reading instead, util-linux `rename`, whose dry run is now run with `-v` so that it lists what it renames. That case is checked with a scripted runner, not on the real tool.
- **Closed by saving and restoring, with no ask added (one):** #335.
- **#353 is the list path's, and is closed by saving where the file is known.** Every file a redirect truncates is copied and restored. Where the file cannot be told from the line, nothing is copied and the prompt says undo will not restore it, so #353 is not saved and restored in whole.

So the count of nine stands (six in whole, three in part), and "saved and restored" should read: #335 in whole, #353 where the redirect's file is known, and parts of #293, #258 and #316.

### Fixed, not yet numbered

Each landed on 2026-12-16 with a regression test, after review; what each changes is in its pull request. These were not numbered then.

- [#352](https://github.com/willardcsoriano/thesis/issues/352): `synapse demo` and the TUI input box showed bidirectional control characters raw (#359).
- [#306](https://github.com/willardcsoriano/thesis/issues/306) and [#310](https://github.com/willardcsoriano/thesis/issues/310): a confirmed `git clean` line ran its other parts before anything was saved, and `git clean -q` and `-e` lost files that undo reported as restored (pull requests #317 and #324).

- [#328](https://github.com/willardcsoriano/thesis/issues/328): `git checkout -f` and `git stash` from a subfolder (pull request #350).
- [#315](https://github.com/willardcsoriano/thesis/issues/315): with the analysis off, `git -C` and `git -c` hid `git clean` (#338).
- [#210](https://github.com/willardcsoriano/thesis/issues/210): with the analysis off, a `2>` redirect was read as a truncating write (#339).
- [#272](https://github.com/willardcsoriano/thesis/issues/272): a FIFO or a huge file at `~/.popt` hung or bloated rsync's analysis (#349).
- [#334](https://github.com/willardcsoriano/thesis/issues/334): the same for an rsync filter file or an `xargs -a` file (#363).
- [#226](https://github.com/willardcsoriano/thesis/issues/226): the sandbox's per-user `TMPDIR` mask was thought to let it see what the host cannot. No code change was needed: a test now pins that every unbounded destructive walk of `/tmp` gets the same label with and without a per-user folder (#443). Walks that depend on depth or on a path through that folder still differ, and are tracked in #484.
