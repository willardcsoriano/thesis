# Defect #558: `wget` overwrote its log file without asking

## Overview

A defect in the recoverability analysis (`prototype/internal/effects`): a `wget` line with `--spider` or `-O -` was read as writing nothing, although a log option on the same line overwrites a file, so it ran without asking and nothing saved the file. It was recorded on 2026-12-28 and is tracked as issue #558. The same reading missed the other files `wget` writes besides its download, `--spider -O FILE`, and the case where the last output option is spelled differently from an earlier one. The entry below says which command shapes trigger it, what it cost, how it was fixed and how that was tested.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

**Command shape:** `wget -qO- -o a.txt URL`, `wget --spider -a a.txt URL`, `wget -qO- --save-cookies a.txt URL`, `wget --spider -O a.txt URL`, `wget -qO- --output-document=a.txt URL`, `wget -qO- -e logfile=a.txt URL`.

**Cost:** the named file was overwritten, emptied or appended to and undo had nothing to restore.

**Fix:**

- The log, the cookie jar, the rejected-URL log and the HSTS database are recorded as written, so they are saved first.
- A `--warc-file`, a `--config` file and a `-e` command other than `robots` or a proxy can name a file that the line does not show, so they ask.
- Every value given to `-O` / `--output-document` and to `-P` / `--directory-prefix` is recorded, whichever `wget` obeys. Picking the last one needs every other option read as `wget` reads it: the first version of this fix took the `--output-document=-` in `--referer --output-document=-` for an option, though `wget` sends it as the referrer and writes the earlier `-O` file.
- The long options that take the next word as their value are listed from `wget` 1.25.0's own report, so that word is not read as an option.
- `wget` is read-only only when it saves nothing it fetches and names no file of its own other than a device such as `/dev/null`.

**What now asks that ran before:** `-e`, `--config` and `--warc-file` on a line that fetches to standard output or only checks a URL, including lines that lost nothing.

**Not covered:** `--backups` and a settings file named by `WGETRC` can still overwrite a file (#580). `-x`, and `-nc` with `-k`, could replace one (#583, fixed since: see `i583-wget-saved-name-and-no-clobber.md`). A shortened long option such as `--refer` is not read, so its value is taken as the next option (#552 will ask about one).

**Tests:** `TestWgetWritesBesidesTheDownload` and `TestWgetValueThatLooksLikeAnOption` in `prototype/internal/effects/wget_test.go` (`go test ./internal/effects/ -run TestWget` from `prototype/`, passed 2026-12-28). The readings were also compared with `wget` 1.25.0 against a local server on 2026-12-28, on 1500 random lines the fix was not developed from: of 507 that changed an existing file, the analysis missed 8, against 57 before the second version, and each of the 8 had `-x`, `-nc` with `-k`, or a shortened long option.
