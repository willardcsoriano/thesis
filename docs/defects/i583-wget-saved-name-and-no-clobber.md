# Defect #583: `wget` replaced files where the line did not show the name or the overwrite

## Overview

A defect in the recoverability analysis (`prototype/internal/effects`): some `wget` lines replace, extend or remove a file that is already there, but were read as creating a new one or as keeping the old one, so they ran without asking and nothing saved the file. It was recorded on 2026-12-28 and is tracked as issue #583. The causes are options that change the name saved to (`-x`, `-E`, `-K` with `-k`), and forms where `-nc` does not keep the file or is not there at all. The entry below says which command shapes trigger it, what it cost, how it was fixed and how that was tested.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

**Command shape:** `wget -x URL`, `wget -nc -E URL`, `wget -k -K URL`, `wget --delete-after -nc URL`, `wget -nc -c -k URL`, `wget -c --no-clobber=off URL`, `wget -q -c --referer -nc URL`, `wget -nd -np -c URL`.

**Cost:** a file already there was replaced, appended to or removed, and undo had nothing to restore.

**Fix:**

- `-x` saves under folders named from the URL and `-E` adds a suffix for the type the server sends, so the line does not show the name. Both ask.
- `-K` with `-k` or `--convert-file-only` keeps a copy under a `.orig` name and replaces a file there, also under `-O`. It asks.
- `--delete-after` with `-nc` removes the file that `-nc` was to keep. It asks.
- `-nc` does not keep the file when `wget` converts links (`-k`, `--convert-links`, `--convert-file-only`), or when `--no-clobber=off` or `--no-no-clobber` follows it, so `-c` and `-N` then count as overwriting.
- `-nc` is read from the parsed options, not from the words of the line, so a `-nc` that is the value of another option is not no-clobber.
- The letters after `-n` are read as `wget` reads them, each an option: `-np` is no-parent and not `-n -p`, and `-ndc` does not continue a download.

**What now asks that ran before:** every `-x` and `-E` download without `-O`, including the plain `wget -E URL`, which replaced nothing in the form tried.

**Not covered:** `--backups` and a settings file named by `WGETRC` can still overwrite a file (#580). A shortened long option is not read (#552 will ask about one).

**Tests:** `TestWgetNamesAndNoClobber` in `prototype/internal/effects/wget_test.go` (`go test ./internal/effects/ -run TestWget` from `prototype/`, passed 2026-12-28). The readings were also compared with `wget` 1.25.0 against a local server on 2026-12-28, on 3000 random lines the fix was not developed from, with whole option names only: of 426 that changed an existing file, the analysis missed none, against 88 before the fix.
