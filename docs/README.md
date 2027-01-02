# Documentation Map

## Overview

This is the index to every document in the SynapseOS project: what each one owns, what it deliberately does *not* own, and the order to read them in when arriving cold. It exists because this repo treats duplicated content as a defect rather than as redundancy — a fact recorded in two files is a fact that will eventually disagree with itself, and that has already happened here more than once. Each document below answers exactly one question, and the boundary between them is stated so that new material has an obvious home. Read the four-file core if you need to understand the project; read the whole table before adding a document, because the file you want almost certainly exists. Files are grouped by what they are *for*, not by where they sit on disk.

## Table of Contents

- [Overview](#overview)
- [Start here](#start-here)
- [Tier 1 — Authoritative](#tier-1--authoritative)
- [Tier 2 — Reference](#tier-2--reference)
- [Tier 3 — Logs](#tier-3--logs)
- [Tier 4 — Working notes](#tier-4--working-notes)
- [The thesis itself](#the-thesis-itself)
- [Where does this belong?](#where-does-this-belong)
- [Rules that keep this map true](#rules-that-keep-this-map-true)
- [Change log for this map](#change-log-for-this-map)

## Start here

Arriving cold, in this order:

1. **`vision.md`** — what SynapseOS is and who it is for. Twenty minutes.
2. **The repository's open issues** (`gh issue list`) — what is currently broken, blocked, or undecided, and the fastest way to know where things actually stand.
3. **`session.md`** — what happened last and what is pending. This is the handoff.
4. **`../prototype/README.md`** — what is actually built right now.
5. **`decisions.md`** — why anything is the way it is. Skim the index; read the entries you need.

That is enough to work. Everything else is consulted when a specific question arises.

## Tier 1 — Authoritative

These decide things. If one of them disagrees with another document, these win.

| File | Owns | Does *not* own |
|---|---|---|
| `decisions.md` | Every architecture and study-design decision, D1–D62. Append-only; decisions are superseded **in place** with a dated note, never rewritten or deleted | Status, deliverables, or how to build anything |
| `scope.md` | The complete deliverables checklist and the three-track critical path (build / ethics / algorithm). If the thesis promised it exists, it is listed here | *Why* a deliverable exists, or the order it gets built in |
| `prior-art.md` | What already exists for a problem, surveyed **before** anything is built for it — adopt, borrow the pattern, or build, with the evidence for whichever it was. The engineering counterpart to Chapter 2's academic review | The design of what gets built (that is `algorithms.md`) |
| `algorithms.md` | The design record for everything the project **builds** rather than adopts — problem, why nothing existing does it, approach, failure modes, evaluation. Each evaluation round's design, written before it ran, and its results as amendments (rounds 1 to 8 and 8x, the plan-cost check). Also the adoption ledger, and the candidates rejected. **Its contents are the contribution, by construction** | The survey that justified building (that is `prior-art.md`), the decision to pursue it (`decisions.md`), or the build order (`build-order.md`) |
| `recoverability-analysis.md` | The single reference for the algorithm **as it is now**: problem, model, every step, the rule map (generated from the code and checked by a test), the guarantees and the test behind each, cost, coverage, the headline results, the measured failures and the limits (section 11: the kinds of line the approach does not model), and next work | Why it was designed this way or how it evolved, and each round's full tables (those are `algorithms.md`), or open bugs (GitHub issues) |
| `shell-fundamentals.md` | A study guide to bash for the team, from reading a command to scripts, with each lesson tied to what the analysis sees (real `effexplain` output) and panel-style questions | The algorithm's full rules (that is `recoverability-analysis.md`) |
| `safety-model.md` | The classifier-verdict and undo-mechanism taxonomy: which command shape gets which undo path, and why | The recoverability algorithm — that is `algorithms.md` Entry 1. This file is the baseline it must beat |
| `vision.md` | Product vision, the thesis hypothesis (the algorithm's, falsifiable), the audience, the non-goals, and the three horizons | Current status of anything |
| `../prototype/build-order.md` | Milestone sequence M1–M8, the F-track, and the Algorithm Track A1–A3; each milestone's dependencies and definition-of-done | The deliverables registry (that is `scope.md`) |

## Tier 2 — Reference

These explain things. Consulted, not read front to back.

| File | Owns |
|---|---|
| `cli.md` | The CLI contract: commands, exit codes, stdout/stderr, the `--json` stream, configuration, and which test enforces each guarantee |
| `analyzer-defects.md` | The soundness defects found in the recoverability analysis after round 7 was frozen: the first seven with the story around them, why they happened, how the next is found, and how a new one is recorded. Every later defect is its own file in `defects/`, named by its number (8 to 91) or its issue (`iNNN-…`); a fix adds one and edits no shared list, checked by `TestDefectFiles` |
| `interface-modes.md` | CLI/TUI/GUI boundaries — what the shared core is, what each mode reuses versus builds, and the GUI session plumbing |
| `layers.md` | Where SynapseOS sits in the Linux stack, the "is this an OS / a distro?" question, and the glossary |
| `agent-command-study.md` | The study of which commands real AI agents run (API and CLI drivers, four phrasing tiers including novice): its questions, task suite, capture layers, record schema, isolation, analysis plan, and status. Results go to `recoverability-analysis.md` |
| `agent-study-runbook.md` | How the owner runs the agent study's pilots on a rented machine: what each arm needs, how a key is typed without being written down, the credential check, the pilot command, resuming, deleting, and what is not yet tested on a real machine. The study's design stays in `agent-command-study.md` |
| `experiments.md` | The register of every experiment: what each measures, whether it is run, the exact command, and where its result files are (round 8 and 8x included); the protocol and hardware of the model-size comparison. Each experiment's design and results stay in their own home, linked from the register |
| `external-baselines.md` | The comparison against checks other people ship (Codex CLI's, cc-safety-net, doover) on round 7's commands: how each was run, the numbers and the caveats |
| `cli-breaking.md` | The plan and the record of trying to break the `synapse` CLI: fuzzing, the hostile-conditions suite, the live attack rounds, and what each found |
| `candidate-algorithms.md` | Algorithmic ideas noticed along the way that are not the committed algorithm. Nothing in it is scheduled or promised |
| `drift.md` | Every claim in the project that goes stale — model choices, benchmark numbers, library APIs — and how to recheck each. **Read before citing any figure as current** |
| `stack.md` | The concrete implementation stack |
| `../prototype/testing-plan.md` | The six-layer engine test plan (F3/F4) |
| `../prototype/setup.md` | Prerequisites, install, run commands |
| `../prototype/manual-tests/` | One hands-on walkthrough per milestone, for what automated tests cannot cover |
| `testing-environment.md` | The disposable cloud VM used for destructive testing and for the manual tests that need a real TTY/GUI — what's installed, how it's reached, the snapshot/reset workflow. The provisioning script itself lives outside this repo (one fact, one home); this is what stays reproducible without it |
| `diagrams/` | Standalone HTML figures used in the paper and in explanation |

## Tier 3 — Logs

These remember things. They are append-mostly and they grow.

| File | Owns | Note |
|---|---|---|
| `session.md` | Session-by-session handoff: what changed, what is pending, the "Files to Know" index | **Not tracked by git** — it is in `.gitignore` deliberately, so it exists only on the working machine and has no history or backup |
| `retrospective.md` | Process log: blockers hit, wrong turns taken, and the reusable lesson from each. A resolved problem closes its issue; it gets an entry here only when its lesson is worth keeping. Distinct from `session.md`, which records *what shipped* rather than *what was learned* | Tracked |

## Tier 4 — Working notes

`docs/notes/` — not authoritative, and nothing should depend on them for correctness. Grouped into a subfolder so the top level of `docs/` contains only files something else references.

| File | Owns |
|---|---|
| `notes/future-features.md` | Deferred ideas, explicitly out of thesis scope |
| `notes/wordbank.md` | Terminology for the paper. Dormant, but live: `scope.md` has an open deliverable to re-verify these terms at final compilation |
| `notes/brainstorm.md` | Unresolved ideas. Dormant, but live: D8 references it for an open reconsideration |
| `notes/groupmate-faq.md` | The team's question-and-answer sheet for the defense, in plain words: what changed since the adviser's review of 2026-12-17, round 8, each objective's verdict, the limitations and likely panel questions, and the standing questions about the platform. Its figures are the paper's and it is brought up to date when the paper is; the Q&A bot (`qa-bot/`) reads it |

## The thesis itself

Not documentation — the artifact.

| Path | What it is |
|---|---|
| `../thesis 2/consolidated/src/` | **The living source** of the paper, one part per chapter (front matter, Chapters 1 to 5, references, appendices). `build_paper.py` joins them into the generated `Recoverability_Analysis_Paper.html` and its `.pdf`, which is what gets graded and must be rebuilt after every edit |
| `../research-methods/archive/submitted-2026-07-10/` | The frozen graded snapshot. Historical record — never edited |

## Where does this belong?

The question that prevents this map from decaying.

| If you are recording… | It goes in |
|---|---|
| A choice, with the reasoning and what was rejected | `decisions.md` |
| Something that must exist before the thesis is done | `scope.md` |
| What to build next and when it counts as finished | `../prototype/build-order.md` |
| A classifier rule or undo mechanism | `safety-model.md` |
| How an existing tool already solves a problem we have | `prior-art.md` |
| Something the project **builds** rather than adopts | `algorithms.md` — after `prior-art.md` shows why, written before the code and amended after |
| Something the project **adopts** instead of building | `algorithms.md`'s adoption ledger |
| What shipped this session | `session.md` |
| Something currently broken, blocked, or undecided | A GitHub issue — open it when you hit it, not when you fix it |
| A mistake worth not repeating, or the lesson from a resolved problem | `retrospective.md` |
| A fact that will be wrong in six months | `drift.md` |
| An idea for after the thesis | `notes/future-features.md` |
| How the destructive-testing environment is set up and reached | `testing-environment.md` |
| The steps to run the agent study on a rented machine | `agent-study-runbook.md` |
| Which experiments exist, how each is run, and the model-size comparison's protocol and hardware | `experiments.md` |
| A round's results: every table, the tests, what the design got wrong | The round's entry in `algorithms.md`, as an amendment; the result files in `prototype/pilot/` |
| A defect in the analysis that was fixed | Its own file in `defects/` (`analyzer-defects.md`, "Recording a new defect") |
| A kind of line the approach does not model, or a failure measured on held-out data | `recoverability-analysis.md`, section 11 |

If it fits none of these, that is the only case where a new document is warranted — and it needs a row here before it is written.

## Rules that keep this map true

- **Three tiers, one direction.** Dirty work happens in `prototype/`, soft documentation here, finalized work in `research-methods/`. Each tier has a different standard of finish — the prototype iterates and throws things away, these docs are honest and current but not polished, and the chapters are held to publication standard. Settle a thing in the cheapest tier that can settle it, then render it upward.

  The rule is economic rather than procedural. A chapter edit is the most expensive operation in this repo: it forces a re-export, a re-derivation of hardcoded TOC page numbers against the actual PDF, an ITRD compliance re-check, and the HTML/PDF pair must move together. A doc edit costs prose alone. A code change costs nothing the compiler and tests don't catch for free. Polishing a chapter about an idea that is not settled means paying the highest cost twice.

  So: **never fix a chapter before fixing the doc it should have come from**, and never write a doc for something the prototype has not yet shown to be true. When a chapter and a doc disagree, the doc is right and the chapter is stale by definition. Every serious error found in the audit of Chapters 1–3 came from prose that had drifted from the system it described, or that asserted something no document here ever decided.
- **Adopt by default; build only what cannot be adopted** (`vision.md`, Principles), and **survey before building**. The order is `prior-art.md` → `algorithms.md` → code: find out who has already solved it, and only then design. A build decision that cannot name what was checked is a preference, not a finding. The consequence for documentation is that `algorithms.md` stays short on purpose, that its adoption ledger is maintained with equal care — a short contribution list is only credible beside a long adoption list — and that negative survey results are never deleted once the thing is built, because they are the only evidence the contribution claim has.
- **One fact, one home.** Duplication is a defect. Link instead. The clearest recent failure: milestone status lived in four files at once and drifted between them, which is why `roadmap.md` was retired.
- **Supersede, don't rewrite.** A decision that changes gets a dated revision note in place. The old reasoning is the record of why the change was needed.
- **Every `.md` opens with `## Overview`**, roughly 4–6 sentences, standing on its own for a reader with thirty seconds.
- **Never hand-write a Table of Contents.** A PostToolUse hook generates it. Edit `.md` files with the Edit/Write tools rather than shell commands, or the hook will not fire and the TOC will silently rot.

## Change log for this map

**2026-12-31** — `agent-study-runbook.md` added (#665): the steps the owner types to run the agent study on a rented machine. `agent-command-study.md` holds the study's design and results, and `testing-environment.md` is a different machine.

**2026-12-29** — Rows added for four documents the map did not list (`experiments.md` had only its where-does-this-belong line; `external-baselines.md`, `cli-breaking.md`, `candidate-algorithms.md` and `notes/groupmate-faq.md` had none). Round 8's results made the split explicit: a round's tables live in its `algorithms.md` entry, the headline and the limits in `recoverability-analysis.md`, the run and its files in `experiments.md`. The decision range is now D1–D62.

**2026-10-22** — `experiments.md` added: no row owned a register of every experiment, and nothing planned the model-size comparison Chapter 3 Section 2.1(d) promises. Each experiment's design stays in its own home, linked from the register.

**2026-10-06** — `testing-environment.md` added: none of the eight prior rows fit a disposable cloud VM used for destructive testing and real-TTY/GUI manual tests, so it's the one case the map's own rule allows a new document for. The provisioning script stays in a separate ops repo (one fact, one home); this doc is what keeps the setup reproducible without it.

**2026-09-13** — `prior-art.md` added (survey before building; the practice behind the adopt-first principle) and a register of open problems added (live register of what is open; resolved rows move out to `retrospective.md`). It was retired on 2026-12-07 (#172): open problems are GitHub issues. `algorithms.md` added, taking the recoverability specification out of `safety-model.md`, which keeps the taxonomy.

**2026-09-12** — Map created. `roadmap.md` retired: its cross-horizon status was the fourth copy of a status already in `scope.md`, `build-order.md`, and `prototype/README.md`, and its horizon framing moved into `vision.md`. `future-features.md`, `wordbank.md`, and `brainstorm.md` moved into `notes/`. `layers.md` trimmed of the mode-by-mode table that `interface-modes.md` owns. `safety-model.md` gained the D29 algorithm specification.
