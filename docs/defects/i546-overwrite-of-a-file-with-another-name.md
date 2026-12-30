# Defect #546: undo left the other name of an overwritten hard link changed

## Overview

A file can have two names, as after `ln b hb`. A line that overwrites it in place through one name, such as `echo x > hb`, changes what both names hold. `synapse` asked the ordinary question for an overwrite, which says that undo can put things back, and after `synapse undo` only the name the line wrote was back: `b` still held `x`. No bytes were destroyed, because the old content was back under the written name, but a file the line never named was left changed with no warning. Such a line now asks with the warning that undo will not bring things back. Restoring both names is not built and stays a limitation.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

**Command shapes:** with `hb` and `b` one file: `echo x > hb`, `echo x >> hb`, `cp s b`, `tee a b < s`, `cat s | tee a > b`, `truncate -s 0 b`, `sort s -o hb` and `cp a b; cp b s; cp s a; rm a b`.

**Cause:** before it restores content, undo sets aside what is at the path by moving it into its trash, then writes a new file there (`keepClear` in `prototype/internal/undo/safely.go`). The new file is a different file from the one the other name still points at, so the restore does not reach it.

**Fix:** in `prototype/internal/effects/othername.go`. When a line overwrites in place a file that, on the disk before the line runs, has more than one name, the analysis asks and keeps its plan, so an approved line is still captured and the written name comes back.

**What is left alone:** a file with one name, which is every ordinary file. So are `mv`, `sed -i` and `install` onto such a file: each puts a new file at the name and leaves the old one, with its other name, as it was. That was measured with GNU coreutils 9.7 and GNU sed 4.9 on 2026-12-29: the other name kept its content after `mv s b`, `sed -i s/b/x/ b` and `install s b`, and lost it after `echo x > b`, `cp s b`, `tee b < s`, `truncate -s 0 b` and `sort s -o b`.

**What now asks that ran with the ordinary question before:** any in-place overwrite of a file with a second name, including one the line moved first (`mv hb z; echo x > z`): a moved file is looked up where it was before the line.

**Not covered:** undo still brings back only the written name. Restoring in place, so that both names come back, would change the step that keeps what is there now from being destroyed, and is a limitation (`recoverability-analysis.md`, section 11, limitation 3). A hard link the line itself makes (`ln -f s hb; echo y > hb`) already asked.

**Tests:** `TestOverwriteOfAFileWithAnotherNameWarns` in `cmd/synapse` and `TestOverwriteOfAFileWithAnotherNameKeepsThePlan` in `internal/effects`, in the strict and capture modes.

```
cd prototype && go test ./cmd/synapse ./internal/effects -run 'TestOverwriteOfAFileWithAnotherName'
```

Last passed 2026-12-29.

**Landed:** 2026-12-29, `6539026e`.
