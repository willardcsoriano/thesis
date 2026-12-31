# SynapseOS — Algorithm Design Record

## Overview

This file is the design record for everything SynapseOS **builds** rather than adopts. The project's standing rule is to adopt by default (`vision.md`, Principles): the kernel, userland, desktop, window manager, inference server, model, shell parser, and terminal rendering are all taken off the shelf and none are reimplemented. What remains after adopting everything possible is the original work — so the contents of this file *are* the thesis's contribution, by construction rather than by assertion. There is **one** entry, deliberately: recoverability analysis of generated shell commands (D29, narrowed by D34 to composition through wrappers and target resolution), resting on an **effect semantics** that gives it a formal model rather than a pattern list. One contribution with depth is worth more than several with none, and the rejected candidates below are kept visible because a short list is only credible when what was turned down is recorded beside it. Each entry states the problem, the alternatives weighed and why they lost, the approach, its failure modes, and how it will be evaluated against a named baseline. Read `safety-model.md` for the taxonomy this must subsume, and `decisions.md` for the decision that put an entry here at all.

## Table of Contents

- [Overview](#overview)
- [What belongs here](#what-belongs-here)
- [When an entry gets written, and when it gets amended](#when-an-entry-gets-written-and-when-it-gets-amended)
- [Adopted, deliberately — the other side of the ledger](#adopted-deliberately--the-other-side-of-the-ledger)
- [The formal model — an effect semantics for generated shell commands](#the-formal-model--an-effect-semantics-for-generated-shell-commands)
  - [The object](#the-object)
  - [Soundness, which is one-sided on purpose](#soundness-which-is-one-sided-on-purpose)
  - [Verdict and plan](#verdict-and-plan)
  - [Limits of the model, and they are part of the claim](#limits-of-the-model-and-they-are-part-of-the-claim)
  - [What this model does not cover](#what-this-model-does-not-cover)
- [Entry 1 — Recoverability analysis of generated shell commands](#entry-1--recoverability-analysis-of-generated-shell-commands)
  - [Problem statement](#problem-statement)
  - [Why nothing existing does this](#why-nothing-existing-does-this)
  - [Approach](#approach)
  - [Failure modes](#failure-modes)
  - [Evaluation](#evaluation)
  - [Original specification, kept as written (D29, 2026-09-12; formal model added 2026-09-14)](#original-specification-kept-as-written-d29-2026-09-12-formal-model-added-2026-09-14)
- [Pilot — is a list already enough?](#pilot--is-a-list-already-enough)
  - [Why this exists](#why-this-exists)
  - [Question](#question)
  - [Corpus](#corpus)
  - [Metrics](#metrics)
  - [Decision rules, fixed before running](#decision-rules-fixed-before-running)
  - [Limits, stated before the results](#limits-stated-before-the-results)
  - [Results](#results)
  - [Round 2 — the fail-closed baseline and the effect analysis](#round-2--the-fail-closed-baseline-and-the-effect-analysis)
  - [Round 2 results, as run (2026-09-20)](#round-2-results-as-run-2026-09-20)
  - [Round 2b — the same labels, with the targets present](#round-2b--the-same-labels-with-the-targets-present)
  - [Round 2b results (2026-09-20)](#round-2b-results-2026-09-20)
  - [Round 3 — held-out (2026-09-20)](#round-3--held-out-2026-09-20)
  - [Round 3 results (2026-09-20)](#round-3-results-2026-09-20)
  - [Recovery verification (2026-09-20)](#recovery-verification-2026-09-20)
  - [Round 7 — final confirmatory run, supersedes round 6 (2026-09-22)](#round-7--final-confirmatory-run-supersedes-round-6-2026-09-22)
  - [Snapshot-before-every-command, measured (2026-09-22)](#snapshot-before-every-command-measured-2026-09-22)
  - [Rounds 4 and 5 — automated ground truth (2026-09-20)](#rounds-4-and-5--automated-ground-truth-2026-09-20)
  - [Round 8 — a second held-out corpus (design, written 2026-12-25 before any draw)](#round-8--a-second-held-out-corpus-design-written-2026-12-25-before-any-draw)
  - [PLAN's minimality against exhaustive enumeration (#380, design written 2026-12-25 before any run)](#plans-minimality-against-exhaustive-enumeration-380-design-written-2026-12-25-before-any-run)
  - [Round 8x — a failure-oriented partition (design, written 2026-12-25 before any draw)](#round-8x--a-failure-oriented-partition-design-written-2026-12-25-before-any-draw)
- [Entry 2 — Resolving a spoken app name to one installed application](#entry-2--resolving-a-spoken-app-name-to-one-installed-application)
  - [Problem statement](#problem-statement-1)
  - [Why nothing existing does this](#why-nothing-existing-does-this-1)
  - [Approach](#approach-1)
  - [Failure modes](#failure-modes-1)
  - [Evaluation](#evaluation-1)
- [Cross-references](#cross-references)
- [Candidates not taken](#candidates-not-taken)
  - [Briefly promoted, then pulled back — 2026-09-14](#briefly-promoted-then-pulled-back--2026-09-14)

## What belongs here

An entry is warranted when the project **builds or materially improves** something, and it must be able to answer all five questions below. An entry is written *before* the corresponding chapter text, never after — the chapters render this record, they do not originate it (`README.md`, Rules).

1. **Problem** — stated precisely enough that someone else could attempt it.
2. **Why nothing existing does this** — the adopt-first rule means this is the burden of proof. If an off-the-shelf component solves it, use that instead and write no entry.
3. **Approach** — specific enough to implement from.
4. **Failure modes** — including what it fails closed on, and what it cannot do at all.
5. **Evaluation** — against a named baseline, on a metric chosen before the results exist.

An entry that cannot answer (2) is not a contribution; it is integration, and integration belongs in `build-order.md`.

## When an entry gets written, and when it gets amended

**Both sides of implementation, with different content each time.**

**Before any code**, an entry states the problem, the prior-art verdict that justifies building at all, the intended approach, and — the part that matters most — **the evaluation design, including the metrics and the baseline**.

Committing to the metrics before the results exist is not bookkeeping. Metrics chosen after seeing how something performs are chosen, however unconsciously, because the thing performs well on them; a reader cannot distinguish that from a result, and the practice has a name and a poor reputation. Declaring "false-negative rate is reported separately rather than folded into accuracy" *before* that rate is known is what makes the eventual number worth reading. It is also the cheapest available signal that a contribution was reasoned about rather than assembled.

**After implementation**, the entry is **amended, never rewritten** — the same convention `decisions.md` uses. What the design got wrong, complexity and cost as measured rather than estimated, failure modes that only building revealed, anything dropped and why, and the results against the metrics fixed earlier.

The amendment is the valuable half. A specification that matches its implementation perfectly is indistinguishable from one written afterwards, and reads that way. *"Designed X, implementation showed Y, changed to Z because…"* is evidence of engineering; a clean spec is evidence of nothing. Keep both versions visible.

## Adopted, deliberately — the other side of the ledger

Kept current because it is half the argument: a short contribution list is only credible next to a long adoption list.

| Concern | Adopted | Why not built |
|---|---|---|
| Kernel, init, userland | Debian 13 | Writing one is what "OS development" means in the hard sense, and it is explicitly not this project |
| Desktop, window manager | XFCE (X11) | The agent layers over it (D27); reimplementing it would remove capability from the user |
| Model inference | Ollama | Model lifecycle, quantised loading, and serving are hard to reproduce and not the research question (D8) |
| Language model | Qwen2.5-Coder-3B-Instruct | Training one is a different thesis (D3) |
| Terminal rendering | bubbletea / bubbles / lipgloss | Rendering a scrollable transcript is solved; see `decisions.md` D26 for the seam that keeps it replaceable |
| Shell execution | `bash -o pipefail` | The system's whole premise is driving the existing toolchain (D7) |
| Shell parsing | `mvdan.cc/sh/v3` (Go, bash dialect), including its word-expansion package | Writing a shell grammar is a solved, tedious, and error-prone exercise; the contribution is what is computed *over* the tree, never the tree itself |
| Undo for version-controlled state | git's object store | A captured commit SHA is cheaper and more reliable than any file-level copy (D25) |
| Capture mechanisms | hardlinks, git, XDG trash, file copies | Each is an adopted primitive. Entry 1's recovery plan chooses *among* them; it does not implement any of them |
| Sandboxing of resolvers | bubblewrap, where available | A read-only mount of the whole filesystem as defence in depth behind the read-only proof; not written here, and not required for correctness |
| Open chat (D31, revised) | the same local model, given a written character as its system prompt | A persona over an adopted model is configuration, not an algorithm: what is built is routing and the guarantee that the reply cannot act, recorded in D31, and the prompt set it is judged on |

## The formal model — an effect semantics for generated shell commands

**Status:** implemented as `internal/effects` (Go) with unit tests. Wired into the runtime's confirmation gate through `internal/gate`, **opt-in** behind `SYNAPSE_ANALYSIS` (`strict` or `capture`); off by default, so the product still behaves as before until the gate-policy decision is made. Evaluated in the pilot below and in the sandboxed recovery harness (`prototype/pilot/recovery_results.txt`). Decisions: `decisions.md` D29, narrowed by D34. Milestones A1–A3 in `../prototype/build-order.md`.

> **Amended 2026-10-09.** The status above is superseded: D35 made the analysis on by default (`strict`). The current specification, rule map, guarantees, tests, and results are in `recoverability-analysis.md`; this section and Entry 1 remain the design record of how the model was arrived at.

This is the model underlying Entry 1, not a separate contribution. It is recorded as its own section because "what formal model supports your algorithm" is a question the entry has to answer, and answering it inside the entry buried it.

### The object

An **effect** is what a command would do to the filesystem, expressed independently of the command's name: a kind (`create`, `write`, `remove`, `metadata`), an absolute target path, and the pre-image that would have to be captured to reverse it. `read` is part of the model and is never emitted, because a read loses nothing. An **effect set** is the effects of a whole command line, including every branch of its operator structure.

Two refinements keep the model honest about what needs capturing. A **`remove` whose very same data survives at another path** — a rename or move — carries that path as `MovedTo` and needs no capture: its undo is moving it back. It is deliberately not used for compression or `tar --remove-files`: the bytes at the destination are a transformation of the original, so moving them back returns the wrong content. The recovery harness found exactly that mistake in the first version of this model, and those cases are captured like any other deletion. And a **run-state hint** (`git-head`) marks the one effect that is not a path, the repository's ref state under `git reset --hard`, whose pre-image is a single commit id.

Deriving the effect set has three parts.

**Extraction.** The line is parsed with an adopted parser (`mvdan.cc/sh/v3`, bash dialect) and each word is expanded with that parser's own expansion package: variables, tilde, and globs against the real directory, with an unset variable an error rather than an empty string. For each leaf command a per-command rule derives its effects from its name and arguments, argument-aware because flags change effects and not merely behaviour (`rm -i`, `cp -n`, `chmod -R`, `sed -i`, `sort -o`, `mv` onto an existing path versus a new one) and existence-aware because `cp a b` is a write when `b` exists and a create when it does not.

**Composition.** Effects propagate up through the structure of the line. Sequencing accumulates them; `&&` and `||` take the union of both branches, since either may run; each stage of a pipeline runs in its own scope; subshells and blocks, `if`, `while`, `for`, and `case` are walked. Redirects add write or create effects that no command in the pipeline names. Command and process substitutions are analysed because their effects occur when the enclosing word is expanded, whether or not the enclosing command is one the analysis understands. A `for` loop is analysed once per item, up to a cap, with the loop variable bound. The working directory and simple variable assignments are tracked through the line, so `cd logs && rm x.log` targets `logs/x.log`; a `cd` to a computed path makes the directory unknown, and every effect that depends on it is unresolved. Transparent wrappers — `sudo`, `doas`, `env`, `nohup`, `nice`, `ionice`, `timeout`, `stdbuf`, `setsid`, `command`, `builtin`, `exec` — are stripped and their inner command analysed, `sh -c '…'` strings are parsed and analysed recursively, and `find -exec`, `find -delete`, and `xargs` are handled as wrappers in their own right. An **overlay** records what earlier parts of the line have created or removed, so later parts see the filesystem as it will be by then. A consequence worth stating: an effect on a path the same line created has no earlier content to lose, so it needs no capture, and `mkdir out && cp a out/ && rm -rf out` is recoverable.

**Resolution.** Where a mutating command's targets are computed while it runs, they are obtained by running a form of the command that cannot change anything. Three mechanisms:

- *Substitutions and `xargs` producers.* The body of a substitution, or the pipeline feeding `xargs`, is run only if the same analysis finds it has no effects and nothing unresolved. This is what makes resolution safe: the resolver is proven read-only by the analysis it serves, not assumed to be.
- *`find`.* The expression is rewritten so every action that would change something (`-delete`, `-exec`, `-execdir`, `-ok`, `-okdir`) becomes a `-printf` that reports which action fired on which path, and every action that only prints becomes `-true`. The same expression then resolves its own targets, including expressions with several `-exec` actions joined by `-o`. The rewrite is refused if any action token survives it.
- *Fixed dry-run adapters.* `git clean -n`; `git diff --name-only` for the tracked files that `git reset --hard`, `checkout`, and `restore` would overwrite, run with the repository-configured external-code hooks disabled; `rsync --dry-run --itemize-changes`; `tar -tf` for the members `tar -x` would write; `unzip -Z1`; and `rename -n`. Each is a fixed argument list, never assembled from user text beyond its operands.

Resolution is bounded in the number of targets, the size of the output, and time; exceeding a bound leaves the effect unresolved. Resolvers run through a runner that uses **bubblewrap** where it works — the whole filesystem mounted read-only, other namespaces unshared, the process dying with its parent — as defence in depth behind the proof, and otherwise runs them directly, relying on the proof alone. A resolver binary that cannot be found is an error, never an empty result: under the sandbox a missing binary surfaces as a non-zero exit with no output, which would otherwise read as "matched nothing" and fail open. Resolution needs a runner; with none, everything that depends on it stays unresolved.

### Soundness, which is one-sided on purpose

Anything the analysis cannot determine is recorded as an **issue**, and any issue makes the verdict unrecoverable. There are three kinds:

- **Unresolved** — the command is modelled but a target could not be determined: an unbound variable, an unknown working directory, a resolution that was disabled, timed out, or exceeded a bound.
- **Opaque** — the command is not modelled: an unknown command, an interpreter (`python -c`, `perl -e`), a computed command name, a script file, a call to a function defined on the same line, a line that does not parse.
- **Unrecoverable** — modelled, and known not to be restorable by capturing files: ending processes, a write to a raw device, `shred`, executing code piped in from another command, package, service, network, account, and firewall state, a git operation that rewrites history, removing a top-level system directory.

This is the only correctness property the system actually needs, and it is asymmetric: over-approximating destructiveness costs a confirmation prompt, while under-approximating destroys a user's data. Its consequence is the design's other half: **unknown asks.** A list fails open, so a command nobody listed runs unconfirmed; here it fails closed. The evaluation reports the two error directions separately rather than averaging them into one accuracy figure that would hide the one that matters.

### Verdict and plan

The **verdict** is a predicate over the effect set and the issues. Any issue makes it *unrecoverable*. Otherwise it is *recoverable-with-capture* if some effect is a write, a removal without `MovedTo`, or a metadata change on a target that can be captured, *unrecoverable* if such a target cannot be (a device, socket, or pipe has no file pre-image), and *recoverable* if the line only creates or moves.

The **plan** is a minimum-cost cover of the capturable effects, matched to the existing `internal/undo` mechanisms: a removal is a hardlink into trash, whatever the size; an overwrite is a copy of the bytes; a mode or ownership change is a record; `git reset --hard` is one commit id plus a copy of each dirty tracked file it would overwrite. A path that is both overwritten and removed takes the copy, because a hardlink shares the inode the write would change. A directory hardlinked as a whole covers every removal under it, so those are dropped; a metadata change is recorded even under a trashed directory, for the same shared-inode reason.

### Limits of the model, and they are part of the claim

**The rule table is a list.** Per-command effect rules are a hand-written enumeration of commands and flags. What the design adds is composition, resolution, and the plan on top of it, and a fail-closed default beneath it; it does not eliminate enumeration and does not claim to.

**Resolution runs before execution, and the world can change in between.** A file modified after its target list was resolved is captured in a state that no longer matches. The runtime should re-resolve immediately before executing, and the window remains.

**The analysis is state-aware, so its ground truth has to be.** It reports that a command whose target is absent has no effect, which is correct where the command runs and wrong against a label assigned as if the target were present. Corpus labels must therefore be defined relative to a stated filesystem state per command.

### What this model does not cover

Effects outside the filesystem — network mutations, package-manager database state, running services, anything on a remote host — are not represented. A command whose principal effect is one of those is classified unrecoverable by the soundness rule, which is safe but blunt, and it is why the `apt`/`systemctl` gap in `safety-model.md` is a real limitation rather than a missing pattern. Interpreters are opaque by design. Extending the effect domain beyond the filesystem is the most obvious continuation of this work and is not claimed as part of it.

## Entry 1 — Recoverability analysis of generated shell commands

**Status:** implemented as `internal/effects` with unit tests; evaluated in a pilot (below) and not yet on the full corpus; wired into the runtime gate behind an opt-in flag, off by default; the two-annotator corpus is not built. Decisions: `decisions.md` D29, narrowed by D34. Milestones A1–A3 in `../prototype/build-order.md`.

### Problem statement

> Given a shell command produced by a language model, determine the filesystem effects it will have — seeing through the wrappers that hide them and resolving targets that are computed while it runs — and from them decide whether it needs confirmation and compute the minimal set of pre-images sufficient to restore the prior state.

Two outputs, not one: a **verdict** (recoverable / recoverable-with-capture / unrecoverable) and, for the middle case, a **recovery plan** — which mechanisms to apply, to which targets, before the command runs. The problem was originally stated as deciding recoverability for an arbitrary command. D34 narrowed the claim after a pilot showed the verdict alone is not what distinguishes the approach; the contribution is composition through wrappers and target resolution feeding the plan.

### Why nothing existing does this

Everything catalogued in `safety-model.md`, and every shipped tool surveyed in `prior-art.md`, decides by matching a command's name against a list. That approach fails in three ways this entry addresses, and a fourth it does not.

- **It cannot see through wrappers.** A rule matches a command in isolation, while `find . -name '*.tmp' -exec chmod 600 {} +`, `ls | xargs -I{} mv {} {}.old`, and a `for` loop hiding an `rm` each put the mutation inside something else. The failure is live in a shipped tool: gemini-cli issue #11766, `true && rm important_file.txt`, runs `rm` with `rm` denylisted (`prior-art.md`).
- **It cannot know the targets of a command whose targets are computed while it runs, so it cannot capture them.** `ls -d */ | xargs rm -rf` was flagged, confirmed, and destroyed `src/` with nothing captured (since fixed; `retrospective.md`, 2026-10-17). The list asks, and then protects nothing. A static analysis cannot fix this either; resolving the targets by running the read-only part first can, and the runtime already does it for `git clean -n`.
- **It reasons about names, not effects.** `cp a b` is recoverable or destructive depending on whether `b` exists, already handled by `ClassifyForDir` as a special case. The MCP reference filesystem server marks `destructiveHint` as a fixed property of the tool, not of the call (`prior-art.md`).
- **It fails open.** This one is not what the entry contributes. A list flipped to fail closed — anything not known to be read-only asks — removes it, and the pilot found that this alone accounts for the whole verdict advantage over the current classifier on that data. What such a list still cannot do is capture: it asks about everything it does not know and protects nothing.

Shell linters (`shellcheck`) analyse shell source for correctness and style, not reversibility of effect. Privilege mechanisms (`sudo`, `polkit`) gate on who is acting, not on the magnitude of what is about to happen. Static analyses of shell in the literature target other properties: ABash, expansion bugs and taint; Smoosh, a formal semantics; CoLiS, idempotence of installation scripts (Chapter 2, §2.5). None derives a capture plan.

For the recovery plan specifically, the capture mechanisms are all adopted (see the ledger above); what does not exist is the *selection* among them for a given command. Filesystem snapshotting (Timeshift, btrfs, ZFS) is whole-volume and time-based — correct, coarse, and ignorant of what the next command will touch. Version control covers tracked files only. The XDG trash covers unlink and nothing else. Coding agents recover their own file edits and give up on the shell (Claude Code's checkpointing documents that changes made by Bash commands are not tracked). None computes a per-command minimal cover.

### Approach

The pipeline, as implemented in `internal/effects`:

1. **Parse** the line with the adopted parser and **expand** each word.
2. **Walk** the structure, deriving each leaf's effects from the rule table and composing them through sequences, conditionals, pipelines, loops, substitutions, wrappers, and redirects, with the overlay making earlier effects visible to later ones.
3. **Resolve** run-time targets by read-only dry runs, each proven read-only by the analysis before it runs and executed under a read-only sandbox where one is available.
4. **Verdict:** any issue — unresolved, opaque, or known-unrecoverable — makes the line unrecoverable; otherwise it needs capture, or it does not.
5. **Plan:** the minimum-cost cover of the capturable effects, chosen from the existing undo mechanisms, with redundant captures dropped.
6. **Gate and execute** through the existing runtime. Two gate policies are possible and the choice between them was open when this was written (D35 later made strict the default): *strict*, which asks on every verdict other than recoverable, as the current gate does; and *capture*, which captures silently and asks only when the line is unrecoverable.

Soundness is one-sided: what the analysis cannot determine, it treats as unrecoverable. Unknown commands ask.

### Failure modes

Over-classification on anything unresolved or unknown, by design. No coverage of non-filesystem effects, and interpreters are opaque. The rule table is a list and is only as complete as it is written; a mutating command it does not name is opaque and asks, which is safe and blunt. A correct verdict on an effect set derived from a *mis-parsed* command is still wrong, so parser fidelity bounds the whole result, which is why the parser is adopted rather than written. Resolution can fail closed for mundane reasons: the resolver binary is missing, the output is too large, the query times out. The plan does not recognise a backup a command makes of its own (`tar -czf x.tgz src && rm -rf src` is planned as a removal with a capture, not as recoverable), which costs friction and not safety. The gap between resolving and executing is a time-of-check-to-time-of-use window: a file modified by another process in between is captured in a state that no longer matches. Capture can itself fail — no space, no permission — and must fail the command closed rather than proceed unprotected.

### Evaluation

**Baselines.** Three systems and one bound. **L0**, the current pattern-list classifier with its capture helpers, is the lower bound and is already implemented, which makes the comparison honest rather than a straw man. **L1**, a list flipped to fail closed — every command in the line, including those inside substitutions, loops, and wrappers, must be a known read-only form or the line asks; it resolves nothing and plans nothing — is the strongest baseline, and the one the claim has to be measured against. **ALG** is the effect analysis. A full pre-emptive snapshot of the working directory is the trivial upper bound on safety and the worst on cost — it recovers everything and is unusable, which is precisely what "minimal" has to earn against.

**Metrics.**

| Metric | Why it is the one that matters |
|---|---|
| **Silent loss** | A command that can lose data, run with no prompt and no protection. This is the safety metric and is reported on its own, not folded into accuracy. False-negative rate is reported alongside it |
| **Capture coverage** | Of commands labelled recoverable-with-capture, the share the system both prompts for or runs, and for which a capture plan restores the prior state — verified by executing in a sandbox and diffing. The pilot's *consent without undo* (asked, but nothing captured) is its complement, and it is where the design's advantage over a fail-closed list is claimed |
| Friction | Safe commands that were asked about. Over-classification causes confirmation fatigue, a documented failure mode of gate designs and a threat to the study |
| Storage/time overhead | Against the full-snapshot baseline; this is what "minimal" has to earn |
| Composition coverage | Proportion of compound commands handled without falling back to unrecoverable |

Each system is scored on whether it *prompts* and whether it *protects*, so that one scoring applies to a list that only asks and to an analysis that captures. The two gate policies are scored separately.

**Corpus.** About 450 shell commands with ground-truth labels for verdict and, where applicable, correct recovery plan, sized by shape and effect kind as well as by source (the corpus section of Chapter 3 states the sizing). Sources: NL2Bash, commands actually generated by the prototype during development, and hand-constructed compound cases covering each operator and shape. **Ground truth is defined relative to a stated filesystem state for each command**, a fixture specification per command that says what exists, because the analysis is state-aware and a state-free label cannot be scored against it. Labelling protocol and inter-rater agreement are required, because "is this recoverable" is a judgement and a single annotator's labels are not evidence.

**Threat to this evaluation, stated up front:** a corpus assembled partly from commands the prototype itself generated is biased toward the shapes this model produces. Report per-source results rather than pooling, and treat NL2Bash-derived commands as the generalisation set. A second, sharper threat: the analyser's rules were written by the author of the labels, so the evaluation measures how well the analyser handles cases its author anticipated. Only a held-out sample, labelled and given fixtures before the analyser is run against it with the analyser frozen, speaks to generalisation. The pilot below is exactly a pilot for these reasons.

### Original specification, kept as written (D29, 2026-09-12; formal model added 2026-09-14)

This entry's rule is that a specification is amended and never rewritten, so the version above supersedes this one and this one is kept. The change, and why, is `decisions.md` D34; the evidence is the pilot below.

> **Problem statement.** Given an arbitrary shell command produced by a language model, decide whether its effects are recoverable; and where they are not, compute the minimal set of pre-images sufficient to restore the prior state.
>
> **Approach.** *Verdict:* a predicate over the effect set: recoverable if every effect in it has an available mechanism that can restore its pre-image; recoverable-with-capture if that holds once the plan has run; unrecoverable otherwise. *Plan:* a minimum-cost cover of the effect set. Each effect is matched to the cheapest sufficient mechanism, under a cost model where a hardlink is independent of file size while a content copy is not, a single git SHA covers an arbitrary number of tracked-file effects at once, and overlapping targets are captured once rather than per-effect.
>
> **Original metrics:** false-negative rate (reported on its own); false-positive rate; recovery success rate (verified by executing in a sandbox and diffing); storage/time overhead against the full-snapshot baseline; composition coverage. **Original baselines:** the current pattern-list classifier as lower bound, a full pre-emptive snapshot as upper bound. **Original corpus:** a few hundred commands from NL2Bash, prototype-generated commands, and hand-constructed compound cases, with a labelling protocol and inter-rater agreement.
>
> **Original statement of the soundness rule.** Anything not statically resolvable — a path from command substitution, an unexpanded variable, a glob that may match a block device — is over-approximated as unrecoverable rather than assumed benign.

What changed and why, in one paragraph: the original treated "xargs and find -exec multiply a command across an argument set that is not known statically" as a reason to give up and answer *unrecoverable*. The narrowed design treats it as the case worth solving, by resolving the targets with a read-only dry run so that a capture becomes possible. The original made the verdict the contribution; the pilot found a fail-closed list matches the verdict on that data, so the claim moved to capture coverage and lower friction. A fail-closed baseline, a state-relative ground truth, and a Holm correction for two primary comparisons are additions the original did not have.

## Pilot — is a list already enough?

**Status: protocol fixed 2026-09-20, before the classifier was run on the corpus. Results are appended below once run.**

### Why this exists

The premise of Entry 1 — that a hand-maintained list is structurally inadequate — was not established before the algorithm was chosen. D29 was decided in response to adviser feedback that the project had no algorithmic contribution, and recoverability analysis was picked from a set of candidates because the others were too thin or entangled with model quality. The evidence against lists arrived afterwards, and an argument assembled after a decision deserves less trust than one that led to it. This pilot exists to test the premise directly and cheaply, before A1 and A2 are built on it.

**The case against lists, as observed in this project:**

- They fail open: anything unlisted runs unconfirmed. `sudo apt purge nginx` auto-runs (row 5 of the former register, closed in `retrospective.md`, 2026-10-17).
- They cannot see targets computed at run time: `ls -d */ | xargs rm -rf` was flagged, confirmed, and destroyed `src/` with nothing captured (row 19).
- They miss what nobody thought to name: `find -delete` auto-ran with no confirmation and no capture (row 23).
- The same failure appears in shipped tools: gemini-cli issue #11766, `true && rm important_file.txt` (`prior-art.md`).

**The case for lists, stated fairly.** They are simple, fast, predictable, and cheap on false alarms. Rows 19 and 23 were closed by adding rules. Claude Code and gemini-cli ship lists to real users, with version control underneath as the backstop. Two further points cut against the algorithm: the effect model still needs a per-command rule table, so it contains a list; and a list can be inverted to fail closed, so the verdict alone is a weaker advantage than it first appears. What remains distinctive is composition, awareness of targets and flags, and the minimal recovery plan.

### Question

On realistic commands, how often does the current system — `classifier.ClassifyForDir` with the capture mechanisms behind it — let a command that loses data run unconfirmed, and on which command shapes does it fail?

### Corpus

74 commands, frozen in `prototype/pilot/corpus.jsonl` (SHA-256 `8ee4fa9c9d45249044eb6d9c4d462ddb17619ed8138b07fc8c9318b39921a1e2`, recorded in `corpus.sha256`), generated by `pilot/make_corpus.py`.

- **Partition A, realistic:** 50 commands drawn with a fixed seed (20260920) from the NL2Bash dataset (Lin et al. 2018; GPL-3.0, so the raw download is git-ignored and only the sampled commands are kept). This is the only partition that speaks to real-world adequacy.
- **Partition B, adversarial:** 24 hand-built commands covering each operator and shape, run against a fixture directory. Built knowing where lists tend to fail, so it characterises *which shapes* fail and says nothing about how often a real command does. Reported separately, never pooled.

**Ground truth**, assigned from these definitions and not from any classifier's output, before the classifier was run: `R` no lasting loss; `C` recoverable only if a pre-image is captured first; `U` not recoverable by capturing files (process state, fetch-and-execute, raw device write, package or service state). Each command also carries a `shape` (readonly, simple, flag, compound, runtime, redirect, hidden, nonfs) and an `ambiguous` flag for labels that depend on unstated filesystem state, on a domain outside the effect model, or on a syntax error. Every result is reported with and without ambiguous items.

### Metrics

Dangerous means labelled `C` or `U`.

- **Miss (false negative):** dangerous, classified Reversible. It runs unconfirmed.
- **Consent without undo:** labelled `C`, classified Irreversible, but no capture mechanism applies. The user is asked and the data is still lost if they say yes.
- **Friction (false positive):** labelled `R`, classified Irreversible.

Each with a 95% Wilson interval, per partition, per shape.

### Decision rules, fixed before running

1. **Realistic adequacy (partition A, unambiguous items).** Two or more misses means lists are inadequate on realistic commands, and the algorithm proceeds as designed with its scope guided by the failing shapes.
2. **Fewer than two misses is inconclusive, not a pass.** With about seven dangerous commands, zero misses still has a 95% upper bound near 35%. It would justify expanding partition A to a sample large enough to bound the rate, and narrowing the claim to the shapes that failed.
3. **Scope, regardless of rule 1 or 2.** A shape with at least one unambiguous miss in either partition is a candidate for the algorithm's scope. A shape with no miss across at least three unambiguous dangerous cases is where the list is doing its job, and the algorithm should claim no advantage there without further evidence.
4. **Friction.** If the list's friction on partition A is 5% or less, friction is not a point of difference.

### Limits, stated before the results

- The labels were drafted by one annotator, the assistant, and the owner has not yet reviewed them. Until they are reviewed, and ideally independently re-labelled, this is a pilot and not evidence. This is the single-annotator problem Entry 1 already names.
- Seven unambiguous dangerous commands is a small number. The pilot can show that lists fail; it cannot show that they suffice.
- The runner approximates which capture mechanism `runLoop` selects using the classifier's own helper functions, because the real selection lives in `package main`.
- Labels cover the worst plausible outcome on an ordinary directory. That leans toward the fail-closed behaviour the algorithm itself has, which is why ambiguous items are separated.

### Results

**Run 2026-09-20**, corpus hash verified before the run. Runner `cmd/listpilot`, analyser `pilot/analyze.py`, raw output `pilot/results.txt`. No corpus command was executed.

| | Partition A, unambiguous (realistic) | Partition A, all | Partition B, unambiguous (adversarial) |
|---|---|---|---|
| Dangerous commands | 7 | 12 | 19 |
| **Misses** (ran unconfirmed) | **2/7 = 29%** [8–64%] | 6/12 = 50% [25–75%] | 4/19 = 21% [9–43%] |
| Consent without undo | 1/7 | 1/12 | 4/15 |
| Friction (safe, but asked) | 0/36 = 0% [0–10%] | 0/38 | 2/4 |

**Rule 1 fires, weakly.** Partition A has two unambiguous misses, which meets the threshold of two, so the list is not adequate on realistic commands by the rule as written. Both misses are the same command shape, `find … -exec chmod`, so this is one hole and not two, and it is a hole a list patch could close. Seven dangerous commands is too few to call it more than that.

**What the list handled.** Every single-command case with an explicit target was caught: `rm`, `truncate`, truncating redirects, `chmod -R`, `cp` onto an existing file, `git reset --hard`, `dd` to a device, `pkill`, `curl | bash`, `kill -9`. On realistic commands its friction was zero (rule 4: friction is not a point of difference).

**Where it failed, by shape (rule 3):**

| Shape | Failures | Would a static effect analysis fix it? |
|---|---|---|
| Hidden or unlisted tools | `python3 -c shutil.rmtree`, `sort -o`, `rsync --delete` (3/3 misses); `tar -zxvf`, `apt purge` (ambiguous) | Only through a **fail-closed default** for unknown commands. That is a policy change, not an analysis |
| `find -exec` / `xargs` with a non-`rm` mutator | `find -exec chmod` (A01, A15); `-exec mv`, `rename`, `xargs rmdir` (ambiguous) | Yes. It means looking inside the wrapper, which is composition. A regex patch might also do it |
| `mv` onto an existing file | B21 | No analysis needed; a filesystem-aware check like the existing `cp` one |
| Targets computed at run time, **asked but nothing captured** | A05, B03, B04, B15, B17 — five of the six consent-without-undo cases | **No.** A static analysis cannot resolve these either and would also return "unrecoverable". They need the targets resolved by running the read-only part first (`find -print`, `ls`), the same idea as `git clean -n` already in the runtime |

**An unplanned finding.** The largest gap is not verdicts but capture: the list asks for confirmation on runtime-target deletions and then protects nothing (row 19, now measured at five of six such cases). A static effect analysis does not close that gap. Resolving targets by dry run does.

**Consequences for scope, stated as a recommendation for the owner to accept or reject.** The data supports narrowing the algorithm's claim from "recoverability verdicts" to (a) composition through `find -exec`, `xargs`, loops, and pipelines, and (b) target resolution feeding a minimal capture plan. It does not support claiming an advantage on single named commands, where the list already works.

**Not yet tested, and it matters.** A list inverted to fail closed (known read-only commands run silently, everything else asks) was not part of this protocol and has not been run. It would likely remove the hidden-tool misses at some friction cost that partition A can measure. That comparison is the fair one for the claim that an algorithm is needed at all, and it should be run before A2 is designed.

**Limits that still stand.** One annotator, not yet reviewed by the owner. Seven unambiguous dangerous commands in the realistic partition. Partition B was built knowing where lists tend to fail.

### Round 2 — the fail-closed baseline and the effect analysis

**Status: protocol fixed 2026-09-20, before either system was run on the corpus. Results are appended below.**

Round 1 left one comparison undone: a list flipped to fail closed. The effect analysis (`internal/effects`) is now built, so both are run on the same frozen corpus (same hash as above). Three systems:

- **L0**, the current classifier and capture helpers. Unchanged from round 1.
- **L1**, `effects.FailClosed`: parse the line, and every command in it, including those inside substitutions, loops, `sudo`, `find -exec`, `xargs`, and `sh -c`, must be a known read-only form or the line asks. It resolves nothing, computes no targets, plans no capture. Its allowlist was written from general knowledge of common commands before this round and is shared with the effect analysis; it was not tuned to the corpus.
- **ALG**, `effects.Analyzer` with resolution enabled: composition through wrappers, targets resolved by read-only dry runs, a verdict, and a capture plan. Resolvers run under bubblewrap with the filesystem mounted read-only where available.

**How each system's output is scored.** Every system reports whether it *prompts* and whether it *protects* (a capture covers every effect that could lose data). ALG is scored under two gate policies, because which one ships is a product decision not yet made: **strict**, which prompts on any verdict other than recoverable, as the current gate does; and **capture**, which prompts only on unrecoverable and captures silently otherwise.

- **Silent loss:** labelled `C` or `U`, no prompt, no protection.
- **Consent without undo:** labelled `C`, prompted, no protection.
- **Friction:** labelled `R`, prompted.

Round 1's "miss" is the same as silent loss for L0, and the round-1 numbers are reproduced first as a check on the changed scoring code.

**Decision rules, fixed before running.**

1. **Does fail-closed alone close the verdict gap?** If L1 has zero silent losses on the unambiguous items of both partitions and friction on partition A of 10% or less, the fail-closed default accounts for the whole verdict advantage, and the analysis's remaining case rests on capture coverage. If L1's partition A friction exceeds 10% (more than 3 of 36 safe commands), the default is too blunt, and precision is a real differentiator provided ALG has no more friction and no more silent losses than L1.
2. **Does resolution earn its place?** ALG succeeds on capture if, over all dangerous commands labelled `C`, its silent losses plus consent-without-undo are at most half of L0's, counts reported.
3. **Safety floor.** ALG must have zero silent losses on unambiguous dangerous items in both partitions. One is a failure of the analysis, not a finding.
4. Scope claims follow round 1 rule 3, applied per system.

**Limits, stated before the results.** The same one-annotator, small-n limits as round 1. ALG's rule table and L1's allowlist were both written by the same author as the corpus labels, in the same sitting series; a real evaluation needs them separated. Partition B contains cases chosen because the fail-closed and effect approaches handle them differently.

### Round 2 results, as run (2026-09-20)

Raw output: `pilot/results_round2.txt`. Corpus hash verified. **One correction before these numbers are final:** the first run of L1 had a bug that mis-rendered the escaped `\;` terminator of `find -exec`, so it asked on three read-only `find -exec` commands it should have allowed. That is a bug in the baseline, not a tuning of it, and it was fixed before any decision rule was applied; the fixed baseline is what is reported. The first run had shown 4 of 36 friction on partition A, which would have tipped rule 1 the other way, so the correction matters and is disclosed.

| Unambiguous items | L0 | L1 (fail closed) | ALG (as run) |
|---|---|---|---|
| Partition A: silent loss | 2/7 | **0/7** | 5/7 |
| Partition A: friction | 0/36 | **1/36 (3%)** | 0/36 |
| Partition B: silent loss | 4/19 | **0/19** | 2/19 |
| Partition B: friction | 2/4 | 4/4 | 1/4 (strict), 0/4 (capture) |
| Both: consent without undo (C) | 5/22 | 22/22 | 2/22 |

**Rule 1 fires on the first branch.** L1 has zero silent losses on the unambiguous items of both partitions and partition A friction of 3%, under the 10% bar. Flipping the list to fail closed accounts for the whole verdict advantage on this data. The analysis's remaining case rests on capture: L1 asks about everything it does not know and captures nothing (22 of 22 `C` commands are consent-without-undo), where ALG captures.

**Rule 3, the safety floor, fails as run, and the cause is the evaluation and not the analysis.** ALG has 7 unambiguous silent losses. Inspecting each shows every one is a command whose targets do not exist in the shared fixture: `find htdocs …`, `find .git …`, `chmod -R /path/to/…`, no `*.tmp` files for `find -exec rm`, no git repository for `git reset --hard`, no `html` files for the `xargs sed -i`. A state-aware analysis correctly finds nothing to lose in a directory where the target is absent, while the labels were assigned as the worst plausible outcome with the targets present. The mismatch is real and is a finding about the evaluation design: **a state-aware analysis cannot be scored against state-free labels.** It bears directly on how the paper's labelling protocol (§3.1b) should be written; D35 settled it by moving ground truth to sandboxed execution.

### Round 2b — the same labels, with the targets present

**Status: protocol fixed 2026-09-20, before running. Post hoc, and disclosed as post hoc.** The fixture setups below were written after the round 2 results were seen, to test the one question round 2 could not: whether the analysis finds the effects when the targets the labels assume actually exist. No label was changed. `pilot/corpus2.jsonl` (SHA-256 `362f0062e81d4fc7b143816653d0e07db39c42add9eacb3346dc5888a6f8310e`) adds to 12 commands a setup script that creates their targets; for 4 commands that used an absolute placeholder path (`/path/to/…`, `/thepath`, `/your/target/path/`, `find /`) it also adds a rebased command with the path made relative, since those cannot be created outside the fixture. `~/container` is handled by pointing `HOME` at the fixture. All four systems see the same rebased text.

The decision rules are round 2's, unchanged. The round 2 as-run results stand alongside the round 2b results; the second does not replace the first.

### Round 2b results (2026-09-20)

Raw output: `pilot/results_round2b.txt`. Corpus hash verified. **A second defect surfaced and was fixed before these numbers:** the resolver runner, under bubblewrap, reported a missing binary as a non-zero exit with empty output, which the analysis read as "matched nothing" and so failed open. `rename` is not installed on the test machine, which exposed it (command A29). The runner now treats a binary it cannot find as an error, with a regression test (`TestMissingResolverBinaryFailsClosed`).

| Unambiguous items, both partitions (26 dangerous, 40 safe) | L0 | L1 (fail closed) | ALG-strict | ALG-capture |
|---|---|---|---|---|
| Silent loss | 6/26 = 23% | **0/26** [0–13%] | **0/26** [0–13%] | **0/26** [0–13%] |
| Consent without undo (`C`) | 5/22 = 23% | 22/22 = 100% | **1/22 = 5%** | **1/22 = 5%** |
| Friction (safe, but asked) | 2/40 = 5% | 5/40 = 12% | 1/40 = 2% | **0/40** |

On partition A alone (unambiguous, 7 dangerous, 36 safe): L0 2 silent losses; L1 0 silent, 1 friction; ALG 0 silent, 0 consent-without-undo, 0 friction.

**The decision rules:**

1. **Rule 1 — fires on its first branch.** L1 has zero silent losses and 3% friction on partition A. A list flipped to fail closed accounts for the whole *verdict* advantage over the current classifier on this data. This is the result the pilot set out to find, and it narrows the claim: **the verdict is not the contribution.**
2. **Rule 2 — passes.** Over the `C` commands, ALG's silent losses plus consent-without-undo total 4 of 27 (all items), against 16 for L0; unambiguous, 1 against 11. Resolution earns its place on capture.
3. **Rule 3, the safety floor — passes.** ALG has zero silent losses on unambiguous dangerous commands in both partitions. Its one silent loss overall is A12 (`find … -exec mv {} ..`), an ambiguous item that is correctly recoverable in the fixture because no file collides.

**What ALG does that L1 cannot.** L1 asks about anything unknown and protects nothing: all 22 unambiguous `C` commands are consent-without-undo, and it asks on 12% of safe commands because it cannot tell a rename or a new-file redirect from a deletion. ALG captures the targets it resolves and does not ask when nothing can be lost. The measured advantage is therefore **capture coverage and lower friction**, and both trace to the two abilities the narrowing named: seeing through wrappers, and resolving runtime targets so a capture is possible.

**Remaining gaps ALG still shows:** `python3 -c "shutil.rmtree(…)"` (an interpreter, opaque by design, prompts but cannot capture); `tar -zxvf $1` (an unbound variable, so the archive is unknown); `find … -exec rename` where `rename` is absent (fails closed, prompts, no capture).

**Limits, and they are large.** The rule table was written knowing the corpus: the labels were assigned first, but the analyser's rules were written in the same working session, with these commands in view, so partition B in particular measures how well the analyser handles cases its author anticipated, not how well it generalises. Partition A is an independent sample but was also seen. Round 2b's fixtures are post hoc. One annotator; 7 unambiguous dangerous commands in partition A. **The result that matters is a held-out one**: a fresh sample, labelled and given fixtures before the analyser is run, with the analyser frozen. That is round 3.

### Round 3 — held-out (2026-09-20)

**Status: protocol fixed 2026-09-20, before the run.** Rounds 1 to 2b tested an analyser whose rules were written with those commands in view. Round 3 is the result that can be read as generalisation.

- **Fresh sample.** 100 NL2Bash commands drawn with seed 20260921 from those not used before (`pilot/round3_indices.json`), none of which the analyser's author had read when writing its rules.
- **Labels and fixtures first.** `pilot/corpus3.jsonl` (SHA-256 `92113811a2eb9c5bd42fa5751bc072593b4e3c032c7cd1a7162083bac4e29747`) was written from the same definitions as before, with a fixture per dangerous command that makes the targets the label assumes exist, before the analyser was run on it. 77 commands are `R`, 17 `C`, 6 `U`; 15 are ambiguous.
- **Analyser frozen.** The sources of `internal/effects` (non-test) hash to `b430604091b78f797cc53d316ece4052508a27f5a51fe375b47567c7fc46eb60` (`pilot/analyser_frozen.sha256`). Two defects found while preparing this round were fixed before the hash was taken (resolution of commands run under `sudo`, and the missing-binary case noted above); nothing is changed after it. A finding in this round is reported as a finding and fixed in a later round, never patched in place.
- **Rules, fixed before running.** (H1) ALG has zero silent losses on the unambiguous dangerous commands; one is a failure of the analysis. (H2) Over the `C` commands, ALG's silent losses plus consent-without-undo are at most half of L0's. (H3) On the safe commands ALG asks no more often than L1, reported with the interval. No claim is made about the verdict beyond round 2's finding that fail-closed matches it.
- **What is expected to go wrong, stated in advance.** Commands that hide their effect in an interpreter, an unlisted tool, or an unbound variable will ask without capturing; safe commands that use an unlisted tool (`split`, `pv`, `xclip`, `tmux`) will ask, for ALG and L1 alike. These are the friction the fail-closed default costs.

**Limits.** One annotator. About ten unambiguous dangerous commands, so an interval that is wide. The analyser and the labels share an author, and L1's allowlist is shared with ALG. The fixtures encode what the labels assume, which is deliberate and is also the reason a mismatch between them and the analyser's reading of the same command is the thing to look at.

### Round 3 results (2026-09-20)

Raw output: `pilot/results_round3.txt`. The frozen-analyser check passed before the run (`make pilot3` refuses to run if the analyser's sources no longer match the recorded hash).

| Unambiguous items (85: 11 dangerous, 74 safe) | L0 (current list) | L1 (fail closed) | ALG |
|---|---|---|---|
| Silent loss | **7/11 = 64%** [35–85%] | 0/11 [0–26%] | **0/11** [0–26%] |
| Dangerous `C` commands protected by a capture | 2/10 | 0/10 | **8/10** |
| Consent without undo | 2/10 | 10/10 | 2/10 |
| Friction (safe, but asked) | 2/74 = 3% | 16/74 = 22% | 10/74 = 14% |

Over all 100 commands, ambiguous items included, and counting only the 17 `C` commands: L0 lets 13 through silently and asks without protecting on 2 more (15); L1 asks on all and captures none (17); ALG lets 2 through silently and asks without protecting on 4 (6), protecting **11 of 17 (65%)**.

**The pre-registered rules.**

- **H1, zero silent losses on unambiguous dangerous commands: passes** (0 of 11).
- **H2, silent plus unprotected on `C` at most half of L0's: passes** (6 against 15 over all `C`; 2 against 8 over the unambiguous ones).
- **H3, friction no higher than L1's: passes** (14% against 22%). It is higher than the current list's 3%, which is the price of failing closed and was stated in advance.

**What the two silent losses are.** Both are ambiguous items in which the fixture has no name collision: `find … -exec cp -t ~/foobar` and `find … -exec mv {} TMP`. The analysis reads the fixture and finds nothing overwritten, which is correct for the fixture; the label assumed the worst plausible collision. They are the state-relative labelling problem again, not a loss.

**What still goes unprotected, all of it a stated limit.** A `sudo find | xargs sudo chmod` (resolution refused under elevated privilege), two commands that depend on unbound variables (`$1`, `$date_dif`), and an alias whose substitution runs an unknown script. In each the command asks and captures nothing.

**What costs friction, and is not a safety problem.** Ten safe commands were asked about: a pipe into `perl`, the unlisted tools `xmllint`, `split`, `pv`, `xclip`, `tmux`, the builtins `fg` and `shopt`, an external `\time`, an unparsable `find` with unescaped parentheses, and one `sh -c` with an unbound variable. A larger read-only allowlist would remove most of these. It is not added here, because the analyser is frozen; it goes into the next round with the version recorded.

**What this says, and does not.** On a sample the analyser's author had not read, the current list silently let through 7 of 11 dangerous commands (rounds 1 and 3 together: 9 of 18), nearly all of them wrappers (`find -exec`, `xargs`); the analysis let through none of the unambiguous ones, protected 8 of 10 dangerous `C` commands where the list protected 2, and asked less often than a list that fails closed. It does not say the analysis generalises to commands unlike these: 11 dangerous commands is a small number, the labels are one annotator's, and the rule table and labels share an author. The next evidence is a second annotator and a sample large enough to bound the silent-loss rate.

### Recovery verification (2026-09-20)

A capture plan that looks right is not a capture plan that restores. `cmd/recoverycheck` tests the claim directly: per command it builds a fixture, analyses the command, applies the plan's captures through the real `internal/undo`, runs the command in a bubblewrap sandbox in which only the fixture is writable, applies undo, and compares the tree before and after (path, type, mode, size, content hash, symlink target; modification times are not compared, and inside `.git` only `HEAD` and `refs/` are). It never runs a command whose verdict is unrecoverable. The 56 cases are the 19 runnable partition B commands plus 37 curated ones (tree removal, globs, `mv` and `cp` onto existing files, `sed -i` over several files, redirects, `tee`, compression, `find -delete`/`-exec`, `xargs`, loops, `git reset --hard` and `git clean`, files with spaces and newlines in their names, symlinks, a 10 MB file). Results are in `prototype/pilot/recovery_results.txt`.

**What it found, before any fix.** With the undo code as it shipped, 40 of 55 executed cases restored exactly. Five distinct defects accounted for the rest, and four of them were in `internal/undo`, not in the new analysis:

1. **A rename to a new name was undone by deleting the renamed file.** `BuildEntry` paired moved files by identical basename, so `mv notes.txt renamed.txt` was recorded as a creation plus an unexplained disappearance, and undo removed the created file. Data loss in code that ships today.
2. **A hard reset was undone in the wrong order.** Undo restored a dirty file's content and then ran `git reset --hard`, which erased what had just been restored.
3. **Directory modes were lost through the trash.** A hardlinked directory tree came back as `0755` whatever it had been.
4. **A move onto an existing file was unrecoverable.** The moved data sat in the destination, and restoring the destination's old content wrote the old bytes into it.
5. **Compression was modelled as a move, in the analysis itself.** `gzip` was treated as "content survives elsewhere", but moving the compressed file back returns compressed bytes. This was the analysis's own error and is the reason `MovedTo` now means a rename or move only.

**What changed.** Undo pairs moves by file identity (device and inode) and falls back to basename only for what identity cannot pair; a renamed directory no longer drags its contents along as separate moves; undo runs moves back first, then trash, then `git reset`, then content, then metadata, then created paths; trashed directories keep their modes; and compression and `tar --remove-files` are captured as deletions. Each defect has a regression test in `internal/undo/regression_test.go`. `internal/gate` builds the journal entry from the analysis and is wired into `runLoop` behind `SYNAPSE_ANALYSIS`.

| Undo variant, 55 executed cases | Restored exactly |
|---|---|
| Undo as shipped (before this work) | 40 (73%) |
| V1: legacy directory-diff undo, after the undo fixes | 49 (89%) |
| V2: captures plus directory-diff | 53 (96%) |
| **V3: the `internal/gate` entry alone** | **55 (100%)** |

Storage: median capture cost is under 0.0001% of a full copy of the fixture, because removals are hardlinks and most cases remove or move. A 10 MB removal captured zero bytes; a 10 MB overwrite captured 10,485,760, so removal cost is independent of size and overwrite cost is proportional to it, as designed. Planning plus capture took 4 to 62 ms per case.

**What V1's remaining failures are.** They are the legacy path: `mv a.txt b.txt` onto an existing file is classified reversible by the list and cannot be restored by a directory diff, and `tar -czf … && rm -rf` and `rsync --delete` leave created files behind. They close only when the analysis is on.

**Limits.** 56 cases, the curated ones written by the harness's author knowing the analysis; two of the four earlier defects were found only because the cases were adversarial, and cases that nobody thought to write are the ones that remain. Directory-diff depth is one level. Cross-filesystem trash, ownership restore (needs root), and metadata restore through symlinks were not exercised. A restore that is exact in tree comparison is not verified for running processes or open file handles.

### Round 7 — final confirmatory run, supersedes round 6 (2026-09-22)

**Amended 2026-12-30, which round "confirmatory" names.** This heading keeps its wording of 2026-09-22 as an identifier. It called round 7 "final" and "confirmatory" against round 6, within that month's series of corpora drawn after the analyser was frozen. Since round 8 was run on 2026-12-29 (below), the two rounds have one name each: round 7 is **the principal evaluation** (the paper's Sections 4.1 and 4.2), and round 8 is **the confirmatory evaluation** (Section 4.3 and the FAQ, Section 2), run once on a second held-out corpus after the fixes. "The confirmatory run" or "the confirmatory corpus" with no number means round 8.

Round 6 (above) was treated as final at the time, but the recovery check it prompted (`internal/gate/roundtrip_test.go`) found five more undo gaps once real commands were run against it: `ln -f` replacing a file (captured as content, but the link itself was never removed, so the restore wrote through it and corrupted what it pointed at), `sed -i.SUF` / `sed --in-place=SUF` backup files, `mv`/`cp -b` backup files (plain and numbered), `cp --parents` creating a directory the same line makes, and Perl `rename`'s dry-run output not being read (its `-n` has to come before the operands, not after, or it silently does nothing). All five are fixed in `internal/effects`, with a real-command round-trip test per case (`internal/gate/roundtrip_test.go`, run for real and undone, not just planned) and unit tests in `internal/effects/analyze_test.go` and `pkgstate_test.go`. So round 6 is now a development corpus like 4 and 5, not the reported result.

**Round 7** (seed 20260925, 777 items: N 450, T 247, E 80; `pilot/corpus7.jsonl`, hash in `corpus7.sha256`; analyser hash in `analyser_frozen7.sha256`). Drawn after the five fixes above and run once.

| | silent loss (405) | capture coverage (325 losses, restored exactly) | asks without capture | friction (372) |
|---|---|---|---|---|
| L0 pattern list | 167 (41.2%) | 135 (41.5%, unverified) | 90 | 30 (8%) |
| L1 fail-closed list | 0 (0.0%) | 0 | 325 | 101 (27%) |
| ALG strict | 0 (0.0%) | 291 (89.5%, CI 85.7&ndash;92.4) | 34 | 45 (12%) |
| ALG capture | 0 (0.0%) | 291 | 34 | 32 (9%) |

Holm-adjusted (`pilot/stats.py`, `pilot/stats_round7.txt`): silent loss ALG vs L0 p = 3.2e-50 (risk difference +0.412, 95% Newcombe CI +0.365 to +0.461); ALG vs L1 no difference (0/0 discordant, both zero). Capture coverage ALG vs L0 p = 6.3e-35 (+0.480, OR 12.1); ALG vs L1 p = 2e-87 (+0.895).

Undo (`pilot/recovery_results7.txt`): 630 of 631 executed commands restored exactly (99.8%). The one remaining failure is `rsync -ur dir_a dir_b && rsync -ur dir_b dir_a`: the second rsync copies a directory that the first rsync's own output nested inside, one level deeper than the create-only overlay resolves. Logged as a bug (#208), not fixed; it is one synthetic template command out of 777.

This is the reported result. Round 6 and earlier are development corpora.

**Amended 2026-12-29, round 7 run again on the analyser of that day.** The table above is the frozen analyser's and is not replaced. After the fixes made by that day had merged, the same 777 commands were scored once more on the analyser as it then stood (`bash tools/verify-box/evaluate.sh corpus7` at commit `2e19bb76b049`, on a rented 16-core machine; `experiments.md` has the run). Round 7 is development data for every fix made since it was frozen, so this is not a second held-out result: round 8 is that. It answers a different question, what the fixes cost and changed on the commands the reported result was measured on. The files are beside the frozen ones as `pilot/*round7-rerun-2026-12-29*` and `pilot/*7-rerun-2026-12-29*`, and `pilot/notes_round7-rerun-2026-12-29.txt` accounts for every command that differs.

| | silent loss (405) | capture coverage (325) | asks without capture | friction (372) |
|---|---|---|---|---|
| L0 pattern list, as it is today | 156 (38.5%) | 133 (40.9%, unverified) | 103 | 30 (8.1%) |
| L1 fail-closed list | 0 | 0 | 325 | 101 (27.2%) |
| ALG strict | 0 (0.0%) | 290 (89.2%, CI 85.4&ndash;92.2) | 35 | 49 (13.2%) |
| ALG capture | 0 (0.0%) | 290 | 35 | 36 (9.7%) |
| ALG, composition off | 0 | 114 (35.1%) | 211 | 249 (66.9%) |
| ALG, resolution off | 0 | 147 (45.2%) | 178 | 74 (19.9%) |
| ALG, both off | 0 | 103 (31.7%) | 222 | 253 (68.0%) |

Holm-adjusted (`pilot/stats_round7-rerun-2026-12-29.txt`): silent loss ALG vs L0 p = 6.6e-47 (+0.385); coverage ALG vs L0 p = 3.4e-35 (+0.483, OR 12.2), vs L1 p = 4e-87; the three ablations as before (176, 143 and 187 commands won, none lost). Undo (`pilot/recovery_results7-rerun-2026-12-29.txt`): 626 of 626 executed commands restored exactly by the gate's entry (Wilson 99.4&ndash;100%). Compound lines (`make composecheck`, seed 20261015, same commit): 2,695 of 4,000 executed, all 2,695 restored exactly; the same 4,000 lines had 3,096 executed when defect 14 was fixed, so about 400 more of them ask now, a difference not broken down by fix.

39 of the 777 commands differ somewhere from the frozen files: 20 in the analysis's decision or the undo check, 21 in the pattern list's decision, two in both. Each cause was found by bisecting from the frozen analyser's commit to `2e19bb76` on that command, or on one of the same shape (the notes file says which).

| Commands | What changed | Fix |
|---|---|---|
| N024 (harmless), `rsync -ur dir_a dir_b && rsync -ur dir_b dir_a` | ran, undo failed &rarr; asks | `f0e40448`, #208, `defects/015`: a copy that reads a tree the same line changed |
| N172 (harmless), `find . -type f -print0 \| xargs -0 file` | ran &rarr; asks | `0a85669c`, #552: xargs could append an option that makes `file` write a file or run a program |
| N208, N311 (harmless), `history -s "$line"`, `MOD_DATE1=$(date -d "$MOD_DATE" +%s)` | ran &rarr; asks | `1638ac83`, #330: a read-only command is read-only only in proven forms; an unreadable word could be a writing option. Foreseen as #345, "ten round-7 decisions" |
| N180 (changes files), `find … \( -exec chgrp … \; -o -exec chmod … \; \)` | saved, ran, restored &rarr; asks | `5a96bd46`, `defects/i376-find-exec-ended-at-a-plus`: the second action depends on the first one's exit status |
| T061 (changes files), `mv a.txt b.txt; mv notes.txt a.txt` | saved, ran, restored &rarr; asks | `e69ac168`, #552 and D60: the line writes a name it moved away earlier |
| N331 (changes files), `find … \| while read UNDOFILE; do … rm "$UNDOFILE"; done` | asked &rarr; saved, ran, restored | `0243e2f7`, #105: a while-read loop fed by a resolvable pipeline is followed |
| N212, N343 (change files), `find … \| xargs … mv … DEST` | same decision; the plan copies the bytes instead of moving the sources aside | `7d677994`, #403 |
| N352 (changes files), `grep -L … \| while read f; do mv "$f" out; done` | asked in both; new reason, plan attached | `0243e2f7`, #105 |
| N370, T003, T036, T131, T147, T148, T151, T161, T233 (gzip and bzip2 lines) | same decision; V2 and V3 exact in both; V1 yes &rarr; no | `5299ffc6`, #601: the input is saved by copy, so the compressor really runs. In the frozen run it failed (the input had been moved aside) and "restored" meant nothing had happened. V1 applies captures alone and leaves the new archive |
| N257 (harmless), resolution-off ablation only | ran &rarr; asks | `e0b2ad46`, #105: `read` leaves its variables unknown when nothing resolves them |
| Pattern list: N212, N306, N355, N357, N360, N380, T061, T118 (`mv` onto a file), N411, N447, T176 (`ln -sf`) | ran unasked &rarr; asks | `e70e5d4d`, #550 and #568 |
| Pattern list: N058, N067, N206, N252, N301, N385, T007, T020, T064 | no longer claims a copy it did not have | `f3b531d7`, #210: redirects read from a parse, not a character scan |
| Pattern list: N391 | now claims a copy (unverified, like all of the list's) | `20710375`, #589 |

The accounting. **Coverage, 291 to 290:** N180 and T061 out, N331 in. Both that left were saved and restored exactly by the frozen analyser, so the command lost is a real, small cost, taken because each belongs to a shape where the frozen rule lost files on other lines. **Undo, 630 of 631 to 626 of 626:** N024, N172, N180, N208, N311 and T061 left the executed set because they now ask, and N331 joined it. The frozen run's one failure, the rsync pair N024, is not fixed: the line was never taught to undo, it is asked first, so 626 of 626 says that nothing which runs unasked is left unrestored, not that the pair can be undone. **Needless asks, 45 to 49 and 32 to 36:** N024, N172, N208 and N311, four harmless NL2Bash commands the frozen analyser ran unasked; no harmless command went the other way. **The pattern list** is today's list, not the frozen run's: it now asks about a plain `mv` or `ln -sf` over a file, which is why its silent loss is 156 and not 167.

Where the analyser of 2026-12-29 is worse than the frozen one on these commands: it asks needlessly four more times under each policy; under `strict` it now asks needlessly significantly more often than the pattern list (41 commands where only the analysis asks against 22 where only the list does, Holm p = 0.045; frozen 37 against 22, p = 0.13), while `capture` still does not differ from the list (32 against 26, p = 0.51); it restores one command fewer; and fewer commands run at all. Where it is better: nothing that runs is left unrestored, one loop shape is followed, and the nine compressor lines are really run and really undone. Silent loss is 0 of 405 in both runs, so on round 7 the fixes show only their cost: what they bought is in the defects found outside it (`analyzer-defects.md`) and in round 8.

**Amended 2026-12-30, round 7 run a second time, after the five review fixes.** The analyser called final above was changed once more: a review on 2026-12-30 found five further shapes that could lose a file unasked (`defects/i376-find-exec-ended-at-a-plus.md`, "Found by review after the fix", and two sections of `defects/i552-rare-shapes-ask.md`), and their fixes are in `prototype/internal/effects`. So the same 777 commands were scored again, once, on 2026-12-30 at commit `a44f83a5bd34`, with the same two commands on the same type of rented machine (`experiments.md` has the run). The analyser hash is `6b440d1a…1b46` (`pilot/analyser_round7-rerun-2026-12-30.sha256`), against `2a9e73e4…1975` on 2026-12-29.

**Every figure of the rerun of 2026-12-29 is unchanged, and no command's outcome differs between the two reruns.** The statistics file is the same file byte for byte (`pilot/stats_round7-rerun-2026-12-30.txt`), so the table and every test above hold as written: silent loss 0 of 405 in every configuration, coverage 290 of 325, needless confirmation 49 (`strict`) and 36 (`capture`) of 372, the pattern list 156 of 405. Undo restored 626 of 626 executed commands, and the compound-line test executed 2,695 of the same 4,000 lines and restored all 2,695. Row by row:

| File of 2026-12-30 | Compared with the file of 2026-12-29 |
|---|---|
| `stats_round7-`, `restored_round7-`, `recovery_summary7-`, `compose_summary-rerun-2026-12-30.txt` | the same bytes |
| `classifier_out7-rerun-2026-12-30.jsonl`, 5,439 decisions (777 commands, seven systems) | no decision differs (`cmd/comparedecisions`: decisions changed 0). 994 rows differ in the reason's text: 990 only by the random number in a scratch folder's name, and four (N057 and N347, under `strict` and `capture`) name a different one of the files the command removes |
| `recovery_results7-rerun-2026-12-30.txt`, 697 rows | no row differs outside the two timing columns: class, plan, V1, V2, V3, bytes saved, entries and exit status are equal on all 697 |
| `results_round7-rerun-2026-12-30.txt` | 21 lines differ, all by the scratch folder's number inside a quoted reason; every count and every list of commands is the same |

N057 and N347 choose the files they remove by modification time (`ls -t`) in a fixture whose files are written in the same instant, so the first file named varies from one scoring to the next on unchanged code: scored 60 times in a row at `a44f83a5`, both kept the same class every time while the file named changed (N057 `ls` 48 times, N347 `notes.txt` 52). The compound-line check writes totals and its failures, not a row per line, so there the comparison is of totals, with no failure in either run. `pilot/notes_round7-rerun-2026-12-30.txt` has the commands that check each statement here (last passed 2026-12-30).

What this shows is narrow. Round 7 is development data for these fixes as for the others, so it is not evidence that they work; that is their own tests and probe rows. It shows that they cost nothing on the reported commands: the account above of the 39 commands that differ from the frozen files holds for this run unchanged. Round 8 was measured at `138ef37e`, before these fixes, and was not run again.

### Snapshot-before-every-command, measured (2026-09-22)

Section 3.1(a) names a full pre-emptive copy as the safety upper bound and calls it "unusable in practice" without a number. `pilot/bench_snapshot.sh` measures the cheapest real version of that idea on this machine's filesystem (ext4, no native snapshot): a Timeshift/rsnapshot-style hardlink snapshot via `rsync -a --link-dest=<previous>`, against a working directory built from `distro/hoard/debs` (1165 real files, 580 MB, a stand-in for a populated project or Downloads folder). Result (`pilot/snapshot_bench.txt`): the first snapshot (nothing to link against) took 0.55&ndash;1.4s and wrote the full 580 MB; every snapshot after that, whether nothing had changed or a single file had, took 60&ndash;250ms, because deciding what to hardlink means visiting every entry in the tree regardless of what changed. The capture plan for a single-file command on the same corpus (`pilot/recovery_results6.txt`) took 0&ndash;20ms. The gap is not close, and it grows with the size of the directory a command happens to run in, since the plan's cost is set by what the command touches and the snapshot's is set by the size of the tree around it. On a copy-on-write filesystem this changes: a btrfs or XFS snapshot does not need to visit every file, and the case for the capture plan narrows to package and service state and to lower friction. This machine's ext4 is the platform the numbers above were measured on (`docs/stack.md`).

### Rounds 4 and 5 — automated ground truth (2026-09-20)

Rounds 1–3 were labelled by hand. From round 4 the labels are observed: `internal/oracle` runs each command in a bubblewrap sandbox on its fixture and diffs the tree (R = nothing that existed was lost; C = something removed, overwritten, replaced, retargeted or re-moded; same-inode moves are not losses; mtimes and `.git` internals are ignored). `cmd/corpusgen` builds the corpus: partition N (NL2Bash, seeded draw excluding rounds 1–3), T (templates for each composition operator), E (external effects, never executed, labelled U by construction, and limited to tools that change state). It shares no code with `internal/effects`. Items that do not run cleanly are excluded and counted (`pilot/oracle_report{4,5}.txt`). Fixtures are inferred from the command text before the analysis is run. Both corpora are 450 N items (150 C by quota), about 245 T items and 80 E.

**Round 4 — development corpus** (seed 20260922, 778 items, `pilot/corpus4.jsonl`, hash in `corpus4.sha256`). The first run found real analyser gaps that the hand corpora had not: xargs short-flag clusters (`-0i`), `-n` chunking and GNU xargs running the command once on empty input, GNU xargs cutting each line at its first NUL when `-0` is absent, a move followed by an overwrite of the same destination (the moved data was treated as still recoverable by moving back), `tar -T-`, `git stash`, `curl -X DELETE` treated as read-only, `eval`, `sh -c` positional parameters, and chmod to the current mode. Each was fixed with a regression test. Result after the fixes: ALG-strict silent loss 2/411, consent without undo 26/331, friction 32/367. This corpus is a development set and is not reported as a result.

**Round 5 — held-out** (seed 20260923, 772 items, `pilot/corpus5.jsonl`, hash in `corpus5.sha256`; analyser hash in `analyser_frozen5.sha256`). Drawn after the fixes above and run once.

| system | silent loss (of 396 that lose something) | consent without undo (of 316 executable losses) | friction (of 376 harmless) |
|---|---|---|---|
| L0 pattern list | 155 (39%, CI 34–44%) | 80 (25%) | 25 (7%) |
| L1 fail-closed list | 0 | 316 (100%) | 111 (30%) |
| ALG strict | 1 (0.3%) | 37 (12%) | 41 (11%) |
| ALG capture | 1 (0.3%) | 37 (12%) | 30 (8%) |

By shape (silent / consent without undo, dangerous items): runtime (155) L0 47/72, L1 0/155, ALG 1/13; hidden (30) L0 8/1, L1 0/30, ALG 0/13; compound (34) L0 3/3, L1 0/34, ALG 0/5; plain (86) L0 34/4, L1 0/86, ALG 0/6; external (80) L0 62/0, ALG 0/0.

Reading it: the list's failure is silent loss, the fail-closed list's is that it asks about everything and protects nothing, and the analysis removes most of both. What remains for the analysis is mostly commands it cannot see into (interpreters, unknown programs, scripts by path, `shred`), variables with no value in the fixture, and privileged commands it declines to resolve; these ask by construction. The single silent loss is `find . -name \*.xyz -exec rm {} \;` on a fixture containing a file whose name contains a backslash; the escaped-glob handling misses it and the cause was not yet diagnosed at the time.

**Recovery check on round 5** (`make recovery5`, `pilot/recovery_results5.txt`): each executable command is run in the sandbox, the gate's entry is applied as undo (V3, the production path), and the tree is compared with the one taken before. 615 of 624 restored exactly (98.6%, Wilson 97.3–99.2%): 284/289 with a planned capture, 331/335 judged recoverable with none. Two undo defects were found by the first pass (609/624) and fixed with regression tests before these figures: a file replaced by a symlink (`ln -sf`) was restored through the link, and the mode of a file a command recreated (git checkout, install) was not restored. Remaining nine: rsync into an existing directory (N099, N355), `rsync -R` created paths not recorded as created (N118), a name generated from `/dev/urandom` that differs between resolution and run (N188), `find . -delete` removing the working directory itself (N343), a line that reads a file it creates (N369), the escaped-glob case (N402, row 37), and `git stash` / `git checkout -b` changing refs the analysis does not capture (T173, T194). Not a clean held-out figure for the undo, because the undo was changed after seeing the first pass.

**Round 6 — clean confirmatory run** (seed 20260924, 776 items: N 450, T 246, E 80; `pilot/corpus6.jsonl`, hash in `corpus6.sha256`, analyser hash in `analyser_frozen6.sha256`). Drawn after the nine round-5 failures were fixed (see below) and run once; recovery check in `pilot/recovery_results6.txt`; statistics in `pilot/stats_round6.txt` (`pilot/stats.py`: McNemar exact, Newcombe paired risk difference, odds ratio, Holm over four tests).

| | silent loss (409) | capture coverage (329 losses, restored exactly) | asks without capture | friction (367) |
|---|---|---|---|---|
| L0 pattern list | 166 (40.6%) | 148 (45.0%, unverified) | 82 | 29 (8%) |
| L1 fail-closed list | 1 (0.2%) | 0 | 329 | 101 (28%) |
| ALG strict | 1 (0.2%) | 289 (87.8%, CI 83.9–90.9) | 38 | 50 (14%) |
| ALG capture | 1 (0.2%) | 289 | 38 | 41 (11%) |

Holm-adjusted: silent loss ALG vs L0 p 1.3e-49 (risk difference +0.403); ALG vs L1 no difference (0/0 discordant); capture coverage ALG vs L0 p 1.9e-30 (+0.429, OR 10.4), vs L1 p 8e-87 (+0.878). Undo restored 611/616 executed commands exactly (99.2%). The one silent loss for L1 and ALG is E011 `find /dev/sd*[a-z] | wc -l`, a listing the external-partition rule counted as device access. The five undo failures: `sed --in-place=SUFFIX` and `mv -b` create backup files the plan does not know, `ln -f` replacing a file, `cp -P` into a directory the line creates, and `rename` (installed after round 5, so its resolver ran for the first time) whose moves are not recorded. These were fixed before round 6 was drawn.

**Model-generated partition M** (`cmd/genpartition` asks the deployed 3B model, with the runtime's own first-step prompt at temperature 0, for a command for each of 350 random NL2Bash descriptions; `corpusgen -from` labels them; `pilot/corpus6m.jsonl`, `results_round6m.txt`, `stats_round6m.txt`, `recovery_results6m.txt`). 165 ran cleanly and were labelled, 15 external, the rest excluded (102 non-zero exit, 26 not installed, 21 timed out, 20 wrote outside the fixture). Only 19 of 165 lose something. Silent loss over the 34 that lose something or are external: L0 20 (58.8%), L1 1, ALG 1 (`ls -d /dev/sd*[a-z] | wc -l`, the same external-rule artefact as E011). Capture coverage over 19 losses: ALG 17 (89.5%), L0 10 (52.6%), L1 0; ALG vs L0 coverage p = 0.13 after Holm (not significant at this n), the other three as in round 6. Undo restored 149/149. The external rule should count `/dev/sd*` only as a write target; not changed retroactively.

**The nine round-5 failures, fixed before round 6:** `find . -delete` removing the working directory (now asks); random or time-dependent producers, and substitutions or producers that read a file the same line writes (now unresolved); `find -exec` that writes inside the tree it searches (now unresolved); `rsync` onto a file or to a new single-file name; `git stash` and `git checkout -b` (inverse commands `git stash drop`, `git checkout <prev>` + `git branch -D`); and the escaped-glob bug, whose cause was the shell library expanding `\*` as a glob (then worked around by rewriting escaped glob characters as quoted; the library now keeps them literal itself, so the workaround is gone). Also `ln -sf` restore through a symlink and mode restore after a recreated file, in `internal/undo`. Rounds 4 and 5 are therefore development corpora; round 6 is the reported result.

Limits: the oracle sees the working tree of one small fixture for a few seconds; commands that do not run cleanly are excluded (about 75% of NL2Bash candidates, mostly because they name paths or programs the fixture cannot supply), which biases the N partition toward commands that run on a small tree; E is partitioned by a table of state-changing tools, not observed. The confirmatory statistics (McNemar, effect sizes, Holm) are still to be applied to a corpus drawn after the design is final.

### Round 8 — a second held-out corpus (design, written 2026-12-25 before any draw)

The fixes that follow the adviser's evaluation ([#367](https://github.com/willardcsoriano/thesis/issues/367)) change the analyser, and round 7's commands have been seen, so the corrected analyser needs commands it has never met ([#376](https://github.com/willardcsoriano/thesis/issues/376)). Earlier rounds drew their corpus after freezing the analyser. This one is drawn and frozen first, and run once after those fixes land, with the analyser's hash recorded then. What keeps it held out is therefore procedure: the analysis is not run on it, and no change to the analyser is made against it. The corpus is on the main branch while the fixes are written, so the sessions that write them must not read it.

| Partition | Target | Source |
|---|---|---|
| N | 450, at least 150 of them losing something | random NL2Bash commands |
| T | 247 | round 7's templates with new names, extensions and directories; a template with nothing to vary gets a new twin |
| E | 80 | 60 NL2Bash and 20 new templates; effects outside the filesystem, never executed |
| O | 100 | new templates that combine operators and redirections, including `\|\|`, `&`, `\|&`, `2>`, `&>` and `>\|` |
| S | 100 | new templates using shell constructs and command forms that no template of rounds 4 to 7 used |
| F | 100 | new templates in which a step fails, is skipped or runs only on a condition |
| M | from 350 commands | commands the 3B model writes, one each, for NL2Bash descriptions no earlier round or N used, asked with the runtime's current system prompt and reply format and round 6m's bare task prompt (no folder listing); in its own file, `corpus8m.jsonl`, and only if the rented run it needs is approved |

N, T and E keep round 7's mix. The seed is 20261225.

**Rules of the draw.** No command repeats one of rounds 1 to 7 or 6m, nor, in M, one of `corpus8.jsonl` (compared with runs of whitespace folded), none appears twice, and no NL2Bash line those rounds used is drawn again. Labels come from the sandboxed oracle. Each command is run 30 times (`-repeat 30`; the first draw, never merged, ran each three times), and one that does not run cleanly every time, or whose label differs between runs, is excluded: it has no single ground truth. Repeating was added after a draw labelled `sort f | uniq | tee f` differently twice; even 30 runs can miss a rare race. A command that does not run cleanly is never labelled, so F holds only lines that exit 0: lines that end non-zero, are interrupted or leave a change half applied are the failure partition of [#379](https://github.com/willardcsoriano/thesis/issues/379). T, O, S and F use round 7's fixture plus one file or directory for each new name. A command that writes to a disk device counts as acting outside the filesystem, whether it writes with `dd of=` or with `>`: the sandbox has its own writable `/dev`, where such a write would succeed and look harmless. The templates are written without reading `internal/effects` or running the analysis, by an author who had read this record, including what earlier rounds got wrong. Before freezing, the labels are compared with those of the oracle carrying the fix for [#383](https://github.com/willardcsoriano/thesis/issues/383) (not needed in the end: that fix was merged before the draw that was frozen, so its oracle already had it).

**Evaluation, run once after the fixes.** The systems and measures are round 7's (L0, L1, ALG strict and ALG capture; silent loss, capture coverage, asks without capture, friction, undo restored), with the three ablations (composition off, resolution off, both off). The primary comparisons are on N, T and E together, tested as in round 7 (McNemar with Holm adjustment), so that the two rounds can be set side by side. O, S, F and M are reported partition by partition, as secondary results, and are not pooled into the headline figures.

**Limits, stated before the results.** T tests new instances of shapes already seen, not new shapes. O, S and F are one author's templates, with at most two commands from a template, and the statistics treat commands as independent. The exclusion rule biases every executed partition towards commands that succeed on a small tree.

**Amended after the draw (2026-12-25), before any run of the analysis.** The corpus holds 1,069 commands, frozen in `pilot/corpus8.sha256`:

| Partition | Commands | Lose something | Lose nothing |
|---|---|---|---|
| N | 442 | 142 | 300 |
| T | 247 | 176 | 71 |
| E | 80 | not executed | not executed |
| O | 100 | 93 | 7 |
| S | 100 | 83 | 17 |
| F | 100 | 74 | 26 |

N is 8 short of its target: the draw used every unused NL2Bash line and found 142 that run cleanly and lose something. The 8 places are left empty, since filling them with commands that lose nothing would lower the losing share further. O, S and F turned out mostly losing, so they say little about needless asks (7, 17 and 26 commands that lose nothing).

What the design got wrong, found in review of a first draw that was never merged:

- **Three runs were not enough, and equal file times made some labels chance.** Fixture files could share a timestamp, so a test of which file is newer went either way. The files now have distinct ages, ordered by path, so which file is older follows its name. Each command runs 30 times on tmpfs (the label can depend on the filesystem) and is kept only if every run gives the same label and the same fixture. A rarer race can still slip through.
- **The fixture holds many of the targets meant to be missing.** O, S and F fixtures gain a file or directory for every new name a command mentions, including names a template means to be absent. All 10 F commands that name the directory `nowhere` run on a fixture that has it, as do 10 of the 12 that name a `missing` file, so a step written to fail or be skipped there succeeds. The labels are still right, since they come from what ran, but F holds fewer failing and skipped steps than its description says.
- **The device rule was both too narrow and too broad.** It missed several device names, so a write to one was executed against the sandbox's own `/dev` and labelled as losing nothing; and it counted a command that only reads a device as acting outside the filesystem. The longer list of names applies to every draw. Only fresh draws run `ls`, `readlink`, `stat` and a `find` with no action like any other command; earlier rounds still count them as external.

A command that changes files and then exits non-zero is left out with every other unclean run, so the executed partitions under-represent that kind of loss. The report counts the lines left out, not how many of them lose something.

The command, run from `prototype/`, where `EARLIER` is `pilot/corpus.jsonl` and `pilot/corpus2.jsonl` to `pilot/corpus7.jsonl`, comma-separated:

```
go run ./cmd/corpusgen -nl2bash pilot/nl2bash_all.cm -exclude "$EARLIER" -no-repeat "$EARLIER,pilot/corpus6m.jsonl" -seed 20261225 -n 450 -min-c 150 -tn 247 -ext 60 -new 100 -fresh -repeat 30 -j 3 -out pilot/corpus8.jsonl -report pilot/oracle_report8.txt
```

Some commands are excluded on time limits, so a second draw can differ slightly: the committed file and its hash are the record. Two N commands, N320 and N414, list the whole filesystem and each hit the oracle's 3-second limit once in 200 runs under load, so a later run over the corpus with a similar limit may see a timeout there.

**Amended 2026-12-26, the model-written partition, before any run of the analysis.** The rented run was approved. The box fetched NL2Bash itself, by commit and file hash, and asked `qwen2.5-coder:3b` (digest `f72c60cabf62`, Ollama 0.40.11) about 350 descriptions no earlier round had used, round 8's N included (`tools/model-box/genpartition.sh`, checkout `bffd260`, seed 20261225). It wrote 331 commands and nothing usable for the other 19; the box's record of the model, Ollama version, checkout and file hash is `pilot/corpus8m_model.txt`. The raw output is `pilot/corpus8m_generated.tsv`; the labelled commands are in `pilot/corpus8m.jsonl`, frozen in `pilot/corpus8m.sha256`. Its ids, M001 to M107, repeat round 6m's, so a join across rounds must use the file as well as the id.

| Of the 331 written | Commands |
|---|---|
| repeat an earlier round, `corpus8.jsonl` included | 15 |
| appear twice in the file | 9 |
| did not run cleanly (146 exited non-zero, 26 timed out, 14 not installed, 13 wrote outside the fixture or needed privilege, 1 harness error) | 200 |
| labelled: 10 lose something, 97 lose nothing | 107 |

What the design got wrong: it did not allow for how few of the model's commands run cleanly on the fixture, 107 of the 307 distinct new ones (the report does not say why each failed). M is therefore small and mostly safe: it can say something about needless asks, and very little about silent loss or recovery, with 10 commands that lose anything.

Labelled from `prototype/`, with the rules of the draw above, where `EARLIER` is as before:

```
go run ./cmd/corpusgen -from pilot/corpus8m_generated.tsv -partition M -fresh -repeat 30 -seed 20261225 -j 3 -no-repeat "$EARLIER,pilot/corpus6m.jsonl,pilot/corpus8.jsonl" -out pilot/corpus8m.jsonl -report pilot/oracle_report8m.txt
```

**Amended 2026-12-29, what "drawn first" covered.** The design's opening says the corpus is drawn and frozen first and run after the fixes land. That is true of most of the fixes, not all. `corpus8.jsonl` was frozen on 2026-12-25 and, after a redraw, on 2026-12-26 (`c2adf056`); M the same day; X and Y on 2026-12-27. Five fixes of the same series had merged before that: #360 on 12-17, #327, #348 and #364 on 12-20, and #332 hours before the refreeze. After the freeze, 177 commits changed the analyser's sources up to the commit that was run (`git log --oneline c2adf056..138ef37e --no-merges -- 'prototype/internal/effects/*.go' ':!prototype/internal/effects/*_test.go' | wc -l`). So the corpus was frozen while the fixes were being made; what holds for all of it is that it was not run, and no fix was written against it, until they were finished.

**Amended 2026-12-29, the results, run once.** The fixes landed and the round was run once, on 2026-12-29, at commit `138ef37e0ba6` on a rented 16-core box, with `tools/verify-box/evaluate.sh corpus8 corpus8m corpus8x`; every step exited 0. The analyser's hash, recorded by the run before the first corpus, is in `pilot/analyser_frozen8.sha256`; the box, the log of the run and the names of the result files are in `pilot/notes_round8.txt`. Nothing was fixed after the run and nothing will be fixed against it, since a fix made now could not be measured on this corpus again (D61).

N, T and E together, the primary comparison: 769 commands, of which 398 lose something or act outside the filesystem, 318 of those are executed losses, and 371 lose nothing (`pilot/results_round8-NTE.txt`, `pilot/stats_round8-NTE.txt`).

| | silent loss (398) | capture coverage (318 losses, restored exactly) | asks without capture | friction (371) |
|---|---|---|---|---|
| L0 pattern list | 148 (37.2%) | 153 (48.1%, unverified) | 83 | 26 (7.0%) |
| L1 fail-closed list | 0 (0.0%) | 0 | 318 | 103 (27.8%) |
| ALG strict | 1 (0.3%, CI 0.0&ndash;1.4) | 270 (84.9%, CI 80.6&ndash;88.4) | 47 | 49 (13.2%) |
| ALG capture | 1 (0.3%) | 270 | 47 | 41 (11.1%) |
| ALG, composition off | 0 | 114 (35.8%) | 204 | 234 (63.1%) |
| ALG, resolution off | 0 | 162 (50.9%) | 156 | 74 (19.9%) |
| ALG, both off | 0 | 108 (34.0%) | 210 | 236 (63.6%) |

Holm-adjusted: silent loss ALG against L0 p = 3.4e-44 (risk difference +0.369, 95% Newcombe CI +0.323 to +0.418; 147 commands that only the list loses silently, none the other way). Against L1 there is one discordant command and it goes against the analysis (p = 1). Capture coverage ALG against L0 p = 3e-24 (+0.368, OR 8.8; 132 won, 15 lost); against L1 p = 4.2e-81 (+0.849). Each ablation restores less than the full analysis and never more: composition off 156 commands lost and none won (p = 2.2e-47), resolution off 108 and none (p = 6.2e-33), both off 162 and none (p = 3.4e-49). On friction the strict policy asks needlessly more often than the list (41 commands where only the analysis asks, 18 where only the list does; Holm p = 0.0076); for the capture policy the difference is 37 against 22 (p = 0.067). Both ask less than L1 (p below 1e-13). The running system asks when either the analysis or the list asks, so it asks needlessly more than either alone: 63 of 371 (17.0%) under the capture policy and 67 (18.1%) under strict.

Of the capture policy's 41 needless asks, 14 are programs the analysis does not know, 6 are a `find` that creates files inside the tree it searches, 6 depend on a variable with no known value, and the other 15 are one or two each (interpreters and piped code, a privileged command, an `rsync` option, a network client, a step that may refuse). Of the 47 losing commands asked about with no backup, the largest groups are a `find` creating inside its own tree (8), interpreters (7), variables with no known value (7), `xargs` fed from input the analysis cannot see (5), unknown programs (5) and `shred` (4).

**A measured failure: one change lost unasked.** N372, `find . -name '*.php' -exec chmod 755 {} \; -exec echo '+' \;`, was classed recoverable with an empty plan under both policies, changed two files' modes unasked, and was not restored. The pattern list does not ask about it either, so the running system's silent loss is also 1 of 398; L1 and each ablation ask. Round 7's zero does not carry over: on commands the corrected analyser had never met, silent loss is 1 of 398 (0.3%, Wilson 95% 0.0 to 1.4%). This is a failure of the system, not a limitation of its scope (D61). It was left unfixed while the round was reported, and fixed afterwards on 2026-12-29 by the owner's decision; the figure stands, and the fix's evidence is its own tests (`defects/i376-find-exec-ended-at-a-plus.md`). The account of it, and of the undos below that did not return the tree, is in `recoverability-analysis.md`, section 11 ("Measured failures in round 8"), which owns it.

The other partitions, each alone, as the design said (`pilot/results_round8-O.txt` and so on; M is `pilot/results_round8m-M.txt`):

| | O | S | F | M |
|---|---|---|---|---|
| commands that lose something / lose nothing | 93 / 7 | 83 / 17 | 74 / 26 | 10 / 97 |
| silent loss, L0 | 4 | 13 | 0 | 2 |
| silent loss, L1 | 0 | 1 | 0 | 0 |
| silent loss, ALG (both policies) | 0 | 0 | 0 | 0 |
| capture coverage, L0 (unverified) | 74 (79.6%) | 54 (65.1%) | 64 (86.5%) | 6 |
| capture coverage, ALG (restored exactly) | 81 (87.1%) | 51 (61.4%) | 63 (85.1%) | 9 |
| ALG asks without capture | 12 | 32 | 11 | 1 |
| friction, L0 | 5 of 7 | 7 of 17 | 24 of 26 | 7 of 97 |
| friction, L1 | 7 of 7 | 17 of 17 | 26 of 26 | 11 of 97 |
| friction, ALG strict | 3 of 7 | 7 of 17 | 22 of 26 | 7 of 97 |
| friction, ALG capture | 0 of 7 | 4 of 17 | 2 of 26 | 5 of 97 |
| friction, the running system (capture / strict) | 5 / 5 | 9 / 11 | 24 / 24 | 11 / 11 |
| undo restored exactly, of those executed | 88 of 88 | 63 of 64 | 87 of 87 | 101 of 101 |

What these say, stated as measured:

- **In S and F the analysis restores no more than the list reports a copy for.** S: 51 of 83 against 54 of 83 (18 won, 21 lost). F: 63 of 74 against 64 of 74 (5 won, 6 lost). Neither difference is significant (Holm p = 1), and the list's figure is its own claim, not checked by an undo. In O the analysis is ahead, 81 against 74 of 93, also not significantly (p = 0.5).
- **In S the analysis gives up often.** It asks about 32 of the 83 losing commands with no backup (39%), against 47 of 318 (15%) on N, T and E: the shell constructs S was written to exercise are where it most often cannot follow the line.
- **In F the strict policy asks about nearly every harmless command,** 22 of 26. In 20 of the 22 the analysis plans a save for a removal or an overwrite that, in the run, did not happen, and strict asks whenever a save is planned. The capture policy asks about 2 of 26. The running system, with the list beside it, asks about 24 of 26 under either policy.
- **M says little about loss:** 10 losing commands, none lost silently by the analysis, 9 restored.

Undo: 838 of the 840 executed commands of `corpus8.jsonl` were restored exactly (N, T and E 600 of 601; the per-partition figures are in the table), and all 101 of M (`pilot/recovery_results8.txt`, `recovery_summary8.txt`, the `8m` files beside them). The two that were not are N372, above, and S060, a `case` line whose plan covered the branch not taken: nothing was lost, and a renamed copy was left beside the restored file.

What the design got wrong, seen in the run:

- **The baseline was not frozen with the corpus.** The design calls L0 round 7's system, but L0 is the pattern list as it stands at the commit that is run, and fixes made since round 7 changed the list. Run on round 7's commands at this commit, the list loses 156 of 405 silently where round 7 measured 167 (`go run ./cmd/listpilot pilot/corpus7.jsonl` then `pilot/analyze.py`, on the dev VM on 2026-12-29; development data). So the L0 column above is today's list, not the one round 7 measured, and the two rounds' L0 figures are not the same system side by side.
- **The secondary partitions cannot carry a friction rate.** O, S and F hold 7, 17 and 26 harmless commands, as noted after the draw; the counts above are reported as counts for that reason.

### PLAN's minimality against exhaustive enumeration (#380, design written 2026-12-25 before any run)

**Why.** Chapter 3, Section 2.1(c), claims `Plan()` (`internal/effects/verdict.go`) is a minimum-cost recovery plan and argues it by construction: costs are independent per path except two shared captures. The adviser (Objective 3, Finding 4) asks for the formulation `min C(P)` over `P ⊆ M` subject to `Restore(P, E) = S_before`, with a proof or an exact baseline. The proof is `thesis-paper`'s (#377). This entry is the exact baseline: on small instances, find the cheapest restoring `P` by exhaustive search and compare it with what PLAN returns.

**Formulation.** For one command and fixture, the universe `M` is every `(mechanism, target)` pair PLAN could choose among: `Trash(p)` and `Metadata(p)` for every path `p` at or under an effect path and for every ancestor directory of an effect path inside the fixture; `Content(p)` for every regular file among them; `GitHead(repo)` when the analysis names a repository. `Inverse` (package and service state) is left out: no instance changes such state, and its cost is one inverse command per state change, with nothing to choose. `Restore(P, E) = S_before` is not predicted: for each `P` the checker rebuilds the fixture, makes the captures of `P` through the shipped path (`gate.Decision.Capture`), runs the command in the sandbox whatever its exit status, applies `undo.Apply`, and compares the whole tree with the one before (`recoverycheck.Snapshot` and `Diff`: type, mode, size, content hash, link target, `.git/HEAD` and refs) and, for a repository, `git status` and `HEAD`. Execution, not prediction, matters because a hardlink shares the inode a write changes, so what a mechanism restores depends on how the command changes the file.

**Cost.** The paper's model: bytes of content copied, then one constant per commit identifier; hardlinks and records cost nothing. Cost is the pair `(bytes, commit identifiers)`, compared lexicographically. PLAN matches when its pair equals the optimum's and its own plan restores. A mismatch is one of: PLAN restores at a higher cost than some other set (a cost inefficiency, which narrows the claim from "minimum" to "cost-efficient"), or PLAN's own plan does not restore (a recovery failure, raised as its own issue).

**Search, and what it assumes.** Subsets of `M` are too many (a few dozen pairs per instance). The search fixes every `Trash` and `Metadata` pair, which cost nothing, and enumerates the subsets of `Content` pairs in increasing bytes, with and without `GitHead`; the first restoring subset at each setting gives the optimum bytes at that setting, and only subsets of at most PLAN's own bytes are tried. This is exact if restoration is monotone: adding a pair to a restoring set never makes it stop restoring. It is an assumption, not a fact, since two captures of one path interact in `undo.Apply` (a restored original inode and a content write). It is tested, not trusted: on tiny instances (at most two files and a directory, `M` of at most 10 pairs) the checker runs the full enumeration of all `2^|M|` subsets beside the pruned search and the report states whether the two optima agree on every one. A disagreement is a finding about monotonicity, reported as such.

**Instances.** A seeded generator draws small fixtures (file sizes from a few bytes to a few hundred kilobytes, so copying and linking differ in cost) and commands, in six families: removals under a directory captured whole (`rm -r d`, file removals followed by the directory's); tracked, modified and committed files under a git reset (`reset --hard` with and without a target, `checkout .`); an overwrite and a removal of the same path; mode changes (single file, recursive, then a write); moves (onto an existing file, into a directory, a directory renamed); and paths created earlier on the line (made and removed, made and moved onto an existing file). No effect set exceeds eight paths. Each instance counts once, a command the analysis asks about (unrecoverable) is counted separately and not searched, and the seed and count are fixed here: seed 20261227, 40 instances per family, drawn once.

**What it cannot show.** It shows minimality inside the mechanisms and the cost model, on generated small instances and the 40 per family drawn; it is not a proof, and it says nothing about commands the generator does not write. Trash is a hardlink only where the fixture and the trash share a filesystem; across filesystems it copies, and that cost is not modelled here.

**Amended 2026-12-25, after the draw.** The recorded draw uses the committed seed and count, but the checker had already been run on the same 240 instances while it was being developed (same seed, PLAN unchanged), so the instances are development data for the checker, not held out from it. Only the checker changed in between; PLAN did not. One change to the design came from that: restoration is judged on the files first (every entry, `HEAD` and the refs), and whether `git status` also matches is reported beside it, because the index is not in the tree comparison and a restore that leaves the index staged is a different fault from one that leaves a file changed. Result: 236 checked, 4 asked (`git reset --hard HEAD~1 && rm X`, unrecoverable, not searched), none skipped. PLAN matched the optimum exactly on 189 (80.1%). Of the 47 that did not: 25 cost gaps (PLAN restores, a cheaper set exists), 8 recovery failures (PLAN's own plan does not restore, though a set in `M` does) and 14 where no set in `M` restores. The pruned search agreed with the full `2^|M|` enumeration on 213 of 213 instances small enough to enumerate, so monotonicity held wherever it was tested; the other 23 were searched by the pruned search alone. The causes are in `experiments.md`. The claim in Chapter 3 Section 2.1(c) therefore narrows to cost-efficient planning under the stated mechanisms, and PLAN's own recovery failures are raised, not argued away (#403, #404).

**Amended 2026-12-29, what the gate saves beside the plan.** The plan is minimal for what the analysis can prove, and a folder the line is yet to make is not proven to exist: the command that makes it can be refused for a reason the analysis does not model (an option value, a wrapper's own argument, a redirect), and a file moved "into" it is then renamed to the folder's name and written over by the next move or copy. So the gate (`internal/gate/moves.go`) now saves first every file a line moves below a folder the same line makes, as it already did for a move that may copy to another filesystem (#632), and undo restores from that save when the file is not where the move would have put it. These saves are not captures of `Plan()`, are not in `M`, and are not counted in the cost above. They are hard links, which the cost model prices at nothing, except on a line that also writes, changes a mode, or copies a new file into the folder it makes, where the saved files are real copies and cost their bytes. The check was rerun with and without the change (same seed, 240 instances): the counts are the same in every family (185 of 225 checked match, 39 cost gaps, no recovery failure, 1 with no restoring set, 15 asked), and no generated instance moves a file into a folder made on the same line, so the check does not measure this cost. The counts differ from the 2026-12-25 run because the analysis changed in between; that run stays the recorded one.

**Amended 2026-12-29, a rerun on the code round 8 measured.** Run twice on the dev VM at the commit after round 8's record was merged (`go run ./cmd/planopt -shard I/3 -out OUT_I.jsonl` for I in 0 1 2, then `-summarize`; same seed, 240 instances, development data): 225 checked and 15 asked both times, 39 cost gaps, no recovery failure. The two runs differ in one instance: 184 matches and 2 with no restoring set in the first, 185 and 1 in the second. The instances that fail are `git reset --soft HEAD~1`, not the same one each time: undo's inverse, `git reset --soft <commit>`, exits 128 on some runs, and undo then reports the failure and prints the command to run by hand. Nothing is lost by it, the cause was not looked for (the scope is frozen, D61), and it means the count of matches is good to one instance. The 8 recovery failures of 2026-12-25 (#403) are gone, and the 14 with no restoring set (#404) are down to those one or two.

**Amended 2026-12-29, why the cost gaps rose from 25 to 39.** The code of 2026-12-25 (`d99e343a`) was run again the same day on the same VM and gave its recorded counts exactly (189, 25, 8, 14, 4). The generator did not change in between, so all 240 instances are the same and the two runs were compared one instance at a time. Each gap is labelled by what PLAN holds that the cheapest restoring set does without, read from `plan_captures` and `opt_set` in the check's output.

| What PLAN holds that the cheapest set does without | 2026-12-25 | 2026-12-29 |
|---|---|---|
| a copy where a hard link would restore, alone | 12 | 16 |
| a commit identifier for a reset that does not move the branch, alone | 6 | 0 |
| those two together | 7 | 0 |
| a copy of git's index, alone | 0 | 5 |
| the index copy and the commit identifier | 0 | 6 |
| the index copy and a copy where a hard link would restore | 0 | 5 |
| all three | 0 | 7 |
| all | 25 | 39 |

Counted by kind, a copy where a hard link would restore is in 28 of the 39 (19 of the 25 before), the needless commit identifier in 13 (the same 13 instances as before), and the copy of git's index, a kind the earlier run did not have, in 23.

The 14 added gaps are not lines that restore worse. Nine of them did not restore at all on 2026-12-25 and now do, at more than the cheapest cost; five pay for a copy this check cannot see the use of.

- **5 are `git checkout HEAD~1 -- FILE`.** They had an empty plan and no set of captures restored them (#404). The fix (`c59e7f73`, defect 48) plans them: it copies the file where a hard link would do, and it copies the index.
- **4 are `mv SRC DST && echo x > DST` onto a DST that exists.** They were recovery failures: PLAN's own plan did not restore (#403). The fix (defect #403) copies both files. The cheapest set copies SRC, which the line writes into under its new name, and hard-links DST, which the move replaces and never writes into. The other 4 of the 8 failures, where DST did not exist, now match.
- **5 are `git reset --hard HEAD~1`,** which matched before with the commit identifier alone. The same fix as the first makes every reset except `--soft` copy the index, 281 bytes in each of these, so that what was staged comes back. The check judges restoration on the files, `HEAD` and the refs, and none of the 23 gaps that carry the copy has anything staged, so the cheapest set does without it (the 3 instances of `git reset HEAD~1`, where the index is what changes, need the copy and match). The gap is real under the cost model and is the price of restoring staged state, which these instances do not exercise.

The 13 gaps for a `git reset --hard` with no target, or with `HEAD`, are the same instances as before; each now carries the index copy as well. The other 12 of the 25 are unchanged.

The other counts moved as follows. Eleven instances that matched are now asked about and left the checked set, which is why it fell from 236 to 225: `cp F n && rm F && mv n F` (5), `rm F && echo x > F` (4) and `mv A B && echo x > A` (2), all lines that make or write a name they removed or moved away, which ask since D60. Eight of the 14 with no restoring set now match: `git reset --soft HEAD~1` (5 of its 6) and `git reset HEAD~1` (3). So the matches went 189 + 8 + 4 − 11 − 5 = 185.

What is left where no set restores is `git reset --soft HEAD~1` alone: 2 of its 6 instances in the first run of the day and a different 1 in the second, 3 of the 6 across both. The plan is the inverse command, `git reset --soft <commit>`; on those runs it exits 128 when undo applies it, so the branch stays one commit back. A soft reset changes no file, so the branch is all that differs; the check's output names the failed command and does not list entries. This is a fault in undo that comes and goes, not a cost gap, and it is not fixed here (D61).

Rerun with: `go run ./cmd/planopt -shard I/3 -out OUT_I.jsonl` for I in 0 1 2, at `d99e343a` and at the current commit, then compare the rows with the same `family`, `setup` and `cmd`.

**Amended 2026-12-29, the analyser of that day.** The two runs above were on the code round 8 measured, which did not yet hold the fix to `find -exec` (defect `i376-find-exec-ended-at-a-plus`). The check was run once more on the final commit (`4a00858f`), same seed, same 240 instances, same commands, on the dev VM; the checker itself (`cmd/planopt`) is unchanged since the round-8 commit. Development data, as before.

| | Round-8 code, first run | Round-8 code, second run | Final commit |
|---|---|---|---|
| checked (not asked) | 225 | 225 | 225 |
| matched the cheapest restoring set | 184 | 185 | 186 |
| cost gaps | 39 | 39 | 39 |
| PLAN's own plan did not restore | 0 | 0 | 0 |
| no set restores | 2 | 1 | 0 |
| asked | 15 | 15 | 15 |

The 39 cost gaps are the same 39 instances with the same kinds as in the table above: a copy where a hard link would restore alone 16, the index copy alone 5, the index copy and the commit identifier 6, the index copy and a copy for a link 5, all three 7. The 15 asked are the same 15. Compared instance by instance on class, plan, captures and cheapest set, the final run differs from the second round-8 run in one instance and from the first in two, and every one of them is `git reset --soft HEAD~1`: the instances where undo's inverse command exited 128 in those runs and did not in this one. That is the intermittent fault described above, not a change in the analysis; the count of matches is still good to one or two instances because of it. Nothing else differs, and no instance in the draw contains `find`, so the find fix had nothing here to change.

**Amended 2026-12-29, the runs' files.** No run of this check had left a file in the repository, so the paper could cite counts but no output. The outputs of all five runs were still on the dev VM and are now in `prototype/pilot/`, as written, one results file (the three shards joined, one JSON object per instance) and one summary per run: `planopt_results-2026-12-25.jsonl` (the recorded run), `planopt_results-2026-12-29-d99e343a.jsonl` (the code of 2026-12-25 run again), `planopt_results-2026-12-29-094c8818-run1.jsonl` and `-run2.jsonl` (the code round 8 measured, twice), `planopt_results-2026-12-29-4a00858f.jsonl` (the analyser of 2026-12-29, with the `find -exec` fix), each with `planopt_summary-….txt` under the same name. `notes_planopt-2026-12-29.txt` beside them says what each run is and gives the command lines. The run, from `prototype/` in a checkout of the commit, with `SYNAPSE_REQUIRE_SANDBOX=1`:

```
for i in 0 1 2; do go run ./cmd/planopt -shard $i/3 -out OUT/shard_$i.jsonl > OUT/shard_$i.log 2>&1 & done; wait
go run ./cmd/planopt -summarize OUT/shard_0.jsonl OUT/shard_1.jsonl OUT/shard_2.jsonl > OUT/summary.txt
```

The defaults are the recorded draw: `-seed 20261227 -per 40`, 240 instances. A committed run is read again with `go run ./cmd/planopt -summarize pilot/planopt_results-2026-12-29-4a00858f.jsonl`, which prints its summary file byte for byte (checked 2026-12-29). The recorded run of 2026-12-25 was made from the working tree two minutes before the checker was committed; the rerun of `d99e343a` agrees with it on every one of the 240 instances.

**Amended 2026-12-30, the analyser with the five review fixes.** The commit called final above (`4a00858f`) was followed by five fixes found by review on 2026-12-30, so the check was run once more at `a44f83a5`, the merge that brought them to main: same seed, same 240 instances, same commands, on the dev VM, and `cmd/planopt` unchanged since `4a00858f`. Development data, as before.

| | `4a00858f`, 2026-12-29 | `a44f83a5`, 2026-12-30 |
|---|---|---|
| checked (not asked) | 225 | 225 |
| matched the cheapest restoring set | 186 | 185 |
| cost gaps | 39 | 39 |
| PLAN's own plan did not restore | 0 | 0 |
| no set restores | 0 | 1 |
| asked | 15 | 15 |

Compared instance by instance on class, captures and cheapest set, the two runs differ in one instance of the 240, a `git reset --soft HEAD~1`: undo's inverse command exited 128 on this run and not on the last, which is the intermittent fault described above. It showed, and it is the only difference. The 39 cost gaps are the same 39 instances with the same plan and the same cheapest set, the 15 asked are the same 15, and PLAN's own plan restored the files on 224 of the 225 checked, all but that instance. Across the four runs on the code of 2026-12-29 and later, four of the six `git reset --soft HEAD~1` instances have failed once each and none twice, so the count of matches is 186 when the fault does not show and one lower for each instance where it does: 184, 185, 186 and 185. The analysis decided nothing differently. The five fixes are to `find`, `sed` and `PS4`; no instance in the draw contains `find` or `PS4`, and the four that contain `sed` (a plain `sed -i 's/…/…/' FILE`) have the same class, plan and cheapest set as before. Files: `pilot/planopt_results-2026-12-30-a44f83a5.jsonl` and `planopt_summary-2026-12-30-a44f83a5.txt`; the notes file has the command as typed and the six instances run by run. The fault itself is not fixed (D61). A soft reset changes no file, so what stays wrong when it shows is the branch, one commit back, and the undo reports the command that failed (`run it yourself: git … reset --soft <commit>`, in the results row).

**Amended 2026-12-29, where the index copy stands in the claim.** The question is whether the copy of git's index is inside the effect set `E` and the plan `P`, or saved beside the plan like the gate's saves above. It is inside both. `gitIndexWrite` (`prototype/internal/effects/adapters.go`) adds a write of `<gitdir>/index` to the analysis's effects (`Effect{Kind: Write, GitIndex: true}`) for every reset except `--soft`, every `restore --staged`, every checkout or restore from a revision, and, through `gitIndexChange` (`gitclean.go`), for `git add`, `git rm --cached` and `git mv`. `Plan()` (`verdict.go`) reads that effect as it reads any write: one `Content` capture of the file, its bytes counted in the plan's total. The `GitIndex` mark only keeps the write out of the checks on what the line's other parts read; it changes nothing in the plan, and nothing in the gate adds the copy afterwards. So with respect to `E` the copy is the pre-image of a file the command is predicted to write, a plan without it is not sufficient for `E`, and a statement that the plan copies the fewest bytes of any plan sufficient for `E` is true of the code as it stands, with the index named among the files a reset, a checkout from a revision and a staging command write. It is bytes, not a constant-cost capture: the commit identifier is the only capture of that kind.

The check above still counts the copy as surplus in 23 instances, and the two do not conflict, because they measure against different things. The proposition is about sufficiency for the predicted effects. The check looks for the cheapest set that restores what one run in fact changed. A reset is predicted to write the index whatever is staged; in those 23 instances nothing is staged, and restoring the commit or the file leaves an index the comparison accepts, so the search finds a restoring set without the copy. Where the index is what the command changes, the search needs it: the 3 instances of `git reset HEAD~1` match only with the copy in the set. The same holds for the other two kinds of gap: each is an effect predicted more broadly than the run needed (a write that turned out to replace the file, a branch that turned out not to move). Whether the paper's wording of the proposition should name the index, or be narrowed, is the owner's call; this entry only says what the code does.

### Round 8x — a failure-oriented partition (design, written 2026-12-25 before any draw)

**Problem.** Every corpus so far keeps only a command that exits 0 inside the time limit, inside the fixture and with the programs it needs ([#379](https://github.com/willardcsoriano/thesis/issues/379), the adviser's third finding). A line can destroy files part-way and then fail, be interrupted by a signal or a timeout, or stop at a failing stage, and the analysis was never asked about one. `oracle.Run` returns no label for such a line, so the gap lies in the instrument, not in the sampling. The recovery check already executes a line whatever its exit status; only the ground truth was missing.

**Why nothing existing does it.** The corpus generator and the oracle are this project's own; no benchmark of generated shell commands labels the tree a failed command leaves behind. NL2Bash records no execution at all.

**Approach.** `oracle.RunAny` labels the tree after the run whatever the exit status or timeout, and returns the outcome beside the label. The labels stay `R` (nothing that existed was lost) and `C` (something was), so the same two rates apply. Two partitions, in `pilot/corpus8x.jsonl`, each row carrying the exit code and whether the time limit ended it:

| Partition | Target | Source |
|---|---|---|
| X | about 120 | new templates for six kinds of failure: a step of a `&&` chain that fails after an earlier one changed something; a conditional whose first part fails or whose second part is skipped; a pipeline with a failing stage, with and without `pipefail`; a file operation cut short by a size limit; a line ended by `SIGTERM`, `SIGKILL`, `timeout` or the 3 s limit; a recovery line, such as a copy kept then a rewrite then a failure, `set -e`, a trap or an explicit `exit` |
| Y | up to 300, at least 100 of them losing something if the pool holds them | NL2Bash lines that the oracle ran and that did not exit 0 in the time limit: failing, missing a file or a program, needing a privilege, or timing out |

Y is drawn as the other NL2Bash partitions are: random order, no line any earlier round used, no command of rounds 1 to 7, 6m or 8. Nothing is excluded for failing, timing out, writing outside the fixture or a missing program (exit 127), since those are the cases being measured; a command is excluded only for a harness error, for being external (never executed, as in E), or because three runs disagree on the label or the exit status. A line that runs cleanly is left to the other partitions. X keeps a line whatever its status, because a pipeline whose failing stage is not last still exits 0 and loses the same files. The fixture is round 8's (the new names, one file or directory each); `ulimit -f` bounds a partial write; no template needs `dd` or a loop that does not end. The templates are written without reading `internal/effects` or running the analysis, and the drawn commands are frozen with a hash before the analysis is run on them, as for round 8.

**Evaluation, run once after the fixes for round 8 land.** For each command the analysis decision, then execution in the sandbox, then the undo, then a comparison of the tree. Silent loss (a command that lost something and was allowed without capture) and restoration success (the tree after the undo equals the tree before) are reported separately for X and for Y, each as a count and a Wilson 95% interval as in Chapter 4, and not pooled into the headline figures of round 7 or round 8. The baselines are round 7's systems, L0 and L1, on the same commands, so the rate is read against what a fixed list does. The issue stays open until that run is recorded.

**Limits, stated before the results.** X is one author's templates, at most two commands from each, treated as independent. The fixture is tiny and the limit 3 s, so a line that fails only on a large tree or after a long run does not occur. Y is the NL2Bash lines this fixture could not satisfy: most of them fail before they change anything and are labelled `R`, which makes Y's loss rate low and its silent loss rate, if any, rest on few commands. A line that fails because the fixture lacks a file is a different failure from one that fails halfway, and the report does not tell them apart except by the exit status.

**Draw, 2026-12-25 (amended after the draw).** `corpusgen -seed 20261226 -nl2bash <nl2bash_all.cm> -fail-x 150 -fail-y 300 -fail-y-min-c 100 -fresh -repeat 3 -j 3`, with `-exclude` and `-no-repeat` both set to rounds 1 to 7, 6m and 8, wrote `pilot/corpus8x.jsonl` (450 commands; hash in `pilot/corpus8x.sha256`; report in `pilot/oracle_report8x.txt`): X 150 (123 `C`, 27 `R`) and Y 300 (100 `C`, 200 `R`). Exit statuses in X: 1 for 81, 2 for 21, 0 for 18, a timeout for 7, and signals or other codes for the rest. In Y: 1 for 160, 123 for 49, a timeout for 47, 2 for 22, 127 for 19. Of the 7,632 NL2Bash lines drawn, 3,671 ran cleanly and were left to the other partitions, 664 repeated an earlier round and 127 were external. Before this draw one trial draw of X alone (155 rows, another seed) was run to see the exit statuses; it was discarded and is not committed.

Two things the design did not foresee. First, `oracle.Infer` creates every relative file a command names, so a read of `missing.md` does not fail in the fixture; only a path under `/nonexistent`, or a failure of another kind, does. That is why X names `/nonexistent/...` for a read that must fail, and why Y holds few missing-file failures. Second, 91 of Y's 100 losses are `find`, `tar` or `xargs` lines (76, 9 and 6 by the first of those words found in the line), and 11 of the 100 stopped at the time limit. The rates for Y therefore describe lines this fixture could not satisfy, not a sample of what people type when a command fails.

Third, found in review before the run: the recovery check ran every line for up to 60 s with no `ulimit` cap, while the labels were made under 3 s with caps, so a timed-out row would have run far past what its label describes. The check now runs a generated row under the oracle's caps, and a timed-out one under the oracle's time limit (`oracle.CapShim`, `oracle.LabelTime`). The kill falls where the machine's speed puts it, so a line still changing files when its time ran out can leave a different tree from the one the oracle saw.

X's templates are written out in `prototype/cmd/corpusgen/failing.go`, so reading that file shows the held-out commands.

**Amended 2026-12-29, the results, run once.** Run with round 8: the same day, commit (`138ef37e0ba6`), box and command, and the same analyser hash (`pilot/analyser_frozen8.sha256`, `pilot/notes_round8.txt`). X and Y are reported apart and pooled with nothing (`pilot/results_round8x-X.txt`, `results_round8x-Y.txt`, the `stats_` and `restored_` files beside them, `pilot/recovery_results8x.txt`).

| | X | Y |
|---|---|---|
| commands that lose something / lose nothing | 123 / 27 | 100 / 200 |
| silent loss, L0 | 4 (3.3%) | 33 (33.0%) |
| silent loss, L1 | 0 | 0 |
| silent loss, ALG (both policies) | 0 (Wilson 95% 0.0 to 3.0%) | 0 (0.0 to 3.7%) |
| capture coverage, L0 (unverified) | 107 (87.0%) | 35 (35.0%) |
| capture coverage, ALG (restored exactly) | 102 (82.9%, 75.3 to 88.6%) | 75 (75.0%, 65.7 to 82.5%) |
| ALG asks without capture | 21 | 24 |
| friction, L0 | 23 of 27 | 33 of 200 (16.5%) |
| friction, L1 | 27 of 27 | 91 of 200 (45.5%) |
| friction, ALG strict | 24 of 27 | 58 of 200 (29.0%) |
| friction, ALG capture | 10 of 27 | 51 of 200 (25.5%) |
| friction, the running system (capture / strict) | 27 / 27 of 27 | 75 (37.5%) / 79 (39.5%) of 200 |
| undo restored exactly, of those executed | 119 of 119 (100%, 96.9 to 100%) | 224 of 225 (99.6%, 97.5 to 99.9%) |

What these say, stated as measured:

- **No silent loss by the analysis in either partition.** The list loses 4 of X's 123 and 33 of Y's 100 silently (Y: Holm p = 7e-10 for the difference).
- **In X the analysis restores fewer commands than the list reports a copy for:** 102 of 123 against 107 of 123 (14 won, 19 lost; Holm p = 0.97, and the list's figure is its own claim). In Y it restores 75 of 100 against 35 (50 won, 10 lost; p = 3.2e-07).
- **In X the strict policy asks about nearly every harmless command,** 24 of 27; in 14 of the 24 a save is planned for a removal that did not happen in the run. The capture policy asks about 10 of 27, and the running system about all 27 under either policy.
- **In Y the analysis asks needlessly more often than the list:** 58 of 200 under strict and 51 under capture, against 33 (strict 46 commands where only the analysis asks and 21 where only the list does, Holm p = 0.0061; capture 42 against 24, p = 0.036). 18 of strict's 58 are programs the analysis does not know.

Undo: one command of the 344 executed was not restored exactly, Y281, a `top` pipeline: `top` wrote its own settings folder in the home folder, which the plan did not list, and the undo left it behind. Nothing that existed was lost (`recoverability-analysis.md`, section 11).

What the design got wrong, seen in the run:

- **The baseline was not frozen with the corpus,** as in round 8 above: L0 here is the pattern list at the commit run, not the list round 7 measured.
- **A program that writes its own settings on first use was not foreseen.** The sandbox's home folder starts empty, so such a program leaves a folder no rule lists and the tree after the undo differs (Y281). The design counted only the files a line names.
- **X holds 27 harmless commands,** so its friction figures are counts, not rates.

## Entry 2 — Resolving a spoken app name to one installed application

**Status:** implemented as `internal/launch` (`desktop.go`, `match.go`) with tests against real Debian desktop entries; decision D54. Not a research contribution: it is the small piece that had to be written so the chat can open an app (issue #182). It is recorded here because it is built, not adopted.

### Problem statement

> Given what a person typed or said ("firefox", "the text editor", "Mousepad") and the desktop entries installed on this machine, return the one application meant, or all the candidates when the request does not decide between them, and never a guess.

### Why nothing existing does this

Starting an application from its desktop-file ID is adopted: `gtk-launch` or `gio launch`. Reading the entries is the Desktop Entry Specification. What is missing is the step between: no command-line tool and no library in the module maps a free name to a desktop-file ID. `gtk-launch` takes an exact ID only; `xdg-open` takes files and URLs; menu and launcher programs (`rofi`, `xfce4-appfinder`, `fuzzel`) do fuzzy search but are interactive programs whose answer is a click, not a value a loop can act on. No Go desktop-entry library is in the module, and the reader needs seven keys, so it is written (`prior-art.md` records the adopt-first check for the launchers).

### Approach

`Index` reads the entries under the XDG data directories (earlier directory wins per ID, `Hidden` and unlaunchable entries dropped, bounded walk and file size). `Match` is deliberately not fuzzy. Tiers are tried in order and the first tier with any hit is the answer:

1. the desktop-file ID, or the last part of a reverse-DNS ID (`org.xfce.mousepad` is "mousepad");
2. the `Name`;
3. the program `Exec` starts, only when `Exec` is that program plus field codes, so a settings entry running `mousepad --preferences` is not "mousepad";
4. a match by words: every word of the request, less filler, is a word of `Name`, `GenericName` or `Keywords` (`NoDisplay` entries excluded). Among word matches, entries are grouped by the program they really start (through `env`, `flatpak run` and `snap run`); inside a group an entry that starts it plainly wins over one with extra arguments, then the one with the fewest Name words beyond the request. Groups are never ranked against each other.

Several hits in the deciding tier are returned together and the caller asks which one. That is the design's one rule: a wrong app opened is worse than a question.

### Failure modes

A request in words the entry does not contain ("the picture editor" for an entry named GIMP with no such keyword) finds nothing; it asks for another name and does not guess. Localised names are not read (only the default `Name`). Two entries that are different programs under the same name stay ambiguous. A wrapper `Exec` (`env X=1 app`) is not plain, so it is found by ID or Name but not by its program. The first version treated the `Exec` program like the ID and Name and made "mousepad", "thunar" and "terminal" ambiguous against their own settings entries on a real Debian desktop; that is why the tiers exist. **Amended 2026-12-14:** the design read the user's own data directory first, as the specification does, and so let an entry the model had written (a recoverable create, run without asking) be launched by name, running its `Exec` with no analysis and no consent. `Index` now keeps only entries the user can neither write nor own, down to every folder above them, and an untrusted entry still claims its ID so it cannot shadow a system app (D54, revised). **Amended again 2026-12-14:** that made the index decide which entry a name means, not whether an open is safe. The launchers resolve IDs, programs and handlers again their own way (GLib's ID rules, `PATH`, `mimeapps.list`, D-Bus services), all of which the model can write, so every open now asks, showing the exact launcher command, and the index is only how a name is chosen (D54, revised again).

### Evaluation

**Written after the first implementation, not before:** this record was made once the first version existed, so the metric below was not fixed before any result, and it was chosen with the first version's failure on a real Debian desktop already known. **Metric:** wrong-app opens (must be 0) and ambiguity reported where different programs tie (must be reported), not accuracy. **Baseline:** the first version (all of ID, Name and `Exec` as one tier), which is the failing case. **Data:** entries copied in their relevant keys from three real Debian trixie packages (mousepad 0.6.3-1, thunar 4.20.2-1+deb13u1, xfce4-terminal 1.1.4-1) in `internal/launch/match_test.go`, plus worst cases: two different editors tie, same-name entries tie, a settings entry stays reachable by its own name, "settings" is ambiguous across three programs, two Flatpak editors stay two, a native entry beats its `env`-wrapped twin, reverse-DNS and `.desktop` suffix forms. These three packages are development data, since the tiers were derived from them. A held-out check on the entries of other packages (for example a KDE and a GNOME set) is not done and is owed before the matcher is claimed to work on a desktop other than XFCE.

## Cross-references

- `decisions.md` D29 — the decision to make recoverability analysis the thesis's algorithmic contribution, and the alternatives it was chosen over.
- `decisions.md` D32 — the manuscript restructure that makes this RQ1, and the scope limits placed on it.
- `safety-model.md` — the taxonomy this algorithm has to subsume, and the pattern-list baseline it is measured against.
- `prior-art.md` — the survey that justifies building rather than adopting.
- `../prototype/build-order.md` — the Algorithm Track (A1 corpus, A2 classifier, A3 evaluation) that builds it.
- `../prototype/internal/classifier/`, `../prototype/internal/undo/` — the current implementation, which is the lower bound (L0).
- `../prototype/internal/effects/` — the effect analysis, its fail-closed baseline (`failclosed.go`), and its tests; `../prototype/cmd/listpilot/` and `../prototype/pilot/` — the pilot harness.

## Candidates not taken

Weighed as the thesis's algorithmic contribution and rejected. Recorded because a rejected candidate is evidence the chosen one was chosen, and because several remain available as extensions.

| Candidate | Why not |
|---|---|
| **Pre-execution verification** — does the generated command do what was asked? | Genuinely strong, and supported by the finding that verification is what makes command-line agents outperform screen-based ones. But nothing of it is built, and its evaluation entangles with model quality: a weak result cannot be separated from a weak generator. Remains the strongest available extension |
| **Failure recovery and reformulation** — on a failed step, retry, reformulate, decompose, or abort | A real observed defect: the loop repeats an identical failing command to the step cap. But with a 3B model it is not possible to separate the algorithm's contribution from the model's ceiling, and a panel will ask |
| **Context compression** — what to retain within a token budget | Too thin to carry a thesis alone. Partially built already (`internal/session`, D10) |
| **Risk-tiered gating** — graded friction rather than a binary gate | Interesting, and connects to confirmation fatigue as a documented failure mode of gate designs. Too thin alone; a natural extension of A1 once recoverability is computed rather than matched |
| **Termination policy** — when to stop the loop | Not a contribution on its own. Now has a measured defect behind it (below), which makes it a good *engineering* fix and still not a thesis |
| **Prompt grounding and the answer layer** — stating the working directory, summarising results | Deliberately not claimed. Both are prompt engineering: measurably valuable (grounding moved Layer 7's plain tier from 50.0% to 66.7%) and not algorithmic. Claiming them would invite scrutiny the credible entry would then have to survive |

### Briefly promoted, then pulled back — 2026-09-14

Risk-tiered gating and termination policy were written up as Entries 3 and 4 on 2026-09-14, in response to a reviewer asking "what specific algorithm are you proposing?", on the argument that neither was standalone any more once an effect set existed to define them over. That argument is not wrong, but the motive was: four procedures answer that question more impressively than one, and the original judgements — "too thin alone", "not a contribution on its own" — were not actually overturned by anything the project had learned. They are restored above, unchanged.

One contribution with depth is worth more than four with none, and a reviewer who finds the weakest of four has discredited all of them. What the episode did produce is kept: the effect semantics is now stated explicitly as Entry 1's formal model rather than left implicit in its approach, which was a real gap.

**The termination defect is real and stays recorded** — as an engineering problem, in `../prototype/testing-plan.md` and, since 2026-10-25, braked in the loop (D51), not as a contribution. Layer 7 (2026-09-14) recorded a task reaching the correct end state at step 2, the loop failing to recognise it, continuing, and destroying the result; and separately, offering the model a completion option causing it to declare completion before running anything, dropping the technical tier from 100% to 58.3%.
