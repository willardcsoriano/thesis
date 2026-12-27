# Defect #472: abbreviated long options of `cp`, `ln` and `install`, and `cp -L` and `ln -n` themselves

## Overview

Defect #472 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): abbreviated long options of `cp`, `ln` and `install`, and `cp -L` and `ln -n` themselves. It was recorded on 2026-12-26. It is tracked as issue #472, and it was numbered defect 71 while the log was one file. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** `cp -r --deref C D`, `cp -r --dere C D`, `cp --recurs -L C D` with `C` a link to a folder and `D/C/` already holding files; `ln -sf --no-deref a.txt lnk` and `cp -r --deref lnk out` with `lnk` a link to a folder. GNU getopt_long reads any unambiguous prefix of a long option as that option.

**Cost:** two causes, and the second showed only once the first was being tested. (1) The rules look an option up by its full name, so `--deref` was read as no option and the line analysed as if it had not been given. (2) The full spellings were wrong too: `copyInto` read a link to a folder as one link under `-L`, `--dereference` and `-H`, so `cp -r -L C D` was modelled as a write of `D/C` and undo lost `D/C/f`; `ruleLn` ignored `-n` (`--no-dereference`) and `-T` (`--no-target-directory`), so `ln -sf --no-dereference a.txt lnk` was modelled as a create of `lnk/a.txt` while the line replaced the link, and the step left no journal entry at all.

**Fix:** `fullLongOpts` (`internal/effects/longopts.go`) spells every long option of `cp`, `ln` and `install` in full at the start of the rule, from a table checked against coreutils 9.7's `--help` (an option that takes a value keeps its next word; `--` ends the options). An option that matches none of the command's, or several, asks. `copyInto` follows a link to a folder under `-L`, `--dereference` and `-H` and lists what it copies from the folder behind it; it asks when `-L` or `-H` meets `-P`, `-a`, `-d` or `--no-dereference` (the last one decides, not modelled), and when a link to a folder is met inside the tree under `-L`. `ruleLn` replaces a destination that is a link to a folder, rather than entering it, under `-n` and `-T`.

**Not covered:** the other rules that read GNU options (`mv`, `rm`, and the rest that use `parseOpts`) have the same gap for abbreviations: #491.

**Effect:** `cp --re a.txt b.txt`, `ln --s …` and an unknown long option of the three commands now ask, as they have no single reading. Tests: `prototype/cmd/synapse/abbrevlongopts_test.go` (the loop, strict and capture, 18 lines, 27 of 36 failing on the base, controls in the full spelling among them), `prototype/internal/effects/longopts_test.go` (4 of 5 failing on the base). Round 7: see the report on #472.
