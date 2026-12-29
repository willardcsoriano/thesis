# Defect #602: git -C through a chain of links the line repoints lost a file unasked

## Overview

A line could repoint a link and then run `git -C` on a second link that leads through the first. `synapse` looked only at the names `-C` spells, so it read git's folder from the disk as it was before the line, while git itself worked in the new target. For `git rm` the file removed there was not saved, undo did not bring it back, and nothing was said before the line ran. `synapse` now follows every link on the way to git's folder and asks when the line changes any of them.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

**Command shape:** with `d -> e -> y`, `ln -sfn o e && git -C d rm -qf f` (also with `rm e` or `mv e gone` as the first part, or a longer chain).

**Cost:** `o/f` was removed with no warning, and `synapse undo` did not restore it.

**Fix:** for a git command that is not a read, the path `-C` names is walked link by link, as the other git commands that change the index already were, and the line asks where it removes, moves or replaces a link on the way. A chain the line leaves alone does not ask.

**Tests:** `TestGitDirThroughAChainOfLinksTheLineRepointsAsks` and the `602-*` rows of `prototype/cmd/probecheck/probes.jsonl`.

```
cd prototype && go test ./internal/effects -run TestGitDirThroughAChain
```

Last passed 2026-12-29.
