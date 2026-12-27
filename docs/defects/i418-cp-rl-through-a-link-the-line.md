# Defect #418: a copy through a link the line made left its tree after undo

## Overview

Fixed 2026-12-27 (#418). `ln -s dir_c L && cp -rL L D` ran without asking, and undo could not remove the copy it made.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

**Command shape:** `ln -s dir_c L && cp -rL L D` (also `-rH`), and `cp -rL C dir_c/new`, where `C` is a link to the folder `dir_c`.

**Cost:** the analysis records a link the line makes as a new path and does not know what it points to, so the copy counted as one file, `D`. The real `cp` follows the link and makes `D` a folder with the whole tree in it, which the undo's one removal cannot remove. A copy through a link into the folder the link points at was not seen as a copy into itself, so it ran unasked and left a nest of folders. No work is lost in either shape; what remains is a copy nobody asked to keep.

**Fix:** `copyInto` in `prototype/internal/effects/rules.go` asks when a recursive copy with `-L`, `-H` or `--dereference` reads a source the line made, and checks a copy into itself against the folder a source link resolves to, as well as the path typed. The rest of #418 (a link that was there before the line) was already closed: a followed source link is walked, and `-L` asks about a tree that holds a link to a folder.

**Not covered:** `ln -s dir_c L && cp -rL L D` is not listed and then run; it asks.

**Effect:** the made-link shapes now ask.

**Evidence:** `prototype/internal/effects/cpfollow_test.go` (what each shape records and what asks) and `prototype/cmd/synapse/cpfollow_test.go` (lines run through the loop, the folder compared before and after undo).
