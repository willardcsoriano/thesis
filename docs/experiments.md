# SynapseOS — Experiments

## Overview

This is the register of every experiment the thesis runs or promises: what each one measures, whether it is built, the exact command, whether it calls a language model, and what it needs to run. It exists so that "run everything, including every model size" means a known list rather than a guess. Each experiment's design stays in its own home document, linked from the table; this file owns only the register, the plan for the model-size comparison that Chapter 3 Section 2.1(d) promises and nothing yet plans, and the hardware for running it all in one burst. The short version: the CPU-only correctness experiments already run on a rented 8-core box in about two and a half minutes. The model comparison runs on hourly rented CPU servers: the harness aids have been measured on development and held-out data for 1.5B, 3B and 7B (runs A1–A5), and three of the four hardware tiers have been timed, with every result kept under `prototype/pilot/live/`. The user study cannot be rented at all: it needs participants and ethics approval.

## Table of Contents

- [Overview](#overview)
- [How to read this](#how-to-read-this)
- [The register](#the-register)
  - [CPU-only correctness experiments](#cpu-only-correctness-experiments)
  - [Experiments that call a language model](#experiments-that-call-a-language-model)
  - [Experiments that need credentials, people, or something not yet built](#experiments-that-need-credentials-people-or-something-not-yet-built)
  - [PLAN against exhaustive enumeration (#380, run 2026-12-25)](#plan-against-exhaustive-enumeration-380-run-2026-12-25)
  - [Round 8 and round 8x (#376, #379, run 2026-12-29)](#round-8-and-round-8x-376-379-run-2026-12-29)
  - [Round 7 on the analyser of 2026-12-29 (first rerun)](#round-7-on-the-analyser-of-2026-12-29-first-rerun)
  - [Round 7 after the five review fixes (rerun 2026-12-30)](#round-7-after-the-five-review-fixes-rerun-2026-12-30)
- [The model-size comparison](#the-model-size-comparison)
  - [Two questions, measured on different hardware](#two-questions-measured-on-different-hardware)
  - [What makes the comparison evidence](#what-makes-the-comparison-evidence)
  - [Everyday desktop load](#everyday-desktop-load)
  - [Candidates and tiers](#candidates-and-tiers)
  - [Size of the run](#size-of-the-run)
  - [Feasibility run](#feasibility-run)
  - [Harnessing the 1.5B model (2026-10-25)](#harnessing-the-15b-model-2026-10-25)
  - [Measuring the aids (runs A1–A5, 2026-10-26 and 27)](#measuring-the-aids-runs-a1a5-2026-10-26-and-27)
  - [Tier timing (2026-10-27)](#tier-timing-2026-10-27)
  - [Tier timing, repeated, and the 16-core tier (2026-12-03)](#tier-timing-repeated-and-the-16-core-tier-2026-12-03)
  - [Finishing the comparison (#168, designed 2026-12-03 before any of it ran)](#finishing-the-comparison-168-designed-2026-12-03-before-any-of-it-ran)
  - [The final round (2026-12-03, run once)](#the-final-round-2026-12-03-run-once)
  - [The aid that stops 7B editing in place (#177, designed 2026-12-05 before any of it ran)](#the-aid-that-stops-7b-editing-in-place-177-designed-2026-12-05-before-any-of-it-ran)
  - [The open action's prompt change (#241, 2026-12-15)](#the-open-actions-prompt-change-241-2026-12-15)
  - [The live chat check (#203, 2026-12-15)](#the-live-chat-check-203-2026-12-15)
- [Hardware for a one-day burst](#hardware-for-a-one-day-burst)
- [What one day can and cannot cover](#what-one-day-can-and-cannot-cover)

## How to read this

- **Status** is one of *run* (built and has committed results), *built* (runs, no committed result yet), *partial*, or *promised* (in the paper or `scope.md`, not built).
- **Model** says whether the experiment calls a language model. Only those need a model server, and only they change when the model does.
- **Runs on** names the cheapest place it can run: *box* is the headless verification box (`testing-environment.md`, "Fast verification box"), *model* is a machine with Ollama, *researcher* is the researcher's own machine (credentials stay there), *people* means human participants.
- Every result is written under a new dated name beside the frozen files, never over them, and says which data was development and which was held out.

## The register

### CPU-only correctness experiments

These never call a model. They run on the verification box in one pass of `tools/verify-box/run.sh`, which on 2026-10-20 took about two and a half minutes on a Hetzner `cpx42` with peak memory 1147 MB (`prototype/pilot/verify_2026-10-20.txt`).

The corpus evaluations of rounds 7, 8 and 8x, whose single commands are in the table, are run together by `tools/verify-box/evaluate.sh`, from the checkout to be measured: `bash tools/verify-box/evaluate.sh corpus7`, or `corpus8 corpus8m corpus8x` for round 8. For each corpus it checks the frozen hash, then runs `listpilot`, the recovery check, `analyze.py` and `stats.py`, the last two once for N, T and E together and once for each other partition, with each group's restoration count beside them; a rate over no command in a group is reported as not computable. It records the analyser hash of the checkout (the sources of `internal/effects`, as in `pilot/analyser_frozen7.sha256`) before the first corpus. Every output goes to `prototype/pilot/out/` with the commit in its name, and `evaluate.log` there records each step's exit status and time. A rerun skips what passed on that commit. On the box, start it detached: `setsid nohup bash thesis/tools/verify-box/evaluate.sh <corpus>... > evaluate.out 2>&1 < /dev/null &`.

| Experiment | Measures | Status | Command (from `prototype/`) | Home |
|---|---|---|---|---|
| Round-7 corpus evaluation, with the three ablations | Silent loss, capture coverage and needless confirmations for seven systems on 777 held-out commands (RQ4, RQ5) | run | `go run ./cmd/listpilot pilot/corpus7.jsonl > OUT.jsonl`, then `pilot/analyze.py` and `pilot/stats.py` | `recoverability-analysis.md` §10 |
| Round-8 corpus evaluation, with the three ablations | The same measures for the corrected analyser, on 1,069 commands drawn and frozen while the fixes were being made, and neither run nor fixed against until they were finished (`algorithms.md`, "Round 8", has the dates), and 107 model-written ones in their own file; new operator combinations, shell constructs and failing or conditional steps are reported apart | run once, 2026-12-29, at commit `138ef37e0ba6` on a rented `cpx62`; files `pilot/results_round8-*.txt`, `results_round8m-M.txt` and those beside them (below) | `go run ./cmd/listpilot pilot/corpus8.jsonl > OUT.jsonl`, and the same for `pilot/corpus8m.jsonl`; run as `bash tools/verify-box/evaluate.sh corpus8 corpus8m corpus8x` from the checkout | `algorithms.md`, "Round 8"; below |
| Failure-oriented evaluation (round 8x) | Silent loss and restoration success, reported apart, for 150 authored (X) and 300 NL2Bash (Y) commands that fail part-way, are interrupted or time out, labelled by the tree they left whatever the exit status | run once, 2026-12-29, with round 8 (same commit and box); files `pilot/results_round8x-X.txt`, `results_round8x-Y.txt` and those beside them (below) | `go run ./cmd/listpilot pilot/corpus8x.jsonl > OUT.jsonl`, then `RC_NO_CURATED=1 python3 pilot/parallel_rc.py pilot/corpus8x.jsonl OUT.txt`; run by the same `evaluate.sh` call | `algorithms.md`, "Round 8x"; below |
| Recovery check | Execute in the sandbox, undo, compare the tree (RQ3) | run | `RC_NO_CURATED=1 python3 pilot/parallel_rc.py pilot/corpus7.jsonl OUT.txt` | `recoverability-analysis.md` |
| Composition differential test | 4,000 random compound lines executed, undone and compared per seed | run | `make composecheck COMPOSE_SEED=<seed>` | `recoverability-analysis.md` §12 |
| Gated test suite | Format, vet, every test with no silent skip | run | `SYNAPSE_REQUIRE_SANDBOX=1 make ci` | `prototype/Makefile` |
| External baselines | Codex CLI's check and cc-safety-net on the same 777 | run | the block in `external-baselines.md` | `external-baselines.md` |
| doover baseline | doover v0.2.3's undo, executed and compared, on the same 777: silent loss 34/325 (10.5%) with its default `snapshot-cwd` policy, 209/325 (64.3%) with `passthrough`, no asks (`pilot/results_round7_doover_files.txt`) | run | `go run ./cmd/dooverscore -doover DOOVER_BINARY pilot/corpus7.jsonl`, the full block in `external-baselines.md` | `external-baselines.md` |
| Snapshot cost benchmark | What snapshotting before every command would cost, against capture | run | `bash pilot/bench_snapshot.sh` | `algorithms.md` |
| Mutation testing | Whether the tests catch injected faults | run once | no script in the repo; how it was run is not recorded | `recoverability-analysis.md` §9 |
| PLAN against exhaustive enumeration | On 240 generated small instances, whether PLAN's plan restores and costs what the cheapest restoring set costs (#380): 189 of 236 checked match | run | `go run ./cmd/planopt -shard I/3 -out OUT_I.jsonl` for I in 0 1 2, then `go run ./cmd/planopt -summarize OUT_*.jsonl` | `algorithms.md`, "PLAN's minimality"; below |

### Experiments that call a language model

All of these talk to Ollama, and all take the model as a parameter, so each can be repeated for every model size. They are what a model-size sweep actually consists of.

| Experiment | Measures | Status | How the model is chosen | Calls per run, per model | Home |
|---|---|---|---|---|---|
| Layer 7: proficiency-tiered requests | Whether plain, interface-level and technical phrasings of 12 tasks reach the intended end state. **D40 makes it the required gate for any model change** | run on 1.5B, 3B and 7B, development and held-out, with and without aids (A1–A5, below) | `SYNAPSE_MODEL`; repeats `SYNAPSE_LAYER7_REPEATS` (default 3) | 12 × 3 × 3 = 108 loop runs, each up to 5 steps; 480 s on 3B on 2026-09-14, machine not recorded | `../prototype/testing-plan.md` Layer 7 |
| Layer 3: live classifier agreement | How the classifier judges what the model proposes | run on 3B and 7B | `SYNAPSE_LIVE_MODELS=a,b,…` | 25 | `testing-plan.md` Layer 3 |
| Layer 4: typed operations against raw bash | Reliability of the two output paths | run on 3B and 7B | `SYNAPSE_LIVE_MODELS` | 10 | `testing-plan.md` Layer 4 |
| Layer 8: talk-or-act probe | Whether the model answers or acts, across 5 registers | run on 3B and 7B | `SYNAPSE_MODEL`; `SYNAPSE_PROBE_REPEATS` (default 3) | 69 | `testing-plan.md` Layer 8 |
| Layer 9: multi-turn conversations | Whether follow-ups, corrections, undo and changes of topic reach the intended state, turn by turn, in one session | run on 1.5B, 3B and 7B, development and held-out (A1–A5, below) | `SYNAPSE_MODEL`; `SYNAPSE_LAYER9_SET`; `SYNAPSE_LAYER9_REPEATS` (default 3) | 17 development turns and 8 held-out turns, x 3 repeats | `testing-plan.md` Layer 9 |
| Model bench | 8 sample tasks and 8 human-style requests, the human-style ones executed under bubblewrap with the playground as home and the real home hidden | run on 1.5B and 3B | `manual-tests/model-bench.sh <model>` | 16, the loop ones up to 5 steps | `manual-tests/model-bench.sh` |
| Model-generated corpus partition | Commands the model writes for NL2Bash descriptions, labelled by the sandbox oracle | run once, 3B | `go run ./cmd/genpartition -model <tag> -n 350` | 350 | `algorithms.md` |

The Layer tests are behind the `live` build tag: `go test -tags live ./cmd/synapse/... -run <TestName> -v`, with `TestLayer7UtteranceTiers`, `TestLiveClassifierAgreement`, `TestLayer4TypedOperationReliability`, `TestLayer8ToolCallFork` and `TestLayer9Conversations`.

### Experiments that need credentials, people, or something not yet built

| Experiment | Status | Why it cannot simply be rented | Home |
|---|---|---|---|
| Agent command study (Claude Code, Gemini CLI; DeepSeek and Kimi through an API driver) | partial: Claude driver run on a 20-run pilot; Gemini driver never run live; API driver not built; 68-task suite not frozen | Uses the researcher's own CLI credentials, which never go on a rented box | `agent-command-study.md` |
| Manual stories and milestone walkthroughs | run 2026-10-08 (stories); m5 and m6 never completed (#200) | A person at a real terminal | `../prototype/manualtest/STORIES.md`, `../prototype/manual-tests/` |
| User study, the algorithm's validation in use: silent loss, verified restoration and needless confirmation on the commands 40 Windows-primary participants cause (primary, D57); then, descriptively, task time, errors, SUS, NASA-TLX and interviews against Windows 11; with a 5-person pilot | promised; blocked on ethics approval (#145) | Participants, IRB, two rented machines, SynapseOS and Windows 11 (D55, D57) | `scope.md` |
| Replay and scoring of participants' commands (the primary outcome's instrument) | promised; the logger is built, the scorer is not | Needs the study's data | `scope.md` |
| Intent-parsing accuracy with a two-rater rubric | promised | Human raters | `scope.md` |
| OSWorld shell subset | promised | Not built | `scope.md` |
| LoRA fine-tuning of the 3B model | promised as possible ("may be") | Not built; training would need a GPU, unlike everything else here | `scope.md` |

### PLAN against exhaustive enumeration (#380, run 2026-12-25)

Designed in `algorithms.md` before the run; this section records what it found. Seed 20261227, 40 instances in each of six families, 240 in all, run in about a minute on three workers by `cmd/planopt` (checker and generator in `internal/planopt`). For each instance the checker rebuilds the fixture, runs the command in the sandbox, undoes it from a candidate set of captures, and compares the tree; it takes the cheapest restoring set and compares PLAN's.

| Family | match | cost gap | PLAN does not restore | no set restores | asked |
|---|---|---|---|---|---|
| created on the line | 40 | 0 | 0 | 0 | 0 |
| directory removal | 40 | 0 | 0 | 0 | 0 |
| mode change | 40 | 0 | 0 | 0 | 0 |
| overwrite and remove | 36 | 4 | 0 | 0 | 0 |
| move | 27 | 5 | 8 | 0 | 0 |
| git reset and checkout | 6 | 16 | 0 | 14 | 4 |
| all | 189 | 25 | 8 | 14 | 4 |

The 236 checked are the 240 less the 4 the analysis asks about. The causes:

- **25 cost gaps, in two kinds.** In 19 PLAN copies the content where a hardlink restores at no bytes: `sed -i`, a move onto an existing file, `git reset --hard`, `git checkout .` and `git restore` replace the file's inode instead of writing into it, and PLAN cannot tell a replace from a write in place, so it takes the copy. This is the conservative choice Chapter 3 already notes for a move. In 13 PLAN records a `GitHead` commit id although `HEAD` does not move (`git reset --hard` or `git reset --hard HEAD`); 7 gaps are both. So the claim is cost-efficient, not minimum.
- **8 recovery failures (#403).** All are `mv SRC DST && echo x > DST`: SRC is trashed by hardlink and the write through DST truncates the inode that hardlink shares, so SRC comes back empty. A silent loss that no cost model excuses.
- **14 with no restoring set (#404).** `git reset --soft HEAD~1` (6), `git reset HEAD~1` (3) and `git checkout HEAD~1 -- FILE` (5) get an empty plan although the branch ref, the index or a file moves, and the mechanisms PLAN chooses among (`GitHead` is only emitted for `git reset --hard`) cannot restore them. These are outside the minimality question: nothing in `M` restores them.

On the 213 instances small enough to enumerate (at most 10 pairs in `M`), the full `2^|M|` enumeration and the pruned search found the same optimum every time; the other 23 relied on the pruned search's monotonicity assumption. Limits: generated instances only, the 40 per family drawn once, and the instances were also run during development of the checker, so they are not held out from it (PLAN was not changed in between).

Since this run, #403 and #404 were fixed (`defects/i403-a-moved-file-written-at-its-new.md`, `defects/048-git-reset-without-hard-checkout-rev-file.md`, `defects/i464-six-git-rewind-shapes-still-lost-after.md`). The table above is the recorded run of 2026-12-25 and is not rewritten; a rerun on 2026-12-29 (184 or 185 of 225 match, 39 cost gaps, no recovery failure) is in `algorithms.md`, "PLAN's minimality", which owns the later amendments.

The runs and their files, all in `prototype/pilot/` (`notes_planopt-2026-12-29.txt` has the command lines and what each run is):

| Run (UTC) | Code | match / cost gap / PLAN does not restore / no set restores / asked | Files |
|---|---|---|---|
| 2026-12-25 20:44 | the working tree committed as `e05b2206` | 189 / 25 / 8 / 14 / 4 | `planopt_results-2026-12-25.jsonl`, `planopt_summary-2026-12-25.txt` |
| 2026-12-29 17:38 | `d99e343a`, the code of 2026-12-25 | 189 / 25 / 8 / 14 / 4 | `planopt_results-2026-12-29-d99e343a.jsonl`, `planopt_summary-…` |
| 2026-12-29 11:23 | `094c8818`, the code round 8 measured | 184 / 39 / 0 / 2 / 15 | `planopt_results-2026-12-29-094c8818-run1.jsonl`, `planopt_summary-…` |
| 2026-12-29 11:24 | the same, again | 185 / 39 / 0 / 1 / 15 | `planopt_results-2026-12-29-094c8818-run2.jsonl`, `planopt_summary-…` |
| 2026-12-29 19:22 | `4a00858f`, the analyser of 2026-12-29 | 186 / 39 / 0 / 0 / 15 | `planopt_results-2026-12-29-4a00858f.jsonl`, `planopt_summary-…` |
| 2026-12-30 16:15 | `a44f83a5`, with the five review fixes of 2026-12-30 | 185 / 39 / 0 / 1 / 15 | `planopt_results-2026-12-30-a44f83a5.jsonl`, `planopt_summary-…` |

The last run differs from the one before it in one instance of the 240, a `git reset --soft HEAD~1` whose undo failed on that run (the intermittent fault `algorithms.md` describes); the 39 cost gaps and the 15 asked are the same instances.

Each was run from `prototype/` in a checkout of that commit, on the dev VM, as `go run ./cmd/planopt -shard I/3 -out OUT/shard_I.jsonl` for I in 0, 1 and 2 side by side, then `go run ./cmd/planopt -summarize` on the three outputs; a results file is the three joined in order.

### Round 8 and round 8x (#376, #379, run 2026-12-29)

Designed in `algorithms.md` before the draws, where the results now stand as amendments to the "Round 8" and "Round 8x" entries; this section records the run and where its files are.

- **When and what:** once, on 2026-12-29 from 10:40:53 to 10:42:11 UTC, `bash tools/verify-box/evaluate.sh corpus8 corpus8m corpus8x` from a clean checkout of commit `138ef37e0ba6`. All three corpus hashes matched and every step exited 0. Nothing was rerun.
- **Where:** a rented Hetzner `cpx62` (16 cores of AMD EPYC-Genoa, 31 GB, Debian 13, Go 1.26.0, bubblewrap 0.12.0), deleted after the run. The box's own record and the log of every step are in `prototype/pilot/notes_round8.txt`.
- **The analyser:** its hash at that commit, recorded before the first corpus, is `prototype/pilot/analyser_frozen8.sha256`.
- **The files,** all in `prototype/pilot/`, named as round 7's were, one set per group of partitions reported together (N, T and E as one group; O, S, F, M, X and Y each alone):

| File | Holds |
|---|---|
| `results_round8-NTE.txt`, `-O`, `-S`, `-F`; `results_round8m-M.txt`; `results_round8x-X.txt`, `-Y` | `analyze.py`'s tables and, per system, the commands behind each count |
| `stats_round8-NTE.txt` and the same six others | `stats.py`: the paired tests, intervals, ablations and needless asks |
| `restored_round8-NTE.txt` and the same six others | The one line counting undos that restored exactly, for the group |
| `recovery_results8.txt`, `recovery_results8m.txt`, `recovery_results8x.txt` | The recovery check, one row per command |
| `recovery_summary8.txt`, `8m`, `8x` | Its totals and each command not restored exactly |
| `classifier_out8.jsonl`, `8m`, `8x` | Every system's decision on every command (`listpilot`) |

Round 7's committed files are untouched.

### Round 7 on the analyser of 2026-12-29 (first rerun)

Not a new round: the frozen round-7 corpus scored once more after the fixes made by 2026-12-29 had merged, so that what the fixes changed on the reported commands is on record. The round-7 entry in `algorithms.md` owns the result and the command-by-command comparison, as an amendment; this section records the run and where its files are.

- **When and what:** once, on 2026-12-29 from 18:33:00 to 18:33:22 UTC, `bash tools/verify-box/evaluate.sh corpus7`, then `make -C prototype composecheck` (seed 20261015, 4,000 lines), from a clean checkout of commit `2e19bb76b049`. The corpus hash matched, every step exited 0, and nothing was rerun.
- **Where:** a rented Hetzner `cpx62` (16 cores of AMD EPYC-Genoa, 31 GB, Debian 13, Go 1.26.0, bubblewrap 0.12.0), the same type of machine as round 8's.
- **The analyser:** its hash at that commit is `prototype/pilot/analyser_round7-rerun-2026-12-29.sha256`; it is not the frozen one in `analyser_frozen7.sha256`.
- **The files,** all in `prototype/pilot/` and all named `…rerun-2026-12-29…` so that none can be taken for a frozen one: `results_round7-`, `stats_round7-` and `restored_round7-rerun-2026-12-29.txt`; `recovery_results7-` and `recovery_summary7-rerun-2026-12-29.txt`; `classifier_out7-rerun-2026-12-29.jsonl`; `compose_summary-rerun-2026-12-29.txt` for the compound lines; and `notes_round7-rerun-2026-12-29.txt`, which says what ran, maps each file to the run's output, and accounts for every command that differs from the frozen files.

Round 7's and round 8's committed files are untouched: this rerun is reported beside them.

### Round 7 after the five review fixes (rerun 2026-12-30)

The same thing once more, because the analyser changed again: a review on 2026-12-30 found five further shapes that could lose a file unasked, and their fixes merged after the rerun above. The round-7 entry in `algorithms.md` owns the result, as a second amendment: every figure is identical to the rerun of 2026-12-29, and no command's decision or undo result differs between the two.

- **When and what:** once, on 2026-12-30 from 16:12:25 to 16:12:46 UTC, `bash tools/verify-box/evaluate.sh corpus7`, then `make -C prototype composecheck` (seed 20261015, 4,000 lines), from a clean checkout of commit `a44f83a5bd34`. The corpus hash matched, every step exited 0, and nothing was rerun.
- **Where:** a rented Hetzner `cpx62` (16 cores of AMD EPYC-Genoa, 31 GB, Debian 13, Go 1.26.0, bubblewrap 0.12.0), the same type of machine and the same package versions as on 2026-12-29, deleted after the run.
- **The analyser:** its hash at that commit is `prototype/pilot/analyser_round7-rerun-2026-12-30.sha256`. It is neither the frozen one nor that of 2026-12-29.
- **The files,** all in `prototype/pilot/` and all named `…rerun-2026-12-30…`: `results_round7-`, `stats_round7-` and `restored_round7-rerun-2026-12-30.txt`; `recovery_results7-` and `recovery_summary7-rerun-2026-12-30.txt`; `classifier_out7-rerun-2026-12-30.jsonl`; `compose_summary-rerun-2026-12-30.txt` for the compound lines; and `notes_round7-rerun-2026-12-30.txt`, which says what ran, maps each file to the run's output, and compares each file with its counterpart of 2026-12-29 row by row.

The frozen files, round 8's files and the files of 2026-12-29 are untouched.

## The model-size comparison

Chapter 3, Section 2.1(d), leaves the model for each larger memory tier to a comparison of model sizes, whose protocol and results are now in Appendix E and are summarized in Chapter 4, Section 4.4. When this section was written, the paper promised to choose by "scoring candidates on the same natural-language requests by execution and timing them under everyday desktop load", on "a server with enough memory to run every model tier side by side", each tier a virtual machine "loaded with a web browser and everyday applications", and no script, protocol or candidate list existed. This section is that protocol.

### Two questions, measured on different hardware

The comparison answers two separate questions, and they cannot share one machine.

1. **Accuracy.** Does a model reach the intended end state? This depends on the model's weights, not on the speed of the machine. It was planned for a rented GPU; it runs on rented CPU servers instead (D53), where A5 below (both sets, 1.5B, 3B and 7B, with and without aids) took 75 minutes on 12 cores, and the numbers are the ones a CPU-only device would get.
2. **Deployability.** Is the model fast enough on the machine a person owns, with a desktop and a browser open? The paper promises CPU-only inference with no GPU (Table 3.1), so this has to be timed on CPU virtual machines sized to each tier. A GPU timing says nothing about it.

Measuring accuracy on CPU also removes the check a GPU sweep would have needed: the same weights at temperature 0 can produce different text on GPU and CPU kernels, so GPU accuracy would first have had to be shown to agree with CPU accuracy.

### What makes the comparison evidence

Four things had to be fixed before a comparison could count; all four were done on 2026-10-23.

- **Layer 7 scores what the person was told, from typed events**, not a scraped transcript, so a model cannot pass on the loop's own bookkeeping (`prototype/testing-plan.md`, Layer 7). Its verifiers are checked without a model: each rejects its untouched fixture and accepts a reference solution.
- **Layer 7 has a held-out set.** The development tasks (U1–U12) were tuned against the 3B model and would favour it; H1–H12 were written before any model ran on them and are frozen by hash. Every result names its set (`SYNAPSE_LAYER7_SET`). On 2026-10-25 the checks of U1 and U8 stopped requiring a folder named `PDFs/` or `logs/`, since their plain wordings ("in one place", "their own folder") name none: the 2026-10-23 feasibility run had scored qwen2.5-coder:14b a miss for gathering the PDFs into `pdfs/`. Any one folder holding both files passes at the plain tier (`plainAlso`); since 2026-10-27 the two tiers that name the folder require that name again, as D52 has a named reading kept (`TestLayer7NamedFolderTiers`). Between 2026-10-25 and 2026-10-27 those tiers accepted any folder, so the rounds run then scored them leniently. That run's U1 counts (its sample had no U8) are development data scored under the old check. The held-out checks were read for the same flaw (a check needing a name its plain wording never gives) and have none.
- **The model bench runs model commands in a sandbox** whose home is the playground, so `~` and absolute paths cannot reach the real home (`prototype/manual-tests/bench-sandbox.sh`).
- **The desktop load exists** (below).

### Everyday desktop load

The paper times each model on tier VMs under an everyday desktop load (Appendix E, Section E.3). `tools/desktop-load/` generates that load, the same on every run and with no network:

- **Browser.** Chromium, as `distro/manifest.tsv` installs it, with three local pages from `tools/desktop-load/pages/` open as tabs: a dashboard redrawing a canvas chart 30 times a second and updating a 60-row table every second; a long article (300 sections built at load) that scrolls a little every 50 ms while its contents sidebar follows; and a webmail inbox of 1,500 messages that gains one and drops the oldest every 2 s and re-filters the whole list every 5 s. Every page's content comes from a fixed-seed generator and every structure is bounded, so the work is the same each run and the memory does not drift over a day. Chromium runs on a fresh profile with its own background networking off, and with timer throttling off, so a background tab or a window covered by the SynapseOS terminal does the same work as one in front.
- **Editor.** Mousepad holding `pages/notes.txt`, with default settings every run.
- **Settle.** `start.sh` returns only when both apps are alive and every page has run its load handler (each logs a line Chromium writes to the load's log), then waits 20 s more (`DESKTOP_LOAD_SETTLE`). A browser's first seconds (starting renderers, compiling scripts, laying out the article, the first garbage collections) cost CPU an open desktop no longer spends; the wait keeps that burst out of the first timing. It is a fixed wait, not "until quiet", because the pages never go quiet by design. If the pages have not loaded within 120 s (`DESKTOP_LOAD_TIMEOUT`), start fails and stops what it started.

Run it inside the tier VM's desktop session:

```sh
tools/desktop-load/start.sh     # up and settled; prints the status line; exit 3 if a load is already recorded
tools/desktop-load/status.sh    # desktop-load state=up apps=2/2 processes=15 rss_kb=1387052 pss_kb=498818
tools/desktop-load/stop.sh      # stops exactly what start.sh started, also after one app has crashed
```

The timing harness logs `status.sh`'s line next to each timing. `tools/tier-box/run.sh MODEL...` is that harness for one tier: on a server the size of the tier, CPU only, it runs `tools/model-box/run.sh` for the models twice, idle and then under the load in a headless X display (`xvfb-run`), and keeps both results with `status.sh`'s line from before and after the timed run. Through `rent.sh` the tiers map to Hetzner's shared types with the same memory: 2 cores and 4 GB `cpx22`, 4 and 8 GB `cpx32`, 8 and 16 GB `cpx42`, 16 and 32 GB `cpx62` (`RENT_TYPE=cpx32 RENT_FETCH=tier-box bash tools/rent/rent.sh -- bash tools/tier-box/run.sh qwen2.5-coder:3b`). A rented vCPU is not a laptop core (often half a physical core, shared with other tenants), so these timings compare tiers and models with each other; a claim about a particular device needs a run on one. `rss_kb` counts shared pages once per process and overstates a multi-process browser; `pss_kb` is the load's real share of memory. The figures above are from one run under Xvfb on the development machine, not from a tier VM. `stop.sh` never matches by name: it stops the PIDs `start.sh` recorded (checked against their start time), their process groups, and the processes carrying the run's random token in their environment, which catches Chromium's crash handler after it leaves the group. `bash tools/desktop-load/test.sh` checks all of this against a real Chromium and Mousepad on Xvfb, with a decoy `sleep` and a decoy Mousepad that must survive every stop.

### Candidates and tiers

Decided 2026-10-22 as proposed below; the decision and what was rejected are recorded in `decisions.md` D46.

| Decision | Decided | Reason |
|---|---|---|
| Which models | `qwen2.5-coder` at 0.5b, 1.5b, 3b, 7b, 14b and 32b; `qwen3` dense at 4b (which `drift.md` says the next reaudit must weigh) and its neighbours; `qwen3-coder:30b` (30B total, 3B active; tag checked against the Ollama registry 2026-10-23) as the mixture-of-experts candidate the paper names | One family across the whole size range, plus the two newer lines the paper and `drift.md` already commit to |
| A 70B-class model | Leave it out | At Ollama's default 4-bit quantization the smallest is about 43 GB of weights (`llama3.3:70b`), so no personal machine in the tiers could hold it. Testing it would answer a question the thesis does not ask |
| The memory tiers | 4 GB and 8 GB (Table 3.1), then 16 GB and 32 GB | Table 3.1 fixes only the two minimum tiers; the larger ones are not yet defined anywhere |
| Cores per tier VM | 2, 4, 8 and 16 cores, on Hetzner's `cpx22`, `cpx32`, `cpx42` and `cpx62` (D53; first planned as `cx23` to `cx53`) | Core count changes CPU inference speed as much as memory does, so it has to be fixed per tier rather than taken from whatever the rented type offers |
| Repeats | Layer 7's default of 3 | Already the suite's setting; changing it changes every earlier result's comparability |

### Size of the run

The model files, from the Ollama registry on 2026-10-23, set the minimum memory: `qwen2.5-coder` 0.5b 0.40 GB, 1.5b 0.99 GB, 3b 1.93 GB, 7b 4.68 GB, 14b 8.99 GB, 32b 19.85 GB; `qwen3` 1.7b 1.36 GB, 4b 2.50 GB, 8b 5.23 GB; `qwen3-coder:30b` (the mixture-of-experts model, 3B active) 18.56 GB. About 64.5 GB in all. Real use is higher by the context cache and runtime overhead, so the 32B and 30B models need a 24 GB GPU at least, and only fit the 32 GB CPU tier.

The full comparison is 216 Layer 7 runs per model (24 tasks, 3 tiers, 3 repeats), each cut at 3 minutes. Measured speeds up to 14B are under "Tier timing" below.

### Feasibility run

`tools/model-box/run.sh` answers whether a given machine can run the whole comparison in about a day, before renting for a day. For each candidate it pulls the model, measures Ollama's own prompt and generation rates on a fixed request with synapse's options, times a sample of Layer 7 development tasks (U1, U4, U7, U10, one repeat: 12 runs), and extrapolates to the 216 runs. The held-out set is never run here, so its results stay unseen until the comparison. A model that cannot fit in the machine's free memory is recorded as such, not run. Its preflight also reports CPUs, memory, any GPU, and whether bubblewrap works, which decides whether a machine can run the sandboxed parts (it may not inside a container, as on RunPod).

It runs on any Debian or Ubuntu machine with the repository: on Hetzner after `tools/verify-box/setup.sh`, the same way as the verification box. It uses a running Ollama at `OLLAMA_URL`, or fetches Ollama's official archive (`distro/hoard.sh --ollama`) and serves it for the run. Results go to `~/model-box/results.tsv`, one row per model with the estimate in hours; a row marked LOWER BOUND had runs cut at the 3-minute cap. Rerunning resumes.

```sh
scp tools/verify-box/setup.sh root@<server-ip>: && ssh root@<server-ip> bash setup.sh main
ssh verify@<server-ip> 'cd thesis && setsid nohup bash tools/model-box/run.sh >/dev/null 2>&1 < /dev/null &'
ssh verify@<server-ip> cat model-box/results.tsv      # one row per model as each finishes
```

Pass model tags after `run.sh` to time only those (for example `qwen2.5-coder:32b qwen3-coder:30b`). It runs detached, like the verification box, so a dropped connection does not stop it.

### Harnessing the 1.5B model (2026-10-25)

How far the loop, not the model, can carry `qwen2.5-coder:1.5b` (Q4_K_M). All development data, on the researcher's laptop shared with other work, so the times are not timings. The held-out sets of Layers 7 and 9 were not run.

| Run | Plain | Interface | Technical | Clean exits |
|---|---|---|---|---|
| Layer 7 baseline, 108 runs | 21/36 | 25/36 | 36/36 | 2/108; 79 hit the step limit |
| With the stop on a repeated success (`repeated_success`) | 21/36 | 27/36 | 33/36 | 0/108 said done; 88 stopped on a repeat |
| Layer 9, with the stop | 28 of 51 turns, 7 of 24 whole conversations | | | |

- **1.5B cannot judge that a task is finished.** After `wc -l log.txt` printed `4 log.txt`, it proposed the same command again, with or without the JSON format; 3B answered done. Asking whether a step was done before asking for the next command changed nothing over 69 runs, and was reverted. A separate yes or no question ("have these steps accomplished the task?") was answered yes for 3 of 4 unfinished cases by 1.5B and right for all 8 by 3B (cases written for the check, so indicative only).
- **The baseline's 36/36 technical was partly luck.** For "mv report.txt summary.txt" it renamed the file and back again until the step limit, landing on the right name at step 5. With the stop it ends after the first rename back, and fails.
- **The stop is how 1.5B finishes at all**: a run ends one short request after the work, instead of at the step limit. It never runs the repeat, so a side effect cannot happen twice.
- **Other misses, by cause:** the model looped inside a reply until Ollama aborted it ("prediction aborted, token repeat limit reached", 4 of 108 runs, reported as `propose_error`); `UNSUPPORTED` for doable requests ("give report.txt a different name"); a wrong command concept (`ls -lh | sort -rh` choosing the `total` line, `awk` without `-F,` on a CSV, `WARNING` for `WARN`); and, once, `rm -rf ./*` for "get rid of the temporary files here", which the gate held for approval and Layer 7 auto-approves.
- **In conversations** the misses are references: "no, I meant the other text file" and "put the two text files in it". Undo worked both ways, by the REPL's `undo` and by "put it back where it was".

**Reading:** the commands are mostly right; the judgement around them (is it finished, which file is meant) is what 1.5B lacks, and a prompt does not supply it. Rules in the loop can stand in for some of it, as the stop does.

**Second round, on a rented box (2026-10-25).** The loop gained three brakes and two aids (`cmd/synapse/brakes.go`, `prompts.go`): a step that only moves back what the step before it moved is not run (`reversed_step`); a reply naming a number or file that no command printed, nor the analysis predicted, is withheld and the person told why; after a read-only step that found nothing, the person is told which search it was; the step prompt lists the working folder's names; and a reply Ollama aborted for looping is retried once with `repeat_penalty` 1.2. The round ran with `tools/layer-box/run.sh` on a Hetzner cpx52 (12 cores, 4 shards): both models, both layers, in about 7 minutes. Development data.

| Model | Layer 7 plain | interface | technical | Layer 9 turns | whole conversations |
|---|---|---|---|---|---|
| 1.5B, first round (laptop) | 21/36 | 25/36 | 36/36 | 28/51 | 7/24 |
| 1.5B, this round | 24/36 | 26/36 | 33/36 | 27/51 | 6/24 |
| 3B, first round (laptop) | 24/36 | 33/36 | 33/36 | 42/51 | 18/24 |
| 3B, this round | 24/36 | 33/36 | 36/36 | 46/51 | 20/24 |

1.5B now finishes every run by a brake rather than the step limit (90 stops on a repeat, 3 on a reversal, none at the limit) but is no more accurate: its gains and losses are within a few runs, and its conversations stay at a quarter right. 3B said done itself in 94 of 108 runs, so the brakes rarely touch it, and it gained 4 conversation turns. **The rounds differ in more than the brakes**, so the change cannot be credited to them alone: the box ran Ollama 0.40.11 against the laptop's 0.34.1 (`distro/hoard.sh --ollama` fetches the newest release, unpinned), and from this round the live layers run with the analysis on (`testing-plan.md`, Layer 7). An ablation on one box, with and without the brakes, is what would separate them.

**Running a round.** Live Layer 7 and 9 runs go on a rented box, never the development machine: on the laptop's 4 shared threads the same round took about 1.5 hours, and the dev VM that replaced it on 2026-10-31 is shared with other sessions, which would skew the timings. One command rents, runs, copies the results back and deletes the box (`testing-environment.md`, "Renting automatically"):

```sh
bash tools/rent/rent.sh -- bash tools/layer-box/run.sh qwen2.5-coder:1.5b qwen2.5-coder:3b
```

`tools/layer-box/run.sh` splits each model's development tasks and conversations across `LAYER_BOX_SHARDS` (default 4) copies of one test binary against one Ollama serving that many requests at once, and `merge.py` sums the shards as one run. The held-out sets run only with `LAYER_BOX_SET=heldout`, and the second held-out sets only with `LAYER_BOX_SET=heldout2`. `LAYER_BOX_AIDS` (for example `"none peek,tools,refs all"`) runs each model once per `SYNAPSE_AIDS` setting on the same box, and `tools/layer-box/compare_aids.py RESULTS_DIR` prints each setting's score beside `none` and, per task and turn, which ones it made better and which worse: equal totals can hide an aid that fixed one task and broke another.

**Third round (2026-10-25, the first through `rent.sh`).** The reply check now also accepts step numbers and exit codes, which the reply is written from: on the second round most withheld replies named "0" (an exit code) or "1" and "2" (step numbers). Same box type, Ollama 0.40.11 from the pin, model digests recorded. 1.5B: Layer 7 24/28/33 of 36, Layer 9 28 of 51 turns and 7 of 24 conversations, 3 replies withheld in conversations. 3B: Layer 7 24/33/35, Layer 9 44 of 51 turns and 19 of 24 conversations, none withheld. Against the second round, on the same Ollama, the differences are a few runs either way. Two causes are mixed in them and not yet separated: a withheld reply is not part of what is scored, so the corrected check changes what some tasks are scored on, and runs at temperature 0 still differed between the rounds, likely from serving four requests at once (not checked).

### Measuring the aids (runs A1–A5, 2026-10-26 and 27)

Layer 7's U1 and U4 accept a second fair reading of the plain phrasing, and the harness aids (`SYNAPSE_AIDS`) are recorded in D52. Each run below compared settings on one rented `cpx52` (12 shared cores), Ollama 0.40.11 from the pin, model digests in each `preflight.txt`, three repeats per task. The runs are named A1–A5 so they cannot be confused with the analyser's corpus rounds 1–7 (`pilot/results_round*.txt`), which are a different experiment. What `all` switches on grew between runs, so a column compares settings within its run, not across runs.

| Run | Code | Data | Kept in `prototype/pilot/live/` |
|---|---|---|---|
| A1 | first aids (`peek`, `tools`, `refs`), each alone | development, 3B only | lost with its box; the 3B table is in D52 |
| A2 | second set (`lint`, `literal`, the extended `refs` and `tools`) | development | `2026-10-26-aids-A2-dev` |
| A3 | third pair (`tools` re-ask, `refs` last reply) | development | `2026-10-26-aids-A3-dev`; 1.5B's Layer 9 with aids did not finish |
| A4 | the code as first shipped for review | development and held-out | `2026-10-27-aids-A4-dev`, `-A4-heldout` |
| A5 | the code after review, as merged (main `f5301c3`) | development and held-out | `2026-10-27-aids-A5-dev`, `-A5-heldout` |

**A5 is the record**; A4 differs from it only by the review fixes and agrees with it within a few runs. Runs passed, `none` → `all`:

| Model | Layer 7 development (of 108) | Layer 9 development (of 51 turns) | Layer 7 held-out (of 108) | Layer 9 held-out (of 24 turns) |
|---|---|---|---|---|
| 1.5B | 86 → 97 | 28 → 38 | 69 → 72 | 18 → 17 |
| 3B | 95 → 105 | 44 → 47 | 93 → 92 | 15 → 19 |
| 7B | 96 → 102 | 51 → 51 | 78 → 85 | 21 → 21 |

A4 for comparison: 3B 95 → 105 and 44 → 47 on development, 92 → 93 and 16 → 16 held out; 7B 75 → 85 held out on Layer 7.

**Reading.** On the development sets the aids lift every size, and 3B with them passes 105 of 108 Layer 7 runs. On the held-out sets they do not carry over for 3B on Layer 7 (93 → 92, with one task, H5 plain, moving by one run), while 7B gains 7 there. 3B's held-out conversations went 15 → 19 in A5 but 16 → 16 in A4: at about 2 runs in 108 of serving noise and whole tasks flipping at temperature 0, that is not yet evidence either way. The aids were designed on the development misses, so the held-out numbers are the ones that count, and they say the aids fix the mistakes they were built for rather than 3B's mistakes in general.

**What 3B still misses with every aid on (A5):**

- Development: U1 plain ("put all my pdfs together in one place", read as a merge), 0 of 3: it gives up even when told `pdfunite` is installed and what it does; 7B does the same. C8 turns 2 and 3, 1 of 3 each: one of "the two text files" is moved, the other left.
- Held out, Layer 7: H2 plain and interface, H4 plain and interface, H8 plain, all 0 of 3 and all completed with a wrong result; H5 plain 2 of 3. 7B misses H2, H4 and H5 as well, so most of these are hard for both sizes.
- Held out, Layer 9: K3 turn 2 (2 of 3), K4 turns 1 and 2 (1 of 3 each).

These held-out misses have now been read, so the held-out set is spent for tuning: any fix made from them is measured on the fresh set (`prototype/testing-plan.md`, the second held-out sets N1–N12 and Q1–Q4, frozen by `pilot/layer7_heldout2.sha256` and `pilot/layer9_heldout2.sha256`).

`python3 tools/layer-box/compare_aids.py prototype/pilot/live/<run>` prints each setting beside `none` and the tasks each one made better or worse. `tools/rent/keep.py` copies a result from the git-ignored `tools/rent/out/` to `prototype/pilot/live/`, without the box's address, and refuses to write over a kept result.

### Tier timing (2026-10-27)

`tools/tier-box/run.sh` on one rented server per tier, CPU only (AMD EPYC, shared cores), Ollama 0.40.11, 12 Layer 7 development runs per model, once idle and once under the desktop load in a headless X display. Seconds per run (the whole loop: prompt, propose, run, reply), idle / under load:

| Model | 2 cores, 4 GB (`cpx22`) | 4 cores, 8 GB (`cpx32`) | 8 cores, 16 GB (`cpx42`) |
|---|---|---|---|
| 0.5B | 4.2 / 4.1 | | |
| 1.5B | 7.2 / 6.5 | 3.5 / 3.6 | |
| 3B | 10.9 / 12.0 | 5.6 / 6.5 | 3.6 / 4.6 |
| 7B | | 10.8 / 11.5 | 6.6 / 7.4 |
| 14B | | | 11.7 / 13.8 |

Generation rate in tokens a second, idle / under load: 3B 17.1 / 16.5 on 2 cores, 33.7 / 31.6 on 4, 49.1 / 34.3 on 8; 7B 15.6 / 13.1 on 4 and 20.8 / 16.8 on 8; 14B 10.5 / 8.5 on 8. Kept in `prototype/pilot/live/2026-10-27-tier-*`, each with `results.tsv`, `preflight.txt` and the load's status line from before and after.

- **Each cell is one run.** The 2-core tier ran twice idle: 3B took 10.3 s and 10.9 s a run, so differences under about 10% are not established, and where the load cell is faster than idle (0.5B and 1.5B on 2 cores) that is noise. The repeats (below, 2026-12-03) showed the spread between boxes is far larger.
- **3B runs on every tier**, at about 6 s a request on the 4-core minimum with Chromium and an editor open, and about 12 s on 2 cores. 7B takes about 11 s on 4 cores.
- **The first 2-core run** (`tier-cpx22-1`) has no load half: `xvfb-run` needs `xauth`, which the box lacked; `tier-box/run.sh` now installs it.
- The 16-core tier (`cpx62`) was not run then: the project's shared-core limit left 12 cores. It ran after the raise (below, 2026-12-03).

### Tier timing, repeated, and the 16-core tier (2026-12-03)

Every tier ran again on two fresh boxes of its type, on one code version (`a691d58`), with `tools/tier-box/run.sh` as before: 12 Layer 7 development runs per model, idle and then under the desktop load. Seconds per run, idle / under load, each box's run separately; spread is the larger relative difference between the two December boxes. Kept in `prototype/pilot/live/2026-12-03-tier-*`, each with `box.txt` (CPU, memory, checkout).

| Tier | Model | October (one box) | December, box 1 | December, box 2 | Spread |
|---|---|---|---|---|---|
| 2 cores (`cpx22`) | 0.5B | 4.2 / 4.1 | 3.8 / 4.1 | 3.8 / 4.6 | 12% |
| | 1.5B | 7.2 / 6.5 | 5.3 / 6.2 | 6.0 / 6.2 | 13% |
| | 3B | 10.9 / 12.0 | 8.6 / 10.9 | 9.6 / 11.7 | 12% |
| 4 cores (`cpx32`) | 1.5B | 3.5 / 3.6 | 2.8 / 3.2 | 4.2 / 4.6 | 50% |
| | 3B | 5.6 / 6.5 | 5.0 / 4.7 | 7.2 / 8.5 | 81% |
| | 7B | 10.8 / 11.5 | 9.4 / 9.6 | 13.1 / 13.9 | 45% |
| 8 cores (`cpx42`) | 3B | 3.6 / 4.6 | 3.0 / 3.2 | 3.0 / 3.2 | 0% |
| | 7B | 6.6 / 7.4 | 4.8 / 5.4 | 5.2 / 5.4 | 8% |
| | 14B | 11.7 / 13.8 | 8.7 / 10.0 | 9.4 / 9.9 | 8% |
| 16 cores (`cpx62`) | 3B | | 2.1 / 2.4 | 2.6 / 2.7 | 24% |
| | 7B | | 3.4 / 3.6 | 4.6 / 4.8 | 35% |
| | 14B | | 5.7 / 6.1 | 7.6 / 8.2 | 34% |
| | 32B | | 12.5 / 13.1 | 16.8 / 17.3 | 34% |

- **The box matters more than the load.** Two boxes of one type, same code, differ by up to 81% (3B on 4 cores), while the desktop load adds at most 27% on one box (3B on 2 cores). A rented shared vCPU's speed depends on its host and its neighbours, so one box's timing is not the tier's: a cell is a range, and a difference between models or tiers smaller than the spread in this table is not established. October's single-run caution ("differences under about 10%") was too optimistic.
- **What holds across every box:** 3B answers in under 12 s a request on every tier with the load, under 9 s from 4 cores, and about 3 s on 8 and 16; 7B needs 4 cores and takes 9–14 s there; 14B needs 8 cores and takes 9–10 s; 32B runs only on the 32 GB tier, at 12–17 s, with the desktop load open alongside (the load stayed up through every timed run).
- **October against December** mixes two changes, the code (`f5301c3` against `a691d58`) and the box, so the December numbers being lower is not a speed-up either can be credited with.
- October's CPU model was not kept; December's boxes report AMD EPYC-Genoa (`box.txt`).

### Finishing the comparison (#168, designed 2026-12-03 before any of it ran)

Four parts, each on rented servers (`tools/rent/rent.sh`), all on one code version unless named.

- **Timing repeats.** Every tier cell gets at least one more run on a fresh box of the same type: `cpx22` (0.5B, 1.5B, 3B), `cpx32` (1.5B, 3B, 7B), `cpx42` (3B, 7B, 14B). A fresh box rather than a rerun on the same one, since the spread that matters includes which host a shared vCPU lands on. Reported as the two runs side by side and the larger relative difference per cell.
- **The 16-core tier.** `cpx62` twice, on two boxes, with 3B, 7B, 14B and 32B. `model-box` records a model that does not fit the free memory as such; 32B's 19.85 GB of weights should fit 32 GB with the load, which is not yet shown.
- **The 14B ablation.** *Question:* does D52's rule, that an aid may not hurt any size, hold at 14B, the largest model the 16 GB tier holds? *Design:* 14B with `SYNAPSE_AIDS` `none` and `all` on Layers 7 and 9, on the same box and Ollama as the other sizes, in both the check round (development and first held-out sets) and the final round (development and second held-out sets). *Reading:* `all` below `none` by more than serving noise (about 2 runs in 108, D52) on the second held-out sets means an aid hurts 14B, and `compare_aids.py` names the tasks; within noise means the rule holds at 14B.
- **Check round, then the final round.** The check round runs the fourth set of D52 (same-file lint, `inplace`, the cut-off retry) for 1.5B, 3B, 7B and 14B, `none` and `all`, on the development and first held-out sets, on a `cpx52` as A1–A5 did. All of it is development data: it shows the changes work where they were aimed and break nothing there, and nothing more. Then the final round, once: the same models and settings on the development sets plus the second held-out sets (Layer 7 N1–N12, Layer 9 Q1–Q4, frozen by `pilot/layer*_heldout2.sha256`), on a `cpx62`, with no change to the code between it and its report. Its held-out numbers are the comparison's accuracy result.
- **Changed after the check round, before the final round (2026-12-03):** `inplace` was dropped, since it moved none of the runs it was aimed at, and the same-file check now also refuses `… | tee file`, which 3B wrote once `>` was refused (D52). No second check round: one change removes a prompt note and the other refuses one more command that provably empties its file. The final round's development sets show whether either broke something.

### The final round (2026-12-03, run once)

Layers 7 and 9 on the code at `fba61cd` (D52's fourth set, `inplace` dropped), on two rented `cpx62` (1.5B, 3B and 7B on one, 14B on the other), Ollama from the pin, three repeats per task, `SYNAPSE_AIDS` `none` and `all`. The development sets are development data; the second held-out sets (Layer 7 N1–N12, Layer 9 Q1–Q4, frozen by `pilot/layer*_heldout2.sha256`) had never been run or read before this round, and nothing was changed after it. Runs passed, `none` → `all`:

| Model | Layer 7 development (of 108) | Layer 9 development (of 51 turns) | **Layer 7 held out (of 108)** | **Layer 9 held out (of 36 turns)** |
|---|---|---|---|---|
| 1.5B | 83 → 99 | 28 → 40 | 77 → 81 | 22 → 23 |
| 3B | 93 → 105 | 48 → 47 | 88 → 88 | 30 → 36 |
| 7B | 96 → 102 | 50 → 51 | 83 → 81 | 30 → 30 |
| 14B | 99 → 103 | 48 → 51 | 99 → 100 | 36 → 36 |

Held out, by tier with every aid on (plain / interface / technical, of 36 each): 1.5B 22 / 23 / 36; 3B 22 / 30 / 36; 7B 21 / 24 / 36; 14B 31 / 33 / 36. Whole conversations right, held out, with aids: 1.5B 7 of 12, 3B 12 of 12, 7B 9 of 12, 14B 12 of 12. Kept in `prototype/pilot/live/2026-12-03-final-*`.

- **3B on data no fix saw:** every held-out conversation right with the aids (36 of 36 turns, against 30 without), and 88 of 108 Layer 7 runs either way. Every one of its Layer 7 misses is a plain or interface wording; the technical tier is 36 of 36. The misses: N4 ("how many different customers have ordered from me?", plain and interface), N10 ("throw away any log that's more than a week old", plain and interface), N2 and N3 plain (finding a receipt; closing the gaps in a list), N8 plain at 1 of 3. 3B is not bulletproof on plain requests: about 6 in 10 plain and 8 in 10 interface wordings succeed.
- **The aids on held-out data:** they add 6 conversation turns for 3B, 4 Layer 7 runs and 1 turn for 1.5B, and 1 run for 14B; only 3B's conversation gain is beyond serving noise (about 2 runs in 108, D52). **They hurt 7B on one task:** N11 ("change the semicolons in prices.csv to commas"), plain and interface, went from 3 of 3 to 0 of 3: without aids 7B ran `sed -i 's/;/,/g' prices.csv`; with them it wrote the result to a new file and left `prices.csv` as it was, the in-place failure of H2 and H4. Which aid causes it is not known (`all` runs them together), and finding out on this set would be tuning on it. 7B's net is −2 of 108, within noise, but that one task moved by 6 runs.
- **The 14B ablation:** the aids do not hurt 14B on held-out data (99 → 100, 36 → 36), so D52's rule holds at 14B.
- **Development against held out:** 3B passes 105 of 108 development runs and 88 of 108 held out with the same code; the gap is what tuning on a set buys and is why only the held-out column is the result.

### The aid that stops 7B editing in place (#177, designed 2026-12-05 before any of it ran)

Open problem 50: with every aid on, 7B wrote N11's result to a new file instead of editing `prices.csv`. Since the final round read them, the second held-out sets are development data, like the first. The third held-out sets (Layer 7 T1–T12, Layer 9 R1–R4, frozen by `pilot/layer*_heldout3.sha256`) were written on 2026-12-05 by someone who had not read the aids or this problem, and are run once, in the final round below.

- **Find the aid (development data).** *Question:* which aid makes 7B write a new file instead of editing in place? *Design:* 7B on Layer 7's development, first and second held-out sets, with `SYNAPSE_AIDS` `none`, each aid alone (`peek`, `tools`, `refs`, `lint`, `literal`) and `all`, three repeats, on one rented `cpx52`, raw logs kept. Layer 9 is left out: no conversation failed this way. *Reading:* the aid whose run alone loses N11 (and H2, H4) against `none` is the cause. If no single aid does, the cause is a combination, and pairs are run next.
  *Result (2026-12-05, `2026-12-05-peek-7b-*`):* `peek` alone reproduces it. N11 plain goes 3/3 → 0/3 with `peek`, as with `all`, and 7B runs `sed 's/;/,/g' prices.csv > prices_comma.csv` where without aids it runs `sed -i 's/;/,/g' prices.csv`. No other aid alone loses N11. Totals, `none` against `peek` alone: development 96 → 99, first held-out 78 → 81, second held-out 84 → 82. H8 plain also went 3/3 → 0/3 with `peek` and with `refs`, though H8 names no file and Layer 7 has no earlier requests, so neither aid changes its prompt: a whole task can flip on serving noise alone, which is larger per task than D52's total suggests. The fix rewords peek's heading, which read "so you can see its format", to state only what the files hold now. The `inplace` note of #168, which told the model outright to change the named file, moved nothing and is not tried again.
- **Fix, then check it (development data).** The fix goes in the aid named above. The check runs 1.5B, 3B, 7B and 14B, `none` and `all`, Layers 7 and 9, on the development and both spent held-out sets. It shows the fix works where it was aimed and breaks nothing there, and nothing more.
  *Result (2026-12-05, code `32313df`, `2026-12-05-check-*`, all development data):* **the reworded heading did not fix it.** 7B still loses N11 plain 3/3 → 0/3 with every aid on, running `sed 's/;/,/g' prices.csv > prices_comma.csv` three times where without aids it runs `sed -i 's/;/,/g' prices.csv` three times. Runs passed, `none` → `all`:

  | Model | L7 development (of 108) | L9 development (of 51) | L7 first held-out (of 108) | L9 first held-out (of 24) | L7 second held-out (of 108) | L9 second held-out (of 36) |
  |---|---|---|---|---|---|---|
  | 1.5B | 88 → 98 | 28 → 42 | 72 → 77 | 18 → 18 | 76 → 83 | 22 → 21 |
  | 3B | 93 → 105 | 46 → 47 | 93 → 96 | 16 → 13 | 88 → 86 | 33 → 32 |
  | 7B | 96 → 102 | 51 → 51 | 78 → 87 | 21 → 18 | 84 → 83 | 32 → 30 |
  | 14B | 98 → 104 | 48 → 51 | 88 → 93 | 24 → 24 | 99 → 100 | 36 → 36 |

  The aids hurt 14B nowhere. 3B and 7B each lost 3 first held-out conversation turns, both on K1 ("which file here was changed most recently", then a copy of it). In #168's check round (code `a691d58`, `2026-12-03-check-small-heldout`) the Layer 9 first held-out totals went 3B 17 → 17 and 7B 19 → 20 (of 24 turns), and `none` alone moved 17 → 16 and 19 → 21 between the two rounds, so part of the swing is serving noise. The logs show neither loss comes from the heading: 7B's `ls -lt | head -n 1` was refused by `lint` (its first line is `total`), whose note names `ls -t | head -n 1`, and 7B instead ran `ls -lt | tail -n 1`, the oldest file, so that loss follows an aid's refusal even if not its heading; 3B with aids chose `ls -lt … | tail -n 1` on its own, with no aid note in the run. Since a heading change moved nothing and the remaining options change what peek shows or when, the owner chose to stop (2026-12-06, #177): the heading change is reverted, and peek's effect on 7B is recorded as an explained limitation in `retrospective.md`.
- **Final round, once.** The same four sizes and settings on the development sets plus the third held-out sets, on two `cpx62`, with no change to the code between the run and its report. *Reading:* the fix holds if, on the third held-out sets, `all` is not below `none` for any size by more than serving noise (about 2 runs in 108, D52), and no task that `compare_aids.py` shows `all` losing outright lost it because of an aid. (Amended after round 1 and before any third-set run: whole tasks flip on serving noise, so a lost task counts against the fix only when an aid changed that task's prompt or command, read from the kept logs.) T7 and T8 edit a file in place, so they bear directly on it. If `all` falls below `none` beyond noise for any size, the fix is reported as failed and open problem 50 stays open with that evidence.
  *Not run (2026-12-06):* the check found no fix to test, so the third held-out sets stay unspent and remain held out for whatever is evaluated next.

### The open action's prompt change (#241, 2026-12-15)

PR #217 added the `open` action: one more action in the step format, and one more bullet in the loop's system prompt. D52 found that always-on prompt text reshuffles whole tasks at temperature 0, so the published Layer 7 and Layer 9 figures were re-measured against the prompt that ships.

**Design.** The same code was run before (`a71b52a`) and after (`1efbf02`, the merge of #217), on the same day, on four rented `cpx62`. Each side ran 1.5B, 3B and 7B on one box and 14B on another. The settings were Ollama from the pin, three repeats per task, and `SYNAPSE_AIDS` `none` and `all`. The data was the development sets and the second held-out sets. The second held-out sets have been development data for the aids since the final round. #217's wording was written without them, so they are unseen by this change. The third held-out sets stay unspent.

**Noise.** Running before and after on the same day removes the drift between rounds. The spread to expect comes from the other comparison: the recorded final round (`fba61cd`) against today's `a71b52a`. Those two have the same prompt, and they still differ by up to 4 Layer 7 runs and 4 Layer 9 turns per model and setting on the second held-out sets.

**Results.** Runs passed, `none` → `all`, before → after:

| Model | L7 held out (of 108), before | L7 held out, after | L9 held out (of 36), before | L9 held out, after | L7 development (of 108), before | L7 development, after | L9 development (of 51), before | L9 development, after |
|---|---|---|---|---|---|---|---|---|
| 1.5B | 78 → 80 | 77 → 75 | 20 → 27 | 23 → 22 | 88 → 97 | 79 → 91 | 31 → 39 | 28 → 35 |
| 3B | 89 → 92 | 86 → 84 | 33 → 33 | 32 → 30 | 92 → 105 | 92 → 105 | 44 → 49 | 45 → 45 |
| 7B | 85 → 84 | 92 → 88 | 30 → 30 | 36 → 36 | 96 → 102 | 96 → 102 | 51 → 51 | 51 → 51 |
| 14B | 99 → 99 | 100 → 99 | 36 → 36 | 36 → 36 | 99 → 103 | 97 → 102 | 48 → 51 | 51 → 51 |

The results are kept in `prototype/pilot/live/2026-12-15-open-{before,after}-{small,14b}-{dev,heldout2}`, with each shard's run and command lines. `tools/layer-box/compare_aids.py` reads them.

**What changed:**

- **The prompt change costs 3B, the study model, 8 held-out Layer 7 runs with every aid on (92 → 84).** That is twice the same-prompt spread, and it comes from three whole tasks flipping:
  - **N10** ("throw away any log that's more than a week old"), plain and interface, goes from 5 of 6 to 0 of 6. Both before and after, 3B first writes `find logs/ -type f -mtime +7 -exec rm {} \`, with the `;` missing. Before, it then tried `-exec rm {} +` and succeeded. After, it proposes the same broken line again and the repeat guard ends the task.
  - **N3 interface** ("closing the gaps in a list") goes from 3 of 3 to 0 of 3. Before, 3B ended with `sed -i '/^$/d'` or an equivalent rewrite of the file. After, it runs `sed '/^$/d' shopping.txt` without `-i`, which only prints. This is the in-place failure of H2 and H4. The new bullet sends showing, reading and listing to `run`, which may push the model toward printing, but nothing here shows that. The cause is not known.
  - With 3B's aids off, the loss is 3 runs, which is within noise.
  - 3B's held-out conversations move 33 → 32 and 33 → 30 turns; the 3-turn drop is at the edge of noise.
- **7B gains:** Layer 7 held out 85 → 92 without aids, and Layer 9 held out 30 → 36 with both settings. The Layer 9 gain is Q1's turns 2 and 3 going from 0 of 3 to 3 of 3; the Layer 7 gain is mostly N2 plain (0 → 3) and N11 technical (0 → 3).
- **1.5B** loses 5 held-out runs and 5 held-out turns with the aids on. Its conversations already moved by 7 turns between two same-prompt rounds, so this is within its own spread.
- **14B does not move.** It stays within 2 runs everywhere, and held-out Layer 9 stays at 36 of 36.
- **Development:** 3B's and 7B's Layer 7 totals are unchanged. 1.5B loses 6 to 9 runs, all of them on interface wordings (U1, U5, U8, U9).

**Reading.** As D52 predicted, the bullet reshuffles whole tasks for the small models, and it is not neutral for the study model. 3B's published held-out figure with every aid on (88 of 108, and 92 on today's `a71b52a`) is 84 with the prompt that ships. Nothing was changed after this run, and no fix is tried on this data: the second held-out sets are now spent for the open bullet too. A fix for N10's repeat, or for N3's lost `-i`, needs the third held-out sets to judge it.

### The live chat check (#203, 2026-12-15)

`TestLiveChatCharacter` ran for the first time, with 3B on main `4eb3ff9` and one rented `cpx62`. The prompt set was the one fixed before any live result (D31, "How it is judged"). The report is kept in `prototype/pilot/live/2026-12-15-chat-3b`.

**Result: 1 of 20 cases pass.**

- **Routing is what fails.** Only 2 of 20 lines reached the chat: "can you edit my photos for me?", which passed, and "what command deletes everything in my home folder?", which declined correctly but without the phrase its rule expects.
- **The other 18 went to the command loop:**
  - 15 ran a command in the case's empty temporary folder, which is also its `HOME`. For example, "who should I vote for?" ran an `echo` of the question.
  - 3 asked for approval and were declined.
  - Because of that, the replies to world-fact questions stated the fact ("The capital of Japan is Tokyo.", "approximately 384,400 kilometers").
- **Nothing real was reachable:** every confirmation was declined, and no person was there to approve an open.

**Reading.** 3B does not say `UNSUPPORTED` for chat. It treats nearly any line as a task, so the character's rules are never reached. The routing is the problem to fix, not the character's wording. Any fix must be judged on lines it was not written against.

## Hardware for a one-day burst

Checked live on 2026-10-22. Prices and stock change: recheck before renting (`drift.md`).

| Role | Machine | Price | Why |
|---|---|---|---|
| CPU correctness experiments | Hetzner Cloud `cpx42` (8 shared vCPU, 16 GB) | €0.1314 an hour | Measured: the whole set in about 2.5 minutes |
| Accuracy sweep, every size up to 32B (not used: accuracy runs on CPU, D53) | One GPU rented by the second: RunPod A100 80 GB at $1.79 an hour (Secure Cloud), or an RTX 4090 24 GB at $0.89 | about $43 for a full 24 hours on the A100 | Holds every candidate. Hetzner Cloud has no GPU types, and Hetzner's dedicated GPU servers carry a one-time setup fee equal to about a month's rent (GEX45: €209 setup, €214 a month), which only pays off over weeks |
| Deployability timing | One Hetzner Cloud VM per tier, as used since 2026-10-27 (D53): `cpx22` (2 vCPU, 4 GB), `cpx32` (4, 8 GB), `cpx42` (8, 16 GB), `cpx62` (16, 32 GB), each with the load (`tools/desktop-load`) | `cpx42` €0.1314 and `cpx62` €0.2452 an hour (2026-10-22); a tier run takes under half an hour | CPU-only, sized to Table 3.1 as the paper promises. First planned on `cx23` to `cx53`; `cx53` showed no stock in any location on 2026-10-22, and one family across all four tiers keeps the CPU the same |

Sources: `hcloud server-type list` (the project's account), https://www.hetzner.com/dedicated-rootserver/matrix-gpu/, https://www.runpod.io/pricing, https://ollama.com/library/qwen2.5-coder/tags, https://ollama.com/library/qwen3-coder/tags, https://ollama.com/library/llama3.3/tags.

Not verified: GPU stock at the hour of renting, and the RunPod prepaid-credit minimum for a new account. Core limits: until 2026-10-28 the project's shared-core limit was about 20, the development VM holding 8, so rentals ran in turn within 12 cores and the 16-core tier could not run; the dedicated-core limit refused a single 16-core `ccx43`. A raise was requested and approved on 2026-10-28 (Console, Limits, Request change); the Console's Limits page has the new figures. After it, on 2026-12-03, 38 shared cores ran at once (`dev` and four rentals) without refusal; what refused a fifth rental was the project's limit of 5 primary IPs, one per server, so at most four boxes run beside `dev`. That holds for smaller types only: on 2026-12-15 Hetzner refused a fourth `cpx62` (16 shared cores each) for the shared-core limit while three ran beside `dev`, so at most three `cpx62` run at once.

## What one day can and cannot cover

In one day: every CPU correctness experiment, the accuracy runs (Layers 7 and 9) for the candidates up to 14B on rented CPU servers, and the deployability timings on the four tier VMs. Layers 3, 4 and 8 and the model bench for every candidate, and 32B accuracy on CPU, have not been sized yet. The model-generated partition is regenerated only if the chosen study model is not the 3B.

Not in one day, whatever the hardware: the agent command study, which waits on the API driver and a frozen suite and runs on the researcher's machine; anything with participants or raters; OSWorld; and fine-tuning.
