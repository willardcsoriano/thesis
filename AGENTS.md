## Overview

Repository-specific instructions for the SynapseOS thesis: a Go prototype under `prototype/` that turns natural language into shell commands, plus the thesis paper and its documentation. The owner's general working rules apply everywhere and are not repeated here; this file holds only what is specific to this repository: its sessions, how its documents relate to the code and the paper, its evidence rules and the facts that are not obvious from the code.

## Table of Contents

- [Overview](#overview)
- [Sessions](#sessions)
- [Evidence in this repository](#evidence-in-this-repository)
- [How to treat this project's docs](#how-to-treat-this-projects-docs)
- [Repository facts](#repository-facts)

## Sessions

The work is split between one main session, one builder, one reviewer and one permanent paper session (the owner's decision, 2026-12-19; the reviewer since 2026-12-28). The main session never builds.

| Session | Role | Takes |
|---|---|---|
| `thesis` | The main session: talks to the owner, writes and triages issues, merges a held pull request on the owner's "ship", and keeps the builder and the reviewer running. It reviews nothing | Nothing to build |
| `thesis-builder` | The builder: builds every issue, independent ones in parallel, each in its own worktree | Everything but the paper and a running temporary session's job |
| `thesis-review` | The reviewer: posts the verdict on every pull request, and starts and ends its overflow, `thesis-review2`, when the queue is long | Nothing to build |
| `thesis-paper` | Permanent: writes the paper and its documentation. The owner directs it from `thesis`, and may still work in it directly | `thesis 2/`, `thesis 3/` |
| `thesis-<job>` | Temporary: one long job, such as a rented live run, ended when it lands | That job's issues only |

- **The owner directs `thesis-paper` from `thesis`** (the owner's decision, 2026-12-29), so that the paper needs no visit to a second session. `thesis` writes what the owner asked as a comment on an issue the owner's account opened, and sends `thesis-paper` a brief naming it. `thesis-paper` checks the issue as a temporary session checks a brief, makes the change in its own worktree, rebuilds the paper, and answers `thesis` with the branch, the commit and the printed pages that changed. `thesis` shows the owner the result and the rebuilt PDF, and merges on the owner's "ship". A brief carries no approval: a permission prompt in `thesis-paper` is still answered there, and nothing merges without the owner's "ship" in `thesis`.
- **`thesis-paper` is permanent.** Never end it, delete its conversation or remove its locked worktree (`file-safety-study`), whatever cleanup or restructure is under way. `.github/permanent-sessions` names it. A stop and resume the owner asks for keeps all three.
- `thesis` runs `/loop /supervise` and `thesis-review` runs `/loop /mydeliver` (the owner's decision, 2026-12-28). A loop does not survive a restart or resume, so start it again after one.
- Rentals (`tools/rent/`) need the owner's yes on the cost before a machine is created.
- Issues here are public: anyone other than the owner appears as initials or a role, never a name.

## Evidence in this repository

- Every corpus is frozen by hash before it is measured on. Earlier corpora were drawn after the analyzer was frozen (`pilot/analyser_frozen*.sha256`). Round 8 (#376) was frozen while the #367 fixes were being made (corpus8 on 2026-12-26, five fixes already merged, 177 analyser commits after); it was not run, and no fix was written against it, until they were finished.
- **Round 8 was run once, on 2026-12-29, at commit `138ef37e`** (step 3 of #376; `prototype/pilot/notes_round8.txt`). Its committed result files are the paper's numbers, beside round 7's, and are never regenerated over. A defect it found (`docs/recoverability-analysis.md`, "Measured failures in round 8") is reported with round 8's figure, which stands whatever is fixed later: a fix made after reading round 8's commands or results cannot be measured on round 8, so its evidence is its own regression test until a fresh corpus is drawn and frozen. The one silent loss (N372) is fixed after the run on that footing (the owner's decision, 2026-12-29); round 8 is development data for that defect from then on.
- **Fixers never read a held-out corpus before it is run.** A session fixing a defect never opens, runs or greps a corpus that is frozen and not yet measured, and never derives a test case from it. Reproduce a defect from its issue or from development data. For anyone fixing the analyzer from now on, the same holds for `prototype/cmd/corpusgen/failing.go`, whose templates are partition X (#379).
- A study batch that exposed a gap becomes development data once that gap is fixed.
- **A review's probes stay in `prototype/cmd/probecheck/probes.jsonl`.** Before asking for review of a change to the analysis, the gate, undo or `cmd/synapse`, run `make -C prototype probecheck`. A verdict gives each shape it probed as a row for that table, and the builder adds the rows with the fix.
- The committed round-7 result files are the paper's numbers and are never regenerated over. A rerun is reported beside them.

## How to treat this project's docs

`docs/README.md` is the map: every document, what it owns and what it does not, the reading order for a cold start, and where new material goes. Each file has one job, and the same content in two files is a bug. Read the map before adding to a doc or proposing a new one; a file whose job it is almost certainly exists.

The docs record why a call was made and what was tried and rejected. They are not a boundary future work must fit inside. Decisions in `docs/decisions.md` are revisable: mark them Revised, Reopened or Superseded in place, never delete or renumber them. Cite a past decision to explain the trade-off being weighed, never as a stopping argument on its own.

**Work moves through three tiers, in one direction, and each has its own standard of finish.**

| Tier | Where | Standard | Cost of a change |
|---|---|---|---|
| Dirty work | `prototype/` | Whatever it takes: iterate, break things, throw away | Cheapest: the compiler and the tests catch mistakes |
| Soft documentation | `docs/` | Honest and current, not polished; decisions superseded in place | Medium: prose, but no build |
| Finalized work | `thesis 2/consolidated/` | Publication standard: guideline formatting, verified ACM citations, a rebuilt PDF | Most expensive: every edit means a rebuild and a compliance re-check |

Settle a thing in the cheapest tier that can settle it, and only then render it upward. Never fix the paper before fixing the doc it should have come from, and never write a doc for something the prototype has not shown to be true. When the paper and a doc disagree, the doc is right and the paper is stale. The paper is a living document, and updating it to match what the system now does is ordinary maintenance, never a reason to hold the prototype back. Dated snapshots in `thesis 1/archive/` and `research-methods/` are frozen records and are never edited.

- **Design record before the code, amended after.** Anything the project builds rather than adopts gets an entry in `docs/algorithms.md` first: the problem, why nothing existing does it, the approach, and the evaluation design including its metrics and baseline, committed before any result exists. After implementation the entry is amended, not rewritten, with what the design got wrong.
- **Log a problem when it is hit, before it is fixed.** Open problems are GitHub issues, raised the moment something blocks. A resolution worth keeping for the paper goes to `docs/retrospective.md`.
- **Adopt by default** (`docs/vision.md`, Principles). Build only what nothing existing does, and show that before building.
- A fact a human reader needs lives in `docs/` or a README, not only in this file.

## Repository facts

- The Go toolchain lives at `~/.local/go/bin/go` (`go version` there; `prototype/go.mod` says what it must be at least). `prototype/Makefile` prefers whatever `go` is on PATH, and the dev VM's system `go` is 1.24, older than `go.mod` asks for, so put `PATH="$HOME/.local/go/bin:$PATH" GOTOOLCHAIN=local` in front of `make` and `go` commands.
- `go run ./cmd/synapse repl` and `tui` are interactive and wait on a terminal, so an unattended session always starts them in the background.
- `make -C prototype ci` runs format, vet, and tests. Run it before calling anything done.
- The sandboxed recovery check runs one case at a time; run it on every CPU with `python3 pilot/parallel_rc.py CORPUS.jsonl OUT.txt` from `prototype/` (with `RC_NO_CURATED=1` for a corpus alone). `make composecheck` runs the differential test of composition (compound lines, undone and compared). While fixing, rerun only the failing cases; run the full draws once to confirm.
- The CLI is the system's contract, and the TUI and GUI are presentation over the same loop (D48). `docs/cli.md` states it and quotes `synapse help`, which a test keeps identical. A change to commands, exit codes, streams, `--json` or `SYNAPSE_*` variables updates the help, the doc and `cli_contract_test.go` together. Tasks are given only as `synapse run …` or `synapse -- …`. `internal/tui` may depend only on `internal/loopevent` and `internal/termsafe` (`boundary_test.go`).
- The analysis in `prototype/internal/effects` must fail closed: unknown or unresolved means unrecoverable, which asks. It never runs a mutating command; its resolvers are proven read-only and run under bubblewrap.
- Corpus ground truth comes from `prototype/internal/oracle` (sandboxed execution), never from the analysis, and never from a human label.
- `prototype/pilot/nl2bash_all.*` is GPL-3.0 and git-ignored. Only sampled commands are kept in the repository.
- Write text that mentions privileged commands through a file-writing tool, not a shell heredoc, so a check on shell commands cannot misread it as one.
- The paper's source is the ordered parts in `thesis 2/consolidated/src/` (`00-front-matter.html` to `07-appendices.html`, one per chapter). `tools/build_paper.py` joins them into the generated `thesis 2/consolidated/Recoverability_Analysis_Paper.html`, builds the PDF, and writes a plain-text copy per chapter to `thesis 2/consolidated/text/` (`chapter-1.txt` and so on, each page headed by its printed page number). Read and review the paper from those text files, cite findings by printed page, and make every change in the part under `src/`, then rebuild; never edit `Recoverability_Analysis_Paper.html`, the text files or the PDF (the build refuses a direct edit to the generated HTML, and CI fails when it differs from the parts). Commit the regenerated HTML and text with the parts so pull requests show the wording that changed.
