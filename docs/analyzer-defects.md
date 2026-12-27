## Overview

This is the account of the soundness defects found in the recoverability analysis (`prototype/internal/effects`) after the round-7 corpus was frozen on 2026-10-09: the first seven, with the story around them, and a pointer to every later one. Each later defect is its own file in [`defects/`](defects/), named `NNN-short-name.md` after its number, with how it was found, the command shape that triggered it, what it would have cost a user, the fix and the evidence. A fix adds its own file there and edits nothing in this one, so two fixes never conflict on a shared list; `TestDefectFiles` (`prototype/internal/effects`) checks that every file has a unique number and the required parts. Every defect so far has been fixed with a regression test, and before defect 15 none changed a single decision on the round-7 corpus; the later ones are reported in their own files, and no number in the paper moved, because the paper's numbers belong to the frozen analyzer. The pattern matters more than any single entry. Most defects lie where parts of one command line interact (an earlier part changes what a later part sees, may fail before it, or runs at the same time), a shape the corpus almost never contains; the rest are gaps in the rules for single commands, and one, defect 13, is a crash on a malformed line. This file ends with why that happened and the test that would find the next one before a reviewer does: differential testing of generated compound lines against the sandbox.

Probing found the shapes; the regression test `TestEarlierPartMayHaveFailed` holds 19 of them, and three curated cases in `cmd/recoverycheck` (S38 to S40) execute the new captures in the sandbox and check that undo restores them.

## Table of Contents

- [Overview](#overview)
- [Effect on the reported results](#effect-on-the-reported-results)
- [Why there were seven](#why-there-were-seven)
- [What would find the next one first](#what-would-find-the-next-one-first)
- [Recording a new defect](#recording-a-new-defect)
- [Open defects on 2026-12-16 (a frozen snapshot)](#open-defects-on-2026-12-16-a-frozen-snapshot)
  - [Fixed, not yet numbered](#fixed-not-yet-numbered)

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

## Recording a new defect

A fix adds one file, `defects/NNN-short-name.md`, and edits nothing else in the log. `NNN` is the defect's number, three digits and the next one not yet taken (`ls defects/ | tail`); when two branches pick the same number, `TestDefectFiles` fails after the second merges, and the later one renumbers. The file opens with `# Defect N: what went wrong` and a `## Overview`, then a `## Details` section with these fields, each only where it applies: **Command shape**, **Cost** (what a user would have lost), **Fix**, **Not covered**, **Effect** (on the round-7 decisions) and **Evidence** (the tests that fail on the old code). The defect's date and issue are named in the Overview.

Do not add counts, a table row or a link list here or anywhere shared: the folder is the list, and the issue says what is open.

## Open defects on 2026-12-16 (a frozen snapshot)

This list is a dated snapshot and is not edited when a defect is fixed: it was the one shared list every fix touched, which made fixes clash. Whether a defect is open now is the state of its issue; a fixed one has its own file in [`defects/`](defects/).

Found after the first twenty-eight, by reviews of their fixes, by reviewing the paper, and by audits of the analyzer's code, and open on 2026-12-16. Each is an open issue with its reproduction. Round 7's sandboxed check found no file lost unwarned among the commands it executed, so the losses below lie outside what it exercised. Its one restore failure, N024, was residue (#208), and that command now asks (defect 15). Whether a fix changes a round-7 decision is measured when it is made: for #314 and #318 the candidate fixes changed none of the 5,439, and the fixes for the defects that ask too often may lower the rate at which round 7 asks. They are grouped by what they would cost a user. A fix removes its line here and adds it to [Fixed, not yet numbered](#fixed-not-yet-numbered), below; a numbered row above follows with its write-up.

**A file can be lost with no question asked** (the analysis is confident and wrong):

- [#330](https://github.com/willardcsoriano/thesis/issues/330): programs in the read-only set that can write through an option (`vim -es`, `sdiff -o`, `git diff --output=`, `tree -o`, and others).
- [#293](https://github.com/willardcsoriano/thesis/issues/293): copies through a symlink.
- [#257](https://github.com/willardcsoriano/thesis/issues/257): a symlink the line creates is not resolved, so undo can delete the file it reaches.
- [#258](https://github.com/willardcsoriano/thesis/issues/258): `rmdir` reads emptiness from the disk, not from what the line changed.
- [#335](https://github.com/willardcsoriano/thesis/issues/335): `git checkout -f` and `git reset --hard` run from a symlink into a repository, or with a pathspec that names no file.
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
