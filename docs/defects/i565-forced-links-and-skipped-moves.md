# Defect #565: lines that still lost a file through a forced link, `mv -n -f` or a skipped move

## Overview

A defect in the recoverability analysis (`prototype/internal/effects`): a line could run without asking and leave a file that undo did not put back. It was recorded on 2026-12-28 and is tracked as issue #565, the gaps left when #397 was closed as superseded. A link forced over an existing name, a `find` under a link the line made, the order of `mv` and `cp` options and a move that `mv -u` skips were each read wrongly. The entry below says which command shapes trigger it, what it cost, how it was fixed and how that was tested.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

**Command shape:** `ln -sfn dir_c L && mv L M && rm -rf M/`, `ln -f a.txt b.txt && mv b.txt c.txt && echo x > c.txt`, `ln -s dir_c C && find C/item.txt -delete`, `mv -n -f a.txt b.txt`, `echo y | cp -ni a.txt b.txt`, `mv --update=none a.txt b.txt && rm a.txt`.

**Cost:** files were written over or removed and undo did not put them back.

**Fix:**

- `ln -f`, and `ln -i` for a yes answer, now record the name as removed and then created, and remember it as a link, so a later part of the line that writes through it asks.
- A `find` that starts at or under a link the line made asks, since what is under the link is not on disk to list.
- `mv` takes the last of `-n`, `-f` and `-i`; `cp` takes the last of `-n` and `-i`, and its `-f` does not override `-n`. Shortened long options of `mv` are read in full.
- `mv -u` and `--update` other than `all`, onto a name that exists, ask: `mv` may skip the move and still exit 0, so whether the source stays cannot be told beforehand.

**What now asks that ran before:** `mv -u` and `mv --update=none` onto an existing name, including lines that lost nothing.

**Tests:** `prototype/cmd/recoverycheck/forcedlink_test.go` runs each losing line under all three variants and requires it to ask, and runs the neighbouring lines and requires an exact restore.
