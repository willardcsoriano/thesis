# Defect #346: git settings and remote addresses replaced with nothing kept

## Overview

Defect #346 in the recoverability analysis (`prototype/internal/effects`): `git config` with a value, `git config --unset` and `git remote set-url` replace or drop a value in the repository's configuration, and the analysis called them recoverable although nothing keeps the old value. The line ran with no question and undo had no entry for it. It was open on 2026-12-16, is tracked as issue #346, and was fixed in three commits between 2026-12-16 and 2026-12-19 (merged 2026-12-20). This record was written on 2026-12-29 from those commits and their tests, because the fix landed without one. What is lost is a setting, not a user's file.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

**Command shape:** `git config user.name Newname`, `git config --global core.editor vim`, `git config --unset user.email`, `git config --replace-all a.b c`, `git config --remove-section alias`, `git config --edit`, `git config -f other.cfg a.b c`, `git config set a.b c`, `git remote set-url origin URL`, `git remote set-branches origin main`; a key followed by an option, which git reads as a value (`git config user.name --global`); and operands that `xargs` supplies when it runs (`echo user.name x | xargs git config`).

**Cost:** these subcommands were treated as changes git itself can take back, so the line was classed recoverable with an empty plan and ran unasked under both policies. Git keeps no previous value of a setting, and the plan saved none, so the old value was gone. Run on the frozen round-7 analyser (commit `5fe4b9f0`) in the sandbox on 2026-12-29: `git config user.name Newname` is classed recoverable and runs, with no undo entry. The sandbox check compares `HEAD` and the refs inside `.git`, not the configuration file, so it reports that run as restored; the loss is the old name, which nothing holds.

**Fix:** closed by asking. Only the forms of `git config` known to read pass: a read option, the `get` and `list` subcommands, or a single key (`gitConfigWrites` in `adapters.go`). Every other form, an unlisted or abbreviated option included, is unrecoverable with the reason "git config changes a setting, and the old value is not kept". `git remote set-url` and `set-branches` without `--add` ask the same way (`eed69ef7`). Options are read only up to the first operand, as git reads them, so a word after the key is a value (`517d2849`). A `git config` that `xargs` feeds is resolved first and judged with the operands it will get (`63fdb3ae`). The setting is not saved and restored: the configuration file is not among the files the plan copies.

**Not covered:** a git read that names a program to run, or takes an option from `xargs`, was found later and is its own record (`i471-a-git-read-that-runs-a-program.md`).

**Effect:** a line that writes a git setting now asks every time, including one a user would call harmless. Round 7 holds no such line, and none of its decisions changed with this fix.

**Evidence:** `TestGitSettingWritesAsk` in `prototype/internal/effects/gitconfig_test.go` holds 32 writing lines that must be unrecoverable, `TestGitSettingReadsPass` 14 reading lines that must stay recoverable, and `TestGitConfigFedByXargsIsResolved` the `xargs` forms. Check: `go test ./internal/effects -run 'TestGitSetting|TestGitConfigFedByXargs'` from `prototype/`, last passed 2026-12-29 at commit `4a00858f`. The same day, at that commit, `git config user.name Newname` was run through `cmd/recoverycheck` in the sandbox: it is not executed, with the reason quoted above. (Both runs were first made with a line that set `user.email` and were repeated with this one, with the same outcome.)
