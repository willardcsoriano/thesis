# Defect #581: `wget` sent data, or deleted on a server, without asking

## Overview

A defect in the recoverability analysis (`prototype/internal/effects`): a `wget` line that sends a request body, or uses a method such as `DELETE`, was read by what it saves alone. With `-O -` or `--spider` it saves nothing, so it ran as a read, while the same request through `curl` asked. A change made on a server cannot be undone. It was found while fixing #558 and is tracked as issue #581. The entry below says which command shapes trigger it, what it cost, how it was fixed and what now asks that ran before.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

**Command shape:** `wget` with `--post-data`, `--post-file`, `--body-data`, `--body-file`, or `--method` other than `GET` or `HEAD`, written in full or shortened (`--meth=DELETE`).

**Cost:** data left the machine, or something was changed or deleted on a server, without asking.

**Fix:** such a line is unrecoverable, with the reason `curl` gives. It also no longer counts as a read inside a substitution or `find -exec`. The same settings given with `-e` already asked.

**What now asks that ran before:** every line of the shape above, including `--spider` with one of these options, and `--method=GET` with a body.

**Not covered:** a setting in a `.wgetrc` the environment already names is the user's standing configuration and is not read.

**Tests:** `TestWgetSendOptions` in `prototype/internal/effects/wgetsend_test.go` (`go test ./internal/effects/ -run TestWgetSendOptions` from `prototype/`). The forms were checked against `wget` 1.25.0 with a local server on 2026-12-28.
