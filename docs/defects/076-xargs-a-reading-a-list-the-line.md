# Defect 76: `xargs -a` reading a list the line had already rewritten

## Overview

Defect 76 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): `xargs -a` reading a list the line had already rewritten. It was recorded on 2026-12-26. It is tracked as issue #477. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** `tar xf a.tar && xargs -a list rm`, `tar xf a.tar; xargs -a list truncate -s 0`, and the same with `echo b.txt > list`, `>>`, `printf`, `cp new.list list`, `mv new.list list`, `sed -i … list`, `tee list < new.list`, `rm list && cp …`, `ln -sf new.list list`, `touch list`, with `--arg-file`, `-ra ./list`, `-n1` or a `cd .` between.

**Cost:** `xargs -a FILE` was analysed with the list as it is on disk before the line. When the archive's `list` names `b.txt` and the `list` on disk names `a.txt`, the line removed `b.txt` and the plan listed `a.txt`, so nothing captured `b.txt` and undo could not restore it. The same held for any earlier part of the line that made the list name other files.

**Fix:** the `-a` case in `st.xargs` now asks through `lineChangesUnder` when an earlier part of the line created, wrote, moved into, removed or touched the list (resolved through symlinks, so `./list` and a link to it count). The pipe form (`cat list | xargs rm`) was already refused by the producer check, and the redirect form (`xargs rm < list`) by the "somewhere the analysis cannot see" exit; the loop test keeps both that way.

**Not covered:** the line still asks when the list changes, it does not read the list as the line will leave it (the content a `tar` member or a `sed -i` will write is not computed); a list changed by a command the analysis does not model as a write is caught only if its own rule records the write.

**Effect:** a line that rewrites the list it then hands to `xargs -a` asks. Tests: `prototype/cmd/synapse/xargslist_test.go` (the loop, strict and capture, 26 lines: 28 of 52 runs fail on the base, none after), `prototype/internal/effects/xargslist_test.go` (the plan for 18 lines, 13 fail on the base).
