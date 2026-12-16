# Paper review rounds

Each round: one fresh read-only reviewer per chapter, findings rated HIGH / MEDIUM / LOW (MEDIUM means it would hurt the defense). Findings are verified before they are applied.

## Round 1, 2026-12-16: all five chapters failed

Fixed: chapter 4 left out the re-measurement after the open-action prompt change; chapter 3 did not say that the external commands are labeled by rule; SaSh was missing from the related work; NaSh was misstated; four open issues were missing from the limitations.

## Round 2, 2026-12-16: all five chapters failed

Fixed: the gap as worded was already filled by snapshot hooks (doover, airbag, SafeShell); the 3B model's gain from the aids did not repeat in a later run; a differential-test result was not labelled development evidence; the coverage metric did not say that baseline captures are credited unexecuted; the plan cost model did not match hardlinked directory trees; templates do not cover `||`; limitations lacked the old-prompt and baseline caveats.

Open, owner's decision: score doover on the corpus; cut the graphical-agent and interface material in chapter 2.

## Round 3, 2026-12-16: chapter 5 passed, chapters 1 to 4 failed

Before the round: chapter 2's interface material was cut (about 10,500 words to 6,700), the doover comparison was raised as #323, and round 2's minor findings were cleared.

Fixed: NaSh was still misdescribed; the gap synthesis left out the snapshot hooks; "needs no sandbox" contradicted the adopted sandbox; chapter 1 said a list cannot make a capture, though the pattern list plans some; the single-entry capture timing came from cases that captured nothing; the model-written partition was not held out as described; the prompt-change noise comparison was reversed; the one-sided rule was claimed to hold on a corpus where one restore failed.

After the round: the reversibility paper was read in full (the chapter 2 citation holds), and three works were added and checked against their texts: the YoloFS study and filesystem, a study of coding-agent safety failures, and POLAR. Chapter 2 now says which ideas the study builds on and does not claim as new. These additions have not been through a review round.

## Round 4, 2026-12-16: all five chapters and the appendices failed

Before the round: an abstract was added.

Fixed: chapter 2 credited a study with a limitation it does not state and left out that fine-tuning lowered the larger models' accuracy; chapter 1 cited two works for accessibility that do not discuss it; chapter 3 said the development rounds showed zero silent loss, which they did not; Algorithm 1 tested redirects in the wrong place and had no branch for groups and subshells; the composition ablation was described as removing all composition; the templates' clustering was missing from the threats; appendices listed a systemctl recovery that does not happen on a running system (#325) and said zstd removes its input; reproduction steps did not say that the reported figures need the frozen analyzer. References for Tellina, mvdan/sh, CARE and Caper were added (66 in total).

Not done: chapter 4 does not report the capture plan's storage overhead, and the unseen-commands subset has no reproduction row. These fixes have not been through a review round.

## Round 5, 2026-12-16: all five chapters and the appendices failed

Fixed: Algorithm 1 as printed lost data silently on a move followed by a removal of the destination; the analyses computed after the held-out run were not disclosed as such; the ablation conclusion denied the rule table's own third of the coverage; "not seen in development" ignored two text repeats from round 3; chapter 2 said no surveyed interface work was evaluated with users and left out Open Interpreter and the December additions from its synthesis and table; the statistical tests had no references; the abstract did not say that people wrote the corpus or that only the command checks of the coding agents were scored; the reproduction instructions named one commit that lacks the ablation switches. New issues raised from the review: #329 (undo of a reset in another directory) and #330 (writing commands treated as read-only); both are listed in Section 5.3.

Not done: storage overhead in chapter 4; a reproduction row for the unseen-commands subset and for rounds 5 and 6; four optional December 2026 works on agent rollback. These fixes have not been through a review round.
