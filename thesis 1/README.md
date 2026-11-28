## Overview

This directory holds the **Thesis 1** course, the course following Research Methods (`research-methods/`). Thesis 1 is passed, and is closed: the proposal it produced (Chapters 1 through 3, defended, with the post-defense revisions of #100 and #102) is frozen here in `archive/final-2026-11-28/` and tagged `thesis1-final`, and the living paper moved on to `thesis 2/consolidated/`, where Thesis 2 extends it. What stays here is the course's record: the dated snapshots of each round, the defense material, the review findings and the correspondence. None of it is edited any more; changes to the paper are made in `thesis 2/consolidated/`.

## Table of Contents

- [Overview](#overview)
- [Contents](#contents)
- [Closing Thesis 1](#closing-thesis-1)

## Contents

- `archive/final-2026-11-28/` — the proposal as Thesis 1 finished it, frozen at its close-out; see its README.
- `archive/synapseos-focused-2026-10-10/` — the last SynapseOS-focused version of the proposal (before the adviser's 2026-10-12 algorithm-first reframe), kept for later use; see its README.
- `archive/submitted-<date>/` — a frozen, dated snapshot of `consolidated/` taken each time a round goes to the adviser, so a specific round stays reachable by date rather than depending on git history alone. Never edited; see each one's own README for the git tag that corresponds to it.
- `review/` — findings from reviews of the proposal that are kept for a later pass (for example `2026-10-12-low-findings.md`), each with the quote to search for in `thesis 2/consolidated/text/`.
- `correspondence/` — material prepared for a specific message to the adviser or course faculty (e.g., a defense follow-up), not part of the proposal itself. See its own README.

## Closing Thesis 1

Thesis 1 was defended, the post-defense revisions were merged in #100 and #102, and it is **passed** (as of 2026-11-28). It was closed out on that date:

- **Verdicts and revisions.** None outstanding: the course was passed with the paper as it stood after #102, so `review/` holds no further round.
- **Freeze.** `consolidated/` was copied to `archive/final-2026-11-28/`, and the commit it was copied from is tagged `thesis1-final`. `submitted-2026-10-04` remains the version sent before the defense.
- **Hand-over to Thesis 2.** `consolidated/` moved to `thesis 2/consolidated/`, and every reference to the old path was updated, except in the archive snapshots and in dated accounts of past work (`review/refinement-journey.md`), which describe where things were at the time.
- **Submission copy.** The final PDF belongs in `~/Documents/SynapseOS-Submissions/` on the laptop, with the copy it replaces moved to `superseded/`. That folder is not on the dev VM, so this step is run on the laptop.
