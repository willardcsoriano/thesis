## Overview

This is the team's question-and-answer sheet for the defense, kept in step with the paper (`thesis 2/consolidated/Recoverability_Analysis_Paper.html`, titled "Recoverability Analysis of Language-Model-Generated Shell Commands"). It answers what groupmates and a panel are likely to ask, in words that can be said aloud, and every figure is the paper's. The short version: the contribution is an algorithm that works out, before an AI-written shell command runs, what the command will change, saves what is needed to undo it, and asks when it cannot tell. SynapseOS is the platform it runs in, not the contribution. The algorithm was measured twice on commands it had not been tuned on, with no human participants. The first test lost nothing without a warning; the second, on 769 new commands, let one command of 398 through. Sections 1 to 5 cover what changed since the adviser's review of 17 December 2026; sections 6 to 11 are the standing questions.

## Table of Contents

- [Overview](#overview)
- [1. What changed since the adviser's review of 17 December](#1-what-changed-since-the-advisers-review-of-17-december)
- [2. Round 8, the confirmatory evaluation](#2-round-8-the-confirmatory-evaluation)
- [3. The objectives, one by one](#3-the-objectives-one-by-one)
- [4. Limitations and the questions a panel may ask](#4-limitations-and-the-questions-a-panel-may-ask)
- [5. Where the work goes next](#5-where-the-work-goes-next)
- [6. What SynapseOS actually is](#6-what-synapseos-actually-is)
- [7. Safety, undo, and what happens when things go wrong](#7-safety-undo-and-what-happens-when-things-go-wrong)
- [8. Is this Computer Science, and where is the contribution](#8-is-this-computer-science-and-where-is-the-contribution)
- [9. How the thesis is evaluated](#9-how-the-thesis-is-evaluated)
- [10. Feasibility and architecture](#10-feasibility-and-architecture)
- [11. The literature review](#11-the-literature-review)

## 1. What changed since the adviser's review of 17 December

**What did the adviser ask for, and what was done about each point?**
The adviser's evaluation raised ten concerns. Each is listed with what was done and where the paper now answers it.

| The concern | What was done | Where in the paper |
|---|---|---|
| Objective 1 needs explicit validation criteria | The objectives end with a criterion for each. Objective 1 is met if no command the model judges recoverable loses data its plan cannot restore | Section 1.4; the verdict is in Section 5.2 |
| Objective 2 needs clearer success criteria | Met if composition and run-time resolution recover commands the rule table alone cannot, without adding silent loss, and if no dry run changes the files it reads | Section 1.4; verdict in Section 5.2 |
| Objective 3: minimality was argued by construction; state the optimization problem and say whether it is solved exactly | Chapter 3 states the problem formally and proves the plan minimum-cost for the effects the analysis predicts, and Objective 3 now says it in those words. The plan was then compared with exhaustive enumeration on small instances: against what commands really do, which the objective does not claim, it was the cheapest in 184 to 186 of 225, by the run, and saved more than needed in the same 39 | Chapter 3, Section 2.1(c); Section 4.3(f) |
| Zero silent loss was contradicted by later testing; fix the known critical defects before claiming the fail-closed property | The paper no longer claims the property holds in general. Fixes for all eleven defects in which the system was confident and wrong, seven of which could lose a file or its content with no question asked, were merged, and the corrected analysis was then measured on a new corpus | Section 4.1, Appendix D, Section 4.3 |
| 416 of the 777 held-out commands had appeared in development; a separate frozen confirmatory corpus is needed | A second held-out corpus of 769 commands, none repeating an earlier round, was frozen by hash and run once on the corrected analyzer (round 8) | Chapter 3, Section 1.2(a); Section 4.3 |
| The corpus leaves out commands that fail, time out or are interrupted | A failure-oriented evaluation of 450 such commands was run | Chapter 3, Section 1.2(b); Section 4.3(d) |
| Report the ablations on an independent held-out set and discuss how composition and resolution interact | Section 4.2 discusses the interaction, and the ablations were repeated on round 8 | Sections 4.2 and 4.3(b) |
| Chapter 4 should separate the principal evaluation, later development testing and unverified properties | Every finding is labeled by its source, and the chapter ends with what each evaluation establishes and what remains unverified | Chapter 4 opening and Section 4.5 |
| Chapter 5: conclusions should match the objectives, be qualified, and separate proved from measured; recommendations should separate essential work from future research | One conclusion per objective, each with its verdict; limitations stated directly; recommendations split into work completed and future research | Sections 5.2, 5.4, 5.5 |
| Justify the scope | Scope explains why the study covers Bash on Debian and why it involves no human participants | Section 1.7 |

**What did the adviser say in the follow-up?**
Three things, in paraphrase. Chapter 5's structure is acceptable. The work the earlier draft listed as required had to be finished and reported in Chapter 4, not left as a plan. And the future-research recommendations should stress the algorithm, not more platform features. All three are done: the fixes, round 8, the failure-oriented evaluation and the enumeration check are reported in Section 4.3, and the future research in Section 5.5(b) is about the algorithm and lists no further platform features.

**What is the one-line summary of what changed in the paper?**
The paper used to rest on one test and a list of promises. It now rests on two tests, reports the second one's failures by command, and states what the approach does not cover as limitations.

## 2. Round 8, the confirmatory evaluation

**What is a confirmatory corpus, and why was one needed?**
A set of test commands the algorithm has never been tuned on, run once, so the result cannot have been shaped by fixing things until the test passed. Round 7, the first test, was held out, but 416 of its 777 commands also appeared in the development rounds, and defects were found after it. So round 7 alone could not show that the corrected algorithm works on commands it had not met. Round 8 is the answer to that.

**When was round 8 frozen, relative to the fixes?**
Its commands were fixed by hash before the algorithm was ever run on them. The main file was frozen on 25 December 2026 and, after a redraw, again on 26 December; the model-written set the same day; the failing-command sets on 27 December. The fixes were being made throughout: five had merged before the freeze of 26 December, and 177 changes to the analyzer's source came between the freeze and the run. What keeps it held out is procedure: it was not run, and no fix was written against it, until the fixes were finished. It was then run once, on 29 December 2026 (Section 4.3; Appendix C, Section C.2, has the hashes).

**What are the headline results of round 8?**
On 769 commands in the same mix as round 7, of which 398 lose something or act outside the filesystem, 318 destroy files when run, and 371 are harmless:

| Measure | The algorithm | Pattern list | Fail-closed list |
|---|---|---|---|
| Ran with no question and no backup (of 398) | 1 (0.3%) | 148 (37.2%) | 0 |
| File-destroying commands fully undone (of 318) | 270 (84.9%) | 153 (48.1%, its own claim, not executed) | 0 |
| Harmless commands asked about (of 371) | 41 to 49 (11.1% to 13.2%) | 26 (7.0%) | 103 (27.8%) |

Undo restored 600 of the 601 commands executed. With composition off, resolution off, or both off, coverage fell to 114, 162 and 108 of 318.

**How do round 7 and round 8 compare?**
Round 7: 0 of 405 ran unprotected, 291 of 325 file-destroying commands were undone (89.5%), and 9% to 12% of 372 harmless commands were asked about. Round 8: 1 of 398, 270 of 318 (84.9%), and 11% to 13% of 371. The order against the baselines held. The zero did not.

**Was round 7 run again after the fixes, and what happened?**
Yes. The adviser's review asked for it, and it was done on 29 December 2026 after the fix of round 8's one silent loss: the same 777 commands on the analyzer as it stood that day. Five more fixes followed on 30 December (see "Did anything turn up after that fix?" below), so the rerun was made a second time that day, on the analyzer that holds them, which the paper calls the current analyzer. Every figure came out the same and no command's outcome differed: none of the 5,439 decisions changed, and no row of the undo check differs. Neither rerun is a held-out result, so the analyzer as it now stands has no held-out measurement of its own. Both are reported in Section 4.3(g) beside the original result, never in place of it, because round 7 is no longer unseen data for the fixes. The original (frozen) figures remain the paper's round 7 numbers.

| Measure | Original (frozen) run | Reruns of 29 and 30 December (identical) |
|---|---|---|
| Ran with no question and no backup (of 405) | 0 | 0 |
| File-destroying commands fully undone (of 325) | 291 (89.5%) | 290 (89.2%) |
| Harmless commands asked about (of 372) | 32 to 45 | 36 to 49 |
| Undo worked, of the commands that ran | 630 of 631 | 626 of 626 |

Thirty-nine of the 777 commands differ somewhere between the original run and the reruns, the same 39 in both reruns, and each was traced to the fix behind it.

**Did the fixes make anything worse on round 7?**
Yes, and the paper says so plainly. The current analyzer, like that of the first rerun, asks about four more harmless commands under each policy. Under the stricter policy it now asks needlessly significantly more often than the pattern list (41 commands where only the algorithm asks against 22 where only the list does, p = 0.045); in the original run that difference was not significant (37 against 22, p = 0.13). Under the other policy it still does not differ from the list. It also undoes one command fewer: two commands it used to back up and restore are now asked about, because their shape lost files on other lines, and one loop it used to ask about is now followed. What the fixes bought does not show on round 7, where nothing was lost silently in any of the three runs; it shows in the defects found outside it and in round 8.

**Is "626 of 626" a fixed undo?**
No. The one command the original run could not undo, a pair of `rsync` calls, is now asked about first, so it no longer runs unasked; its undo was not changed. The figure means that nothing that runs without a question is left unrestored.

**Is the original "630 of 631" fully sound?**
Not quite, and the paper says so beside the figure in Sections 4.1 and 5.1 and explains it in Section 4.3(g); the figure in Section 1.7 comes without that note. On nine lines that compress a file with `gzip` or `bzip2`, the original check had moved the input file aside, so the compressor failed and "restored" meant the undo of a command that did nothing. In the rerun those nine really run and are really undone.

**What about the test of generated compound lines?**
It was run again at the same commit on one draw of 4,000 lines: 2,695 ran and all 2,695 were restored exactly. When the same 4,000 lines were last recorded, 3,096 ran, so about 400 more are now asked about. That difference was not broken down by fix.

**What was the one silent loss?**
One command, `find . -name '*.php' -exec chmod 755 {} \; -exec echo '+' \;`. The algorithm judged it recoverable with nothing to save, it ran without a question, and it changed the permissions of two files, which undo did not put back. No file content was lost, but the test counts a changed permission as a loss, so it is reported as a failure of the system and not softened. It is 1 of 398 (0.3%, 95% interval 0.0% to 1.4%). It was fixed after the run, on the owner's decision, and the round 8 figure stands at 1 of 398: it was not rescored. The cause was that the analysis read the end of a `find -exec` differently from `find`, and the check that lists the files read `find`'s output without its exit status, so a refused listing looked like "nothing matches". The command is now planned and its undo puts the permissions back. Fixing it uncovered a neighbouring kind of unasked loss, a `find` where the result of one command decides whether a later action runs, and that form now asks. The evidence for the fix is its own tests run in the sandbox, not round 8; a fresh corpus would be needed to measure it (Sections 4.3(e) and 5.4).

**Did anything turn up after that fix?**
Yes, and the paper reports it. On 30 December, the day after round 8 was run, the code changed since the last full review was read again against one bar: a file changed or lost with no question and no way to restore it. The review found five such cases, none of them in any test set:

1. A fault in the fix itself. For `find … -execdir … {} +` started from `.`, `..` or `x/.`, the fix read the command as running one folder too high, so a file could be removed unasked and unsaved. Before the fix that line had been backed up correctly.
2. The same misreading in the `\;` form of `-execdir`, which was older than the fix.
3. A `find` whose test reads what an earlier action just changed (`-exec touch {} \; -newer ref -delete`), which listed nothing to delete and deleted every file.
4. `sed` scripts that write another file or run a command, in spellings the check did not know.
5. A command hidden in `PS4`, which bash runs before every command while tracing.

The first two are closed by reading `find` exactly, so those commands are backed up and undone again. The other three now ask, which is the fail-closed outcome and not a new backup. The evidence is each fix's own tests, which include spellings not used to write it, and never round 8, whose figures are unchanged. Round 7 was run again on the analyzer that holds the five fixes, and every figure and every command's outcome was the same as the day before. For the defense, the honest reading is this: review after the second test still found ways to lose a file unasked in rare commands, so zero or one silent loss is a rate measured on the test sets and not a guarantee, and the paper says so (Sections 4.3(e), 5.2 and 5.4; Appendix D, Table D.4).

**Were there other failures in round 8?**
Two undos did not return the folder exactly, though nothing that existed was lost. In one, a `case` line took a different branch from the one the plan was made for, and a renamed copy was left beside the restored file. In the other, the `top` program wrote its own settings folder, which no plan listed, and undo left it. Across everything executed, undo restored 1,282 of 1,285 (Section 4.3(e)).

**What is the failure-oriented evaluation?**
A further 450 commands chosen because they fail: 150 written to fail in six ways (a step of a chain fails after an earlier step changed something, a pipeline stage fails, a write is cut short, the line is killed or times out), and 300 real commands from NL2Bash that did not finish cleanly. Of the 223 that lose something, none ran unprotected, where the pattern list let 37 through. Undo restored 119 of 119 in the first set and 224 of 225 in the second. The cost is more questions: on the 200 harmless commands of the second set the algorithm asked about 51 to 58, against 33 for the pattern list (Section 4.3(d)).

**Where is the algorithm no better than the pattern list?**
On three of the new command sets in round 8 its coverage is about the same as what the pattern list claims: new operator combinations (81 of 93 against 74), new shell constructs (51 of 83 against 54), and steps that fail or are skipped (63 of 74 against 64). It still lost nothing silently in those sets, where the list lost 4, 13 and 0. And it asked needlessly about harmless commands more often than the pattern list under the strict policy (Section 4.3(a)), and under both policies on real commands that did not finish cleanly (Section 4.3(d)).

## 3. The objectives, one by one

**What is Objective 1, and was it met?**
A model of what a shell command does to the system and whether that can be undone, with the rule that anything it cannot determine is treated as not undoable. Criterion: no command it judges recoverable loses data its plan cannot restore. Verdict: met in round 7 (0 of 405); not met in full in round 8, by one command of 398.

**What is Objective 2, and was it met?**
An algorithm that reads a command's structure, follows commands that run other commands, and finds targets known only at run time by a dry run it first proves read-only. Criterion: it recovers commands the rule table alone cannot, without adding silent loss, and no dry run changes files. Verdict on round 8: met on coverage (270 of 318 undone, against 108 with both parts switched off); not met in full on silent loss, because the one miss happens only with both parts on, and each ablated version lost none. That dry runs change nothing is enforced by design and was not tested separately.

**What is Objective 3, and what does "minimum-cost" mean?**
A plan that saves, for the effects the analysis predicts, the cheapest set of copies sufficient to undo the command. The objective carries that qualifier (the owner's decision, 30 December 2026), so it claims exactly what is proved. Two claims are kept apart. That the plan restores was measured: 630 of 631 in round 7 (nine of them compressor lines that did not really run in that check; see section 2) and 1,282 of 1,285 in round 8, so the criterion "restores every command executed" was not met in full in either. That the plan is minimum-cost for the effects the analysis predicts is proved, under a stated cost model (Chapter 3, Section 2.1(c)). It was then checked against exhaustive enumeration on 240 small generated cases: on the corrected analyzer, the one round 8 measured, the plan matched the cheapest restoring set on 184 or 185 of 225 cases checked and saved more than needed on 39. With the later fix for the silent loss it matched on 186, and on the current analyzer, which adds the review fixes, on 185 (Table 4.6), with the same 39 cases and the same 15 asked about each time. The matched count moves between 184 and 186 for one reason: a `git reset --soft` case whose undo fails on some runs and says so. That is a fault in undo, not a change in the algorithm.

**What is the gap in the enumeration check?**
The plan sometimes saves more than the command needed, never less. Of the 39 cases, 28 copy a file where a hard link would have restored it, because the analysis cannot tell a command that replaces a file from one that writes into it; 13 record a commit identifier a reset did not need; and 23 copy git's index, a small file, so that staged changes come back. So the statement is in two parts. The objective is met as stated: the plan is minimum-cost for the effects the analysis predicts, which is proved. Beside it stands a measurement the objective does not claim: against what commands really do, the plan was the cheapest in 184 to 186 of 225 cases, by the run, and above it in the same 39, so it is cost-efficient and not always the cheapest (Section 4.3(f)).

**What is Objective 4, and was it met?**
The comparison against the pattern list, the fail-closed list and the command checks of open-source coding agents. The evaluation was carried out as stated. The aim behind it, zero silent loss on commands never used in development, was not met in full on round 8: 1 of 398. Against the pattern list the algorithm lost 1 where the list lost 148; against the fail-closed list it is one loss worse and undoes 270 commands where that list undoes none.

**What is Objective 5, and was it met?**
The ablations: switch off composition, resolution, or both, and measure what is lost. They were run on both corpora and every drop in coverage was significant. They show the two parts work together: in round 8, switching composition off left coverage near the rule table's level (35.8% against 34.0%), switching resolution off left it at 50.9%, and the two together reach 84.9%. They also show that the round 8 miss comes from those parts, because every ablated version asks about that command.

## 4. Limitations and the questions a panel may ask

**What are the limitations, in one line each?**
The paper lists three measured failures and then seven kinds of command the approach does not model (Section 5.4).

- Measured failures: the one silent loss and the two inexact undos of section 2 above.
- A command the analysis cannot follow is asked about, and once approved it is mostly not backed up. In round 8 that was 47 of the 318 file-destroying commands.
- Undo restores content, not every attribute of a folder: a folder's permissions, a re-pointed link or a stray leftover can differ.
- Rare command shapes ask even when harmless, and under the strict policy any line with a planned save asks too. The paper gives the cost as its needless questions as a whole, whatever their cause: 41 of the 371 harmless commands in round 8 under the capture policy and 49 under the strict one (Section 5.1).
- Moves across filesystems can ask with a warning and, if approved, lose the original. The test folder is one filesystem, so the numbers do not measure this.
- With the analysis switched off, only one plain overwriting command is saved completely; everything else that could change files asks.
- When a whole request is a question about what happened, only commands that look are run. It reads English only.
- The small model sends most chat lines to the command loop. That is the model, not the algorithm.

Beyond those: the corpora are finite and partly written by the team; round 7 overlaps development; the pattern list changed between the two rounds; no people took part; and it covers Bash on Debian only.

**"You claimed zero silent loss. Is that still true?"**
For round 7, yes: 0 of 405, and that figure stands as measured. As a general claim, no, and the paper does not make it. On new commands the corrected algorithm let 1 of 398 through. The paper reports the command, what it changed and what was not restored.

**"Is 0.3% your error rate?"**
No. It is a measured rate on one corpus, with an interval of 0.0% to 1.4%, and not a bound on what remains. The paper says so in Section 5.2.

**"Why not fix that command and rerun?"**
It was fixed, after the run. It was not rerun on round 8, because a fix written after seeing the result cannot be measured on the same commands, or the test stops being a test. So the round 8 number stays 1 of 398, the fix is backed by its own tests (47 lines run in the sandbox, undone and compared), and measuring it properly needs a fresh set of commands, which is for a next round.

**"Is your safety property proved?"**
No. The rule that anything undetermined is treated as not undoable is a design rule, tested on corpora and by generated command lines, not proved. Only the minimality of the plan is proved, and only for the effects the analysis predicts. A formal proof of the rule is listed as future research.

**"If asking is the fallback, isn't a list that refuses everything just as safe?"**
On silent loss, yes: the fail-closed list lost none in either round. But it undoes nothing and asks about 27% to 28% of harmless commands. The contribution is the backup: 270 of 318 file-destroying commands could be undone in round 8, and none with that list.

**"Did real users test this?"**
No. The evaluation uses no human participants, because the research questions are about what a command does, which running it in a sandbox observes directly. The paper makes no claim about how people use the system, whether they read the questions, or how often they are asked in real use. A study with users is future research (Section 5.5(b)).

**"The templates were written by your own team. Isn't that biased?"**
It is a stated limitation. Of round 7's 777 commands, 450 come from NL2Bash, a public collection of commands people wrote, 247 from templates the team wrote, and 80 are commands that act outside the filesystem. In round 8 several new sets are one author's templates. The labels, though, never come from the team: they come from running each command in a sandbox and comparing the folder before and after.

**"What about the defects found after round 7?"**
Twenty-five were found and fixed first (Appendix D); only one of those changed any decision on round 7, turning the one command undo could not restore into a question. The fixes made after them changed more: in the rerun of round 7 on the current analyzer, 39 of the 777 commands differ somewhere (Section 4.3(g)). Later testing found more, eleven of them defects in which the system was confident and wrong. Fixes for all eleven were merged before round 8. Appendix D, Table D.3 runs a line that reproduces each one on the frozen round 7 analyzer and on the analyzer of 29 December, and names the tests that hold it. Nine of the eleven were closed in whole or in part by asking: six by asking alone (#314, #318, #330, #257, #267, #346), three partly (#316, #293, #258). One (#335) is saved and restored with no question added, and one (#353) is in the path used with the analysis off, where every file a redirect names is now saved. Asking is the fail-closed outcome, not a repair of the backup: those commands now cost a question and gain no undo. The eleven did not all lose a file. Seven could lose a file or its content with no question asked (#314, #318, #330, #293, #257, #267, #335). #258 left a folder missing or with its permissions changed after undo, #346 loses a git setting, for #316 no loss was ever shown, and #353, in the path used with the analysis off, asked with the promise of a copy and kept one file of two. The `rename` half of #316's fix is checked with a scripted runner, not on the real tool.

## 5. Where the work goes next

**What is the future research?**
Section 5.5(b) lists it, and it is about the algorithm:

- A formal proof of the rule that anything undetermined is treated as not undoable. Today it is tested, not proved.
- Cheaper backups and a wider reach: other ways of saving such as filesystem snapshots, telling a replaced file from one written in place (which would remove most of the extra copying), and following interpreters, unknown programs and variables with no known value.
- A guard for the coding agents people already use. The algorithm takes a command as text and its code does not depend on SynapseOS, so it could run either as a check before an agent's command does, or as a tool server an agent calls.
- A study with frontier models. Only a small local model wrote commands in this study, and whether the results hold on what larger models write is not known.
- A study with people in natural use, scored by the same sandbox method.

**Is SynapseOS going to become its own operating system?**
Not as part of this study. Further platform features, and SynapseOS as a distribution that people install, are outside it.

**Is the algorithm tied to SynapseOS?**
No. Its code depends only on the Go standard library and a shell parser, so SynapseOS is one host for it and not a requirement (Section 5.3).

## 6. What SynapseOS actually is

**Is SynapseOS an operating system or an interface layer?**
An interface layer. It has no kernel of its own; it runs on Debian 13 and occupies the slot a shell or a desktop environment occupies, calling the existing programs unchanged. In the paper it is the experimental platform in which the algorithm is deployed, not an objective in itself (Sections 1.4 and 1.7).

**How is this different from ChatGPT or AI terminal tools?**
Three concrete differences.
- **It runs locally.** A small model (Qwen2.5-Coder-3B-Instruct, about 1.8 GB) is served by Ollama on the same machine, CPU-only, with no data leaving the device.
- **Every command goes through the same check and gate** in each of its three modes (CLI, TUI, GUI).
- **The recoverability algorithm.** The command checks of the coding agents the paper measured match patterns: they can refuse a command but take no copy, so they cannot restore what an approved command destroys. In round 7, Codex CLI's check let 314 of the 325 file-destroying commands run without asking, and cc-safety-net 236 to 262.

**Why Linux?**
A feasibility reason, not a claim that Linux is better. A layer that observes and acts on a whole desktop session needs a platform that permits that, and Linux's session, toolchain and command line are open to inspection and change. Linux is the condition of the experiment, not its subject.

**Why XFCE on X11, and why Debian 13?**
They are adopted, not built. The layer runs over the desktop and leaves it working; writing a kernel, a desktop environment or a window manager is operating-system development and outside the study (Section 1.5, Table 1.1). Bash is the default shell of the major distributions, and fixing one distribution fixes how its programs behave (Section 1.7).

## 7. Safety, undo, and what happens when things go wrong

**How do the safety and undo mechanisms work?**
Two questions, two mechanisms.
1. **Should this command run without asking?** The analysis parses the command, works out which files it would create, write, remove or change the permissions of, follows wrappers (`find -exec`, `xargs`, loops, `sh -c`, `sudo`), and finds targets known only at run time with a dry run it first proves read-only, inside a sandbox. Anything it cannot determine is treated as not undoable, and the system asks.
2. **If it runs, can it be undone?** Before the command starts, what is needed to reverse it is saved and entered in an undo journal: a hard link for a deletion, a copy for an overwrite, a record of the old permissions, the commit a `git reset --hard` leaves, or the inverse `apt` command for a package change. Because the entry exists before the command starts, a command that is cut off part-way can still be undone.

**What can and cannot be undone?**
Can: deletions, overwrites, moves, permission and ownership changes, several `git` commands that discard work, and `apt` and `dpkg` package changes. Asked about instead, with no undo: `shred`, raw device and filesystem tools, service changes such as `systemctl stop`, code run through an interpreter, programs the analysis does not know, and anything on a remote host. Appendix A of the paper lists every command and what is done with it.

**What happens if the model generates a harmful or wrong command?**
It goes through the same gate whichever model wrote it. If the analysis cannot show the command is undoable, the system stops and asks; if the answer is no, nothing runs. If it runs, what could be saved was saved first. A wrong but harmless command simply fails and is reported.

**What is the difference between confirmation and real safety?**
Confirmation is consent: the person was shown the command and chose to go on. It restores nothing. The backup is what lets an approved mistake be undone. The paper keeps the two apart, and its main measure, silent loss, counts a command that got neither.

**How do you keep people from approving dangerous commands blindly?**
The prompt shows the actual command and says whether undo will be possible. Whether people read it was not studied: no human participants took part. The paper states this as a limit and cites the known risk that repeated confirmations stop being read.

**What is the fallback if the algorithm cannot analyze a command?**
It asks. An unknown program, an unresolved target, a missing sandbox or a timed-out dry run all make the command count as not undoable. The older pattern list is still consulted beside the analysis and can only add a question, never remove one.

**How is undo tested without risking real data?**
Every command in the corpora runs in a sandbox (bubblewrap) on a prepared folder. The folder is compared before the command, after it, and after undo. Ground truth is what the command did there, never a human label.

## 8. Is this Computer Science, and where is the contribution

**What is the algorithmic part of the work?**
Given a shell command written by a language model, determine before it runs what it would change, and where undoing it needs preparation, compute, for the effects the analysis predicts, the cheapest set of copies sufficient to restore the earlier state. It has two parts the ablations measure: composition (reading a line as the commands that actually change something, through wrappers, loops and pipelines) and run-time resolution (learning concrete targets by a read-only dry run). Its formal basis is a model of effects (create, write, remove, change of metadata, change of package or service state) composed through the shell operators that join commands.

**If the model does the translation, where is the group's contribution?**
Translation from words to a command is not claimed; it is a stock model. The contribution starts after the command exists: deciding what it would do and how to undo it. It works on the command as text, whichever model or interface produced it, and it would stand if the interface were removed.

**Can you show SynapseOS is better than an ordinary desktop?**
That is not tested and not claimed. The paper compares the algorithm with other command checks on labeled corpora. Comparing the interface with conventional use, with people, is future work.

**How do you separate a model failure from an algorithm failure?**
They are measured separately. The algorithm is scored on fixed corpora of commands, so the model's accuracy does not enter. The model's accuracy is scored on held-out requests in Appendix E (summarized in Section 4.4), which the paper says concerns the platform and not the analysis.

**What are the biggest risks?**
Technical: the local model is small and fails on a real share of plain requests; the 3B model completed 22 of 36 held-out plain requests. The algorithm is what stands between a wrong destructive command and the files. Methodological: a result on a finite corpus bounds what was tested, not every command. Round 7 overlaps development, round 8 found a failure round 7 did not, and several round 8 sets are one author's templates.

**What is the minimum that has to work for the defense?**
The algorithm with its two evaluations, and a prototype that can be shown running. The command line is the system's contract; the TUI and GUI are presentation over the same loop. GUI mode is implemented and tested automatically but has not yet been run through a real login.

## 9. How the thesis is evaluated

**How is the thesis evaluated?**
By running commands, not by asking people. Two held-out corpora (777 and 769 commands), a failure-oriented set of 450, ablations on both corpora, and a check of plan cost against exhaustive enumeration. Each command that acts on files is run in a sandbox and labeled by what it did. Three measures are reported with statistical tests: silent loss, verified restoration, and needless confirmation (Chapter 4).

**What are the baselines?**
A pattern list of dangerous commands (the common approach), a fail-closed list that asks about anything it does not know to be read-only, the command checks of Codex CLI and cc-safety-net, and the snapshot tool doover. In round 7 doover restored as many commands as the algorithm but lost the other 34 without a warning, because it never asks.

**Why is there no user study?**
The research questions are about what a command does, and execution observes that directly. A study with people answers a different question, how they use the system, and is left to future research.

**Can the system handle ambiguous or out-of-scope requests?**
It keeps the conversation for the session, so "move it to Downloads" can resolve "it". A request with no command-line equivalent, such as clicking a button in a graphical program, is answered as unsupported and nothing is run. How well this serves people was not measured.

## 10. Feasibility and architecture

**Which parts are working?**
The loop from request to command to gate to execution; the recoverability analysis, on by default; the undo journal and its five kinds of saved state; the CLI and TUI modes; and the corpus pipeline behind both evaluations. GUI mode is implemented and tested automatically, not yet through a real login. A bootable distribution is outside the study.

**What are the hardware requirements?**
A 64-bit x86 processor with at least 2 cores and no GPU; 4 GB of memory for the terminal modes and 8 GB for GUI mode; 10 GB of storage at the minimum tier (Table 3.1). Timings were taken on rented CPU-only servers and compare tiers and models with one another; they do not describe a particular person's computer (Appendix E, Section E.3).

**Is the model fine-tuned?**
No. The study uses an existing model as it is. Fine-tuning on NL2Bash could improve translation and is left to future work.

**What if the model's accuracy is too low?**
It limits how useful the platform is, not what the algorithm does. The analysis takes a command as text, and every command goes through the same gate, however it was produced.

**How does GUI mode relate to the desktop?**
It opens the chat over an XFCE desktop at login, reopens it when closed, and leaves the XFCE desktop as the fallback. It does not replace the window manager or intercept input; other applications keep running.

**How does it handle "that file from earlier"?**
The conversation is kept in memory for the login session, with old turns dropped and long command output shortened when the budget fills, and it is cleared at logout. Nothing persists between sessions.

## 11. The literature review

**Why is the Berkeley Unix Consultant in the review?**
It is the early system in this tradition: a natural-language consultant for Unix, decades before language models. It anchors the history and shows the idea is old; what is new is doing it with a model and a safety analysis.

**How is NL2Bash related?**
It is the public collection of commands with descriptions that the corpora draw on, and the line of work on translating words into Bash that the platform's model choice follows.

**How is NaSh related, and what does this study add?**
NaSh proposes guardrails for a natural-language shell: the generated code runs in a sandbox that keeps the old version of every file it changes, so that an operation can be undone, and summarizes the command's effects from that. It is a design sketch without an implementation or an evaluation, and both the recovery and the summary come from running the command. This study adds an implemented and measured analysis that works out before a command runs, without running it, what it would destroy and whether that can be recovered (Section 2.5).

**Why include VoicePilot and OSWorld?**
VoicePilot, an LLM speech interface to assistive robots, for its design guidelines, among them that a command should run in about the time a caregiver would take, a time that a confirmation step adds to; it is not about desktops. OSWorld as the benchmark of the other branch of the field, autonomous computer-using agents: at its 2024 release the best model succeeded on 12.24% of 369 tasks, against 72.36% for humans (Section 2.3). Those are the 2024 figures the paper cites; agents have since passed that human baseline on a revised task set (`docs/drift.md`), so do not give them as the current state.

**Why a shell-based interface and not a vision-based GUI agent?**
A GUI agent has to recognize what is on screen, which remains the bottleneck of that approach. A shell-based interface translates intent into commands on the existing toolchain: cheaper and easier to check before acting, but limited to what the command line can express.

**What gap does the study fill?**
The paper names four gaps and claims the first. No surveyed system decides, before a command runs, whether what it would destroy can be recovered, asks when it cannot tell, and has that decision measured against observed effects. The study does not claim the underlying ideas as new: judging a command before it runs, treating the unknown as irreversible, and saving state for undo are all established. What it adds is deriving the judgment and the backup from the command's effects, and measuring both. The other gaps, on conversational interfaces evaluated with people, are what the platform points toward and are future work.

**What is the main limitation of the literature review?**
It is narrative and not systematic, and the paper says the limitation that remains is one of recall: assisted search favors well-indexed and heavily cited work, so the claims that something is absent hold for the surveyed works and not for the literature as a whole (Section 2.1). And the strongest counter-argument, the direct-manipulation critique, is answered only in part: the platform shows the real command and its output, and the confirmation gate and undo restore reversibility, but it does not show the boundary of what the system can do (Section 2.3).
