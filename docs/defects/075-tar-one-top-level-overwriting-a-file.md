# Defect 75: `tar --one-top-level` overwriting a file unasked, and abbreviated tar long options

## Overview

Defect 75 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): `tar --one-top-level` overwriting a file unasked, and abbreviated tar long options. It was recorded on 2026-12-26. It is tracked as issue #476. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** `tar --one-top-level -xf a.tar`, `tar --one-top-level=a -xf a.tar`, `tar -xf a.tar --one-top-level=a`, `--one-top-level=a/inner`, `--one-top`, `--one-top=a`, with `-v`, `-k`, `-C elsewhere` before or after, `--strip-components=1`, and a member named on the command line, when the folder it extracts into already holds the member.

**Cost:** `ruleTar` extracted into the working folder and never read `--one-top-level`, so a member that overwrote `a/inner/m.txt` was listed as a create in the working folder and nothing was captured; undo could not bring the old file back. `parseTar` also matched long options by their literal spelling only, but GNU tar accepts any unique prefix, so `--one-top` and `--strip=1` were read as unknown options and ignored.

**Reproduced on the real tool (GNU tar 1.35, 2026-12-26):** the bare option takes the folder from the archive name minus a `.tar` suffix (`a.tar` gives `a`, `my.v1.tar` gives `my.v1`, `sub/s.tar` gives `s` in the current folder); it is made under the last `-C` in effect; a value may be absolute or `x/y`; `--strip-components` applies to the members inside it; an empty value (`--one-top-level=`) means no folder; `--one-top` is accepted, `--one` is refused as ambiguous with `--one-file-system`; the value is attached only with `=`, so `--one-top-level t2` leaves `t2` as a member name. Names such as `x.tar.xz`, `x.tar.zst`, `x.bin` fail with "Cannot deduce top-level directory name", and `x.tar.gz`, `x.tgz`, `x.tbz` and `x.TAR` derive one by rules this analysis does not read.

**Fix:** `taropts.go` holds the GNU tar 1.35 long-option table. `tarLongName` resolves an option against it (an exact name wins, one prefix match resolves, several ask) and `parseTar` uses it, so an abbreviation is the option it stands for. `ruleTar` moves the extraction base into the named folder, made under the last `-C`; with no value it derives the folder from the archive's name only for a `.tar` suffix and asks for any other. The overwritten member is then captured by the existing extraction code, and a folder the archive creates is created and removed on undo.

**Not covered:** the table is the one installed here (GNU tar 1.35) and has no check against a newer tar; another tar implementation (bsdtar, busybox) is untried; the derivation rules for `.tar.gz`, `.tgz` and the other suffixes ask instead of being modelled.

**Effect:** `--one-top-level` lines that overwrite a file are now captured, and an ambiguous or unknown spelling asks. Tests: `prototype/cmd/synapse/taronetoplevel_test.go` (the loop, strict and capture, 20 lines: 26 of 40 runs fail on the base, none after), `prototype/internal/effects/taropts_test.go` (the plan for 11 lines, 9 fail on the base).
