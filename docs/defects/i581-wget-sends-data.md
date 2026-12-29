# Defect #581: `wget` sent data, or deleted on a server, without asking

## Overview

A defect in the recoverability analysis (`prototype/internal/effects`): a `wget` line that sends a request body, or uses a method such as `DELETE`, was read by what it saves alone. With `-O -` or `--spider` it saves nothing, so it ran as a read, while the same request through `curl` asked. A change made on a server cannot be undone. It was found while fixing #558 and is tracked as issue #581. The entry below says which command shapes trigger it, what it cost, how it was fixed and what now asks that ran before.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

**Command shape:** `wget` with `--post-data`, `--post-file`, `--body-data`, `--body-file`, or `--method` other than `GET` or `HEAD`, written in full or shortened (`--meth=DELETE`).

**Cost:** data left the machine, or something was changed or deleted on a server, without asking.

**Fix:** such a line is unrecoverable, with the reason `curl` gives, and the line's file changes are still copied first, so `synapse undo` brings them back (the send itself cannot be taken back). It also no longer counts as a read inside a substitution or `find -exec`. The same settings given with `-e` already asked.

**What now asks that ran before:** every line of the shape above, including `--spider` with one of these options, and `--method=GET` with a body.

**Not covered:** a setting in a `.wgetrc` the environment already names is the user's standing configuration and is not read.

**Tests:** `TestWgetSendOptions` in `prototype/internal/effects/wgetsend_test.go` (`go test ./internal/effects/ -run TestWgetSendOptions` from `prototype/`). The forms were checked against `wget` 1.25.0 with a local server on 2026-12-28.

**Found in review:** the first version dropped the capture plan for the whole line, so `wget --post-data=… -O a.txt` or `sort -o a.txt n.txt; wget --post-data=…` lost `a.txt` after asking only about the network. `TestSendingWgetKeepsTheLinesCopies` in `prototype/internal/gate/roundtrip_test.go` runs such lines for real and undoes them (`go test ./internal/gate/ -run SendingWget`), and the `634-*` rows in `prototype/cmd/probecheck/probes.jsonl` cover more shapes. Last passed 2026-12-29. A line that sends with `curl` still drops its copies (#635).

The second version still counted a sending `wget` as a command that might change files, so `git checkout -- a.txt; wget --post-data=…` ran no `git` copy and lost the change to `a.txt`. Whether a command writes no file and whether it sends are now two separate questions: `wget`'s no-file-written test is what it was, and the send is raised beside it, at dispatch and for the inner command of `find -exec`. The raised issue also keeps the line from being run ahead of consent. `TestSendingWgetKeepsCopiesBesideGitFindAndXargs` (gate) and `TestSendingWgetIsNeverRunAheadOfConsent` (effects) cover both halves (`go test ./internal/gate/ ./internal/effects/ -run SendingWget`). Last passed 2026-12-29.

The third finding in review: a shortened send option (`--post-da`) was also listed among the options that decide what `wget` writes, so it was taken as a line that could not be read and the whole capture plan was dropped. The send names are matched by prefix in the send question alone. The same tests and the rows `634-32` to `634-39` cover it. Last passed 2026-12-29.
