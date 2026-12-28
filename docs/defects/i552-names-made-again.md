# Defect #552: a name the line removed and made again could cost a file

## Overview

A family of defects in the recoverability analysis (`prototype/internal/effects`): a line that removed or moved away a name and later made or moved onto that name could run without asking and leave a file that undo did not put back. It was recorded on 2026-12-28 under issue #552 and replaces the separate fixes for #416, #425 and #549. Undo tells what was at a name before the line from what the line made there by the name alone, so each new spelling needed its own model. The line now asks instead of being modelled.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

**Command shape:** `rmdir d && mkdir d && rmdir d` (#416), a move onto a name an earlier move left free (#425), and in capture mode `mkdir a/n && rmdir a/n a && mv b a && rm -r a` (#549).

**Cost:** undo left a file or folder missing, or put the wrong content at a name.

**Fix:** where an earlier part of the line removed or moved away a name, or a folder above it, a later part that makes or writes that name asks. A command that replaces a name itself (`ln -sfn`, `mv -T`) removes and makes it at once and does not ask. The question keeps the capture plan (`IssueUnfollowed`, `Analysis.PlanStands`), so an approved line still has its copies taken before it runs.

**What now asks that ran before:** swaps and rotations (`mv a t && mv b a && mv t b`), `rm -rf build && mkdir build`, `mv x x.bak && cp y x`, `mkdir L2 && rmdir L2 && touch L2`. Most of these were restored exactly.

**What the warning says:** an asked line carries "undo will NOT be able to bring things back", as every line the analysis does not follow does, although the copies are taken.

**Tests:** `prototype/cmd/synapse/rareshapes_test.go` runs the asked and unasked lines with the analysis strict and capture, and approves asked lines and requires undo to restore them.
