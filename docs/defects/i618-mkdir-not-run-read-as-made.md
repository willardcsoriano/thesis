# Defect #618: a mkdir that never ran was read as having made its folder

## Overview

On `mkdir new < nope; mv e new`, bash cannot open `nope`, so `mkdir` does not run and no folder is made. `synapse` read the folder as made and the move as going inside it, so the line ran with no question, `e` was renamed to `new`, and undo took the moved files out of place. The same happened when the redirect was on a block, a subshell or a loop, and when a wrapper such as `timeout abc` refused its own argument and ran nothing. A redirect that bash may fail to open, and a wrapper that may refuse its arguments, now ask and say that undo will not bring things back.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

**Command shapes:** `mkdir new < nope; mv e new`, `mkdir new > nope/x; mv e new`, `{ mkdir new; } < nope; mv e new`, `for i in 1; do mkdir new; done < nope; mv e new`, `timeout abc mkdir new; mv e new` and `nice -n abc mkdir new; mv e new`.

**Cost:** after undo the moved folder was not back under its name. Its files were set aside in undo's kept copy, not destroyed. With two moves after the `mkdir`, the second overwrote the first with no question.

**Fix, redirects:** in `prototype/internal/effects/unopened.go`. Before a redirect is read, the analysis asks whether bash may fail to open it: a file to read that is not there, cannot be read, or that an earlier part of the line may have taken away or may not have made; a file to write in a folder that is not there, cannot be written, or is in the same doubt; a file that cannot be written; `>&N` or `<&N` for a descriptor other than 0, 1 and 2; and `>` onto a file that is there on a line that sets `noclobber`. It does not try to say what the line does after the failure: it asks.

**Widened after a review of the rule (2026-12-29),** each spelling measured in the probe sandbox first, where 20 of 56 lost a file with no question: an input whose name is not known or is not one word (`< "$nope"`, `< $1`, `< *.txt` with several matches); `<&word` and `N>&word` where the word is no descriptor; `N-` forms that move a descriptor above 2 (`<&5-`); `/dev/fd/N` and `/proc/self/fd/N` above 2, and any other name under `/dev` that is not there (except `/dev/tcp/…` and `/dev/udp/…`, which bash opens as a connection and the network rule asks about when their output is used); a file written as a folder (`< a.txt/`, `> out/`); `noclobber` set as one letter among several or after other options (`set -Cx`, `set -x -C`, `set -u -o noclobber`); and `&>` and `>&` onto a file that is there under `noclobber`. `< <(cmd)`, a folder read with a trailing slash, and a device written under `noclobber` open and do not ask.

**Fix, wrappers:** in `prototype/internal/effects/wrapperrefused.go`. `timeout`, `nice`, `ionice`, `stdbuf`, `nohup`, `setsid`, `env`, `exec` and `command` are taken at their word only when their options, and the values given to them, are ones the tool accepts, as the installed tools list them (GNU coreutils 9.7, util-linux, bash 5.2). `builtin` is taken at its word only for one of bash's own commands, which `mkdir` is not. Otherwise the line asks through the rule of [defect #641](i641-refused-option-read-as-done.md). The long options of `timeout`, `nice`, `ionice` and `stdbuf` that take a value as the next word are now read that way.

**What is left alone:** a command that is the whole line, such as `sort < nope` or `timeout abc mkdir new`. It does not run, it changes nothing, and there is no rest of the line to misread. So is a last command that only prints (`echo`, `printf`, `:`, `true`), as in `mv a b && mv b c; echo done >> c/log`: where its redirect does not open, only that write is left undone. A file that can be neither read nor written is left to the copy taken before the line runs, which fails, so the line is not run. Writing into a folder the line removed earlier is the question of defect #552, which keeps undo's plan; reading a file the line removed earlier keeps the plan too.

**What now asks that ran before:** a line with more than one command where a redirect names a missing input or a missing folder; one that reads a file made only on a condition earlier in the line, such as `test -e cfg || echo d > cfg; sort < cfg` with no `cfg`; and one that uses a descriptor above 2, such as `exec 3> log; echo x >&3`.

**Not covered:** a redirect that fails for a reason not visible beforehand, such as a full disk or a limit on open files. `sudo`, `doas` and `unbuffer` are not checked. The other two lines of the issue, `install -d -m zzz new; mv e new` and `for i in 1; do continue; mkdir new; done; mv e new`, already asked through defects #641 and #576.

**Tests:** `TestUnopenedRedirectAsks`, `TestOpenedRedirectsDoNotAsk`, `TestUnopenedRedirectOnALoneCommandDoesNotAsk`, `TestRedirectOntoAFileThatCannotBeCopiedIsNotRun` and `TestRefusedWrapperAsks` in `cmd/synapse`, and `TestUnopenedRedirectInsideAWrapperAsks` and `TestRedirectIntoAFolderMadeAgainKeepsThePlan` in `internal/effects`, in the strict and capture modes.

```
cd prototype && go test ./cmd/synapse ./internal/effects -run 'Unopened|OpenedRedirects|RefusedWrapper|RedirectOnto|RedirectInto'
```

Last passed 2026-12-29.

**Landed:** 2026-12-29, `f6dc6666`, `96e0aad6`, `9478063b`; the section below, `6bdd572d`.

### The consequence, whatever the cause (2026-12-29)

A review listed more causes the rules above do not model: a value `cp` refuses for an option (`--sparse=zzz`), a wrapper refusing its own argument (`env -u A=B`, `timeout '5 '`, a size `stdbuf` cannot hold), a redirect reading a file that a refused command was to make, and a parent that only reads as there (`mkdir -p /proc/zz/../..$PWD/new`). Each lost a file with no question in the probe sandbox (9 of 9), and the list has no end. So the consequence is covered instead of each cause: a file moved below a folder the same line makes is saved first, by a hard link, and undo restores it from there when the folder was not made (`internal/gate/moves.go`; `TestMovesIntoAFolderThatWasNotMadeAreUndone` runs each cause and an ordinary line). The line asks nothing more than before. Where the line also copies a new file into that folder, the save is a real copy, because `cp b new` writes into the renamed file and a link would follow it. Where the folder was made, undo moves the files back as before and sets none of them aside. Not covered: a line whose later command writes into the misplaced file by a redirect (`…; mv a new; echo z > new`), which asks with the warning as it did.
