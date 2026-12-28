# Defect #583: `wget` replaced files where the line did not show the name or the overwrite

## Overview

A defect in the recoverability analysis (`prototype/internal/effects`): some `wget` lines replace, extend or remove a file that is already there, but were read as creating a new one or as keeping the old one, so nothing saved the file. `synapse` still asked, as for any line that uses the network, but the prompt did not warn of the loss and said changes to your own files are copied first. It was recorded on 2026-12-28 and is tracked as issue #583. The causes are options that change the name saved to (`-x`, `-E`, `-K` with `-k`), forms where `-nc` does not keep the file or is not there at all, and names or options the analysis misread (query strings, percent escapes, shortened long options, `--spider`). The entry below says which command shapes trigger it, what it cost, how it was fixed and how that was tested.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

**Command shape:** `wget -x URL`, `wget -nc -E URL`, `wget -k -K URL`, `wget --delete-after -nc URL`, `wget -nc -c -k URL`, `wget -c --no-clobber=off URL`, `wget -q -c --referer -nc URL`, `wget -nd -np -c URL`, `wget -np -c URL/%61.txt`, `wget -np --backups=1 URL`, `wget -np --recurs URL`, `wget -c --spider=off URL`, `wget -c 'URL/a.txt?x=1'`, `wget -np -c 'URL/a.txt?sig=<300 characters>'`, `wget -np -N 'ftp://HOST/a.txt;type=a'`.

**Cost:** a file already there was replaced, appended to or removed, and undo had nothing to restore.

**Fix:**

- `-x` saves under folders named from the URL and `-E` adds a suffix for the type the server sends, so the line does not show the name. Both ask.
- `-K` with `-k` or `--convert-file-only` keeps a copy under a `.orig` name and replaces a file there, also under `-O`. It asks.
- `--delete-after` with `-nc` removes the file that `-nc` was to keep. It asks.
- `-nc` does not keep the file when `wget` converts links (`-k`, `--convert-links`, `--convert-file-only`), or when `--no-clobber=off` or `--no-no-clobber` follows it, so `-c` and `-N` then count as overwriting.
- `-nc` is read from the parsed options, not from the words of the line, so a `-nc` that is the value of another option is not no-clobber.
- The letters after `-n` are read as `wget` reads them, each an option: `-np` is no-parent and not `-n -p`, and `-ndc` does not continue a download.
- Reading `-np` correctly sent lines that had asked to the rest of the rule, which had gaps that the second round closed. A URL holding `%`, a wildcard FTP URL, `--backups`, `--default-page` and `--restrict-file-names` save under a name the line does not show, so they ask. So do an FTP URL with a `;`, from which `wget` drops the rest, a URL holding a control byte (0–31, DEL, 128–159), which `wget` may write as `%XX`, and a name over 100 bytes, which `wget` may cut (1.25.0 cuts one over 236). A shortened long option that would change what the rule records asks.
- `--spider` saves nothing only when it has no `=off`-style value, `--no-spider` does not follow it, and it is not paired with `-nc` and `--delete-after`, which still remove the file.
- The saved name keeps the query string, with `/` written as `%2F`, and a bare host, a trailing slash, `.` or `..` gives `index.html`.

**What the analysis now calls unrecoverable that it did not before:** every `-x` and `-E` download without `-O`, including the plain `wget -E URL`, which replaced nothing in the form tried. Also a URL holding `%` even when nothing is there, `--default-page`, `--restrict-file-names`, and any of the shortened options.

**Not covered:** a settings file named by `WGETRC` or `~/.wgetrc` can still change what is written (#580).

**Tests:** `TestWgetNamesAndNoClobber` in `prototype/internal/effects/wget_test.go` (`go test ./internal/effects/ -run TestWget` from `prototype/`, passed 2026-12-28). The readings were also compared with `wget` 1.25.0 against a local server on 2026-12-28, on 3000 random lines the fix was not developed from, with whole option names only: of 426 that changed an existing file, the analysis missed none, against 88 before the fix. After the second round, on 3000 new lines that also held percent escapes, query strings, shortened options and `--spider` forms, 401 changed a file and the analysis missed none, against 203 missed on `main`. A review then found the `;type=` suffix and the long name, which those lines did not hold, and a second one the other `;` forms and control characters; each has a test line. The names `wget` writes over HTTP were then compared with the analysis on 1500 URLs holding punctuation, control and non-ASCII characters, in the `C` and `C.UTF-8` locales: 233 differed in each, and all of those ask. Asking for every non-ASCII URL dropped the copy for names such as `café`, which `wget` writes unchanged, so the check is by byte; 1500 further URLs with more non-ASCII characters gave 216 differing names, all asked.
