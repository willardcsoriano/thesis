# Defect #635: a line that sends with curl lost the copies of its other changes

## Overview

A line where `curl` sends data, such as `curl -d`, `-T` or `-X DELETE`, asks first because the send cannot be recalled. It was also treated as if nothing on the line could be restored, so no copy was taken of the files that the rest of the line removed or wrote over. After the person said yes, `synapse undo` had nothing to bring back. The copies are now taken as they already were for a `wget` send, and the question is still asked.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

**Command shape:** a `curl` send on the same line as another change, in either order: `sort -o a.txt n.txt; curl -s -d x=1 URL`, or curl's own `-o`, `-D` or `-c` file beside the send.

**Cost:** the files the line removed or wrote over were lost for good. The question said that undo could not take the line back, in words about the network.

**Fix:** the send is marked as a part that only asks (`IssueUnfollowed`), not as one that cannot be restored, so the line's other changes are still planned and copied.

**Not covered:** a line that is saved without a plan stays as it was, and can still lose a file when it also sends (the kind stated as limitation 1 in `recoverability-analysis.md`, section 11). Seen for a `git` command beside the send, `shred`, and a move into a folder that may not be made. The missing warning on such lines is #640.

**Tests:** `TestLineThatSendsWithCurlKeepsTheCopiesOfItsFileChanges`.

```
cd prototype && go test ./cmd/synapse -run TestLineThatSendsWithCurl
```

Last passed 2026-12-29.

**Landed:** 2026-12-29, `755bbc60`.
