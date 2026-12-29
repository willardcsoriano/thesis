# Defect #598: curl options that write files were not read

## Overview

The `curl` rule read a handful of write options and only the last value of each, so several lines overwrote a file without asking: cache and code options, `-w '%output{…}'`, `--remote-name-all`, and an absolute `-o` path, which was checked as a file under the working directory. The rule now records every `-o`, `-D` and `-c` value and every `-O` name, and asks where the written name cannot be read off the line. Ordinary fetches are judged as before. The behaviour was checked against curl 8.14.1 writing from a local server.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

Found while fixing #552 (issue #598).

What is read off the line:

- Every `-o`, `-D` and `-c` value, except `-` (standard output) and, for `-D` only, `%` (standard error; `-c %` writes a file named `%`). Which `-o` curl uses depends on how many URLs there are and on `--next`; with one URL, `-o a -o b` writes `a` and leaves `b`.
- An absolute path as itself. Under `--output-dir`, `-o` and `-O` names are joined to that directory even when absolute, as curl does.
- A URL with no file name in its path, which `-O` saves as `curl_response`.

What asks, because the name comes from somewhere else:

- `-K`, `--trace`, `--trace-ascii`, `--stderr`
- `--etag-save`, `--hsts`, `--alt-svc`, `--libcurl`, `--ssl-sessions`
- `--remote-name-all`, `-J`
- a URL list, `@file` or `@-` as a URL or after `--url`: curl then saves every URL in it as `-O` would, with or without `-O` (#614)
- any `--expand-*` option
- `-O` with a URL path that curl rewrites before naming the file: a `.` or `..` segment, plain or as `%2e`, or a backslash, which curl takes for a slash
- a `-w` format holding `%output{` or read from a file with `@`
- a URL pattern that names files (`-O`, or `#1` in `-o`), unless `-g`
- `--next` together with `--output-dir`

Not covered: a `.curlrc` found through `CURL_HOME` or the home directory can name an output file, and the line does not show it. Send options written in a cluster, such as `-sXDELETE`, are #599.

Command that checks it, last passed 2026-12-29:

```
cd prototype && go test ./internal/effects -run 'Curl'
```
