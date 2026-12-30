# Defect #640: a line that sends dropped the warning that undo cannot bring files back

## Overview

A line that sends something over the network asks first and says the send cannot be recalled. When the line also changed files that could not be copied beforehand, the question said nothing about them, although the same line without the send warns that undo will not be able to bring things back. A person could approve on the strength of the network sentence alone and lose a file without having been told. The question now says both.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

**Command shape:** a send or an administrator action on the same line as a change that is saved without a full copy: `shred u.txt; wget --post-data=x=1 URL`, `test -e nope && mkdir new; mv u.txt new; wget …`, `git checkout -- a.txt; wget …`, or a send beside `curl -s @list`.

**Cost:** the person was not told that the files could be lost. Nothing was lost that the same line without the send would have kept.

**Fix:** the sentence about the send now ends with one of two: the files are copied first, or undo will not be able to bring them back. A line counts as copied where the old conditions held, or where the only open question is what `curl` or `wget` sends and every changed file is one that can be copied (`Analysis.FilesCopiedFirst`).

**Not covered:** the warning says nothing of which file cannot be brought back. It is also given for some lines that do not change a file at all, such as `ssh host ls`, because what a remote command does is not followed.

**Tests:** `TestPromptForASendStillSaysFilesCannotBeBroughtBack` and `TestPromptForASendSaysWhenNoUndoHistoryIsKept`.

```
cd prototype && go test ./cmd/synapse -run TestPromptForASend
```

Last passed 2026-12-29.

**Landed:** 2026-12-29, `9fae0f27`.
