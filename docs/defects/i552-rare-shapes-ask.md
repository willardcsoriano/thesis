# Defect #552: rare shapes that ran unasked and could cost a file

## Overview

Families of defects in what runs unasked or is promised back by undo, recorded on 2026-12-28 under issue #552, each a rare line shape that could run without asking and cost a file or leave the work tree changed. Modelling each new spelling exactly had not ended, so these shapes now ask instead. One family is a name the line removed or moved away and then made again, which undo could not tell apart. Another is a command read as read-only by its words while a git variable or an `xargs` argument made it write a file or run a program. A third is git moving the work tree to a start point it then cannot track. A fourth is found with the analysis off: a line whose file names the copy made before running reads differently from bash. A fifth is the exotic git spelling found in the reviews of #447 and #441: a name that is a branch and a tag, or a folder the line itself re-points.

## Table of Contents

- [Overview](#overview)
- [Details](#details)
  - [A name removed and made again](#a-name-removed-and-made-again)
  - [Git variables and xargs options](#git-variables-and-xargs-options)
  - [Tracking a start point under refs/remotes](#tracking-a-start-point-under-refsremotes)
  - [Words the copy reads differently, with the analysis off](#words-the-copy-reads-differently-with-the-analysis-off)
  - [Names and folders git reads differently from the disk](#names-and-folders-git-reads-differently-from-the-disk)
  - [Shortened curl options](#shortened-curl-options)
  - [A value expanded as a prompt](#a-value-expanded-as-a-prompt)
  - [Round 7 rerun](#round-7-rerun)
  - [An in-place sed script that writes or runs](#an-in-place-sed-script-that-writes-or-runs)
  - [A sed script whose write or run was spelled another way](#a-sed-script-whose-write-or-run-was-spelled-another-way)
  - [PS4 expanded as a prompt while tracing](#ps4-expanded-as-a-prompt-while-tracing)

## Details

### A name removed and made again

Replaces the separate fixes for #416 and #549. #425 was already answered by the fix for #505, and the moved-folder case it left is covered here. Undo tells what was at a name before the line from what the line made there by the name alone.

**Command shape:** `rmdir d && mkdir d && rmdir d` (#416), a move onto a name an earlier move left free (the case left of #425), and in capture mode `mkdir a/n && rmdir a/n a && mv b a && rm -r a` (#549).

**Cost:** undo left a file or folder missing, or put the wrong content at a name.

**Fix:** where an earlier part of the line removed or moved away a name, or a folder above it, a later part that makes or writes that name asks. A command that replaces a name itself (`ln -sfn`, `mv -T`) removes and makes it at once and does not ask. The question keeps the capture plan (`IssueUnfollowed`, `Analysis.PlanStands`), so an approved line still has its copies taken before it runs.

**What now asks that ran before:** swaps and rotations (`mv a t && mv b a && mv t b`), `rm -rf build && mkdir build`, `mv x x.bak && cp y x`, `mkdir L2 && rmdir L2 && touch L2`. Most of these were restored exactly.

**What the warning says:** an asked line carries "undo will NOT be able to bring things back", as every line the analysis does not follow does, although the copies are taken.

**Tests:** `prototype/cmd/synapse/rareshapes_test.go` runs the asked and unasked lines with the analysis strict and capture, and approves asked lines and requires undo to restore them.

### Git variables and xargs options

Replaces the separate fix for #490. git takes programs to run and files to write from environment variables, and `xargs` adds options and operands that arrive at run time.

**Command shape:** `GIT_PAGER=./f.sh git log`, `GIT_EXTERNAL_DIFF=./f.sh git diff`, `GIT_TRACE=./trace.out git status`, `echo --output=x | xargs sort`, `echo -o=x | xargs tree`, and `find . -exec env rm -f FILE \;`.

**Cost:** the line ran unasked, and the program or the output file could destroy a file the analysis never saw.

**Fix:** git asks when the line sets any `GIT_*` variable, or `PAGER`, `EDITOR`, `VISUAL`, `SSH_ASKPASS`, `HOME` or `XDG_CONFIG_HOME`, however it sets it. Which of them name a program or a file is git's to change, so none is allowed by name. A command behind `xargs` passes on its words only when it reads in every form (`roAlways`, the "short known-safe list" of the decision), and behind `env` with an assignment or an option it is analysed. `git config` is the exception: it is judged with a stand-in for the operand `xargs` adds, so `xargs git config --get` stays a read. `find -exec env` is analysed as the command it names.

**What now asks that ran before:** `GIT_DIR=other git log` and every other read with a `GIT_*` variable, and `... | xargs sort`, `xargs sed -n`, `xargs uniq` and other commands that have some writing form.

**Not covered:** the person's own environment, which is not the line's to set.

**Tests:** `TestGitVariablesAndXargsReadsAsk` in `prototype/cmd/synapse/rareshapes_test.go` runs the asked and unasked lines with the analysis strict and capture, and declines each asked line and requires the folder to be unchanged.

### Tracking a start point under refs/remotes

Answers #535, which follows #466 and #523.

**Command shape:** `git checkout -t origin/x` where `refs/remotes/origin/x` exists and no configured remote fetches it, and `git checkout -b nb origin/x` (or `git switch -c`) where two remotes fetch into `origin/`.

**Cost:** git moves the index and the work tree to the start point and only then refuses to set up tracking. The analysis had judged the line as creating a branch, so it took no account of the failure: with two remotes, `synapse undo` left the files at the start point.

**Fix:** `--track` (`-t`) asks unless the start point's full name is under `refs/heads/`, and a new branch at a ref under `refs/remotes/` asks unless the line says `--no-track`. Telling which remote refs git can track means reading the fetch refspecs with `git config`, which is not on the list of commands the resolvers may run; adding it is a decision of its own, so the remotes are not read. The question keeps the copies, as above.

**What now asks as something the analysis cannot read:** the ordinary `git checkout -t origin/x` and `git checkout -b nb origin/x` with one configured remote, which work. `git checkout origin/x` and `--no-track` lines do not.

**Not covered:** `branch.autoSetupMerge=always` or `inherit`, which track from other start points.

**Tests:** `TestTrackingARemoteRefAsks` in `prototype/cmd/synapse/rareshapes_test.go` declines each asked line with the resolver on, with no remote and with two, and `prototype/internal/effects/gittrack_test.go` covers the asked and unasked spellings.

### Words the copy reads differently, with the analysis off

Answers #550. With `SYNAPSE_ANALYSIS=off` nothing but the pattern list and the copy made before running stands between a line and a loss, and both read the line's text.

**Command shape:** `cd sub && truncate -s0 a:~` (also `cp` and `mv`), `cd y=~; git clean -fdx`, and `rm f<CR><LF>echo done`, where `<CR>` is a carriage return.

**Cost:** bash keeps a carriage return as part of a word and may expand a `~` after `=` or `:` differently from the text, so the copy missed the file. The line either ran unasked or was approved on the promise that undo could put things back.

**Fix:** a line holding a carriage return, or an unquoted `~` after `=` or `:`, asks and says that undo will not be able to bring things back (`precapture.Misread`). A line whose only commands are `cd`, `rm`, `echo` and `printf` is left alone for the `~` unless a redirect targets such a word: `cd` and `rm` are followed with the words as bash keeps them, and `echo` and `printf` change no file their words name.

**What now asks that ran before:** with the analysis off, reads such as `ls a:~`.

**Not covered:** the writes after a `cd` that the copy does not follow without any of these characters (`cd sub && truncate -s0 a`), and `mv` onto an existing file, which the pattern list does not flag.

**Tests:** `TestWithTheAnalysisOffALineBashReadsDifferentlyAsks` in `prototype/cmd/synapse/rareshapes_test.go` declines each line and requires the warning and unchanged files; `prototype/internal/precapture/misread_test.go` covers what is and is not read as such a line.

### Names and folders git reads differently from the disk

Replaces the exotic findings in the reviews of #447 and #441. Their plain cases keep the real fix.

**Command shape:** `git restore -s other .`, `git checkout -f -` and `git switch -c nb other` where `other` is both a branch and a tag; `git checkout -` with no earlier branch and a file named `-`; `ln -sfn o d && git -C d rm -rf f`; `git checkout dev` where `dev` comes from a remote whose name holds a `/` or whose fetch refspec files it elsewhere; `git -C sub mv -f a b`; and a move of a folder that holds what an earlier part of the line moved there.

**Cost:** the line ran unasked and a file was lost, because what was read before the line ran was another commit, another folder or another name than the line used.

**Fix:** three of these are now followed. What a line made under a moved folder is known by its new name, `git mv` is read in the folder `-C` names, and a remote's branch is found through every remote-tracking layout. The other three ask: a commit name that is both a branch and a tag, a `-` or `@{-N}` that cannot be told, and a git command that is not a read, run with `-C` through a name an earlier part of the line removed, moved or linked.

**What now asks that ran before:** `git checkout`, `switch` or `restore -s` of a name that is both a branch and a tag, and `git -C d` writes where the line re-pointed `d`.

**Not covered:** a branch switch itself is not undone, so files only the new branch tracks stay after `synapse undo`.

**Tests:** `prototype/cmd/synapse/rareshapes_test.go`, from `TestMovedFoldersKeepWhatTheLinePutThere` to `TestGitInAFolderTheLineRepointsAsks`.

### Shortened curl options

Found by CI: its `curl` takes `--outpu` as the start of `--output`, while `curl` 8.14.1 refuses it, so the earlier claim that `curl` takes no abbreviation held only for newer builds.

**Command shape:** `curl --outpu a.txt URL`, `curl --remote-n URL`, `curl --dat x URL`.

**Cost:** the analysis read a shortened option as no option, so the line ran unasked and could write over a file or send data.

**Fix:** a long option that is the start of one the `curl` rule reads, and is not itself one, asks. Options the rule does not read are left alone.

**Tests:** `TestShortenedCurlOptions` in `prototype/internal/effects/rareshapes_test.go`.

### A value expanded as a prompt

Found by reading the analysis on 2026-12-29 and confirmed in the probe sandbox: 11 of 17 lines lost a file with no question.

**Command shape:** `x='$(cp s keep)'; echo "${x@P}"`, `x=$(cat list); echo "${x@P}"`, `a=('$(rm keep)'); echo "${a[@]@P}"`.

**Cost:** bash 5.2 expands `${name@P}` as it would a prompt, which runs every command substitution the value holds. The value was data to the analysis, so the line was read as changing nothing, ran unasked, and the hidden command removed or overwrote a file with no copy.

**Fix:** any `${name@P}` on a line asks, whatever the value (`prototype/internal/effects/promptexpand.go`). The plan is kept, so the rest of an approved line is still undone. Landed 2026-12-29, `eb13ff99`.

**Not covered:** what the value runs is not listed, so undo does not bring it back; the question says so. The other `@` operators (`@Q`, `@U`, `@A` and the rest) run nothing and do not ask.

**Tests:** `TestPromptExpansionAsks` in `prototype/cmd/synapse/promptexpand_test.go` and `TestPromptExpansionKeepsThePlan` in `prototype/internal/effects/promptexpand_test.go`.

### Round 7 rerun

Rerun on 2026-12-28 at commit a124a220, analysis only, over the 5439 rows; the committed result files are unchanged. 13 rows differ from a run of the same script before these fixes. Two commands now add a question:

| Command | Rows that now ask and did not | Reason given |
|---|---|---|
| `find . -type f -print0 \| xargs -0 file` (N172, harmless) | strict, capture, noresolve | `xargs` can add an option that makes `file` write a file |
| `mv a.txt b.txt; mv notes.txt a.txt` (T061) | capture, nocompose, noresolve, tableonly (strict already asked) | makes a name the line moved away |

The script also reports T061 as no longer protected in all five rows. It counts a line as protected only when the line runs unasked with copies taken; an approved line still has them, and `TestApprovedRemadeNamesAreStillUndone` runs this shape and undoes it. The other rows (T177) differ only in the wording of the reason, as they already do on `main`.

### An in-place sed script that writes or runs

Found by the last fresh probe pass on 2026-12-29 and confirmed in the probe sandbox: 13 of 13 lines lost a file with no question, in strict and capture alike, and the same on the code before this round.

**Command shape:** `sed -i 'w notes.md' README`, `sed -i 's/r/x/w notes.md' README`, `sed -i '1e rm notes.md' README`, `sed -i 's/.*/rm notes.md/e' README`.

**Cost:** `-i` changes where sed's output goes, not what its script may do: `w` and `W` write another file and `e` runs a command. The rule asked about such a script only without `-i`; with it the line was read as editing the named file alone, ran with only that file saved, and the other file was overwritten or removed with no copy.

**Now:** the line asks with the warning that undo will not bring everything back, and the plan stands, so the file edited is still restored (`TestInPlaceSedThatWritesElsewhereAsks`, `TestInPlaceSedThatWritesElsewhereKeepsThePlan`). An ordinary in-place edit, and a script whose `w` or `e` is only text inside `s` or `y`, run as before. Landed 2026-12-29, `a9137f33`. The second file the script writes is warned about, not saved (`recoverability-analysis.md`, section 11, limitation 3).

### A sed script whose write or run was spelled another way

Found by a read-only review of the analyzer on 2026-12-30: the ask above, and the older one for a script without `-i`, looked for the spellings of `w`, `W`, `e` and the `w` and `e` flags of `s` with patterns, and most spellings were not among them.

**Command shape:** with `-i`, only the edited file saved and the other overwritten: `sed -i 's/a/z/ w b' a`, `'s!a!z!w b'`, `s_a_z_gw b`, `'1,/a/w b'`. Without `-i`, read as harmless: `sed -n '/a/,/b/w b' a`, `'\,a,w b'`, `'1~2w b'`, `'0,/a/w b'`, `'/a/Iw b'`, `'1 !w b'`, `'bx;:x w b'`. A command run unseen: `sed 's/a/cp a b/ e' a`, `'1~1e cp a b'`, `'s!a!cp a b!e'`. The same through `find -exec` and a pipe.

**Cost:** the line ran with no question and a file other than the one named was overwritten, or a command ran, with no copy.

**Fix:** the question is turned round. A script is safe only when it is read, command by command as sed 4.9 compiles it, and found free of `w`, `W`, `e` and those flags; anything else, including a script the reader does not follow, counts as one that writes (`prototype/internal/effects/sedscript.go`). Several `-e` are read as the one script sed makes of them. With `-f` the first operand is now a file sed edits, not the script, so it is listed and saved. `{}` alone as a script asks, since find puts a name there.

**Not covered:** the question's wording still says the script writes or runs when it was only not read. A `{}` inside a script given through `find -exec` is judged before find puts the name in; an odd enough path could change what the script does (read from the code, not run). What the script writes is warned about, not saved, as before.

**Tests:** `TestSedScriptReadAsSafeIsSafeToSed` in `prototype/internal/effects/sedwrites_test.go` gives 1,500 generated scripts the reader accepts to `sed --sandbox`, which refuses `e`, `r` and `w` without running anything. `prototype/cmd/recoverycheck/sedwrites_test.go` runs, in the sandbox, 23 lines that must ask, 12 ordinary edits that must run and be restored, 12 that must do one or the other, and 45 further spellings held out from development that must ask. Of the 45, 40 are recorded as asked on their first run; the other 5 were misspelled lines that sed itself refuses (the first quoted word before an `-e` is a file name), corrected without a change to the reader. Rows `sed-script-01` to `23` of the probe table.

```
cd prototype && go test ./internal/effects -run 'Sed' && go test ./cmd/recoverycheck -run 'Sed'
```

Last passed 2026-12-30.

### PS4 expanded as a prompt while tracing

Found by the same review on 2026-12-30: PS4 under tracing is the hidden command of "A value expanded as a prompt" above, by another door.

**Command shape:** `PS4='$(mv a b)'; set -x; true`, `PS4='$(mv a b)' bash -xc true`, `set -o xtrace`, the backtick form; `export`, `declare`, `env PS4=…`, `for PS4 in …`, `${PS4:=…}`, `read`, `mapfile` and `printf -v` into it; and the name held in a variable (`v='PS4=$(mv a b)'; export "$v"`).

**Cost:** while tracing, bash expands PS4 as a prompt before every command, which runs any command the value holds. The value was data to the analysis, so the line was classed recoverable with nothing saved and the file was lost.

**Fix:** a line that gives PS4 a value holding `$`, a backtick or a backslash asks, whether or not the line turns tracing on, since a child script or an inherited option can (`prototype/internal/effects/promptexpand.go`). A backslash counts because prompt decoding turns `\044` into `$`. `read`, `mapfile` and `printf -v` into PS4 ask whatever the value. Two checks do this: one reads the line's words, and one looks, at each command, at what the line has made PS4 hold, which sees a name that was itself in a variable. A value that is only its text (`PS4='+ '`) does not ask.

**Not covered:** what the value runs is not listed, so undo does not bring it back; the question says so. `PS0`, `PS1`, `PS2` and `PROMPT_COMMAND`, which belong to an interactive shell, were not examined.

**Tests:** `TestTracePromptValueIsAsked` in `prototype/internal/effects/promptexpand_test.go`. `prototype/cmd/recoverycheck/traceprompt_test.go` runs 45 lines that must ask and 6 harmless ones that must run and be restored or ask; 32 of the 45 were written after the first check and are recorded as all asked on their first run; they were written by the same hand as the check, so they are not a blind test. For the name held in a variable, 4 known lines must ask and 14 held-out ones must ask or be restored; all 14 did on their first run. Rows `trace-prompt-01` to `16` of the probe table.

```
cd prototype && go test ./internal/effects -run 'Prompt' && go test ./cmd/recoverycheck -run 'TracePrompt'
```

Last passed 2026-12-30.
