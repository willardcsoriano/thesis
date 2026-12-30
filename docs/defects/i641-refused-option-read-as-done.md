# Defect #641: a cp or mv that refuses an option was read as done

## Overview

On a line such as `cp -X -r e new; mv a new; mv b new`, `cp` refuses the option and makes nothing, but `synapse` read it as having made the folder `new`. The two moves were then read as going into that folder, so the line ran with no question. In fact `a` was renamed to `new` and `b` was renamed over it, and undo did not bring `a` back. A `mkdir`, `mv`, `cp`, `ln` or `install` is now taken at its word only when nothing in its words or in the state of the folders lets the tool refuse it. Any other call asks and says that undo will not bring things back.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

**Command shape:** `<cp, mv, ln, mkdir or install with an option it refuses>; mv a new; mv b new`.

**Cost:** a file overwritten with no question, and not restored by undo.

**Fix:** one rule for the whole class, in `prototype/internal/effects/refused.go`, shared with #642 and #643. Before a rule records what one of these five tools does, it asks whether the tool may refuse the call. For options that means: a one-letter option the tool does not have, a long option given a value it does not take (`--verbose=1`, `--preserve=zz`, `--update=zz`), an empty value (`--parents=`), two options the tool does not accept together (`-b` with `-n`, `-t` with `-T`, `cp -s -l`, `ln -r` without `-s`), a second `-t`, and a mode `mkdir` or `install` cannot read. `--help` and `--version` do nothing and ask as well. The lists of options are those of GNU coreutils 9.7, the version on the test machine. The rule does not try to say what a refused command leaves behind: it asks, and the question carries the warning that undo will not bring things back. What the rules list for the line is still kept for undo, so a line that undo could put back before still can be. A command that is the whole line, such as `cp -X -r e new` alone, is not asked about: refused, it changes nothing, and there is no rest of the line to misread.

A `git mv` that git refuses, beside other commands, was already asked about, because such a line changes the index. `git mv -n` moves nothing and is now read that way: before, `git mv -n a new; mv b a` was read as moving `a` away, and `b` overwrote it with no question.

**Not covered:** a failure that depends on what happens while the line runs, such as a full disk, a file that cannot be changed, or a folder inside one the line makes whose rights the line itself takes away. An option added by a later coreutils is asked about until it is listed.

**Tests:** `TestRefusedCommandIsNotReadAsDone` and `TestRefusedGitMvIsNotReadAsDone`, in the strict and capture modes. Each runs the line in a real shell: a refused line must warn, and a line nothing can refuse must not warn and must be put back by undo.

```
cd prototype && go test ./cmd/synapse -run 'TestRefusedCommandIsNotReadAsDone|TestRefusedGitMvIsNotReadAsDone'
```

Last passed 2026-12-29.

**Landed:** 2026-12-29, `c6becc6a`.
