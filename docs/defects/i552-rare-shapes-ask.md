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
  - [Round 7 rerun](#round-7-rerun)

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
