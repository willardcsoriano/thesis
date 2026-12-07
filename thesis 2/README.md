## Overview

This directory is for the **Thesis 2** course, which follows Thesis 1 (`thesis 1/`). Thesis 1 delivered the proposal: Chapters 1–3, the effect analysis as the contribution, and round 7's 777-command evaluation. Thesis 2 is where that proposal is carried out. SynapseOS is the platform for the user study, and the study validates the analysis in use. The paper lives here, in `consolidated/`: it moved from `thesis 1/` when Thesis 1 was closed out, and the version Thesis 1 finished with is frozen in `thesis 1/archive/final-2026-11-28/` (tag `thesis1-final`). This README records what Thesis 2 starts from. `docs/scope.md` remains the checklist of deliverables, and `docs/open-problems.md` remains the register of what is broken or undecided. The critical path is ethics approval: nothing involving participants can start without it.

## Table of Contents

- [Overview](#overview)
- [The paper](#the-paper)
- [Starting point](#starting-point)
- [Carried forward](#carried-forward)
- [Still to find out](#still-to-find-out)

## The paper

- `consolidated/SynapseOS_Proposal_Chapters_1_to_3.html` — the sole living document for the paper. Edit this, then rebuild the paired PDF with `tools/build_paper.py` (see `tools/TOOLING.md`); never edit the PDF directly.
- `consolidated/SynapseOS_Proposal_Chapters_1_to_3.pdf` — the exported, submission-ready PDF. Regenerated from the HTML above; not hand-edited.
- `consolidated/text/` — a generated plain-text copy of the built paper, one file per chapter, each page headed by its printed number. For reading, review, and readable diffs; never edited (change the HTML and rebuild).
- `consolidated/references.bib` — the paper's references as BibTeX. Citations follow ACM style, as the proposal grading rubric requires: numbered, sorted, and compressed in the text ([3, 7], [34–36]; "Gyawali et al. [10]" when the author is named), with the reference list typeset by ACM's own `ACM-Reference-Format.bst` (TeX Live's `acmart`) and copied into the HTML. To add a reference, add it here, re-typeset with that style, and renumber the in-text citations: numbers follow alphabetical order, so a new entry shifts the ones after it.

## Starting point

- **Paper:** the defended proposal with its post-defense revisions (#100, #102), built from `thesis 2/consolidated/SynapseOS_Proposal_Chapters_1_to_3.html`.
- **Algorithm (Track C):** essentially complete. Round 7 restores 89.5% with zero silent loss, and the ablation is measured (`docs/recoverability-analysis.md` §10). One known limit is disclosed: row 37, the bidirectional `rsync` nesting.
- **Platform (Track A):** the CLI, REPL, and TUI modes ship, with the effect analysis as the default gate. The GUI-mode session launch is built but has not been tried through a real login (`docs/scope.md`, "GUI-mode session launch").

## Carried forward

In priority order. Row numbers refer to `docs/open-problems.md`.

1. **Ethics (row 7).** Compile the ethics application package from the drafted instruments and submit it. Approval turnaround is the one thing in the plan that is outside our control, so this starts first, and development continues in parallel (`docs/scope.md`, "Process — Ethics and Recruitment").
2. **Study-facing safety bugs.** These are what a novice participant would hit:
   - row 20: a verification question producing `rm`
   - row 21: pronoun scope over-broadening
   - row 42: undo reverting an entry from another folder
   - rows 15 and 39: answers that state things the output does not support
3. **Approval prompt wording (row 40).** It explains what the analysis found, but not what the command does.
4. **Loop behaviour (rows 16, 22, 26).** Completion detection, multi-intent requests, and the step-cap message.
5. **Human TTY passes (row 8)** and the plain-language gap (row 12b), which the pilot's real utterances will re-measure.

## Still to find out

- What Thesis 2 must deliver beyond its action plan: the chapters and the deadlines. The course's templates in `module 1/references/` set three mandatory deliverables: the action plan (AP1 cover page, AP2 activities, AP3 deliverables, completed and signed by the adviser) by week 4, a status report by week 7, and an end-of-term report by week 10, the last two in a format the course coordinator specifies. Clean copies of those templates, with the originals' typos and layout accidents removed, are in `module 1/templates/`. Thesis 2 has no defense: the Thesis 1 course's requirement slides say students "need to complete the development of their software and documentation before being endorsed by the Adviser for a grade of P". Thesis 3, taken in the same term (`thesis 3/`), ends in the final oral examination, by the procedure in `thesis 3/README.md`.
- The structure of the final paper. The only course guidance on chapters after the methodology is the writing guidelines (`research-methods/module 3/references/writing-guidelines.pdf`, ITRD Handout 01). It makes Chapter 3 a stand-alone journal article (abstract, introduction, methodology, results and discussion, conclusion, references), with one such chapter for each major aspect of the study, then a chapter of overall Conclusion and one of Recommendation. It also says internet references should not be included and uses author–year references, where the paper follows ACM, as the proposal rubric requires. The defended proposal used a traditional Chapter 3 Methodology. Which structure the final paper takes is the adviser's call (#145).
