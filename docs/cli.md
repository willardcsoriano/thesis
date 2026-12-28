## Overview

`synapse`'s command line is the system's contract, and every other interface sits on top of it. Scripts, agents, the study harnesses, the bootable image's boot test, and the TUI all drive the same loop, so this page states what the CLI accepts, what it writes where, and what each exit code means. Free text becomes a task only after `run` or `--`; anything else the parser does not recognise exits 2 without contacting the model (D48). Prompts and diagnostics go to stderr, results to stdout, and `run --json` turns the loop's events into JSON Lines that end with the task's outcome. The help text below is checked against the program by a test, and the guarantees are tested end to end against a scripted fake model.

## Table of Contents

- [Overview](#overview)
- [Help text](#help-text)
- [Guarantees](#guarantees)
- [The `--json` stream](#the---json-stream)
- [Study capture](#study-capture)
- [Known limits](#known-limits)

## Help text

This is `synapse help`, verbatim. `TestCLIDocMatchesHelp` fails when the two differ; after changing the help, paste the new output here.

<!-- help:begin -->
```
synapse turns a request in plain language into shell commands, runs the
ones it can undo, and asks before anything it cannot.

Usage:
  synapse run [--json] <task...>   run one task, e.g. synapse run "list the files here"
  synapse -- <task...>             same, for a task that starts with "-"
  synapse repl                     read tasks line by line, with memory of earlier ones
  synapse scratch                  read tasks line by line, without memory
  synapse tui [scratch]            the full-screen interface (scratch: without memory)
  synapse undo                     undo the most recent recorded command
  synapse demo                     propose commands for a built-in sample suite; runs nothing
  synapse help                     this text
  synapse version                  the build's version

run reads confirmations from stdin; answer y to approve. Anything else, or a
closed stdin, declines, so nothing unrecoverable runs unattended. Opening an
app, file, folder or web address also asks, and only a person at a terminal
can answer that: with stdin from a pipe or a file, it opens nothing (exit 3).
Prompts and diagnostics go to stderr; stdout carries only results.

What is not a task for this machine (small talk, a question about synapse, how
to do something in Linux) gets a short reply from a chat character on the same
local model, printed as one line starting "chat:" (in --json, an answer event
with "source":"chat"). The chat cannot run or open anything and nothing it
says is run; the task ends unsupported (exit 4).

--json writes one JSON object per line to stdout: command, result, answer,
notice, problem, note, approval, and open events, then a final
{"type":"end","outcome":...,"exit_code":...}.

Exit codes:
  0    done
  1    failed: a command could not run or kept failing, or undo failed
  2    the command line or environment was not accepted; nothing ran
  3    a confirmation was declined, or no one was there to answer it
  4    no command fits the request (a chat reply may answer it); nothing ran
  5    the step limit was reached before the task finished
  6    the model backend could not be reached or did not answer
  7    done, but a step could not be recorded for undo, so it cannot be undone
  8    asked to open something with no display to open it on; nothing was started
  129  stopped by a hang-up (SIGHUP)
  130  interrupted (Ctrl+C)
  143  stopped by SIGTERM, as timeout and supervisors send

Environment:
  SYNAPSE_MODEL         Ollama model to use; unset, qwen2.5-coder:14b with 15 GiB of memory and 8 cores, if installed, else qwen2.5-coder:3b
  SYNAPSE_OLLAMA        Ollama endpoint (default http://localhost:11434)
  SYNAPSE_NUM_CTX       model context window, in tokens (at least 4096) (default 8192)
  SYNAPSE_KEEP_ALIVE    how long Ollama keeps the model loaded ("10m", seconds, or -1 for always) (default 30m)
  SYNAPSE_ANALYSIS      effect analysis: strict, capture, or off (default strict)
  SYNAPSE_RESOLVE       resolve run-time targets: auto (only in a sandbox), always, or never (default auto)
  SYNAPSE_SESSION_LOG   study telemetry log path; requires SYNAPSE_PARTICIPANT
  SYNAPSE_PARTICIPANT   participant ID written into the study log
  SYNAPSE_TASK_ID       study task ID for the events that follow
  SYNAPSE_STUDY_DIR     study capture folder: the current folder is copied there before each command; requires SYNAPSE_SESSION_LOG
  SYNAPSE_AIDS          harness aids to use, for experiments: all, none, or a list of peek,tools,refs,lint,literal (default all)
```
<!-- help:end -->

## Guarantees

| Guarantee | Enforced by |
|---|---|
| A command line the parser does not accept never contacts the model, exits 2, and writes usage to stderr | `TestParseArgsRefuses`, `TestRefusedCommandLinesNeverReachTheModel` |
| A declined confirmation exits 3; only `y` or `yes` approves; a closed stdin declines | `TestExitCodeDeclinedWhenStdinIsClosed`, `TestOnlyAnExplicitYesApproves` |
| Each exit code comes from the task's recorded outcome, the same value the study log's `task_end` holds | `exitCodeFor` in `cmd/synapse/outcome.go`; the `TestExitCode*` tests |
| stdout carries only results; the model banner, step-time notice and prompts go to stderr | `TestStdoutCarriesOnlyResults` |
| The model is chosen at each start from the machine (D58): `qwen2.5-coder:14b` with 15 GiB of installed memory and 8 cores when Ollama has it, else `qwen2.5-coder:3b`; `SYNAPSE_MODEL` always wins. The stderr line `model: NAME (REASON)` names the model every request uses and why; help, version and undo choose none and never contact Ollama | `TestChooseModel`, `TestTheModelLineNamesTheModelUsedAndWhy`, `TestCommandsWithoutTheModelNeverAskOllama` |
| Every `--json` line parses, and the last is `end` with the outcome and the same exit code the process returns | `TestJSONStreamEndsWithTheProcessOutcome`, `TestJSONWhenTheModelIsUnreachable` |
| Ctrl+C stops the running command, or ends a wait at a confirmation prompt at once, records the outcome, and exits 130; nothing waiting for approval runs | `TestInterruptStopsTheTaskAndExits130`, `TestInterruptAtAConfirmationPromptExitsAtOnce`, `TestDoubleInterruptEndsPromptly` |
| In `repl` and `scratch`, Ctrl+C at a prompt cancels only that task, and the next line typed reaches the session as a new task | `TestRunREPLInterruptAtAConfirmationPromptIsImmediate`, `TestLineSourceCancelledWaitDoesNotLoseTheLine` |
| A set but invalid `SYNAPSE_*` value exits 2 before the model is contacted; `undo` ignores model settings | `TestInvalidConfigurationIsRefusedBeforeTheModel`, `TestUndoIgnoresModelConfiguration` |
| Losing stdout (`synapse run … \| head -1`) stops the task at the next step boundary with exit 130, never between running a command and journaling its undo; the commands synapse runs still get the default SIGPIPE | `TestStdoutClosedEarlyNeverLeavesAStepUnjournaled`, `TestCommandsStillGetTheDefaultSIGPIPE` |
| A command's output costs bounded memory: synapse keeps the first and last 512 KiB of each stream and says how many bytes it left out | `TestHugeCommandOutputIsBounded`, `TestRunCappedBoundsOutput` |
| Text mode and the TUI show a command's terminal control sequences and Unicode bidirectional controls (U+061C, U+200E, U+200F, U+202A to U+202E, U+2066 to U+2069) instead of obeying them; `--json` keeps them raw, control characters escaped by the JSON encoder (bytes that are not valid UTF-8 become U+FFFD there, because JSON strings are UTF-8). Text mode does this whether or not the output is a terminal, so redirected or piped text carries the same escapes, including for U+061C, U+200E and U+200F in ordinary Arabic and Hebrew text; a script that needs the exact bytes uses `--json`. The TUI input box shows a pasted control the same way and sends the task as typed; `synapse demo` shows them in the commands it prints | `TestDemoShowsControlsInTheCommand`, `TestTUIInputBoxShowsPastedBidiControls`, `TestTextModeNeutralisesTerminalEscapes`, `TestTUIShowsControlSequencesInsteadOfObeyingThem`, `TestTextModeShowsBidiControls`, `TestTUIShowsBidiControls` |
| A file name from the file system is shown on one line in the approval, in `synapse open`'s notices and in every undo listing, with a line break, carriage return, tab, U+2028 and U+2029 written as `\n`, `\r`, `\t`, `\u2028` and `\u2029` and other controls as in the row above, so the text after a break cannot pass for the program's words. A backslash is not doubled, and the `error:` lines printed after an undo's yes are not escaped this way | `TestApprovalNamesAFileOnOneLine`, `TestUndoListingShowsANameOnOneLine`, `TestEveryEventTextKeepsAFileNameOnOneLine`, `TestName` |
| Concurrent synapse processes share the undo journal without losing, tearing, or double-applying an entry; an undo whose entry changed while it was being confirmed does nothing and says so | `TestConcurrentRunsShareTheJournalSafely`, `TestConcurrentUndosNeverApplyOrLoseAnEntryTwice`, `internal/undo/journal_test.go` |
| An unreadable journal line (an append cut off by a crash) is kept and skipped with a warning, so the rest of the journal still undoes | `TestCorruptJournalLineDoesNotDisableUndo` |
| Whatever the model replies (empty, not JSON, a dropped connection, an HTTP error, a huge or multi-line command), the run ends with a defined exit code and a valid `--json` stream, and nothing unapproved is deleted | `TestHostileModelReplies` |
| A panic inside the analysis fails closed: the command asks | `TestAnalysisPanicFailsClosed` |
| Undo never destroys what is there now: before it removes, overwrites or restores into a path, the current version goes to synapse's trash, and the plan shown before confirming says so in plain words; uncommitted git changes are stashed first | `undo_safety_test.go`, `internal/undo/safely.go` |
| Undo asks before reverting a step done in another folder or session, naming which; with no terminal it undoes nothing, keeps the entry and exits 3; an unknown folder or session counts as another (D56) | `TestAScriptedYesDoesNotUndoAStepFromAnotherFolder`, `TestAScriptedYesDoesNotUndoAStepFromAnotherSession`, `TestAnEntryWithNoRecordedSessionCountsAsAnotherSession`, `TestAPersonIsAskedAboutAStepFromAnotherFolderAndTheAnswerHolds` |
| A failed command's planned creations are not journaled, and a new journal entry after a crash-torn line starts on its own line | `TestAFailedCreationIsNotJournaledAsACreation`, `TestAppendAfterATornLineStartsANewLine` |
| SIGTERM and SIGHUP stop a run like Ctrl+C: what ran is journaled, the stream ends with `end`, and the exit code is 143 or 129 | `TestTermAndHangupJournalWhatRanAndExitCleanly` |
| SIGTERM and SIGHUP also end a `repl`, `scratch` or TUI session: the running command is stopped and journaled, a waiting confirmation is declined, and the exit code is 143 or 129, also when the last input line had no newline and was still being run. A SIGINT sent to the TUI process ends it too, with 130; Ctrl+C typed there is a keypress, which cancels the task, or quits at an idle prompt with 0. A SIGHUP that was already ignored when synapse started (`nohup synapse repl`) stays ignored: `nohup` asked for that, so only SIGTERM ends the session | `TestEndSignalStopsTheCommandInASession`, `TestEndSignalStopsTheCommandInTheTUI`, `TestEndSignalEndsAnIdleSession`, `TestEndingTheSessionDeclinesAPendingConfirmation`, `TestEndSignalDuringALastLineWithNoNewlineStillSetsTheExitCode`, `TestHangupStaysIgnoredUnderNohup` |
| Stopping a command, by a signal or a time limit, stops its child processes too. A process that has already detached from it (a daemon, or a background job whose shell has exited) goes on. So do the processes a `sudo` command started: they run as root, which synapse cannot signal. Finding the children is limited to one second, so a process that keeps forking faster than it can be stopped does not hold synapse up: what was found by then is killed and synapse returns. When the stopped command had turned the terminal's echo off (`read -s` on `/dev/tty`), the terminal's settings are put back | `TestCancelStopsTheWholeProcessTree`, `TestKillTreeReturnsWhileAChildKeepsForking`, `TestKilledReadDashSDoesNotLeaveEchoOff` |
| What was saved before a command ran is in the undo history before it starts, so a command cut off by a hang-up or a kill can still be undone; `undo` leaves out moves and creations that did not happen, never resets git history, and says the step did not finish; it is refused while the command is still running. Saved contents and metadata are put back even if the command had not reached them, which reverts a later change to those files. Not covered: a step the analysis did not decide completely (or with it off) that saves no copy and relies on the before-and-after folder listing | `TestUndoAfterSynapseIsEndedDuringACommand`, `TestJournalHoldsTheEntryWhileTheCommandRuns`, `TestNoEntryForACommandThatDidNotStart`, `internal/undo/pending_test.go` |
| stdin is read only when a prompt asks, a line is capped at 64 KiB, and endless input declines in bounded memory | `TestEndlessStdinIsBoundedAndDeclines`, `stdin_test.go` |
| Every confirmation says, in plain words, what the command does and whether undo can take it back, and the undo sentence follows the capture exactly; text mode, `--json` and the TUI show the same message | `TestConsentForADeletionIsPlainAndTrue`, `consent.go` |
| A command that uses administrator rights or reaches the network always asks, and says undo cannot take it back | `TestNetworkAndAdministratorCommandsAlwaysAsk`, `TestDetectRiskExtras` |
| A command that failed, followed by the model giving up, exits 1 (`gave_up`), not 4; a deleted working folder stops with a plain explanation | `TestGivingUpAfterAFailedCommandIsAFailure`, `TestDeletedWorkingFolderIsReported` |
| Session chrome (banner, `> `, prompts) goes to stderr; with piped input a confirmation declines without consuming the next task; "undo" typed in a session runs undo | `TestPipedREPLNeverSwallowsTheNextTask`, `TestUndoTypedInASessionRunsUndo` |
| A model reply cut off by the token cap is never parsed or run | `TestACutOffModelReplyIsNeverRun` |
| Results that cannot be written to stdout exit 1 with a diagnostic | `TestUnwritableStdoutIsAFailure` |
| A write through a symlink is undone in the file it reached, and the link is restored | `TestUndoThroughASymlinkRestoresTheTargetAndTheLink` |
| A command whose promised copy cannot be saved does not run (`capture_failed`); a command that changes synapse's own history or trash (`~/.synapse`) always asks and says undo cannot take it back | `TestACommandWhoseCopyFailsDoesNotRun`, `TestCommandsOnSynapsesOwnStateAskAndWarn` |
| After a yes, the command is checked again; if the folder changed while the person was deciding, it says so and asks again | `TestAChangeWhileDecidingIsAskedAgain` |
| When the undo history cannot be written, every command that changes files asks, saying undo is unavailable | `TestUnwritableJournalMakesChangesAsk` |
| Undo checks every saved copy exists before changing anything, stashes git edits before setting anything aside, and clears files added inside folders the command made; a step with nothing restorable is reported and dropped | `TestUndoWithAMissingCopyChangesNothing`, `TestUndoOfAGitResetStashesOnlyRealEdits`, `TestUndoOfACreatedFolderWithAddedFilesFinishes`, `TestUndoPlanSaysWhereAndWhetherAnythingCanComeBack` |
| A password in `SYNAPSE_OLLAMA` is never printed; numeric `SYNAPSE_KEEP_ALIVE` reaches Ollama as a number | `TestEndpointPasswordIsNeverPrinted`, `TestKeepAliveIsSentInTheTypeOllamaAccepts` |
| What a command was expected to create or move but did not is not journaled, so undo never reports a phantom "move back" as complete | `TestAFailedMoveLeavesNoPhantomUndo` |
| A command that empties a file it reads (`sort f > f`) asks with a plain warning, and a run that leaves a file empty says so and how to undo it | `TestSelfTruncationIsWarnedBeforeAndAfter` |
| Appends are described as adding, links are named with what they reach, and a URL or socket library inside an interpreter one-liner counts as network | `TestConsentNamesAppendsLinksAndEmbeddedNetwork` |
| A step that ran but could not be recorded for undo ends the task as `not_undoable` (exit 7: neither a failure nor a clean success), not `complete`; a study log that stops accepting events is reported once on stderr | `TestAStepThatCouldNotBeJournaledIsNotComplete`, `TestWriteFailureIsReportedOnce` |
| The help documents every variable and exit code the program has | `TestHelpDocumentsEveryVariableAndExitCode`; the environment section is printed from `envVars` |
| The model's `open` action, once a person says yes, starts an app, file, folder or web address detached (its own session, no step timeout) and ends the task as `opened` (exit 0) with one `approval` and one `open` event and no further model call; the app outlives synapse | `TestOpenActionStartsTheAppAndEndsTheTaskWithoutAnotherModelCall`, `TestRunOpensDetachedAndTheAppOutlivesSynapse`, `TestOpenedProcessIsDetachedAndSurvivesCancel` |
| A run command that is only a launch (`xdg-open X`, `gtk-launch X`, `gio open X`, a bare GUI program) is opened instead of run, and asks like any open; anything with options, pipes, redirects or expansions stays a command | `TestLaunchShapedRunCommandsBecomeOpens`, `TestOnlyPlainLaunchesAreNormalised` |
| Every open asks first, showing the exact command it will run (the launcher's path, then its argument), and nothing starts without a person's yes; with no one at a terminal (input from a pipe or a file, a REPL fed by a pipe) nothing opens and the task ends `declined` (exit 3) with the reason, whatever the input says. The yes is consent to opening that target at all, not proof of which program will handle it: of the ways a user-writable file can redirect the launcher, only a launcher found earlier on `PATH` shows in the command, while a desktop entry that takes the app's ID, a `mimeapps.list` handler or a D-Bus service file leaves the command identical (D54, #261). Only a run command that is a plain launch is turned into an open; one written any other way (`env xdg-open X`, `/usr/bin/xdg-open X`, `nohup mousepad &`) is an ordinary command, asked about or not by the same rules as any other, so a piped `y` can approve it | `TestWithoutAYesNoHijackedOpenRunsAnything`, `TestWithAYesTheShownCommandIsWhatRan`, `TestAPipedYesOpensNothing`, `TestTheTUIAsksBeforeAnOpenAndOpensOnAYes` |
| A target that is refused or not found is never offered for a yes, and no target reaches a shell or a launcher as anything but one literal argument; executables, `.desktop` files and schemes other than http, https and mailto are refused | `TestHostileTargetsAreNeverRunAndNeverAsk`, `TestFilesThatCouldRunAreRefused`, `TestHostileTargetsNeverRunAnything` |
| An app name that matches several apps ends as `ambiguous` (exit 1) listing at most five; an unknown name, a missing path or a failed launcher is a failed step the model can answer, and a repeat of it stops the task | `TestAmbiguousNameListsAtMostFiveAndStartsNothing`, `TestUnknownAppIsAFailedStepAndTheModelCanTryAnotherName`, `TestRepeatedOpenStopsAtOnceAndStartsNothing` |
| With neither `DISPLAY` nor `WAYLAND_DISPLAY` an open starts nothing; it is fed back as a failed step, and a task that cannot go on without the screen exits 8 (`no_display`) while one the model finishes with a command ends normally | `TestRunWithoutADisplayExitsWithItsOwnCode`, `TestRunWithoutADisplayAfterTheModelRetriesExitsEight`, `TestNoDisplayEndingsAreNoDisplay`, `TestNoDisplayOpenIsNotTheCauseOfALaterStepLimit`, `TestRepeatedFailureAfterANoDisplayOpenIsStillRepeatedFailure`, `TestNoDisplayOpenIsFedBackAndTheModelCanRecoverWithACommand` |
| A request the model finds no command for at its first step is answered by the chat character (D31), shown as the answer, and ends `unsupported` (exit 4); nothing the chat says is run, opened, asked about, journaled or kept in memory, and with no chat reply, or one cut off at its token cap, the fixed text is shown instead. The reply is marked: `"source":"chat"` in `--json`, one line starting `chat:` in text. It is recorded in the study log. A cancel while the chat answers is `interrupted`. A task that stops midway is not chat | `TestRunJSONGivesTheChatReplyAsOneMarkedAnswer`, `TestWhatIsNotATaskIsAnsweredByTheChatCharacter`, `TestTheChatReplyIsOneLabelledLineInTextMode`, `TestNothingTheChatSaysRunsOrOpens`, `TestAChatReplyIsNotKeptInTheSession`, `TestUnsupportedAfterAStepIsNotChat`, `TestNoChatReplyFallsBackToTheFixedText`, `TestAChatReplyCutOffByItsCapIsNoReply`, `TestACancelDuringTheChatIsAnInterrupt`, `TestTheChatReplyIsInTheStudyLog`, `TestTheChatCannotReachAnythingThatActs`, `TestTheChatImportsOnlyWhatItNeeds` |
| With `SYNAPSE_STUDY_DIR` set, the working folder is copied before every command the loop runs or asks about, declined ones too, and a command whose folder cannot be copied does not run (`capture_failed`); a study folder inside the folder being copied is refused; unset, the study log is unchanged | `TestStudyCaptureSnapshotsTheFolderAsItWasBeforeEachCommand`, `TestStudyCaptureSnapshotsADeclinedCommandAndKeepsCounting`, `TestStudyCaptureFailureStopsTheCommand`, `TestStudyFolderInsideTheWorkingFolderIsRefused`, `TestStudyDirWithoutASessionLogIsRefused`, `TestWithoutStudyDirTheLogIsUnchanged` |

The end-to-end tests run the real `main` (the test binary re-executes itself) against a fake Ollama, with the shipped default analysis (strict), and observe exit codes, both streams, and the files left behind.

## The `--json` stream

One object per line on stdout. `type` is always present; the other fields appear where that type sets them.

| `type` | Fields | Meaning |
|---|---|---|
| `command` | `step`, `command`, `tokens`, `latency_ms` | the model chose a command; it has not been checked or run yet |
| `approval` | `step`, `command`, `text` | the command needs confirmation; the prompt is read from stdin next. For an open, `command` is the launcher command that will run |
| `result` | `step`, `command`, `stdout`, `stderr`, `exit_code`, `timed_out`, `not_run` | what the command did; `exit_code` is always present, including 0 |
| `open` | `step`, `command`, `text` | something was opened and the task is over; `command` is what was asked for, `text` says what opened ("Opened Mousepad."); no `result` follows |
| `answer` | `text`, `source` | the plain-language reply to the task; `source` is `chat` when it is the chat character's reply, given when the task ends `unsupported` at its first step, which no command stands behind, and absent otherwise |
| `notice` | `text` | something to read now |
| `problem` | `text`, `detail` | something went wrong: plain words, then the technical cause |
| `note` | `text` | bookkeeping, such as memory being condensed |
| `end` | `outcome`, `exit_code` | always last |

An open step is a step like any other, so in `command` and `result` events, the plain `step N:` line and the study log its `command` is the target with the fixed prefix `OPEN ` (`OPEN firefox`, `OPEN ~/notes.txt`). The prefix is upper case so it cannot be mistaken for a shell command, and it is stable: a consumer may match on it. The `open` event itself carries the bare target in `command`.

`outcome` is one of `complete`, `nothing_to_do`, `declined`, `unsupported`, `step_limit`, `propose_error`, `execution_error`, `repeated_failure`, `repeated_success`, `reversed_step`, `opened`, `ambiguous`, `no_display`, `gave_up`, `capture_failed` (the copy undo needs could not be saved, so the command did not run), `not_undoable` (the task ran, but a step could not be recorded for undo), `no_working_directory`, `interrupted`, `model_unavailable` (the pre-flight check failed before a task started), or `incomplete` (a bug if ever seen). `repeated_success` exits 0 like `complete`: the model proposed the command it had just run instead of saying it was done, so it was not run again and the task was answered from what had run. It is kept apart so a study never counts it as a task the model finished. `reversed_step` is the same for a proposed command that would only move back what the step before it had moved. `gave_up` is a command that failed with no other to try (exit 1). `step_limit` is a task that used every step without being reported finished (exit 5), whatever its last step did: when that step worked, the `problem` record's text says what it showed instead of reading as a failure, but the outcome and the `detail` stay the same. `opened` is a request to open an app, file, folder or web address (D54) that was started detached; it exits 0 and ends the task with no further model call. `ambiguous` is an app name that matched several installed apps, so none was opened and the candidates were listed (exit 1). `no_display` is an open with neither `DISPLAY` nor `WAYLAND_DISPLAY` set; nothing is started and the exit code is 8. The open is first fed back to the model as a failed step (no screen here; contents can be shown with a command), so the task can still finish normally if the model recovers with a command that completes it; it ends as `no_display` when the open is the newest step and the model then gives up, repeats that open, says done with nothing shown, or runs out of steps. Once any later step has succeeded or failed for its own reason, the open is not the cause: the task ends as it otherwise would (`step_limit`, `repeated_failure`, `gave_up`). A bare program name is taken for an open only when a display is present. The wire names of the event types live in `internal/loopevent` and do not depend on the order of its constants. The reply is generated as a stream, but `--json` writes only the `answer` record that carries all of it: the pieces (`answer_part` in `internal/loopevent`, which the TUI draws as they arrive) are left out, so a script never reads half a reply. A reply that breaks off writes no `answer` record, as when it failed before streaming.

## Study capture

`SYNAPSE_STUDY_DIR=<dir>` records what is needed to replay and score every command afterwards. It needs `SYNAPSE_SESSION_LOG` and `SYNAPSE_PARTICIPANT`, and `<dir>` must be an existing folder outside the one the session works in.

- Before each command is run or asked about, the working folder is copied to `<dir>/snapshots/<seq>/` (`0001`, `0002`, …) with `cp -a`, which keeps modes, symlinks and modification times. Numbering continues across sessions that share `<dir>`.
- The log gains a `request` event (field `request`, the text typed), before the task's commands.
- `command_issued` gains `snapshot` (the `<seq>`), `cwd`, and, when the analysis is on, `verdict`, `confident`, `reasons` and `capture_plan` (a list of `mechanism`, `path`, `bytes`, `inverse`, `sudo`). An absent `reasons` or `capture_plan` beside a `verdict` is an empty one.
- A `command_issued` without `snapshot` is a proposal that was neither run nor asked about (`DONE`, a refused or unrunnable command), or one whose copy failed. There is nothing to score.

The snapshots are copies of the working folder, so run the study in a prepared folder that holds no personal files.

## Known limits

- With `SYNAPSE_ANALYSIS=off`, the list alone decides, so a quoted `>` (as in `printf 'a>b'`) asks. With the analysis on, it runs (D49; `TestGateClearsOnlyTheListsTextScans`).
- With `SYNAPSE_ANALYSIS=off`, a line that could write, move or delete asks, with the warning that undo will not bring the files back, unless it is a plain shape the off mode is known to save completely: one overwriting command with plain-word targets, nothing else on the line that writes or moves, and a copy that `precapture` shows it made of every target. Any other spelling asks (D34, #612; `TestOffUnknownLinesAskWithTheWarningOrAreUndone`, `TestOffPlainShapesStillSaveAndRestore`, `TestOffReadingAndAddingLinesAreNotAsked`, `TestKnownPlainShapes`). `strict` and `capture` are unchanged.
- A confirmation prompt waits on stdin. An agent that never answers waits, one that closes stdin gets a decline, and a final `y` without a newline counts as an answer.
