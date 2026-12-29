# Defect #614: curl overwrote files named by a list of URLs

## Overview

`curl` can read its web addresses from a file, written `curl @list` or `curl --url @list`. It then saves each address in that file under a name taken from the address, writing over a file already there. `synapse` did not read this form, so the line ran unasked and the old files were lost. It now asks first, since the names are in the list and not on the line. The behaviour was checked against curl 8.14.1.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

**Command shape:** `curl -s @list`, `curl -s -O @list`, `curl -s -o out @list`, `curl -s --url @list`, and `@-` for a list on standard input.

**Cost:** every file sharing a name with an entry in the list was overwritten without a question and without a copy.

**Fix:** a URL operand starting with `@` asks. This holds with or without `-O`: the issue named only the `-O` form, but curl saves every listed address as `-O` would even when `-O` is not given. An `@` inside a URL, or in the value of another option such as `-H @headers`, is not a list and is judged as before.

The files that `-o`, `-D` and `-c` name are written as well, so they are still copied before the line runs, and undo puts them back. Only the files named inside the list are not saved. The question gives the reason (curl reads addresses from a list and saves each under a name taken from it) and says undo cannot take the line back, but its wording speaks of the network and does not name the listed files. The first version of this fix kept no copy at all, which lost the `-o` file that was saved before; the probe check caught it.

**Tests:** `TestCurlWrittenFiles`, and the probe rows `614-1` to `614-5`.

```
cd prototype && go test ./internal/effects -run 'Curl'
```

Last passed 2026-12-29.
