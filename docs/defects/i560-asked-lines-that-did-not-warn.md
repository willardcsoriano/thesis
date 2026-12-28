# Defect #560: asked lines that lost a file without warning that undo would not restore it

## Overview

A defect in the recoverability analysis and in the capture used when it is off: a line was asked about, as it should be, but the question did not say that undo could not bring a file back, and undo did not. It was recorded on 2026-12-28 and is tracked as issue #560, found by the review of #431. A move onto a name that an earlier `rm` had or had not removed, a write after an `rm -i` whose answer was no, and an overwrite after `cd` with the analysis off each did this. The entry below says which shapes trigger it, the fix, how it was tested and what is still open.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

**Command shape:**

- Analysis on: `rm -rf new; mv a.txt new && rm -i new && echo x > new`, `rm -i a.txt; echo x > a.txt`, and lines that move a folder, move a file out of it and write to that file.
- Analysis off: `x=$(cd sub; cp a important); rm a`, `x=$(mv a new); echo n > new`.

**Cost:** a file was overwritten or removed, the user approved expecting undo to work, and undo did not put the file back.

**Root causes:**

- A name left empty by a removal that may not have happened was read as surely empty.
- `rm -i` exits 0 when the answer is no, so the rest of the line runs with the file still there. A write then goes into the same file the capture hard-linked, which changes the saved copy too.
- With the analysis off, the capture reads what a command overwrites from the starting folder, so it saves nothing after a `cd`, and it did not say so. The same held for a line that moves a file and also writes over one.

**Fix:**

- The analysis marks a name an asking `rm` removed, and reports a later write or move that depends on it as not recoverable. It does the same for a name an uncertain removal left empty.
- With the analysis off, a line that changes folder and also runs a command that changes or replaces a file warns, and so does a line that moves and also writes.
- The two new doubts ask as a line not followed, not as an unresolved one, so the approved line still has its copies taken first. Marking them unresolved had taken those copies away, and undo then restored less than before.
- A file that a removal names and the same line writes again gets a content copy as well. The removal may not run, and the write then lands in the file the trash copy shares.
- A line in doubt also gets the content copies taken when there is no plan. The plan takes each removal to run, so it misses the file a later `mv` or redirect overwrites when `rm -i` kept it, as in `rm -i a && mv a b`.

**What now warns that did not:** with the analysis off, a line such as `cd dir && cp a b` warns even when `b` did not exist, so nothing could have been lost.

**Tests:** `prototype/cmd/synapse/askedlines_test.go` runs each losing line for real and requires it to be asked about, and then either warned or fully restored by undo. `prototype/internal/effects/askedlines_test.go` covers the flags that make `rm` ask. Check with `go test ./cmd/synapse ./internal/effects` from `prototype/`, last passed 2026-12-28.

**Still open:**

- With the analysis off, only one of several overwrites on a line is saved, with no warning (#589).
- With the analysis off, some writes after `cd` or a move run without asking at all (#568).
