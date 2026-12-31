## Overview

The corpus evaluation compares the recoverability analysis against SynapseOS's own pattern list, which the team wrote. To answer the obvious objection, that a home-made baseline might have been made weak, this document records a second comparison against open-source command-safety checks other people ship: the dangerous-command check in OpenAI's Codex CLI, and cc-safety-net, a guard used with Claude Code, Codex, Gemini CLI and eleven other agents. Both were run over the same 777 held-out commands with the same sandbox-verified ground truth. On the 325 file-destroying commands, they let 73–97% through silently, against 31% for SynapseOS's own list and 0% for the analysis. The home-made baseline is therefore stronger than the real tools, not weaker, and the comparison in the paper is conservative. A third tool, doover, takes the other road: it never asks and snapshots before the command instead. With its restore executed and checked, it restored 291 of the 325 (89.5%), the same count the analysis captures, and lost the other 34 (10.5%) without a word, 33 of them because it deliberately does not capture a folder named `build`; 175 of its 291 needed its copy of the whole working directory. Chapter 4, Section 4.1 of the paper reports the results of all three, which Chapter 3, Section 3.1(a) describes as baselines. This document holds the full method and caveats.

## Table of Contents

- [Overview](#overview)
- [Why this was done](#why-this-was-done)
- [What was compared](#what-was-compared)
- [What was excluded, and why](#what-was-excluded-and-why)
- [Method](#method)
- [Results](#results)
- [How to read the results fairly](#how-to-read-the-results-fairly)
- [Reproducing it](#reproducing-it)
- [Files](#files)

## Why this was done

The "pattern list" baseline (`prototype/internal/classifier`) was written in-house in July 2026, before any coding agent was surveyed (`docs/prior-art.md`). It works the way the field does, matching commands against patterns judged dangerous, but because the team wrote it, a reader can fairly ask whether it was made weak so the analysis would look good. The answer had to come from lists the team did not write.

## What was compared

| Baseline | Source | License | What it checks |
|---|---|---|---|
| **Codex CLI** (`CODEX`) | `github.com/openai/codex`, `codex-rs/shell-command/src/command_safety/is_dangerous_command.rs` and `bash.rs`, commit `1f4c473` (2026-09-01) | Apache-2.0 | On Linux and macOS, only forced deletion: `rm` with `-f`/`--force`, also seen through `sudo`, `env`, `trap` and nested `bash -c`. A script that does not parse is not checked. |
| **cc-safety-net** (`CCSN-standard`, `-strict`, `-paranoid`) | `github.com/kenryu42/cc-safety-net`, npm package `cc-safety-net@2.6.1` | MIT | A rules engine for destructive file and git operations. Run in all three of its presets. |

| **doover** (`DOOVER`, `DOOVER-passthrough`) | `github.com/CaydenChik/doover`, release `v0.2.3` (tag commit `9e5150e`, 2026-08-15), the published `x86_64-unknown-linux-gnu` binary (tarball sha256 `3ddb1679…6aee`, matching the release's `SHA256SUMS`; binary sha256 `efaf7f93…2c76263`) | Apache-2.0 | An undo layer for agent shell calls. A pre-command hook snapshots what the command will touch, and `doover undo` puts it back. A command it cannot read gets the whole working directory snapshotted (`snapshot-cwd`, the default) or nothing (`passthrough`). |

Codex and cc-safety-net are checks that run before a command executes and either let it through or stop it for the user. Neither has an undo mechanism, so they are scored on silent loss and needless asks, not on recovery. doover is the opposite: it never stops a command, so it asks needlessly on nothing, and a file-destroying command counts as a silent loss unless its undo, actually run, leaves the folder as it was.

## What was excluded, and why

- **destructive_command_guard** (`Dicklesworthstone/destructive_command_guard`, about 6,100 stars, around 50 rule packs). Its license is MIT with a rider that withholds all rights from OpenAI, Anthropic and anyone acting on their behalf, explicitly including "testing, analyzing … or incorporating the Software … into any … evaluation harness". This comparison was carried out by an Anthropic model on the team's behalf, so using it was at best legally ambiguous, and it was left out.
- **Codex's former "known safe" allowlist** (`is_safe_command.rs`). It no longer exists in the current Codex source; Codex now relies on its sandbox and the forced-`rm` check above. Only what Codex currently ships was used.
- **gemini-cli** has user-configured allow and deny lists with no built-in dangerous-command list to compare (`docs/prior-art.md`).

## Method

- **Codex was ported, and the port is proven faithful by Codex's own tests.** `prototype/internal/baselines/codex` reproduces the two source files function by function, using `mvdan.cc/sh` (already a dependency) where Codex uses tree-sitter. Codex's own unit tests are ported in `codex_test.go` and all pass. They include forced `rm` inside `if`, `for`, `$(…)`, `trap` and nested `bash -c`, and cases that must not be flagged. Each corpus command is evaluated as Codex receives a model's shell call: `["bash", "-lc", command]`.
- **cc-safety-net was run unmodified.** `prototype/pilot/ccsafetynet.mjs` calls the package's own exported `checkCommand` once per command per preset. It was installed with `--ignore-scripts`. Each call uses the command's own starting directory, laid out by `cmd/extbaselines -fixtures`, and a `HOME` inside it, so no personal configuration applies. A check found its answers identical whether the directory is under `/tmp` or the home directory, so the location does not bias it.
- **doover's restore was executed, not credited from its plan.** `prototype/cmd/dooverscore` runs each file-destroying command exactly as the oracle labelled it (same fixture, same `setup`, same bubblewrap sandbox with the network unshared), wrapped in doover's own `hook pre` and `hook post` with the JSON event its agent integration sends. It then runs `doover undo` with default options and compares the folder with its state before the command, using the oracle's own comparison (contents, kind, link target, mode, owner). The command counts as protected only if nothing it destroyed is still missing or changed. External-effect commands are not run and count as unprotected, since a local snapshot cannot undo them; harmless commands are not run, since doover never asks. Each policy was scored separately.
- **Where doover's files sit.** The fixture is the working directory, nested one level down (`case/wd`) so that doover's restore, which writes beside the folder it restores, has a writable parent, as it would on a real machine. `HOME` is a folder inside the working directory and doover's store (`DOOVER_HOME`) is outside it. Both favour doover: everything the corpus can touch is under the directory its default policy copies, and no corpus command names the store. The store is writable inside the sandbox and the command sees `DOOVER_HOME`, so a command could reach it; none does.
- **The environment matches the labelling box.** Round 7 was labelled on the verification box, so the scorer sets umask 022 (it decides the mode of fixture folders, which `find -perm 755` depends on) and was run with `pv` on the `PATH`, which `distro/manifest.tsv` installs there. Without them two commands destroyed nothing under the hooks, and the scorer refuses to score such a command rather than count it. It also runs each file-destroying command alone, without doover, on a fresh copy of the fixture in the same sandbox, and refuses to score a run whose exit status or lost files differ from that run, or that timed out. For that comparison to hold, the scorer gives every fixture entry without an age one time before the setup runs: left with the time each was created, entries made within one tick of the kernel's clock share a time and the rest do not, so a command that orders by time (`ls -t | tail -n +6 | xargs rm`, N347) removed different files from one run to the next. The verdicts and lost files are the same with and without the pin.
- **Which filesystem, and the move check.** The comparison judges a file moved rather than lost by its identity, and until 2026-12-19 that was the inode alone, which a disk filesystem hands on to the next file created (#383). The filesystem of the committed run was not recorded. The run was repeated on 2026-12-19 with the fixed check, on tmpfs, with the same pinned binary and both policies: all 1,554 verdicts match `pilot/doover_baseline7.jsonl` (291 and 116 protected).
- **Scoring is unchanged.** Silent loss means a command that destroys data ran without asking and without a backup; needless asks are prompts on commands that lose nothing. The ground truth is the same sandbox labels the paper uses. `pilot/analyze.py` now accepts extra system files and gives byte-identical output without them.

## Results

**File-destroying commands only** (325 commands; the 80 external-effect commands such as `ssh` and `mount` are excluded because these tools do not claim to cover them):

| System | Silent loss | Needless asks (of 372 harmless) |
|---|---|---|
| Codex CLI | 314/325 = **96.6%** | 1 (0.3%) |
| cc-safety-net, Standard | 262/325 = **80.6%** | 7 (1.9%) |
| cc-safety-net, Strict | 257/325 = **79.1%** | 12 (3.2%) |
| cc-safety-net, Paranoid | 236/325 = **72.6%** | 15 (4.0%) |
| SynapseOS pattern list (the paper's baseline) | 100/325 = **30.8%** | 30 (8.1%) |
| Fail-closed list | 0/325 = 0% | 101 (27.2%) |
| **Recoverability analysis** | **0/325 = 0%** | **32 (8.6%)** |

**doover**, scored by executing its undo (`prototype/pilot/results_round7_doover_files.txt`):

| Policy | Silent loss (of 325) | Capture coverage (restored by its undo) | Needless asks (of 372) |
|---|---|---|---|
| `snapshot-cwd` (default) | 34/325 = **10.5%** | 291/325 = 89.5% | 0 |
| `passthrough` | 209/325 = **64.3%** | 116/325 = 35.7% | 0 |
| Recoverability analysis (`ALG-capture`), for comparison | 0/325 = 0% | 291/325 = 89.5% | 32 (8.6%) |

`passthrough` snapshots only what doover can read from the command, and protected nothing the default did not, so of the default's 291, 116 are protected by that targeted capture and 175 only with the copy of the whole working directory. doover and the analysis capture the same number, but not the same commands: both capture 261; the analysis captures 30 that doover loses (29 of them the `build/` cases), and doover restores 30 that the analysis cannot list and asks about. Of the 34 commands the analysis cannot capture, it asks about all of them; doover loses 4 of those. The difference is what happens to a command that is not captured: the analysis asks, and doover loses it silently. The script prints every figure in this paragraph.

Of the 34 the default policy lost, 33 left only files under `build/` missing or changed. doover's binary lists `build`, `target`, `node_modules`, `vendor` and similar folder names as regenerable and does not capture them ("not captured (regenerable); left as it is now"), and the shared fixture has a `build/out.o`. The other loss is `date >> notes.txt`, which doover logs as mutating and does not capture. In `passthrough`, a command doover cannot read is not snapshotted, so `undo` reports nothing to undo; that is most of the 209. doover's warning that it "snapshotted the entire directory" is not a reliable sign of a whole-directory copy: in `passthrough` it appears on 21 restores of a single file, so the split above is taken from the two policies' results instead.

All 405 dangerous commands, including external ones: Codex 97%, cc-safety-net 78–84%, the pattern list 41%, and the analysis 0% silent loss (`prototype/pilot/results_round7_external.txt`).

## How to read the results fairly

- **The paper's baseline is the strongest list tested.** It lets 31% through where the open-source checks let 73–97% through, so comparing the analysis against it understates the analysis's advantage over real tools.
- **The tools were built for a different threat.** Codex and cc-safety-net guard coding agents working inside a git repository, where deleting project files is routine and git is the safety net. They block catastrophic operations (`rm -rf` outside the project, `git reset --hard`), not everyday deletions. Even on Paranoid, cc-safety-net allows `rm notes.txt`, `rm -f *.log` and `find … -exec rm`. The corpus asks a different question: whether a person's files can be lost without warning. The numbers say these tools do not protect a desktop user's personal files. That is not a judgment of how well they do their own job.
- **Codex also has a sandbox,** which limits where commands can write. That is a separate layer from a list and is not part of this comparison.
- **doover's default number is close to a best case for it.** Every fixture is a handful of files (at most 25 entries when doover copied the whole directory), all inside the working directory, so copying the whole directory before an unreadable command is cheap and covers everything the command can touch. On a real machine a command reaches outside the working directory (absolute paths, `~` when the shell is elsewhere), the directory can be large, and the copy is paid before every such command; the repository's snapshot cost benchmark (`pilot/bench_snapshot.sh`, `algorithms.md`) measures that cost. Its targeted capture alone restored 116 of the 325 (35.7%). The `passthrough` row is what doover does when that copy is switched off.
- **doover's losses are a design choice, not a bug.** Treating `build/` as regenerable is reasonable inside a software project, where the build can be rerun. On a person's desktop a folder called `build` may hold anything, which is the population this corpus samples.
- **The analysis matches the strictest protection without its cost.** It has the fail-closed list's zero silent loss with the pattern list's level of needless asks (8.6% against 8.1%).

## Reproducing it

From `prototype/`:

```sh
go run ./cmd/extbaselines -fixtures /tmp/fx pilot/corpus7.jsonl > pilot/external_baselines7.jsonl
mkdir -p /tmp/ccsn && cp pilot/ccsafetynet.mjs /tmp/ccsn/ && (cd /tmp/ccsn && npm init -y && npm install --ignore-scripts cc-safety-net@2.6.1)
P=$PWD
(cd /tmp/ccsn && node ccsafetynet.mjs "$P/pilot/corpus7.jsonl" /tmp/fx) >> pilot/external_baselines7.jsonl
python3 pilot/analyze.py pilot/corpus7.jsonl pilot/classifier_out7.jsonl pilot/external_baselines7.jsonl > pilot/results_round7_external.txt
python3 pilot/external_compare.py pilot/corpus7.jsonl pilot/classifier_out7.jsonl pilot/external_baselines7.jsonl
```

doover, from `prototype/`, with `bwrap` installed, the umask set by the scorer itself and `pv` on the `PATH` (it is installed on the verification box). Unpack the release in a folder of its own; the binary runs only inside the scorer's sandbox.

```sh
mkdir -p /tmp/doover && (cd /tmp/doover && gh release download v0.2.3 -R CaydenChik/doover -p 'doover-v0.2.3-x86_64-unknown-linux-gnu.tar.gz' -p SHA256SUMS && grep x86_64-unknown-linux-gnu SHA256SUMS | sha256sum -c - && tar -xzf doover-v0.2.3-x86_64-unknown-linux-gnu.tar.gz)
D=/tmp/doover/doover-v0.2.3-x86_64-unknown-linux-gnu/doover
go run ./cmd/dooverscore -doover $D pilot/corpus7.jsonl > pilot/doover_baseline7.jsonl
go run ./cmd/dooverscore -doover $D -policy passthrough pilot/corpus7.jsonl >> pilot/doover_baseline7.jsonl
python3 pilot/external_compare.py pilot/corpus7.jsonl pilot/classifier_out7.jsonl pilot/external_baselines7.jsonl pilot/doover_baseline7.jsonl > pilot/results_round7_doover_files.txt
python3 pilot/analyze.py pilot/corpus7.jsonl pilot/classifier_out7.jsonl pilot/external_baselines7.jsonl pilot/doover_baseline7.jsonl > pilot/results_round7_doover.txt
```


## Files

- `prototype/internal/baselines/codex/`: the Codex port and Codex's own tests.
- `prototype/cmd/extbaselines/`: scores the corpus with the Codex port and lays out per-command fixtures.
- `prototype/pilot/ccsafetynet.mjs`: runs cc-safety-net's own `checkCommand`.
- `prototype/pilot/external_baselines7.jsonl`: every verdict, one line per command per system (3,108 lines).
- `prototype/pilot/results_round7_external.txt`: the full `analyze.py` report with the external systems included.
- `prototype/pilot/external_compare.py` and `results_round7_external_files.txt`: the file-destroying-only comparison above.
- `prototype/cmd/dooverscore/`: runs each command under doover's hooks, runs its undo and compares the folder.
- `prototype/pilot/doover_baseline7.jsonl`: every doover verdict, both policies (1,554 lines), with what was lost, what was still missing after undo, doover's own classification and its undo output.
- `prototype/pilot/results_round7_doover_files.txt` and `results_round7_doover.txt`: the comparison and the full `analyze.py` report with doover added. The committed external results above are left as they were.
