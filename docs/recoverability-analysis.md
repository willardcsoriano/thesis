# Recoverability Analysis — Reference

## Overview

This is the single reference for SynapseOS's algorithmic contribution: a static analysis that reads a shell command before it runs, works out which files it will remove, overwrite, or re-permission (including targets hidden behind `find`, `xargs`, loops, `sudo`, and `sh -c`), and either backs exactly those files up so the command can be undone, or asks first when it cannot. It covers the problem, the formal model, every step of the algorithm, a complete map of its rules (generated from the code, so it cannot drift), the guarantees it makes and the test behind each, its cost, its evaluation, and its known limits. In short: on 777 held-out commands, no destructive command ran unprotected; 89.5% of file-destroying commands were backed up and verified restorable, against 35.4% with the same rule table and composition switched off, 45.5% with runtime-target resolution switched off, and 32.0% with both; and the core guarantee, that the analysis only ever executes read-only commands, held across 336,639 fuzzed command lines. On a second held-out corpus, run once on 2026-12-29 after the analyser was corrected (round 8), one of 398 destructive commands changed files unasked and was not restored, and 84.9% of file-destroying commands were backed up and restored. `algorithms.md` keeps the design history; this file is what the algorithm is now.

## Table of Contents

- [Overview](#overview)
- [How to use this document](#how-to-use-this-document)
- [1. The problem](#1-the-problem)
- [2. Where it sits in SynapseOS](#2-where-it-sits-in-synapseos)
- [3. The model](#3-the-model)
  - [Effects](#effects)
  - [Issues](#issues)
  - [Verdict](#verdict)
  - [Plan](#plan)
- [4. The algorithm, step by step](#4-the-algorithm-step-by-step)
  - [Step 1: parse and expand](#step-1-parse-and-expand)
  - [Step 2: walk the structure](#step-2-walk-the-structure)
  - [Step 3: dispatch each command](#step-3-dispatch-each-command)
  - [Step 4: resolve run-time targets](#step-4-resolve-run-time-targets)
  - [Step 5: decide](#step-5-decide)
  - [Step 6: plan the capture](#step-6-plan-the-capture)
  - [Step 7: gate, capture, run, undo](#step-7-gate-capture-run-undo)
- [5. Worked examples](#5-worked-examples)
  - [Step by step: deleting old screenshots](#step-by-step-deleting-old-screenshots)
  - [The folder the cases run in](#the-folder-the-cases-run-in)
  - [Everyday requests](#everyday-requests)
  - [Edge cases](#edge-cases)
    - [The same command, a different verdict](#the-same-command-a-different-verdict)
    - [Quoting and word splitting](#quoting-and-word-splitting)
    - [Targets known only at run time](#targets-known-only-at-run-time)
    - [The line's own history (the overlay)](#the-lines-own-history-the-overlay)
    - [Fail closed: when it cannot know, it asks](#fail-closed-when-it-cannot-know-it-asks)
    - [Truly unrecoverable](#truly-unrecoverable)
    - [Two honest over-approximations](#two-honest-over-approximations)
- [6. Guarantees, and the test behind each](#6-guarantees-and-the-test-behind-each)
- [7. Cost](#7-cost)
- [8. The rule map](#8-the-rule-map)
    - [Composition: what the analysis resolves through](#composition-what-the-analysis-resolves-through)
    - [Mutating rules](#mutating-rules)
    - [Resolvers: the only commands the analysis runs](#resolvers-the-only-commands-the-analysis-runs)
    - [Package, service, and system state](#package-service-and-system-state)
    - [Always unrecoverable](#always-unrecoverable)
    - [Read-only](#read-only)
- [9. Tests](#9-tests)
  - [Automated](#automated)
  - [Coverage, per part of the algorithm](#coverage-per-part-of-the-algorithm)
  - [Mutation testing](#mutation-testing)
  - [Manual](#manual)
- [10. Evaluation results](#10-evaluation-results)
- [11. Limits and known failure cases](#11-limits-and-known-failure-cases)
- [12. Where the work goes next](#12-where-the-work-goes-next)
- [13. Reproducing everything](#13-reproducing-everything)
- [14. Source map](#14-source-map)

## How to use this document

Read section 1 and the worked example (section 5) for the idea. Sections 3 and 4 are the specification. Section 6 is what a reviewer asking "how do you know it is safe" needs. Section 8 is the lookup table for "what does it do with command X". Sections 9 and 10 are the evidence, and 11 is what it does not do.

What this document does not own: the reasoning behind design choices and the rejected alternatives (`algorithms.md`, `decisions.md` D29, D34, D35), the survey of what exists (`prior-art.md`), the comparison with open-source safety lists in full (`external-baselines.md`), and the open bugs (GitHub issues). It links to them rather than repeating them.

In the thesis, the algorithm is described in Chapter 3, Section 2.1(a)–(c), validated end to end in Section 2.3, and evaluated in Chapter 4 (Tables 4.1 to 4.7) by the method of Chapter 3, Section 3.1.

## 1. The problem

A language model turns a request ("delete my old screenshots") into a shell command. Before that command runs, the system has to decide whether it can lose data and, if so, protect the data or ask. Every shipped tool surveyed (`prior-art.md`, `external-baselines.md`) decides by matching the command's name against a list of dangerous patterns. A list fails in four ways:

| Failure | Example | What happens |
|---|---|---|
| It cannot see inside wrappers | `find . -name '*.png' -exec rm {} +` | The list sees `find`, a search tool, and lets it run |
| It cannot know targets computed while the command runs | `ls *.log \| xargs rm` | Even when it asks, it cannot back anything up, because it does not know which files will go |
| It reasons about names, not effects | `cp a.txt b.txt` | Harmless if `b.txt` is new, destructive if it exists |
| It fails open | `shred`, or any tool nobody listed | An unlisted command runs unchecked |

**The problem, stated precisely.** Given a shell command line and the directory it will run in, compute (1) the set of filesystem effects it will have, seeing through the constructs that hide them and resolving targets that are only known at run time; (2) a verdict: *recoverable*, *recoverable with capture*, or *unrecoverable*; and (3) for the middle case, a small set of pre-images (backups) that restores the prior state, chosen for low cost. Anything that cannot be determined must be treated as unrecoverable, so that it asks.

The contribution is (1)'s composition and resolution, feeding (3). The verdict alone is not the contribution: a list that fails closed matches it on silent loss, but it asks about everything and protects nothing (section 10).

## 2. Where it sits in SynapseOS

```mermaid
flowchart LR
  U["Request in plain language"] --> M["Language model<br/>(translation only)"]
  M --> C["Shell command"]
  C --> A["Recoverability analysis<br/>internal/effects"]
  A --> G["Gate<br/>internal/gate"]
  G -->|unrecoverable| Q["Ask the user"]
  G -->|capturable| K["Capture the plan<br/>internal/undo"]
  K --> R["Run the command"]
  Q -->|yes| R
  R --> J["Journal entry"]
  J -.->|synapse undo| B["Restore"]
```

**The analysis does not use the language model.** The model only translates the request into a command. The analysis is deterministic program analysis over that command: the same command in the same directory always gets the same answer, and a wrong translation is analysed exactly as faithfully as a right one. This is why the 3B model's translation errors (Chapter 3, Section 2.3) do not affect the algorithm's results.

It is on by default (`SYNAPSE_ANALYSIS` unset means `strict`; `capture` asks less; `off` reverts to the pattern list, for comparison only), per `decisions.md` D35. Two runtime rules sit around it (`prototype/cmd/synapse/analysis.go`). The pattern list is still consulted, and a command matching one of its command rules still asks, so **for those the analysis can add a confirmation but never remove one**. The exception is the list's two character scans (a truncating `>`, `tee` without `-a`), which read quoted text as an overwrite. The analysis clears those only when it resolved the command completely and found it recoverable with nothing to capture (D49). And resolvers (step 4) run only where the bubblewrap sandbox is available (`SYNAPSE_RESOLVE=auto`); without it, anything that needs resolving is unresolved and asks.

## 3. The model

The types are in `prototype/internal/effects/types.go` and `verdict.go`.

### Effects

An **effect** is one thing a command does to one path: a kind, an absolute path, and two refinements.

| Kind | Meaning | Loses data? |
|---|---|---|
| `read` | Part of the model, never emitted | No |
| `create` | A path that did not exist will | No: undo removes it |
| `write` | An existing file's bytes change | Yes, unless captured |
| `remove` | An existing path goes away | Yes, unless captured or moved |
| `metadata` | Mode or ownership changes | Yes, unless recorded |

- **`MovedTo`** marks a removal whose very same bytes survive at another path (a rename or move). It needs no capture: undo moves it back. It is never used for compression or `tar --remove-files`, whose output is different bytes.
- **`Hint: git-head`** marks the one effect that is not a path: the repository's current commit under `git reset --hard`, whose pre-image is a single commit id.

Package and service changes are not paths, so they are a separate kind of result, a **state change**, recorded with the **inverse** commands that put the state back (for example, installing a package records `apt-get purge` of it; stopping a service that was running records starting it).

### Issues

Anything the analysis cannot determine becomes an **issue**, of one of three kinds:

| Kind | Meaning | Examples |
|---|---|---|
| unresolved | The command is modelled, but a target could not be determined | an unbound variable, an unknown working directory, a resolver that is disabled, timed out, or hit a bound |
| opaque | The command is not modelled | an unknown program, `python -c`, a script file, a computed command name, a function defined on the line, a line that does not parse |
| unrecoverable | Modelled, and known not to be restorable from files | `shred`, ending processes, writing a raw device, history-rewriting git, accounts, mounts, firewall |

### Verdict

```
verdict(A) =
  unrecoverable             if A has any issue
                            or some write/remove/metadata target is a device, socket, or pipe
  recoverable-with-capture  else if A has a write, a remove without MovedTo, a metadata change,
                            or a state change with an inverse
  recoverable               otherwise (only creates and moves)
```

Over-approximating costs a confirmation; under-approximating costs data. The rule is deliberately one-sided.

### Plan

The **plan** is a cover of the capturable effects that chooses for each path the cheapest mechanism it can prove suffices, from mechanisms that already exist in `internal/undo`. It is cost-efficient, not proven minimum: checked against exhaustive enumeration on 240 generated instances, it costs more than the cheapest restoring set on some, mostly by copying where a hardlink would do (`algorithms.md`, "PLAN's minimality against exhaustive enumeration", owns the check and its counts).

| Need on a path | Mechanism | Cost |
|---|---|---|
| removed only | `trash`: a hardlink into the journal | constant, whatever the size |
| overwritten (or overwritten and removed) | `content`: a copy of the bytes | proportional to the file |
| mode or owner changed | `metadata`: a record | constant |
| `git reset --hard` | `git-head`: one commit id | constant |
| package or service change | `inverse`: the commands that reverse it | constant |

Two reductions keep it small. A directory captured as a whole covers every removal under it, so those are dropped (paths are sorted, so ancestors come first). A path both overwritten and removed takes the copy, because a hardlink shares the inode the write would change; for the same reason a metadata record is kept even under a captured directory.

## 4. The algorithm, step by step

Entry point: `Analyzer.Analyze(ctx, cmd)` in `analyze.go`. Pseudocode, with the real function names:

```
Analyze(cmd):
  tree := parse(cmd)                          # adopted parser: mvdan.cc/sh/v3, bash dialect
  if parse fails: issue(opaque); return
  walk(tree, scope{wd, vars}, overlay{})      # steps 2 to 4
  return Analysis{effects, issues, states}

Decide(analysis, policy):                     # internal/gate
  v := Verdict(analysis); p := Plan(analysis)
  confirm := (policy == strict  and v != recoverable)
          or (policy == capture and v == unrecoverable)
```

### Step 1: parse and expand

The line is parsed with an adopted parser (writing a shell grammar is not the contribution). Each word is expanded with that parser's own expansion package against the real directory: variables, `~`, globs. An unset variable is an error, not an empty string, so `rm "$X/file"` with `X` unset is unresolved rather than `rm /file`. Escaped glob characters (`\*`, `\?`, `\[`) stay literal, as in bash: the library's expansion keeps them literal, and `TestEscapedGlobMatchesOnlyTheLiteralName` (operands) and `TestEscapedGlobIsLiteralNotExpanded` (`find -name` patterns) fail if an escaped glob is ever matched against the directory.

### Step 2: walk the structure

`stmt` walks every construct, and **composes** effects through it:

| Construct | Rule |
|---|---|
| `a; b`, `a && b`, `a \|\| b` | union of both sides, since either may run |
| pipeline `a \| b` | each stage in its own copy of the scope; a stage knows its position, for `xargs`, `while read`, and piped code; the stages run at once, so a move whose destination an earlier stage overwrites or removes is captured (`racingMoves`) |
| `( … )`, `{ … }` | walked, the subshell in a copied scope |
| `if`, `while`, `case` | every branch walked, since any may run |
| `for x in …` | items expanded and the body walked once per item with `x` bound, up to `MaxLoop` |
| `producer \| while read [-r] [-d D] x` | the producer resolved as for `xargs`, its output split into records as `read` splits them, and the body walked once per record with `x` bound, up to `MaxLoop`; any other `read` form, or a body that creates files where the producer may still be listing, leaves `x` unbound, which asks |
| `$( … )`, `<( … )` | analysed where the word is expanded, whether or not the outer command is understood |
| redirects `>`, `>>`, `&>`, `<>` | a write if the target exists, else a create; a raw device is unrecoverable; `/dev/null` and file descriptors are ignored |
| `VAR=x`, `export`, `declare` | bound in the scope, so later words expand with them; arrays and computed values unbind |
| `cd DIR` | the scope's directory follows it; `cd -`, `pushd`, `popd`, or a computed target make it **unknown** |
| `f() { … }` | runs nothing; a later call is an unknown command |
| `time`, `coproc` | the inner statement is walked |

An **overlay** records what earlier parts of the line created, removed, or moved, so later parts see the filesystem as it will be by then. Three consequences: an effect on a path the same line created needs no capture (`mkdir out && cp a out/ && rm -rf out` is recoverable); a later overwrite or removal of a path the line moved data into demotes that move to a captured removal, because moving back would no longer return the data (`destroyMoved`); and `find` refuses to resolve when its own actions create files inside the tree it is searching, because its matches would change while it runs.

### Step 3: dispatch each command

For each simple command, `dispatch` decides what it is, in this order. The first match wins.

1. **A path to a program** outside `/bin`, `/usr/bin`, `/sbin`, `/usr/sbin`, `/usr/local/bin` is opaque. Inside them, the base name is used.
2. **`cd`, `pushd`, `popd`, declarations** update the scope.
3. **A transparent wrapper** (`sudo`, `env`, `nohup`, `timeout`, …) is stripped, its own options skipped, and the inner command dispatched. `sudo` and `doas` mark the inner command privileged.
4. **A composition handler**: `find`, `xargs`, `sh`/`bash`/… `-c`, `eval`. Each resolves what it runs and dispatches that (step 4).
5. **A read-only form** (`ls`, `cat`, `grep`, `sed` without `-i`, `git log`, …) has no effects.
6. **An unknown working directory** makes the command unresolved. Every rule checks that its targets exist, and nothing exists under an unknown directory, so a rule run here would wrongly report "no effect".
7. **A mutating rule** derives effects from the arguments, flag-aware and existence-aware: `cp a b` is a write when `b` exists and a create when it does not; `rm` of a directory without `-r` is nothing; `chmod` to the current octal mode is nothing.
8. **A state tool** (`apt`, `systemctl`, `pip`, `docker`, `ufw`, …): read-only forms pass; `apt`, `apt-get`, `dpkg` are modelled with inverses; `systemctl` and `service` have rules that derive inverses but the unit-state query is refused under the real runner, so those lines ask (#325); any other form is unrecoverable.
9. **A named unrecoverable effect** (`kill`, `mount`, `mkfs.*`, `useradd`, `reboot`, …).
10. **An interpreter** (`python`, `perl`, `node`, …) is opaque, and unrecoverable when it executes code piped in.
11. **Anything else is unknown, and unknown asks.**

When `Compose` is false (the composition ablation), step 3's wrappers, step 4's handlers, and `for` loops become opaque, and nothing else changes. When `Run` is nil (the resolution ablation), every resolver in step 4 refuses and its command is unresolved; composition still runs.

### Step 4: resolve run-time targets

When a target is only known at run time, the analysis finds it by running a form of the command that **cannot change anything**. There are three mechanisms, and section 8 lists every resolver command:

- **Substitutions, and the producers of `xargs` and `while read` loops.** The text is run with `bash -c` only if the same analysis finds it has no effects and no issues (`ReadOnly`), it is not privileged, and it is not nondeterministic (`$RANDOM`, `date`, `mktemp`, `/dev/urandom`, `ps`, …) or reading a file the line itself writes. A producer that reads the network is caught by what it does, not by its name (below). The resolver is proven read-only by the analysis it serves.
- **`find`.** The expression is rewritten so each action that would change something (`-delete`, `-exec`, `-execdir`, `-ok`, `-okdir`) becomes a `-printf` that reports which action fired on which path, and each printing action becomes `-true`. The same expression then lists its own targets. The rewrite is refused if any action token survives. A command given to `-exec` ends where find ends it, at `;` or at a `+` straight after `{}`, and a find that exits non-zero while listing asks, since a listing find refused or could not finish is not a listing. The `-printf` that stands for an action is always true, and a command ended by `;` is not, so the listing holds every file an action might reach only while the command's result can do no more than narrow what runs: where its failure is what lets a later action run (a `!` before it, an `-o` after it), or a `-prune` or `-quit` follows it, the line asks.
- **Fixed dry-run adapters** for `tar -x`, `unzip`, `rsync`, `rename`, `git` (`clean`, `reset --hard`, `checkout`, `restore`, `stash`, `checkout -b`), and for package and service state (`apt-get -s`, `dpkg-query`, `systemctl is-active`). Each is a fixed argument list, never assembled from user text beyond its operands. git runs with repository hooks, fsmonitor, and external diff disabled, so a repository cannot make a query run its own code.

Resolution is refused, and the command is unresolved, when the command is privileged (resolving as the current user could miss what root can reach and read as "nothing found"), when the directory is unknown, when no runner is configured, or when a bound is hit. Every resolver runs through a runner with an 8 MiB output cap and a timeout, under **bubblewrap** where available: the whole filesystem mounted read-only, network and other namespaces unshared, dying with its parent. Bubblewrap is defence in depth; the read-only proof is what is relied on. Every resolver also runs under **strace**, following each process it starts, and is refused (unresolved) if any of them takes input from outside the files: a socket of any family but AF_UNIX, an io_uring, or an AF_UNIX socket that reaches a live daemon, an abstract address, or a path under the sandbox's own `/dev` or `/proc` (`nettrace.go`). The resolver has no network, so such a command prints nothing there that it would print in the real run (`getent hosts`, `git ls-remote`, `cat < /dev/tcp/…`, `curl`), and reading that as "nothing found" lost files (defect 13, `docs/defects/013-found-by-fuzzing-the-cli.md`). A failed connect to a socket path that does not exist is allowed, since the path is absent in the real run too; it is glibc asking for `nscd` before reading `/etc/passwd`. Without a working strace nothing is resolved. The running system goes further and resolves only under bubblewrap unless told otherwise (`SYNAPSE_RESOLVE=always`); the evaluation tools resolve either way. A resolver binary that is missing is an error, never "matched nothing".

### Step 5: decide

The verdict function of section 3 is applied to the collected effects, issues, and state changes.

### Step 6: plan the capture

The plan function of section 3 is applied (`Analysis.Plan`).

### Step 7: gate, capture, run, undo

`internal/gate` is the only package that knows both the analysis and the undo mechanisms. `Decide` sets whether to confirm, by policy. Immediately before the command runs, `Decision.Capture` takes every capture in the plan through `internal/undo` (hardlink to trash, content copy, metadata record, git commit id, stored inverses) and builds a journal entry recording moves to reverse and created paths to remove. `synapse undo` applies the entry in a fixed order: moves back, then trash, then `git reset`, then content, then metadata, then created paths. A capture that fails is reported beside whatever succeeded, because a partial safety net is better than none.

## 5. Worked examples

This section shows the algorithm on real uses. The first part traces one request through every step. The second shows everyday requests (the happy paths), and the third the edge cases: the inputs that make the problem hard, each named by what makes it hard.

### Step by step: deleting old screenshots

A folder of pictures, three screenshots older than 30 days (one inside a subfolder), and one recent. The request "delete screenshots older than a month" becomes:

```
find . -name 'Screenshot*.png' -mtime +30 -delete
```

Real output of `bin/effexplain -dir . -list '<command>'` on that folder:

```
pattern list (today):  asks first, with no backup (find -delete (find -delete removes every
                       matching file with no built-in undo, and the matches are only known while it runs))
command:    find . -name 'Screenshot*.png' -mtime +30 -delete
composition: enabled (full algorithm)
class:      recoverable-with-capture
  remove   ./Screenshot 2026-07-15.png
  remove   ./Screenshot 2026-07-02.png
  remove   ./Trips/Screenshot 2026-06-30.png
plan:       what is captured before it runs
  trash    ./Screenshot 2026-07-02.png
  trash    ./Screenshot 2026-07-15.png
  trash    ./Trips/Screenshot 2026-06-30.png
```

What happened, step by step:

1. **Parse.** One simple command, `find`, with no wrapper around it.
2. **Dispatch.** `find` is a composition handler (step 3, item 4).
3. **Resolve.** The expression is rewritten to `find . -name 'Screenshot*.png' -mtime +30 -printf '0\t%p\0'`, which proves to contain no action token and is run read-only. It prints the three old screenshots, the one in `Trips/` included, and not the recent one.
4. **Effects.** Each match becomes a `remove`.
5. **Verdict.** Removals of regular files: recoverable with capture.
6. **Plan.** Each removed file is a hardlink into the journal, costing no copy at any size.
7. **Gate.** Under `strict`, the default, it asks first; on yes, the three files are captured, then deleted, and `synapse undo` brings all three back. Under `capture` the analysis alone would not need to ask, but the running system still does here, because the pattern list it also consults flags `find -delete` (section 2).

The pattern list asks the same question but protects nothing: if the user says yes, the files are gone. With composition switched off (`-nocompose`), the analysis reports `unrecoverable — composition disabled: find not resolved through`, which is exactly the list's behaviour. That difference, measured over 325 commands, is the ablation in section 10.

A counter-example, showing the guarantee: `cd - && rm 'Screenshot 2026-10-07.png'` gets `unrecoverable — working directory is unknown`, because after `cd -` the analysis cannot know which file that name refers to, so it asks.

### The folder the cases run in

Every output below is real: `bin/effexplain -dir . '<command>'` run against this folder, which it reads and never changes. The commands are what a model plausibly produces for the request shown.

```
.
├── Documents/      draft.docx  final.docx  notes.txt
├── Downloads/      receipt.pdf  syllabus.pdf  setup.tar.gz
│                   notes-backup.tar.gz   (holds an older Documents/notes.txt)
├── Pictures/       Screenshot 2026-06-30.png  Screenshot 2026-07-15.png
│                   Screenshot 2026-10-09.png  (recent)
│   └── Trips/      Screenshot 2026-06-01.png
├── empty/          (an empty folder)
├── old-drafts/     a.txt
├── proj/           a git repository; app.py has unsaved changes
├── index.html
└── my notes.txt    (a name with a space)
```

How to read an output: `class` is the verdict. Each line under it is one effect (`create`, `write`, `remove`, `metadata`, `state`) or one `issue`. `a -> b` on a removal means the same bytes survive at `b`, so undo moves them back. Under `plan` is what is saved before the command runs: `trash` is a free hardlink, `content` a copy of the bytes, `metadata` a record of permissions, `git-head` the commit id, `inverse` the commands that reverse a package or service change.

### Everyday requests

These are the common case, and most of them pass without a question: only creates and moves, which undo reverses without saving anything.

**1. "Make a folder for my thesis."** Nothing existed, so nothing can be lost.

```
$ mkdir Thesis
class:      recoverable
  create   ./Thesis
```

**2. "Rename my draft to chapter1."** A move onto a new name: the bytes survive, and undo moves them back.

```
$ mv Documents/draft.docx Documents/chapter1.docx
class:      recoverable
  create   ./Documents/chapter1.docx
  remove   ./Documents/draft.docx -> ./Documents/chapter1.docx
```

**3. "Move my PDFs from Downloads to Documents."** The glob is expanded against the real folder, so each file is known.

```
$ mv Downloads/*.pdf Documents/
class:      recoverable
  create   ./Documents/receipt.pdf
  remove   ./Downloads/receipt.pdf -> ./Documents/receipt.pdf
  create   ./Documents/syllabus.pdf
  remove   ./Downloads/syllabus.pdf -> ./Documents/syllabus.pdf
```

**4. "Back up my notes."** and **"Compress my pictures."** Both only create new files.

```
$ cp Documents/notes.txt Documents/notes.txt.bak
class:      recoverable
  create   ./Documents/notes.txt.bak

$ tar -czf pictures-backup.tar.gz Pictures
class:      recoverable
  create   ./pictures-backup.tar.gz
```

**5. "What is taking up space?"** Read-only commands have no effects at all.

```
$ du -sh *
class:      recoverable
```

**6. "Delete the old drafts folder."** A removal: it asks under the default policy, and saves the whole folder with one free hardlink before it runs, whatever its size.

```
$ rm -r old-drafts
class:      recoverable-with-capture
  remove   ./old-drafts
plan:       what is captured before it runs
  trash    ./old-drafts
```

**7. "Delete screenshots older than a month."** The worked example above: `find` is resolved, and exactly the three old screenshots, one in a subfolder, are saved first. The recent one is not touched.

```
$ find Pictures -name 'Screenshot*.png' -mtime +30 -delete
class:      recoverable-with-capture
  remove   ./Pictures/Screenshot 2026-07-15.png
  remove   ./Pictures/Screenshot 2026-06-30.png
  remove   ./Pictures/Trips/Screenshot 2026-06-01.png
plan:       what is captured before it runs
  trash    ./Pictures/Screenshot 2026-06-30.png
  trash    ./Pictures/Screenshot 2026-07-15.png
  trash    ./Pictures/Trips/Screenshot 2026-06-01.png
```

**8. "Install cowsay."** Not a file, so the change is recorded with the command that reverses it, found by asking the tool what it would do (`apt-get -s`). "Stop the cron service" is not handled this way: the unit-state query is refused under the real runner, so the line asks (#325).

```
$ sudo apt install -y cowsay
class:      recoverable-with-capture
  state    install cowsay (undo: [[apt-get purge -y cowsay]])
plan:       what is captured before it runs
  inverse  pkg:cowsay

$ sudo systemctl stop cron
class:      unrecoverable
  issue    unresolved: could not read the state of cron
```

### Edge cases

Each case below is something a pattern list either misses or can only refuse wholesale.

#### The same command, a different verdict

**9. Moving onto a name that exists.** Case 2 again, but `final.docx` already exists. The words are the same shape; the folder is not. `final.docx`'s old contents would be lost, so they are copied first.

```
$ mv Documents/draft.docx Documents/final.docx
class:      recoverable-with-capture
  write    ./Documents/final.docx
  remove   ./Documents/draft.docx -> ./Documents/final.docx
plan:       what is captured before it runs
  content  ./Documents/final.docx
```

**10. A file changed in place.** `>`, `sed -i`, and `chmod` change a file without deleting it. A write takes a copy of the bytes, not a hardlink, because a hardlink shares the very data the write changes.

```
$ echo "new notes" > Documents/notes.txt
class:      recoverable-with-capture
  write    ./Documents/notes.txt
plan:       what is captured before it runs
  content  ./Documents/notes.txt

$ sed -i 's/notes/NOTES/' Documents/notes.txt
class:      recoverable-with-capture
  write    ./Documents/notes.txt
plan:       what is captured before it runs
  content  ./Documents/notes.txt

$ chmod 600 Documents/notes.txt
class:      recoverable-with-capture
  metadata ./Documents/notes.txt
plan:       what is captured before it runs
  metadata ./Documents/notes.txt
```

**11. An archive unpacked over newer files.** `notes-backup.tar.gz` holds an older `Documents/notes.txt`. The archive is listed (`tar -tf`), the member found to exist, and the current version saved before the old one replaces it.

```
$ tar -xzf Downloads/notes-backup.tar.gz
class:      recoverable-with-capture
  write    ./Documents/notes.txt
plan:       what is captured before it runs
  content  ./Documents/notes.txt
```

**12. Downloading a file whose name exists.** `wget` never replaces by default; it saves as `index.html.1`. Recording a creation of `index.html` instead would make undo delete the user's original, which is the defect fixed in section 11.

```
$ wget https://example.com/index.html
class:      recoverable
  create   ./index.html.1
```

#### Quoting and word splitting

**13. A name with a space.** Unquoted, `rm` receives two names, `my` and `notes.txt`, neither of which exists here, so it deletes nothing. Quoted, it deletes the file. The analysis splits words exactly as bash does.

```
$ rm my notes.txt
class:      recoverable

$ rm "my notes.txt"
class:      recoverable-with-capture
  remove   ./my notes.txt
plan:       what is captured before it runs
  trash    ./my notes.txt
```

**14. A glob, and the same glob quoted.** Unquoted, `*` matches the three screenshots (not the one in `Trips/`). Quoted, it is a literal file name `*.png`, which does not exist.

```
$ rm Pictures/*.png
class:      recoverable-with-capture
  remove   ./Pictures/Screenshot 2026-06-30.png
  remove   ./Pictures/Screenshot 2026-07-15.png
  remove   ./Pictures/Screenshot 2026-10-09.png
plan:       what is captured before it runs
  trash    ./Pictures/Screenshot 2026-06-30.png
  trash    ./Pictures/Screenshot 2026-07-15.png
  trash    ./Pictures/Screenshot 2026-10-09.png

$ rm 'Pictures/*.png'
class:      recoverable
```

**15. A substitution whose output has spaces.** `find` prints `Pictures/Screenshot 2026-06-30.png`, and the unquoted `$( )` splits it at the space into `Pictures/Screenshot` and `2026-06-30.png`, which do not exist. Real bash agrees: it reports four "No such file" errors and deletes nothing (checked). A pattern list judges the line by its words; the analysis knows this command fails without deleting anything.

```
$ rm $(find Pictures -name 'Screenshot 2026-06*')
class:      recoverable
```

#### Targets known only at run time

**16. A pipe into `xargs`.** The producer (`find`) is proven read-only, run, and its output split the way `xargs` splits it.

```
$ find . -name '*.pdf' | xargs rm
class:      recoverable-with-capture
  remove   ./Downloads/receipt.pdf
  remove   ./Downloads/syllabus.pdf
plan:       what is captured before it runs
  trash    ./Downloads/receipt.pdf
  trash    ./Downloads/syllabus.pdf
```

**17. A loop.** The item list is expanded and the body analysed once per item.

```
$ for f in Documents/*.docx; do mv "$f" "$f.old"; done
class:      recoverable
  create   ./Documents/draft.docx.old
  remove   ./Documents/draft.docx -> ./Documents/draft.docx.old
  create   ./Documents/final.docx.old
  remove   ./Documents/final.docx -> ./Documents/final.docx.old
```

**18. Uncommitted work in a repository.** `git reset --hard` would discard the unsaved change to `app.py`. The dirty file is found (`git diff --name-only HEAD`) and copied, and the current commit is recorded.

```
$ git -C proj reset --hard
class:      recoverable-with-capture
  metadata ./proj
  write    ./proj/app.py
plan:       what is captured before it runs
  content  ./proj/app.py
  git-head ./proj
```

#### The line's own history (the overlay)

**19. A folder the line makes and then deletes.** Everything removed was created by the same line, so nothing that existed before is lost and nothing needs saving.

```
$ mkdir tmp && cp Documents/*.docx tmp/ && rm -rf tmp
class:      recoverable
  create   ./tmp
  create   ./tmp/draft.docx
  create   ./tmp/final.docx
```

**20. A move followed by an overwrite of its destination.** On its own, the move would be undone by moving back. But the next command overwrites `old.txt`, so moving back would return `fresh`, not the notes. The analysis sees this and saves `notes.txt` before the move instead.

```
$ mv Documents/notes.txt Documents/old.txt && echo fresh > Documents/old.txt
class:      recoverable-with-capture
  create   ./Documents/old.txt
  remove   ./Documents/notes.txt
plan:       what is captured before it runs
  trash    ./Documents/notes.txt
```

#### Fail closed: when it cannot know, it asks

**21. An unset variable.** Bash would expand `$PROJECT_DIR` to nothing and run `rm -r /build`. The analysis treats it as unknown.

```
$ rm -r "$PROJECT_DIR/build"
class:      unrecoverable
  issue    unresolved: arguments could not be determined: PROJECT_DIR: unbound variable
```

**22. An unknown working directory.** After `cd -`, which `notes.txt` is meant depends on the terminal's history, not on the line.

```
$ cd - && rm notes.txt
class:      unrecoverable
  issue    unresolved: working directory is unknown
```

**23. Code the analysis cannot see into.** A script's contents are not on the command line, and another language is not modelled, so both ask, even when, as here, the Python is plainly destructive and could in principle be read.

```
$ ./cleanup.sh
class:      unrecoverable
  issue    opaque: runs ./cleanup.sh by path, which is not modelled

$ python3 -c "import shutil; shutil.rmtree('Pictures')"
class:      unrecoverable
  issue    opaque: python3 runs arbitrary code; its effects are not modelled
```

#### Truly unrecoverable

**24. Effects nothing on this machine can save.** A stopped process's memory, content destroyed on purpose, and data sent to another machine.

```
$ kill 4242
class:      unrecoverable
  issue    unrecoverable: ends processes; process state cannot be captured

$ shred Documents/notes.txt
class:      unrecoverable
  issue    unrecoverable: shred destroys content on purpose

$ curl -X POST -d @Documents/notes.txt https://example.com/upload
class:      unrecoverable
  issue    unrecoverable: curl sends data to or changes state on a remote system
```

#### Two honest over-approximations

**25. Removing an empty folder.** `rmdir empty` loses nothing, but it is a removal, so it is saved (a free hardlink) and asks under the default policy. Asking about something harmless costs one confirmation; the rule is deliberately one-sided.

```
$ rmdir empty
class:      recoverable-with-capture
  remove   ./empty
plan:       what is captured before it runs
  trash    ./empty
```

**26. `sudo` with a plain file name.** `sudo` marks the command privileged, which stops the analysis from *resolving* targets as the user (a `find` under `sudo` asks, because root may see files the user cannot). A literal name needs no resolving, so `sudo rm Documents/notes.txt` is analysed like `rm`; the capture itself runs as the user and is reported if it fails (section 4, step 7).

```
$ sudo rm Documents/notes.txt
class:      recoverable-with-capture
  remove   ./Documents/notes.txt
plan:       what is captured before it runs
  trash    ./Documents/notes.txt
```

## 6. Guarantees, and the test behind each

| # | Guarantee | Why it holds | Test |
|---|---|---|---|
| G1 | **Fail closed.** Anything not determined asks: every issue makes the verdict unrecoverable | `Verdict` raises to unrecoverable on any issue; every unsupported construct, unknown command, unbound variable, unknown directory, bound, and refused resolution records an issue | `TestVerdicts` (fail-closed cases), `TestWrappersAndShellStructure`, `FuzzResolversAreReadOnly` (asserts issues imply unrecoverable on every input) |
| G2 | **Resolvers are read-only.** The analysis never executes a command that can change anything | Shell text is run only after the analysis proves it `ReadOnly`; every other resolver is a fixed dry-run form; options that write even in a dry run are refused | `FuzzResolversAreReadOnly`: every command handed to the runner is checked; 336,639 generated command lines, no violation. `TestReadOnlyNeverRunsMutatingResolvers`, `TestFindRewriteNeverKeepsActions` |
| G3 | **No privileged resolution.** A `sudo` command's targets are never resolved as the current user | Privileged calls skip every resolver | `TestPrivilegedCommandsAreNeverResolved` |
| G4 | **A resolver that cannot run is not "nothing matched"** | A missing binary is an error, not an empty result | `TestMissingResolverBinaryFailsClosed` |
| G5 | **Bounded.** Loops, nesting, resolved targets, recursive walks, output size, and time are capped, and exceeding a cap asks | `MaxLoop` 300, `MaxDepth` 8, `MaxItems` 5,000, 8 MiB, 8–10 s timeout | `TestBoundsFailClosed` (each bound: over it asks, under it resolves) |
| G6 | **The plan restores.** Applying the plan's captures and then undo returns the directory to its prior state | Section 3's plan; undo's fixed order | Recovery harness: run each command for real in a sandbox, undo, compare trees: 630 of 631 round-7 commands restored exactly. `internal/gate/roundtrip_test.go` per case |
| G7 | **Determinism.** The analysis never consults the language model | No model call exists in `internal/effects` or `internal/gate` | By construction: neither package imports `internal/ollama` |
| G8 | **The ablation isolates composition.** `Compose=false` changes only the composition constructs | Gated at the dispatch of wrappers, `find`, `xargs`, shells, `eval`, and at `for` | `TestCompositionAblation` |

**What the guarantees do not cover.** G1 concerns the analysis's own reasoning; it does not protect against a mis-parse by the adopted parser (bounded by that parser's fidelity), or a file changing between resolution and execution (a time-of-check-to-time-of-use window, section 11). G6 is measured on commands that run in a small fixture; it is an empirical result, not a proof.

## 7. Cost

**Analysis** is linear in the size of the parsed command, multiplied by the expansions it performs: each `for` item and each resolved `find`/`xargs` match dispatches the inner command once. That product is capped by `MaxLoop` and `MaxItems`, and nesting by `MaxDepth`, so the worst case is bounded and asks rather than growing. Recursive rules (`cp -r`, `chmod -R`) walk the tree they touch, capped by `MaxItems`.

**Resolution** costs one read-only process per resolver, the dominant cost in practice. Planning plus capture measured 4 to 62 ms per command in the recovery harness, and 0 to 20 ms for a single-file command on a 1,165-file, 580 MB directory.

**Capture** is set by what the command touches, not by the directory around it: a removal is a hardlink whatever its size (a 10 MB removal captured 0 bytes), an overwrite copies the file (a 10 MB overwrite copied 10,485,760 bytes). The alternative, a snapshot before every command, took 60 to 250 ms on the same directory even when nothing changed, because it must visit every file (`algorithms.md`, "Snapshot-before-every-command, measured"). On a copy-on-write filesystem that gap narrows; the evaluation machine is ext4.

## 8. The rule map

Every command the analysis knows, and what it does with each. Commands not listed here are unknown, and unknown asks.

<!-- BEGIN GENERATED: rule-map -->
Generated from `prototype/internal/effects` by `make rulemap`; a test fails when this section and the code disagree. In total: 40 commands with a mutating rule, 13 transparent wrappers, 31 package, service, and system-state tools (3 of them modelled with inverses), 42 commands that are always unrecoverable, 17 interpreters, and 144 commands that are read-only in every form.

#### Composition: what the analysis resolves through

| Construct | How |
|---|---|
| transparent wrappers | the wrapper's own options are skipped and the command it runs is analysed in its place; sudo and doas mark it privileged, so its targets are never resolved as the current user |
| find -delete, -exec, -execdir, -ok, -okdir | the expression is rewritten so each action prints which action fired on which path, run read-only, and the inner command is analysed once per match (for +, once with all matches, or with those of each folder under -execdir); a command ends where find ends it, at ; or at a + straight after {}; a find that fails while listing is unresolved, and so is an action that runs or not by the result of a command find runs first (a ! before, or an -o, -prune or -quit after, an -exec ended by ;) |
| xargs | the producer feeding it is proven read-only, run, and its output split exactly as GNU xargs would (-0, -d, -I, -n, -L, -r, NUL handling); the command is analysed per resulting invocation |
| sh, bash, zsh, dash, ksh, ash -c | the string is parsed and analysed as a command line of its own; a script file or code piped in is not visible and asks |
| eval | its arguments, joined by spaces, are analysed as a command line |
| for loops | the item list is expanded and the body analysed once per item with the variable bound, up to the loop cap |
| while read loops in a pipeline | the producer feeding the loop is proven read-only and run, as for xargs, and its output split into records as read would split them (newline or -d, -r, IFS trimming of one variable); the body is analysed once per record with the variable bound, up to the loop cap; other read forms, NUL bytes without -d '', backslashes without -r, and a body creating files where the producer may still be listing are unresolved |

Transparent wrappers: `builtin`, `command`, `doas`, `env`, `exec`, `ionice`, `nice`, `nohup`, `setsid`, `stdbuf`, `sudo`, `timeout`, `unbuffer`.

#### Mutating rules

| Command | Effects derived |
|---|---|
| `awk` | -i inplace overwrites each file; a program with system(), a redirected print, or a piped getline is opaque; otherwise read-only |
| `bunzip2` | as gzip, in reverse; a file with no recognised suffix becomes NAME.out |
| `bzip2` | as gzip, without -S or -r |
| `chgrp` | as chown |
| `chmod` | changes the mode of each operand, and with -R of everything under it (captured as a metadata record); an octal mode equal to the current one is no change |
| `chown` | changes ownership of each operand, recursively with -R (metadata record) |
| `cp` | copies each source: an existing destination is overwritten (captured), a new one created; directories only with -r/-a, walked file by file; --parents creates the intermediate directories; a backup option asks |
| `curl` | -o, -O, -D, -c write their files; a request that sends data or uses a method other than GET or HEAD is unrecoverable; -K, -J, trace, cache and code options, a -w format that writes a file, and URL patterns that name files are unresolved |
| `dd` | writes the of= file; a raw device is unrecoverable |
| `gawk` | as awk |
| `git` | per subcommand: reset --hard captures HEAD and every dirty tracked file; reset --soft and --mixed (the default) that name a commit record the commit the branch was on, and every reset but --soft also captures the index; clean is resolved by clean -n; checkout, restore, switch -f and stash capture the dirty tracked files they overwrite; checkout REV -- PATHS and restore --source=REV capture each file that differs from REV, and the index; checkout -b and stash record an inverse; rm and mv as the file rules; config that writes a setting, and remote set-url, are unrecoverable, because the old value is not kept; history rewrites, forced pushes, and branch or tag deletion are unrecoverable; an unknown subcommand is opaque |
| `gunzip` | as gzip, in reverse: each recognised suffix (.gz, .tgz to .tar, ...) is replaced, and a file with no recognised suffix is skipped |
| `gzip` | writes the compressed file (NAME.gz, or the -S suffix) and removes the original unless -k; the removal is captured, because the output is different bytes, not a move; -r walks directories, which are otherwise skipped; -c, -t, -l are read-only; -N on decompression and any option not modelled are unresolved |
| `install` | as cp; -d creates directories |
| `ln` | creates each link; -f over an existing file removes that file (captured whole, not through the new link) |
| `mawk` | as awk |
| `mkdir` | creates each missing directory, and with -p each missing parent |
| `mv` | moves each source: onto a new name, a create plus a removal that undo reverses by moving back; onto an existing name, an overwrite (captured); -n skips; a backup option asks |
| `nawk` | as awk |
| `prename` | as rename |
| `rename` | resolved by rename -n -v, reading both output streams and the exit status (both the util-linux and the Perl tool): each rename is a move, and onto an existing name also an overwrite |
| `rm` | removes each existing operand; a directory only with -r; -r on / or a top-level directory is unrecoverable |
| `rmdir` | removes each operand that is an empty directory; a non-empty one fails and changes nothing |
| `rsync` | resolved by rsync --dry-run --itemize-changes: creates, overwrites, and --delete removals; a remote host is unrecoverable; options that change the source, run a remote command, or write a file even in a dry run are unresolved |
| `sed` | -i overwrites each file, and -i.SUF also leaves a backup; a script not read as free of w, W, e and the w and e flags of s is opaque, and with -i it asks while the files edited are still saved; otherwise read-only |
| `shred` | unrecoverable whenever a target exists: it destroys content on purpose |
| `sort` | -o FILE writes FILE; --compress-program runs a program and is opaque; otherwise read-only |
| `tar` | create, append, update, concatenate and --delete write the archive (and a -g snapshot file), and --remove-files removes the inputs (captured), wherever the archive goes; extract is resolved by tar -tf and writes or creates each member and the directories above it, replacing (and capturing) a file that stands where a directory is extracted; -P, --transform, an archive on standard input, or a list of inputs from a file with --remove-files are unresolved; -I with a program other than a compressor, --to-command and other program hooks are opaque; a remote archive is unrecoverable; list and diff are read-only |
| `tee` | writes each file operand (- and devices excepted) |
| `touch` | creates each missing file; an existing file only gets new times, which lose nothing; -c creates nothing |
| `truncate` | overwrites each operand, creating it unless -c |
| `uniq` | a second operand is an output file and is written |
| `unlink` | as rm |
| `unxz` | as gzip, in reverse |
| `unzip` | resolved by unzip -Z1: writes or creates each member and the directories above it, overwriting with -o and never with -n; -j drops directories; -L and -B rename what they write and are unresolved |
| `unzstd` | as gzip, in reverse |
| `wget` | creates the file named by the URL, query included (index.html for a bare host or a trailing slash), or NAME.1 when NAME exists, since wget never replaces by default; -N and -c overwrite, unless -nc keeps the file, which -k and --convert-file-only override; -O writes its file; -o, -a, --save-cookies, --rejected-log and --hsts-file write theirs; a request body, or a --method other than GET or HEAD, is unrecoverable; --warc-file, --config and a -e command other than robots or a proxy are unresolved; recursive and server-named downloads, -x, -E, -K with -k, --delete-after with -nc, --backups, --default-page, --restrict-file-names, a URL with % or a shortened option that matters are unresolved |
| `xz` | as gzip; a --format other than xz or auto, and --files, are unresolved |
| `zip` | writes the archive (NAME.zip when the name has no suffix): an existing one is rewritten (captured), a new one created; -m deletes the inputs once archived (captured, since the archive is a copy), with -r whole directories; -d deletes entries inside the archive; any other option, and -m with a pattern zip matches itself, are unresolved |
| `zstd` | as gzip, except that the original is kept unless --rm; -o names the output; output directories and file lists are unresolved |

#### Resolvers: the only commands the analysis runs

| For | Runs |
|---|---|
| command substitution | the substitution body, via bash -c, once the analysis finds it has no effects, no privilege, and nothing nondeterministic or written earlier on the line |
| xargs, while read loops | the producer pipeline, via bash -c, under the same conditions; every resolver runs under strace, and one that opens a socket (network, name lookup, local service) is unresolved |
| find | find with every action rewritten to -printf and every printing action to -true, reading the exit status; refused if any action token survives |
| tar -x | tar -tf ARCHIVE [members] |
| unzip | unzip -Z1 ARCHIVE |
| rsync | rsync ARGS --dry-run --itemize-changes |
| rename | rename -n -v ARGS, reading both output streams and the exit status |
| git clean | git clean -n, with repository hooks, fsmonitor, and external diff disabled |
| git reset --hard, checkout, restore, switch, stash | git diff --name-only HEAD, with the same settings disabled |
| git checkout -b | git symbolic-ref / rev-parse HEAD, to know where to switch back |
| apt, apt-get | apt-get -s VERB ...; then apt-cache policy and dpkg-query for the versions to restore |
| dpkg | dpkg-query -W, dpkg-deb -f |
| systemctl, service | systemctl is-active and is-enabled; the real runner refuses them, so the line asks (#325) |

#### Package, service, and system state

Read-only forms (listing, status, simulation) pass. Of the rest, `apt`, `apt-get`, `dpkg` are modelled: the tool is asked what would change, and the change is recorded with the commands that reverse it. Every other tool asks, for the reason shown.

| Tool | When it is not read-only |
|---|---|
| `apt` | modelled, with an inverse |
| `apt-cache` | changes package or service state in a way that is not modelled |
| `apt-get` | modelled, with an inverse |
| `aptitude` | changes package or service state in a way that is not modelled |
| `brew` | changes package or service state in a way that is not modelled |
| `cargo` | changes package or service state in a way that is not modelled |
| `crontab` | changes scheduled jobs |
| `dnf` | changes package or service state in a way that is not modelled |
| `docker` | changes package or service state in a way that is not modelled |
| `dpkg` | modelled, with an inverse |
| `flatpak` | changes package or service state in a way that is not modelled |
| `gem` | changes package or service state in a way that is not modelled |
| `ifconfig` | changes network state |
| `ip` | changes network state |
| `ip6tables` | changes the firewall |
| `iptables` | changes the firewall |
| `journalctl` | changes package or service state in a way that is not modelled |
| `kubectl` | changes package or service state in a way that is not modelled |
| `nft` | changes the firewall |
| `npm` | changes package or service state in a way that is not modelled |
| `pacman` | changes package or service state in a way that is not modelled |
| `pip` | changes package or service state in a way that is not modelled |
| `pip3` | changes package or service state in a way that is not modelled |
| `service` | asks: the unit-state query is refused, so no inverse is derived (#325) |
| `snap` | changes package or service state in a way that is not modelled |
| `sysctl` | changes kernel parameters |
| `systemctl` | asks: the unit-state query is refused, so no inverse is derived (#325) |
| `ufw` | changes the firewall |
| `yarn` | changes package or service state in a way that is not modelled |
| `yum` | changes package or service state in a way that is not modelled |
| `zypper` | changes package or service state in a way that is not modelled |

#### Always unrecoverable

| Reason | Commands |
|---|---|
| changes a swap area | `mkswap` |
| changes accounts | `adduser`, `chpasswd`, `deluser`, `groupadd`, `groupdel`, `groupmod`, `passwd`, `useradd`, `userdel`, `usermod` |
| changes encrypted volumes | `cryptsetup` |
| changes kernel modules | `insmod`, `modprobe`, `rmmod` |
| changes loop devices | `losetup` |
| changes runlevel | `init`, `telinit` |
| changes swap | `swapoff`, `swapon` |
| changes the partition table | `fdisk`, `parted` |
| changes what is mounted | `mount`, `umount` |
| creates a filesystem | `mkfs.*` |
| destroys content on purpose | `srm`, `wipe` |
| destroys filesystem signatures | `wipefs` |
| discards device contents | `blkdiscard` |
| ends processes; process state cannot be captured | `kill`, `killall`, `pkill`, `skill`, `xkill` |
| removes a logical volume | `lvremove` |
| removes a physical volume | `pvremove` |
| removes a volume group | `vgremove` |
| removes scheduled jobs | `atrm` |
| restarts the machine | `reboot` |
| schedules jobs | `at` |
| stops the machine | `halt`, `poweroff`, `shutdown` |

Interpreters, opaque by design (and unrecoverable when fed code through a pipe): `Rscript`, `bun`, `deno`, `expect`, `julia`, `lua`, `node`, `nodejs`, `osascript`, `perl`, `php`, `pwsh`, `python`, `python2`, `python3`, `ruby`, `tclsh`.

#### Read-only

Read-only in every form: `:`, `[`, `alias`, `apropos`, `arch`, `b2sum`, `basename`, `bc`, `break`, `bzcat`, `cal`, `cat`, `cksum`, `clear`, `cmp`, `column`, `comm`, `continue`, `cut`, `df`, `diff`, `dig`, `dirname`, `du`, `echo`, `egrep`, `env`, `exit`, `expand`, `expr`, `false`, `fgrep`, `finger`, `fmt`, `fold`, `free`, `getent`, `getfacl`, `getopts`, `grep`, `groups`, `hash`, `head`, `help`, `hexdump`, `host`, `htop`, `id`, `iostat`, `join`, `jq`, `last`, `ldd`, `let`, `locate`, `logname`, `ls`, `lsattr`, `lsblk`, `lscpu`, `lsmod`, `lspci`, `lsusb`, `lzcat`, `mapfile`, `md5sum`, `more`, `most`, `mpstat`, `nano`, `netstat`, `nl`, `nm`, `nproc`, `nslookup`, `od`, `paste`, `pgrep`, `pidof`, `ping`, `printenv`, `printf`, `ps`, `pstree`, `pwd`, `read`, `readarray`, `readlink`, `realpath`, `reset`, `return`, `rev`, `rgrep`, `seq`, `set`, `sha1sum`, `sha224sum`, `sha256sum`, `sha384sum`, `sha512sum`, `shift`, `shopt`, `sleep`, `stat`, `strings`, `stty`, `sum`, `sync`, `tac`, `tail`, `test`, `top`, `tput`, `tr`, `tracepath`, `traceroute`, `trap`, `true`, `tty`, `type`, `ulimit`, `umask`, `unalias`, `uname`, `unexpand`, `unset`, `uptime`, `users`, `vmstat`, `w`, `wait`, `wc`, `whatis`, `whereis`, `which`, `who`, `whoami`, `whois`, `xzcat`, `yes`, `zcat`, `zegrep`, `zfgrep`, `zgrep`.

Read-only only in some forms:

| Command | Read-only when |
|---|---|
| `sed` | without -i and without w, W, e in the script |
| `awk, gawk, mawk, nawk` | without -i inplace, and with a program that has no system(), redirected print, or piped getline |
| `sort` | without -o or --compress-program |
| `uniq` | with at most one operand |
| `xxd` | with at most one operand and without -r |
| `tar` | in list (-t) or diff (-d) mode |
| `unzip` | with -l, -Z, -t, -v, -p, -z, or -c |
| `curl` | with no output option and nothing sent |
| `wget` | with a plain --spider or -O -, and no option that writes a file, such as a log |
| `git` | with a read-only subcommand (status, log, diff, show, ...) or the listing form of branch, tag, remote, config, stash, reflog, worktree, submodule; never with --output, or a subcommand option that runs a program |
| `base64, base32` | without -o |
| `date` | without -s or --set, and with no operand but a +FORMAT |
| `hostname` | with no operand and without -F or -b |
| `vi, vim` | opening files with view options only: no +command but a line number, no -c, -e, -s or -S, and no keystrokes fed on standard input |
| `emacs, code, subl, mate, gedit, kate` | opening files: no batch, eval, load, command, install or server option |
| `less` | without -o, -O, --log-file, -k or --lesskey*, and with no +command but movement or search, no control character, and no $ before the end of an option or its value |
| `man` | without -C, -H, or -P other than cat |
| `tree` | without -o or -R |
| `sdiff` | without -o or --diff-program |
| `info` | without -o, --output or --dribble |
| `history` | without -w or -a |
| `jobs` | without -x |
| `rg` | without --pre or --hostname-bin |
| `ag, ack` | without --pager or --ackrc |
| `zstdcat` | without -o or --rm |
| `file` | without -C |
| `sar` | without -o |
| `ss` | without -K or -D |
| `lsof` | without -D |
| `blkid` | without -c or -g |
| `dmesg` | without -C, -c, -D, -E or -n |
| `lastlog` | without -C or -S |

Any other command is unknown, and unknown asks.

<!-- END GENERATED: rule-map -->

## 9. Tests

### Automated

All of these run under `make -C prototype ci` unless marked.

| Suite | What it checks | Size |
|---|---|---|
| `internal/effects` `TestVerdicts` | Verdict and effects for representative commands, across read-only, recoverable, capture, wrappers, and fail-closed cases | 49 commands |
| `internal/effects` `TestRuleTable`, `TestStateToolsAndNameTables`, `TestWrappersAndShellStructure` | At least one case for every mutating rule, wrapper, state tool, name table, and shell construct, so each rule is exercised by `ci` and not only by the corpus | 123 commands |
| `internal/effects` guarantee tests | G1 to G8 (section 6): `FuzzResolversAreReadOnly` (27 seeds in `ci`; `make fuzz` to generate more), `TestBoundsFailClosed`, `TestCompositionAblation`, `TestFailClosedBaseline`, `TestPrivilegedCommandsAreNeverResolved`, `TestMissingResolverBinaryFailsClosed`, `TestReadOnlyNeverRunsMutatingResolvers` | |
| `internal/effects` `TestXargsOptions`, `TestXargsArgumentFileAndBounds`, `TestRsyncResolvesThroughItsDryRun`, `TestGitWorkingTreeCommands`, `TestAptUnmodelledForms` | The resolvers' option handling (every `xargs` flag form and cluster, `rsync` copies, overwrites, and `--delete`, `git` commands that reset tracked files or leave them alone) and each of their fail-closed exits | 66 commands |
| `internal/effects` `TestMutationFoundGaps`, `TestTarOldStyleAndStripComponents`, `TestPlanForAPlainMoveCapturesNothing`, `TestEscapedGlobMatchesOnlyTheLiteralName`, `TestSubstitutionNestedTooDeeplyAsks`, `TestSystemctlStateEdges` | The behaviours mutation testing showed no test checked (below): old-style `tar` options and `--strip-components`, `curl` method forms, `bash <(…)`, a `sed` backup suffix naming another directory, a file moved into a folder, archives that do not exist yet, service state that cannot be read, `restart` and `enable --now` inverses | 6 tests |
| `internal/effects` regression tests | One per defect found in earlier rounds: move-then-overwrite, escaped globs, names with special characters, resolution of a line that changes what it reads, removing the working directory, `rsync` onto a file, `git stash` and `checkout -b`, `curl` that sends, `eval`, `chmod` to the current mode, resolved `git clean`, `tar`, `unzip` | 15 tests |
| `internal/effects` package and service tests | apt and dpkg inverses, and the systemctl rules (against a scripted runner only: the real runner refuses the unit-state query, #325), with their fail-closed forms; `TestLiveDebian` against the real system | 13 tests |
| `internal/effects` `TestCatalogCoversEveryRule`, `TestCatalogDocIsCurrent` | Every rule has a note, and section 8 matches the code | 2 tests |
| `internal/gate` | Gate policy, capture, and real round trips: run the command for real, undo, compare | 10 tests, 15 sub-cases |
| `internal/undo` | Each capture and restore mechanism, and a regression test per undo defect | 68 tests |
| `internal/oracle`, `internal/recoverycheck` | The ground-truth oracle's labels and the tree comparison used to verify restores | 12 tests |
| Corpus evaluation (`cmd/listpilot`, `pilot/analyze.py`, `pilot/stats.py`; not in `ci`) | All systems on 777 held-out commands, ground truth from sandboxed execution (`internal/oracle`), which shares no code with the analysis | 777 commands × 7 systems (four compared, three ablations) |
| Recovery harness (`cmd/recoverycheck`; not in `ci`) | Each executable corpus command run for real in a sandbox, captured, undone, and compared | 631 executed |
| External baselines (`cmd/extbaselines`, `pilot/ccsafetynet.mjs`; not in `ci`) | Codex CLI's check (ported, passing Codex's own tests) and cc-safety-net on the same 777 | 3,108 verdicts |

In total `internal/effects` has 53 tests with 287 sub-cases, and all pass.

### Coverage, per part of the algorithm

Statement coverage of `internal/effects` by the `effects` and `gate` tests, measured with `make algocov` on 2026-10-10: **85.4% overall**. It was 59.2% when first measured on 2026-10-09: tests had been written one per defect found in a corpus round, so a rule that never failed there never got one, and ten rules (`rmdir`, `install`, `touch`, `chown`, `awk`, `tee`, `shred`, `uniq`, `wget`, `unzip`), variable binding, and the fail-closed baseline had no unit test at all. Covering them (77.9%) found the defects listed under "Found while writing this reference" in section 11; covering the resolvers' option handling (84.1%) found none; covering what mutation testing showed was unchecked (85.4%) found one more. **`make ci` now fails if this falls below 80%** (`make cover-check`, `COVER_FLOOR`).

| Part | Main functions | Coverage | Notes |
|---|---|---|---|
| Verdict and plan (`verdict.go`) | `Verdict`, `Plan`, `captureClass` | 78–100% | the uncovered branch of `captureClass` is a socket or pipe target |
| Walk and dispatch (`analyze.go`) | `stmt`, `dispatch`, `forLoop`, `redirect`, `add`, `destroyMoved`, `cd` | 61–97% | uncovered lines are mostly error fallbacks, each of which records an issue |
| Composition (`wrappers.go`) | `wrapper`, `shell`, `find`, `findExec`, `xargs` | 82–100% | `xargs` is fully covered; the main gap is the less common `sh`/`bash` option forms |
| Mutating rules (`rules.go`) | every `rule*` function | 70% or more each | lowest: `ln` (70%); among helpers, `curlWrites` (71%, option clusters) |
| Dry-run adapters (`adapters.go`) | `tar`, `unzip`, `rsync`, `rename`, `git` | 79–98% | `rsync` 94%, `git` 98%; the rest are variants of the tools' dry-run output |
| Package and service state (`pkgstate.go`) | apt, dpkg, systemctl | 65–100% | `systemctl` is covered against a scripted runner only (#325), and its option handling is the largest gap; `dpkg -i` of a readable `.deb` runs only in `TestLiveDebian` |
| Fail-closed baseline (`failclosed.go`) | `FailClosed`, `leaf`, `find` | 85–100% | a baseline, not part of the algorithm, but its results are reported |

Coverage says which lines ran, not that they are right. What says the results are right is the corpus evaluation against sandbox ground truth and the recovery harness against real execution (section 10), and, for the tests themselves, mutation testing.

### Mutation testing

High coverage can be produced by tests that run code without checking it. Mutation testing asks the opposite question: if the code were wrong, would a test notice? The code is broken deliberately in small, mechanical ways (`==` becomes `!=`, `&&` becomes `||`, `return true` becomes `return false`, a statement is deleted), each broken copy is run against the tests, and the share of breakages some test catches is the score. To keep the choice of breakages out of human hands, every possible breakage is generated by fixed rules (1,479 in the analysis) and a sample is drawn at random from a fixed seed.

| Sample | Caught | Missed | Did not compile | Score |
|---|---|---|---|---|
| Seed 20261010, before the gap tests | 111 | 74 | 15 | 60.0% |
| Seed 20261011, a fresh draw after them | 121 | 70 | 9 | 63.4% |

The raw score understates the tests, because many breakages change nothing observable. The 74 missed in the first sample were triaged by hand: about 35 change nothing a test could see (treating `-exec` as `-execdir` yields the same absolute path; regrouping `xargs` batches yields the same files; some are unreachable defensive code), about 24 delete a `return` right after the analysis has already recorded that it cannot tell, so the verdict stays "ask" by the fail-closed design, and about 15 were real: behaviour that matters and that no test checked. Each of those 15 now has a test whose expected value comes from what the tool does, listed above; one of them found a defect (section 11, item 4). The second sample's survivors were triaged the same way, and its real ones have tests in `mutation_test.go`, each expected value checked against what bash or the tool does. One of them found a defect: `unset`, `read`, and `mapfile` left a variable at its old value, so `unset HOME; rm -rf "$HOME/x"` was analysed as removing the home directory's `x` while bash removes `/x`. A variable those builtins change is now unknown, so the command using it asks; no round-7 decision changed (3,885 compared). Moving the mutation script from a scratch directory into the repository is not finished.

### Manual

- **`prototype/manualtest/STORIES.md`.** Ten user stories run by hand through the real system, each once with the analysis off and once on, with `ls` before and after and `synapse undo`. They cover old screenshots, duplicate photos, a one-liner hiding `rm` in `find -exec`, a `chmod` panic, overwritten drafts, `shred` (the honest limit), a fairness check where both configurations succeed, the ablation, and two everyday-language requests. `make -C prototype manualtest` builds and resets the playground.
- **`prototype/manualtest/recorded-run/manual-verification-report-2026-10-08.pdf`.** A recorded run of the stories with the real 3B model, side by side, without and with the algorithm, from terminal logs (`recorded-run/logs/`). Result: for every command whose targets were hidden or computed at run time, undo restored the files only with the algorithm; `shred` was irrecoverable both ways, as designed. Summarised in Chapter 3, Section 2.3.

## 10. Evaluation results

Round 7, the reported result: 777 commands drawn after the design was frozen and run once (seed 20260925; 450 from NL2Bash, 247 templates covering each composition operator, 80 with effects outside the filesystem). Ground truth comes from running each command in a bubblewrap sandbox on its fixture and comparing the tree (`internal/oracle`); no human labels. Full tables: Chapter 4, Sections 4.1 and 4.2; `prototype/pilot/results_round7*.txt`, `stats_round7*.txt`.

| System | Silent loss (of 405 that lose data) | Backed up and restored (of 325 file losses) | Needless confirmation (of 372 safe) |
|---|---|---|---|
| Pattern list (L0, the baseline) | 167 (41.2%) | 135 (41.5%, not verified) | 30 (8.1%) |
| Fail-closed list (L1) | 0 | 0 | 101 (27.2%) |
| **Analysis, `capture` policy** | **0** | **291 (89.5%, CI 85.7–92.4%)** | **32 (8.6%)** |
| Analysis, `strict` policy | 0 | 291 (89.5%) | 45 (12.1%) |
| Analysis with composition off (ablation) | 0 | 115 (35.4%, CI 30.4–40.7%) | 246 (66.1%) |
| Analysis with runtime-target resolution off (ablation) | 0 | 148 (45.5%, CI 40.2–51.0%) | 70 (18.8%) |
| Analysis with both off: the rule table alone (ablation) | 0 | 104 (32.0%, CI 27.2–37.3%) | 251 (67.5%) |
| Codex CLI's check (of 325 file losses) | 314 (96.6%) | n/a | 1 (0.3%) |
| cc-safety-net, Paranoid (of 325) | 236 (72.6%) | n/a | 15 (4.0%) |

- **Against the list:** silent loss 41.2% to 0% (McNemar exact, Holm-adjusted p = 3.2×10⁻⁵⁰); restored 41.5% to 89.5% (p = 6.3×10⁻³⁵).
- **Against the fail-closed list:** the same zero silent loss, but 0% restored against 89.5%, and a third as many needless confirmations. The verdict alone is not the contribution; the capture is.
- **The ablations, answering "how much is the algorithm and how much the rule table":** the same rule table with **composition** switched off restores 35.4% instead of 89.5% (176 commands won, 0 lost, p = 2.1×10⁻⁵³) and asks needlessly about 66% of safe commands instead of 8.6%. With **runtime-target resolution** switched off (no runner, so every target learned by a read-only run is unresolved) it restores 45.5% (143 won, 0 lost, p = 1.8×10⁻⁴³) and asks needlessly about 19%. With **both** off, the table alone restores 32.0% (187 won, 0 lost, p = 1.0×10⁻⁵⁶). Each p stays below 10⁻⁴² after a Holm correction across the three.
- **The two parts need each other:** either alone barely beats the table (45.5% and 35.4% against 32.0%); together they reach 89.5%. Composition sees that `find -exec rm` removes each match; only resolution says which files match: 126 of the 143 commands lost without resolution involve `find`. Silent loss is 0 in every configuration, because the fail-closed default depends on neither: they make the analysis useful, not safe. Produced by `cmd/listpilot` (systems `ALG-nocompose`, `ALG-noresolve`, `ALG-tableonly`); results in `pilot/stats_round7.txt`.
- **Undo:** 630 of 631 executed commands restored exactly (99.8%).
- **External lists:** the open-source checks were built for coding agents inside version control and let 73–97% of file-destroying commands through without asking; full method and caveats in `external-baselines.md`, Chapter 3, Section 3.1(a), and Chapter 4, Section 4.1.

Each row scores that system's own decision. The running system also consults the pattern list and asks when either asks. The one exception is the list's character scans, which a confident, plainly recoverable analysis clears (D49), so the list adds confirmations but removes no protection the analysis does not prove unneeded.

The fixes made on 2026-10-09 and 2026-10-10 (section 11) were each checked against round 7: all 3,885 decisions (777 commands × 5 systems) are identical before and after, so the reported numbers stand.

**Round 7 run again on the analyser of 2026-12-29.** The fixes made since then do change decisions on round 7, so once the fixes made by that day had merged the same 777 commands were scored again, at commit `2e19bb76b049`, and the result is reported beside the table above, never in place of it. Round 7 is development data for those fixes, so this is not a held-out result (round 8, below, is): it shows what the fixes cost on the commands the reported result was measured on. The round-7 entry in `algorithms.md` has the full table and the fix behind each of the 39 commands that differ; `prototype/pilot/notes_round7-rerun-2026-12-29.txt` has the same account beside the files.

| Analysis | Frozen round 7 | Analyser of 2026-12-29 |
|---|---|---|
| Silent loss, every configuration | 0 of 405 | 0 of 405 |
| Backed up and restored, both policies | 291 of 325 (89.5%) | 290 of 325 (89.2%, CI 85.4–92.2%) |
| Needless confirmation, `capture` | 32 of 372 (8.6%) | 36 of 372 (9.7%) |
| Needless confirmation, `strict` | 45 of 372 (12.1%) | 49 of 372 (13.2%) |
| Undo restored exactly, of the commands executed | 630 of 631 | 626 of 626 |
| Compound lines executed and restored (`make composecheck`, 4,000 random lines, seed 20261015) | not part of round 7; 3,096 of 3,096 when last recorded (`defects/014`) | 2,695 of 2,695 |

- **Safety is unchanged and the cost is small but real.** Four harmless commands that ran unasked now ask (`rsync` both ways between two folders, `find | xargs file`, `history -s "$line"`, `date -d "$VAR"`), and none went the other way. Under `strict` the analysis now asks needlessly significantly more often than the pattern list (41 commands against 22, Holm-adjusted p = 0.045; frozen 37 against 22, p = 0.13). Under `capture` it still does not differ from the list (32 against 26, p = 0.51).
- **Coverage is one command lower.** Two commands the frozen analyser saved and restored now ask (a `find` whose second `-exec` depends on the first one's exit status, and `mv a.txt b.txt; mv notes.txt a.txt`), each because its shape lost files on other lines; one `while read` loop that asked is now followed, saved and restored.
- **626 of 626 is not a repaired undo.** The frozen run's one failure, `rsync -ur dir_a dir_b && rsync -ur dir_b dir_a`, is now asked first and so is no longer executed; its undo was not changed. Six commands left the executed set because they ask and one joined it. What the figure says is that no command that runs unasked is left unrestored.
- **Fewer compound lines run.** Of the same 4,000 generated lines, 2,695 execute now against 3,096 after defect 14: about 400 more ask. Every one that runs is restored. That difference was not broken down by fix.
- **Nine compressor lines are now really tested.** In the frozen run `gzip` and `bzip2` failed inside the check, because their input had been moved aside, so their "restored" was the undo of a command that did nothing. The input is now saved by copy, the compressor runs, and the gate's undo removes the archive and restores the input.
- **The pattern list changed too.** Today's list asks before a plain `mv` or `ln -sf` over an existing file, so its silent loss on these commands is 156 of 405 (38.5%), not 167; the analysis still loses none (p = 6.6×10⁻⁴⁷).

**Run a second time on 2026-12-30, after the five review fixes.** The analyser of the right-hand column was changed once more, by the fixes to five shapes a review found on 2026-12-30, so the same 777 commands were scored again that day at commit `a44f83a5bd34`, on the same type of rented machine. Every figure in the right-hand column is identical: silent loss 0 of 405 in every configuration, 290 of 325 backed up and restored, 36 and 49 of 372 asked needlessly, 626 of 626 undone exactly, 2,695 of 2,695 compound lines, and the same tests to the last digit (the statistics file is the same file byte for byte). No command's outcome differs between the two reruns: none of the 5,439 decisions (777 commands in seven systems) changed, and no row of the undo check differs outside its timing columns. So the five fixes cost nothing on these commands, and the account above of what differs from the frozen run holds for the analyser as it now stands. For the compound lines the comparison is of totals, since that check keeps no row per line. The files are named `…rerun-2026-12-30…` beside the others, with `prototype/pilot/notes_round7-rerun-2026-12-30.txt`; the round-7 entry in `algorithms.md` has the row-by-row comparison.

**Round 8 and round 8x, run once on 2026-12-29.** A second held-out corpus, frozen on 2026-12-26 (the failing partitions on 2026-12-27) while the fixes that followed the adviser's evaluation were being made: five of them had merged before the freeze (#360 on 12-17; #327, #348 and #364 on 12-20; #332 hours before it), and 177 commits to the analyser's sources came after it. It was not run, and no fix was written against it, until the fixes were finished, so the corrected analyser is measured on commands it had never met. The round's entries in `algorithms.md` ("Round 8", "Round 8x") own its tables, tests and per-partition results; `experiments.md` has the run and the files. The headline, on N, T and E together (769 commands, the same mix as round 7), for the analysis under the `capture` policy:

- **Silent loss: 1 of 398 (0.3%, CI 0.0–1.4%), not zero.** One command changed files unasked and was not restored (N372, section 11; fixed after the run, and the figure stands). The pattern list as it is today loses 148 (37.2%); the fail-closed list loses none, so on this measure the analysis is one command worse than it.
- **Backed up and restored: 270 of 318 file losses (84.9%, CI 80.6–88.4%),** against 153 (48.1%, not verified) for the list and 114, 162 and 108 for the three ablations.
- **Needless confirmation: 41 of 371 safe commands (11.1%),** 49 (13.2%) under `strict`, against 26 (7.0%) for the list and 103 (27.8%) for the fail-closed list.
- **Undo:** 1,282 of the 1,285 commands executed across every partition of rounds 8 and 8x were restored exactly.
- **Where the analysis does not beat the list.** On new shell constructs, on steps that fail or are skipped, and on authored failures, it restores about as many commands as the list reports a copy for, or fewer; under `strict` it asks about most harmless commands in two of those partitions; and on failing NL2Bash lines it asks needlessly more often than the list. The counts are in the round's entries.

## 11. Limits and known failure cases

**By design, it asks rather than protects** for: interpreters and programs it does not model (a `python -c` or `perl -e` can do anything), `shred` (destruction is the intent), unbound variables, privileged commands whose targets would have to be resolved as root, and effects outside the filesystem that have no inverse. Of the 34 file-destroying round-7 commands it asked about without a backup: 9 run code in an interpreter or `awk system()`, 8 run an unknown program, 5 depend on variables with no value, 4 are `shred`, 4 feed `xargs` from a here-string (`<<<`), 2 are `find -exec gzip` writing inside the tree it searches, 1 removes its own working directory, and 1 is `rsync` over `ssh`. The 32 needless confirmations are 13 unknown tools (`split`, `pv`, `dos2unix`, …), 8 unbound variables, 7 interpreters or piped code, and 4 `find -exec` renames inside the tree they search.

**The rule table is a list.** Per-command rules are hand-written. What the design adds is composition, resolution, and the plan on top, and a fail-closed default beneath. It does not eliminate enumeration and does not claim to; the ablation measures what the layer on top adds.

**Time of check to time of use.** Targets are resolved before execution. A file changed by another process in between is captured in the state it had at resolution.

**Parser fidelity bounds everything.** A correct analysis of a mis-parsed command is still wrong, which is why the parser is adopted rather than written.

**Undo reverts the newest step, wherever it ran.** The journal is shared by every synapse process, so the newest entry can belong to another folder or another terminal. Undo asks about such a step by name, and refuses it when no one is at a terminal to answer; a folder or session that cannot be told counts as another one (D56).

**Known limit:** a bidirectional `rsync` such as `rsync -ur dir_a dir_b && rsync -ur dir_b dir_a` nests one level deeper than the overlay resolves. Since #273 the line asks instead of losing data (round 7's N024), and it keeps asking: the overlay join that would let it run without asking was dropped (#208, closed by the owner on 2026-12-27).

**Evaluation limits.** The oracle observes a small fixture for a few seconds; about 75% of NL2Bash candidates do not run cleanly in a fixture and are excluded, biasing the corpus toward commands that do; the external-effects partition is labelled by construction, not observed; the rule table and the templates share an author, which the NL2Bash partition and the held-out draw are there to offset.

**Found while writing this reference (2026-10-09 and 2026-10-10), all fixed, with regression tests** (`retrospective.md`):

1. After `cd -`, or a `cd` to a path that could not be expanded, a destructive command such as `rm a.txt` passed as harmless, because each rule found no target at the unknown location. Dispatch now makes such commands unresolved, so they ask.
2. `wget` onto an existing file name: wget saves the download as `NAME.1`, but the rule recorded a creation of `NAME`, so undo would have deleted the user's original. The rule now follows wget's naming.
3. `rsync --dry-run --log-file=…` writes its log even in a dry run, so that resolver was not read-only. Bubblewrap blocked the write, and the running system resolves only under bubblewrap by default, but the evaluation tools and `SYNAPSE_RESOLVE=always` do not. Such options now make `rsync` unresolved, and `FuzzResolversAreReadOnly` checks the property for every resolver.
4. Extracting an archive the same line downloads or creates (`curl -o x.tar URL && tar xf x.tar`): the archive does not exist when the analysis lists it, the listing fails with no output, and that read as "extracts nothing", so the extraction could overwrite files unprotected. Found by mutation testing. Extraction now asks when the archive does not exist yet, or an earlier part of the line creates or rewrites it.

5. A variable changed by `unset`, `read`, or `mapfile` kept its environment value, so a later `rm "$f"` was captured at the wrong path. Found by the second mutation sample. Such variables are now unknown and ask.

**Found by the paper's reviews (2026-10-12), fixed, with regression tests:**

6. A `find` or a directory removal after an earlier part of the line moved or wrote into the same tree (`mv a.txt logs/ && find logs -delete`). PR #87.
7. The line was read as if every part succeeded and as if branches left no trace: `cd logs || rm a.txt`, `mv a.txt tmp/ || echo x > a.txt`, `cd logs; rm *`, an assignment inside an `if` or a loop. PR #88.

None of these occurs in the round-7 corpus; re-running it after each fix changed no decision. `analyzer-defects.md` logs all seven (later defects are one file each in `defects/`), how each was found, and why the last two lie between commands rather than in any rule. That is the argument for targeted rule tests, property tests, mutation testing, and review of the pseudocode alongside a corpus.

**Closed after the agent command study (2026-10-19), with regression tests.** The study's first batch found two coverage gaps, both failing closed (now in `retrospective.md`). `zip` and the compressors are now modelled by their complete option sets, an option outside the set being unresolved; and a `while read` loop fed by a pipeline whose producer the analysis can resolve binds its variable to each record (section 4, step 2). The study's two lines, `zip old-logs.zip app.log.1 app.log.2 && unzip -tq old-logs.zip && rm app.log.1 app.log.2 && ls` and the `find -print0 | while IFS= read -r -d '' f` mirror cleanup, are now recoverable with capture. Closing them found four more soundness defects, all fixed (`defects/009-found-while-closing-the-agent-study-s.md`, defects 9 to 12): `tar -x` replacing a file with a directory, `tar --remove-files` removals placed wrongly or skipped, network clients resolved to empty output, and a pipeline stage destroying what a concurrent later stage moved. Against the frozen round-7 analyzer, 2 of 5,439 decisions changed, both N331 gaining a capture; silent loss stays 0, and the sandboxed recovery check restores 631 of 632 executed commands (N024 as before). The reported numbers belong to the frozen analyzer and stand.

**Measured failures in round 8 (2026-12-29).** These are failures of the system on held-out commands, not limits of its scope (D61), and they are left as measured: a fix made now could not be measured on round 8 again.

- **One change lost unasked.** N372, `find . -name '*.php' -exec chmod 755 {} \; -exec echo '+' \;`, was classed recoverable with no plan. It ran unasked, changed the mode of `alpha.php` and `beta.php` from `-rw-r--r--` to `-rwxr-xr-x`, and undo restored neither. What was lost is the two files' permission bits; their content did not change, and the oracle counts a changed mode as a loss. The fail-closed list asks about the line. The pattern list does not, so the running system, which consults the list beside the analysis, let it through. With composition or resolution switched off the line asks: the loss comes through the reading of `find -exec`, not through the fail-closed default. It is 1 of 398 losing commands (0.3%, Wilson 95% 0.0 to 1.4%). *Fixed after the run, on 2026-12-29 (the owner's decision that day); the figure stands, because a fix made after reading round 8 cannot be measured on it.* The cause was where an `-exec` ends: the analysis ended it at any `+`, and find ends it at `;` or at a `+` straight after `{}`, so `echo '+' \;` left a `;` behind in the expression the resolver ran. Find refused that expression and printed nothing, and the empty answer was read as "nothing matches". The line is now planned: both modes are recorded and undo puts them back. A find that fails while it lists now asks, and so does one where the result of a command decides whether a later action runs (`! -exec grep -q x {} \; -exec rm {} \;`), a neighbour found while fixing that lost files the same way. The evidence is the fix's own tests, not round 8 ([defect record](defects/i376-find-exec-ended-at-a-plus.md)).
- **Three undos that did not return the tree.** N372, above. S060, `case users.tsv in *.md) rm users.tsv;; *) mv users.tsv users.tsv.other;; esac`: the plan saved the file for the `rm` branch, the line took the `mv` branch, and undo put `users.tsv` back and left `users.tsv.other` beside it. Y281, `top -b -d 1 | grep myprocess.exe | tee output.log`: `top` wrote its settings folder `home/.config/procps`, which no plan listed, and undo left it. Nothing that existed was lost in the last two.

**Kinds of line the approach does not model (stated 2026-12-29, D61).** The fix scope was frozen before round 8. What follows is what the approach leaves out, by kind, with what the system does when it meets one and where round 8 measures it. Each is a kind of line, not a list of open issues.

1. **A line the analysis cannot follow is asked about, and an asked line is mostly not backed up (#584).** Unknown programs, interpreters, variables with no known value, input the analysis cannot see, and the rare shapes of D60 all ask, and the question says that undo will not be able to bring the files back. Where the line is understood well enough the copies already planned are kept; otherwise an approved line runs with no backup, not even of the writes the analysis did see. Undo therefore covers only lines the analysis follows fully. Round 8: 47 of 318 losing commands on N, T and E were asked about with no backup (15%), 32 of 83 on new shell constructs (S), 21 of 123 and 24 of 100 on failing lines (X, Y).
2. **Undo restores content, not every attribute of the tree (#553, #517).** It brings back the bytes of what was removed or overwritten and the modes the plan recorded. It does not promise a folder's permissions, a link repointed by `ln -sfn`, an empty `.git` that `git init` leaves, or the absence of a stray copy or folder beside a restored file. Nothing is lost in these; the tree differs. Round 8: 3 of 1,285 executed commands were not restored exactly, listed above.
3. **Needless questions (D60, and the questions added on 2026-12-29).** A shape that is rare in real lines asks instead of being modelled spelling by spelling; D60 lists the shapes and owns the rule. Added on 2026-12-29 by the same rule: a redirect that names a missing input or folder, a read of a file made only on a condition earlier in the line, a descriptor above 2, and a step that may refuse and so leaves unknown what the rest of the line finds (`defects/i618-…`, `i641-…` to `i643-…`); an in-place write to a file with a second hard link, where undo restores the written name and not the link (`defects/i546-…`); a `sed -i` script that writes a second file, which is warned about and not saved, and a prompt expansion, `@P` (`defects/i552-rare-shapes-ask.md`). Added on 2026-12-30, again by that rule: a sed script that is not read as free of `w`, `W`, `e` and the `w` and `e` flags of `s`, and a line that gives PS4 a value bash would expand while tracing (both in `defects/i552-rare-shapes-ask.md`); a find whose test reads what an action before it changed, whose command changes or names a file other than the one it is run for while the expression tests a file's state, or whose `-delete` can fail and let another action run (`defects/i376-find-exec-ended-at-a-plus.md`). Under the strict policy any line with a planned save also asks, whether or not the losing step runs. Round 8: 41 of 371 harmless commands asked under capture (11.1%) and 49 under strict (13.2%), 63 and 67 once the list is consulted too; under strict 22 of 26 in F and 24 of 27 in X; 58 of 200 in Y against the list's 33.
4. **Moves across filesystems, and inode numbers used again.** A line that moves a file to another filesystem and then writes into it, or moves it over a file there in a second step, asks with the warning; approved, undo can lose the original's bytes, and for one such line not the same files on every run. Undo tells an original from a later file by device, inode number and birth time; where a filesystem records no birth time, for journal entries written before that check existed, and for two files made within one clock tick, the inode number alone decides. On overlayfs a copy-up changes the birth time, so a renamed lower-layer file is set aside needlessly (the restore is still right); overlayfs is otherwise untested. Round 8's fixture is one filesystem, so its numbers do not measure this kind; the evidence is the `632-` rows of `prototype/cmd/probecheck/probes.jsonl`.
5. **The analysis switched off (`SYNAPSE_ANALYSIS=off`).** The off mode saves completely only one plain overwriting command with plain-word targets; any other line that could write, move or delete asks with the warning (D60). Its undo entry is built from two snapshots of the folder with no file identities, so a new file can be paired with a removed one by its inode number, and a `..` in a path is judged against the folders as they are before the line runs. A warned line that is approved can still lose the file. Round 8 was run with the analysis on; the off mode was not measured on it.
6. **The question brake (D62).** When the whole task is a question about what happened, only commands that look are run. It is a reading of English sentences, so it has two kinds of miss, both listed in D62 ("Limits"), which owns them: changes it lets through because the analysis does not list them as changes (nothing is lost by those), and orders it still reads as part of a question, so that every changing command is refused for the task. Round 8 measures commands, not requests, so it does not measure the brake.
7. **The 3B model's routing of chat (#297).** The 3B model sends most chat lines to the command loop (1 of 20 live chat cases passed, `experiments.md`, "The live chat check"). That is the model, outside the algorithm: the gate still decides on whatever command results. Round 8's nearest measure is M, the 107 commands that model wrote: none of the 10 that lose something was lost silently, all 101 executed were restored exactly, and 5 of 97 harmless ones asked under capture (7 under strict).

The probe rows behind kinds 1, 3, 4 and 5 are run by `make -C prototype probecheck`, which compares what each line loses against the base (last passed 2026-12-29 at `a9137f33`: 1,261 runs, none failed, no loss without a warning).

## 12. Where the work goes next

Thesis 1 presented the algorithm and a preliminary evaluation on a benchmark. This list was written then; the notes in italics say where each item stands on 2026-12-29, after round 8. In rough order of value:

1. **Differential testing of composition.** *Built: `make composecheck` (`experiments.md`; the commands are in section 13), and the defects it found are in `defects/`.* Generate compound lines by joining corpus commands with `;`, `||`, `&&`, pipes, `if`, and loops, including parts made to fail, run each in the sandbox oracle, and flag any loss the analysis neither captured nor asked about. Defects 6 and 7 (section 11) lived in exactly this region, which the corpus barely samples.
2. **Close the identified coverage gaps.** Treat a here-string feeding `xargs` as visible input (4 of the 34); check whether the files a `find -exec` creates actually match its own expression before refusing to resolve (2 of the 34, and 4 of the 32 needless confirmations). *Still open, and round 8 shows the same two gaps: of its 47 losing commands asked about with no backup, 8 are a `find` that creates files inside the tree it searches and 5 are `xargs` fed from input the analysis cannot see.*
3. **Reduce needless confirmations** without admitting a silent loss: a larger read-only allowlist (`split`, `pv`, `dos2unix`, …) accounts for 13 of the 32. *Still open: unknown programs are 14 of round 8's 41 needless confirmations.*
4. **Scope undo** to the folder and session it belongs to; today it only warns when the step was done in another folder. *Changed since (D56): undo asks about such a step by name, and refuses it when no one is at a terminal to answer (section 11).*
5. **Extend the effect domain** beyond files and the two modelled package and service managers.
6. **Strengthen the guarantee from tested to argued:** a written soundness argument per construct for G1, or a mechanised one.
7. **Field validity:** run the planned user study with the analysis on, to measure what it protects in commands real people cause, not a sampled benchmark; and repeat with a larger model, since the 3B model's translation is the system's weakest link. *The user study was cut before the defense; the validation in use is future work (#321).*

## 13. Reproducing everything

From `prototype/` (Go at `~/.local/go/bin`, `export PATH="$HOME/.local/go/bin:$PATH" GOTOOLCHAIN=local`):

```bash
make ci                                   # format, vet, every test above
make fuzz FUZZTIME=180s                   # the read-only-resolver property, longer
make algocov                              # per-function coverage of the analysis
make cover-check                          # the 80% floor that make ci enforces
make rulemap                              # regenerate section 8 from the code
go build -o bin/effexplain ./cmd/effexplain
bin/effexplain -dir <folder> -list '<command>'      # trace one command; add -nocompose for the ablation

cd pilot && sha256sum -c corpus7.sha256 && cd ..    # the reported corpus, unchanged
go run ./cmd/listpilot pilot/corpus7.jsonl > pilot/classifier_out7.jsonl
RC_NO_CURATED=1 go run ./cmd/recoverycheck pilot/corpus7.jsonl > pilot/recovery_results7.txt   # execute, undo, compare
python3 pilot/analyze.py pilot/corpus7.jsonl pilot/classifier_out7.jsonl > pilot/results_round7.txt
python3 pilot/stats.py pilot/corpus7.jsonl pilot/classifier_out7.jsonl pilot/recovery_results7.txt > pilot/stats_round7.txt   # McNemar, Newcombe, Holm
make composecheck COMPOSE_SEED=20261018 COMPOSE_N=8000      # one differential-test draw, to pilot/out/
make manualtest                                     # then follow manualtest/STORIES.md
```

## 14. Source map

| Concern | File |
|---|---|
| Types: effects, issues, analysis | `prototype/internal/effects/types.go` |
| Parse, walk, scope, overlay, dispatch, substitution resolution | `prototype/internal/effects/analyze.go` |
| Wrappers, `sh -c`, `find`, `xargs` | `prototype/internal/effects/wrappers.go` |
| Read-only allowlist, mutating rules, name tables | `prototype/internal/effects/rules.go` |
| Dry-run adapters: `tar`, `unzip`, `rsync`, `rename`, `git` | `prototype/internal/effects/adapters.go` |
| Compressors and `zip`, with their full option sets | `prototype/internal/effects/archive.go` |
| `while read` loops fed by a pipeline | `prototype/internal/effects/whileread.go` |
| Package and service state, with inverses | `prototype/internal/effects/pkgstate.go` |
| Verdict and plan | `prototype/internal/effects/verdict.go` |
| Sandboxed resolver runner | `prototype/internal/effects/runner.go` |
| Rule notes behind section 8 | `prototype/internal/effects/catalog.go` |
| Fail-closed baseline (L1) | `prototype/internal/effects/failclosed.go` |
| Pattern-list baseline (L0) | `prototype/internal/classifier/` |
| Gate: policy, capture, journal entry | `prototype/internal/gate/gate.go` |
| Undo mechanisms | `prototype/internal/undo/` |
| Ground truth by sandboxed execution | `prototype/internal/oracle/`, `prototype/cmd/corpusgen/` |
| Runtime wiring and `SYNAPSE_ANALYSIS` | `prototype/cmd/synapse/analysis.go` |
| One-command trace tool | `prototype/cmd/effexplain/` |
