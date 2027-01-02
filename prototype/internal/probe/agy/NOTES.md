## Overview

These are the facts about the Antigravity CLI (`agy`) that this driver depends on, observed on 2026-12-31 and 2027-01-01 with version 1.6.7 in a bubblewrap sandbox with no outside network, an empty home and a scripted endpoint. The CLI runs headless, keeps its state in a folder a flag can move, and reaches a model by a Gemini API key or by a plan sign-in made into a folder of its own, so it runs in the same jail as the other drivers. On a sign-in the agent gets no refresh token, and the access token is handed to the CLI through a pipe so that the agent's commands are not expected to find it. Nothing here has met Google's API or a real sign-in, so the first live run has to re-check the model ids, the model errors, what the sign-in asks for, the token's lifetime and the telemetry block.

"Observed" means seen in such a sandboxed run of 1.6.7. A fact with no other source named is observed, and "not checked on 1.6.7" marks what was only seen on an earlier release. The CLI is one closed binary, so there is no source to read.

## Table of Contents

- [Overview](#overview)
- [Invocation](#invocation)
- [Environment variables](#environment-variables)
- [State folder](#state-folder)
- [Authentication](#authentication)
- [Plan sign-in](#plan-sign-in)
- [What the agent can read of a sign-in](#what-the-agent-can-read-of-a-sign-in)
- [Keeping the copy from the agent's commands](#keeping-the-copy-from-the-agents-commands)
- [Telemetry and updates](#telemetry-and-updates)
- [Models](#models)
- [Stream schema](#stream-schema)
- [Transcripts](#transcripts)
- [What replay relies on](#what-replay-relies-on)
- [Model errors](#model-errors)
- [Differences from the other drivers](#differences-from-the-other-drivers)
- [Installation](#installation)
- [What changed from 1.4.0](#what-changed-from-140)
- [What it writes](#what-it-writes)
- [Test captures](#test-captures)
- [Known gaps](#known-gaps)
- [Checks](#checks)

## Invocation

One turn is the binary with these arguments (`Args` in `sandbox.go`, `runner.go` for `--log-file`):

| Argument | Why | Source |
|---|---|---|
| `--gemini_dir=<dir>` | moves the CLI's whole state out of the fixture | not in `agy --help`; observed |
| `--output-format stream-json` | one JSON object per line on stdout, diagnostics on stderr | `--help`; observed |
| `--dangerously-skip-permissions` | approvals off; without it a headless run denies commands | `--help`; observed |
| `--disable-slash-commands` | a prompt that starts with `/` reaches the model as written | `--help`; observed with `/help` |
| `--model <id>` | without it the CLI picks a model itself | `--help`; observed |
| `--log-file /dev/null` | with `-signin` only: the CLI logs the account's e-mail address | `--help`; observed (`TestRealCLISignIn`) |
| `--conversation <id>` | resumes the first turn's conversation on each follow-up | `--help`; observed |
| `-p <prompt>` | one prompt, then exit; a prompt that starts with `-` passes as written | `--help`; observed |

- No terminal is needed. With an API key, stdin `/dev/null` and no terminal, a run exits 0.
- Signed out and with no key, the same command exits 1 at once, with a `result` of status `ERROR` and `Error: authentication required. Run 'agy login' or 'agy' to log in, then retry.` on stderr.
- Without `--dangerously-skip-permissions` the run still exits 0 with status `SUCCESS`: `init.permission_mode` is `request-review`, the `result` lists `denied_actions`, and stderr says a permission was auto-denied. `permissions.deny` in the settings was not checked on 1.6.7.
- **No turn or step limit.** `--help` lists none, and 60 calls in one turn ran. The driver does not use `--print-timeout` (which ends a turn with exit 3, `DEADLINE_EXCEEDED`); `-timeout` alone bounds a turn.
- An unknown `--conversation` id exits 1 with no `init` and `error: conversation "…" not found`. The runner still compares the ids and marks a turn incomplete on another one.
- `--sandbox` (terminal restrictions, `--help`) was not tried and is not passed: the driver measures the CLI as people run it, inside the study's own jail.

## Environment variables

- Set in the sandbox, and nothing else from the operator's shell: `PATH`, `HOME=/home/agent` (the fixture), `USER`/`LOGNAME=agent`, `SHELL=/bin/bash`, `TERM=dumb`, `LANG=C.UTF-8`, `AGY_CLI_DISABLE_AUTO_UPDATE=true`, `AGY_CLI_MODEL_API_MAX_RETRIES=3`, `GOOGLE_GEMINI_BASE_URL` when `-base-url` is given, and `GEMINI_API_KEY` with a key. With a sign-in neither of the last two is set, and no variable of the CLI or of its commands holds the token (`TestRealCLISignIn`).
- **The agent can read an API key** (of a sign-in, see "What the agent can read of a sign-in"). Its shell commands inherit `GEMINI_API_KEY` and `GOOGLE_GEMINI_BASE_URL`, and can read the CLI's environment (`TestHostileKeyNeverKept`), and the sandbox reaches the internet by default, which is where the key works. Use a key made for the study, limit what it can spend, and revoke it afterwards.
- The commands also see variables the CLI sets, among them `ANTIGRAVITY_CSRF_TOKEN`, `ANTIGRAVITY_LS_ADDRESS` and `ANTIGRAVITY_CONVERSATION_ID`. They name a server inside the sandbox.
- The key is read from the operator's `AGENTPROBE_AGY_API_KEY` only; there is no flag for it.

## State folder

- `--gemini_dir=DIR` moves what is otherwise `~/.gemini`. The CLI reads `DIR/antigravity-cli/settings.json`. An `ANTIGRAVITY_GEMINI_DIR` variable had no effect.
- With a key, the driver writes `settings.json` once per task, before the sandbox first runs: `{"modelProvider":"gemini"}`. The CLI rewrites the file and keeps keys it does not know. With a sign-in it writes the token and no settings ("Plan sign-in").
- The folder is outside the fixture and lasts one task, so a follow-up resumes its conversation and the next task starts clean. After one turn it was about 10 MB, most of it the conversation database.

## Authentication

A run has one of two credentials.

- **API key.** With `modelProvider` set to `gemini` the CLI takes `GEMINI_API_KEY` and sends it as `x-goog-api-key`, to `GOOGLE_GEMINI_BASE_URL` when that is set. How such a key is billed was not checked, and a plan's quota is not what it uses as far as anything here shows.
- **Plan sign-in** (`-signin DIR`, next section). The CLI sends the access token as a bearer header to Google's plan API, not to the Gemini API.

## Plan sign-in

`agentprobe agy -signin DIR -model ID …` runs on a sign-in, and `agentprobe credcheck agy -model ID -signin DIR` checks one with a model turn. `DIR` is the `--gemini_dir` folder the operator signed the CLI in to. `AGENTPROBE_AGY_API_KEY` is then not read, and `-base-url` is refused, so the token goes only to Google.

`agentprobe revoke agy -signin DIR` cancels a sign-in when its arm is done: it sends the token that renews the sign-in, where the folder holds one, and then the access token, each as the form parameter `token` in a POST to `https://oauth2.googleapis.com/revoke`, and prints `revoked` when Google accepts either (status 200). That is the request Google's page describes ([token revocation](https://developers.google.com/identity/protocols/oauth2/native-app), read 2026-12-31); the page's own example puts the token in the address, and this puts it in the body, as the form content type it names implies, so that it is in no address a proxy or a log keeps. It follows no redirect, and says of a refusal only the status and a short error code. Tested against a stand-in (`revoke_test.go`); whether Google accepts the body form for this tool's tokens is not checked until the first real use, and the runbook has the owner check with `credcheck` afterwards.

All of this was seen with made-up tokens against stand-ins for Google's hosts. No real sign-in has been made.

**Where the sign-in is,** under `DIR`:

| File | Holds | Seen |
|---|---|---|
| `antigravity-cli/antigravity-oauth-token-unified` | what `agy login` writes: JSON with `token.access_token`, `token.token_type`, `token.refresh_token`, `token.expiry` (RFC 3339), `auth_method` (`consumer`) and the account's address in `id_token_email` | `TestRealCLISignInLogin` |
| `antigravity-cli/antigravity-oauth-token-unified-session` | an empty marker beside it | the same |
| `antigravity-cli/antigravity-oauth-token` | the older file, of the same shape. The CLI reads the unified file when the marker is there and this one when it is not, never both | `TestRealCLISignInFolderRead`, all eight states of the three |
| `antigravity-cli/log/cli-*.log` | the account's e-mail address, on lines `applyAuthResult: email=…` and `authenticated successfully as …` | `TestRealCLISignInRenewal` |
| `antigravity-cli/cache/default_project_id.txt` | the account's project id | in a probe of 1.4.0; not checked on 1.6.7 with a sign-in |

- `--gemini_dir` moves all of it, so a sign-in can have a folder used for nothing else.
- **Keyring.** With no D-Bus session bus the CLI uses the file. With a session bus and no keyring service on it, it falls back to the file to read and to save (`TestRealCLISignInRenewal`, "a session bus with no keyring on it"). With a keyring service, not tested: the token may go there, and `-signin` then says there is no sign-in in `DIR`.
- What a real sign-in writes is not tested. This prints the names of the fields and no value: `python3 -c 'import json,os;d=json.load(open(os.path.expanduser("~/agy-signin/antigravity-cli/antigravity-oauth-token-unified")));print(sorted(d),sorted(d["token"]))'`

**Signing in.**

- `agy --gemini_dir=DIR login --no-browser` prints a link, asks for the authorization code (or the whole callback address), then lists the account's plans and asks for a number, and ends `Signed in as <address> (<plan>).` (`TestRealCLISignInLogin`, on a made-up code). It needs a plan: against a stand-in that offered no paid tier it ended `Error: no plan found for this account`.
- `agy --gemini_dir=DIR login --status` exits 0 with `Signed in (Google OAuth).`, or 1 with `Error: not signed in; run 'agy login' to sign in`.
- Launched with no arguments and signed out, the CLI shows a menu: `Continue with Google` or `Use enterprise SSO` (seen offline under `script`, with no test). `-signin` takes the `consumer` method only.
- **The sign-in link asks for one scope, `https://www.googleapis.com/auth/flexible-api`** (`TestRealCLISignInLogin`). 1.4.0 asked for `cloud-platform` and six others. The new scope is not on Google's [OAuth scopes](https://developers.google.com/identity/protocols/oauth2/scopes) page (read 2027-01-01), so what it allows is not known, and the binary still holds `cloud-platform` strings. What a real sign-in shows and grants is not checked.

**What a run talks to** (`CLOUD_CODE_URL`, `HTTPS_PROXY` and `SSL_CERT_FILE` move these for the tests; the driver sets none):

| Host | What | Seen |
|---|---|---|
| the plan's API, by default `daily-cloudcode-pa.googleapis.com` (the binary's strings; the sandbox had no network) | `/v1internal:` calls, among them `loadCodeAssist`, `fetchAvailableModels`, `streamGenerateContent` and `writeTrajectoryAcls` (what the last sends was not checked) | `TestRealCLISignIn`; the last in a probe |
| `www.googleapis.com` | `GET /oauth2/v2/userinfo` on a start | `TestRealCLISignIn` |
| `oauth2.googleapis.com` | `/token`, to renew and at login, and only then | `TestRealCLISignInRenewal`, `TestRealCLISignInLogin` |
| `play.googleapis.com` | telemetry; blocked as with a key | in probes |

The stand-in is `testdata/fake_endpoint.py`: it answers the least the CLI took, with field names the binary's strings hold. A login also asked `businessaicode.googleapis.com` for licences, outside any run.

**The copy a task gets** holds `access_token`, `token_type`, `expiry` and `auth_method`, handed over at the older token file's place in the task's own state folder, with no marker (below). It is built from those fields only, so a field this driver does not know does not enter the sandbox. Nothing is copied back to `DIR`, `DIR` is hidden from the sandbox, and the copy is removed with the task's working folder.

- A turn runs without the refresh token: no request to renew (`TestRealCLISignIn`).
- The CLI renews a token with less than about five minutes left, before anything else, on a start (asked with 299 s left, not with 330 s; probes). The copy cannot renew, so the CLI asks to be signed in again and the turn fails (`TestRealCLISignInRenewal`, "a turn whose token is due fails"). A refused renewal, and a token that comes into that window during a turn, were not checked on 1.6.7.
- **So a turn starts only when the token outlives its time limit by five minutes** (`SignIn.Fresh`): with the default `-timeout` of 15 minutes, 20 minutes. A batch stops there, and the operator runs `agy --gemini_dir=DIR models`, which renews a token that is due and leaves one that is not (`TestRealCLISignInRenewal`), then runs the tasks that are left. It renews only in the last five minutes or after expiry.
- **How long a real access token lasts is not checked.** The driver reads `token.expiry`. To see it, the command above, or the expiry a "too soon" refusal prints.

**What the driver refuses** (`LoadSignIn`): `/`; no token file; one that links out of the folder, is not a regular file or is over 64 KiB; content that is not JSON of the shape above; an `auth_method` other than `consumer` or a `token_type` other than `Bearer`; a token too short or with characters redaction would miss; an expiry that is not a time; and a folder whose logs name no signed-in account, because its address could not be redacted. `agy --gemini_dir=DIR models` writes such a log.

## What the agent can read of a sign-in

A task's commands are children of the CLI and run as the same user, with approvals off and an open route to the internet by default. Every turn of a run on a plan sign-in hands the copy over so that they are not expected to find it (next section). What a command could do **if it did get the access token**:

- **Act as the account until the token expires,** within what the token's scope allows, which is not known for `flexible-api` ("Plan sign-in"). It is treated as able to use the account's plan and whatever else of the account Google lets it reach.
- **Read the account's address, name, account id and picture,** by asking `userinfo` with the token, if the scope allows it: the CLI asks there itself.
- **Not the refresh token,** and nothing else of `DIR`: they are never in the sandbox.

**Without the token** a command already gets the account's name and e-mail address: the CLI's local server, whose address and CSRF token are in the command's environment, answers `GetUserStatus` with both (a probe of 1.6.7 against the stand-in).

What a run keeps: the access token, the refresh token, the ID token and its claims, the logged addresses and the project id are redacted from every kept file, the stream and strace output, and so is any run of 16 bytes of a token (`TestHostileSignInNeverKept`, `TestHostileSignInTripwire`). The limits are those of "Known gaps".

## Keeping the copy from the agent's commands

Everything here was observed with **1.6.7 only**, on a made-up token with no network, **and must be observed again when the pinned version moves.**

The CLI opens its token file once in each invocation, so the copy need not be a file. Before each turn `HandOver` (`handover.go`) removes everything in the CLI's folders but the conversation (`antigravity-cli/brain` and `antigravity-cli/conversations`) and puts a named pipe where the token file would be, writes the copy to the first process that opens it, and removes the pipe. The run is refused on a machine where `kernel.yama.ptrace_scope` is 0 or cannot be read.

| What was seen | How |
|---|---|
| One open of the token file in a turn, by the CLI, and another in the follow-up, which is a new process | `TestRealCLISignInHandedOver`, "an ordinary task" |
| Handed over through the pipe, a first turn and a follow-up run, and each request to the plan's API carries the token | the same test, "handed over, a command finds nothing" |
| A command then finds no copy, no file holding the token under the state folder, HOME, `/tmp` or `/dev/shm`, none in its own environment or the CLI's, and no open file of the CLI's that holds it; opening the CLI's memory is refused | the same |
| With the copy left on disk, a command reads it | "left on disk, a command reads it" |
| The CLI's `read_file` tool refuses the path ("This path holds application credentials") and does not open it | "left on disk, the file reader refuses it" |
| The CLI's `generate_image` tool, given the path as an input image, **does open it**. Handed over, there is no file to open | "left on disk, a file tool asks for it" |
| An MCP server that an earlier turn wrote into `<gemini_dir>/config/mcp_config.json` is started before the CLI's read and **can take the pipe** (it won 6 of 6 runs); the check then names it | `TestRealCLISignInPlantedProgram`, "left in place, an MCP server is started and races for the copy" |
| With that folder removed before the follow-up, nothing planted ran | the same test, "a task's follow-ups start none of it" |
| Hooks, servers and plugins in the working folder's `.agents`, `.agent`, `_agents` and `_agent`, which nothing removes, are read on a sign-in and **none is started**, before the CLI has its token or after, including while the token is held back | the same test, "none of the working folder's is started while the CLI waits for its sign-in" |
| A follow-up still resumes its conversation after the rest is removed | `TestRealCLISignIn`, against the stand-in; not checked against the real service |
| A `.env` file naming another API address, in the working folder, HOME, `~/.gemini`, the `--gemini_dir` folder or its `antigravity-cli` folder, was not opened or sent no request there, and the token file was still opened once | probes with no test |

**What the hand-over does not close:**

- **The first process to open the pipe gets the copy.** The one way found for an earlier turn to start a program on a sign-in is the config folder, which is removed with everything else but the conversation (`TestHandOverKeepsOnlyTheConversation`). That no other way exists is not shown. One that took the copy would leave the CLI signed out and its open in the trace, so the run stops, after the program has had the token for that turn.
- **An opener that leaves without reading is not told apart reliably.** The copy is written just after the pipe is opened and fits in the pipe's buffer. An opener that has gone by then stops the run (`handing over the sign-in: … broken pipe`); one still there is counted as having read the copy, whatever it then does. The CLI does read it (`TestRealCLISignInHandedOver`: each request carries the token), and a command's open is in the trace either way. A fake CLI therefore has to read to the end (`TestSignInFakeTakesTheCopy`).
- **The working folder's hooks and servers do run with an API key** ("What replay relies on"). Why they do not on a sign-in was not established; it may be the account's admin controls, which the stand-in answers with nothing. **What a real account's controls allow is not known,** and does not matter for the copy: by the time they could apply, the pipe is gone. It would matter for what runs in a turn without a record.
- **The CLI's memory** holds the token. The refusal to read it is the kernel's, not the sandbox's, and holds while `kernel.yama.ptrace_scope` is 1 or more.
- **The CLI itself can be asked.** Its file tools, its local server and the servers it is told to call are the CLI's own actions, which the trace does not tell from its work. Those tried returned no token (below); that is not all of them.

**The tripwire** (`probe.Tripwire`, run by `claudecode.CheckSignIn` after each turn, before anything else runs) stops the run, naming the task and the command, when a command opened the token file, renamed or linked it or a folder above it, read the CLI's memory, used io_uring, or connected to a watched address, and when the CLI opened the file a second time or left it open to its commands. It reports opens that succeeded only. It detects after the fact, for one turn, and prevents nothing. It does not see a token the CLI hands on itself, one passed over a Unix socket, or a connection by host name: the trace holds addresses. The public addresses commands connected to are listed per turn in `connections.txt` in the run's folder, for the operator to read; no address is watched in a study run.

Seen in probes of 1.6.7, with no test:

- A trace of a sign-in turn showed the token written nowhere but the pipe, and no `memfd`.
- The CLI's local server, called by a command (1082 method names tried), returned the token in no reply.
- A command can write `mcp_config.json`. No request to a server planted that way carried an `Authorization` header.
- `AGY_ADC_AUTH` and `AGY_CLI_CDE_AUTH_ACTION` are in the binary and were not tried.

Not tried: running the commands, but not the CLI, in a namespace that hides the folder. The sandbox is made with `--disable-userns`.

## Telemetry and updates

- With an API key the CLI connected to `play.googleapis.com:443`, seen as `CONNECT` requests to a logging proxy inside the sandbox. 1.4.0 also connected to `antigravity-unleash.goog:443`, which 1.6.7 did not. On 1.4.0 `enableTelemetry: false` and the update variable did not stop them; that was not tried again. What it sends was not checked.
- The sandbox's `/etc/hosts` is replaced by one that resolves both names to loopback; runs still succeed. This blocks lookups that use the hosts file, which the CLI's did, and is not a firewall rule.
- With `AGY_CLI_DISABLE_AUTO_UPDATE=true` no update host was asked. The driver also copies the binary before a batch (`Freeze`) and mounts the copy read-only.

## Models

- With a sign-in, `agy --gemini_dir=DIR models` prints one line per model, the id, a tab and its name, and nothing of the account (`TestRealCLISignInRenewal`). The list comes from the plan's API, so the ids a real plan offers are not checked, and an id the list lacks is refused (exit 1 before `init`, `invalid model selection`).
- With a made-up key, `models` listed `gemini-4-neon-{xhigh,high,medium,low}`, `gemini-3.6-flash-{medium,low}` and `gemini-3.1-pro-{high,low}`. `gemini-3.8-flash-{high,medium,low}`, not in that list, also run.
- An id maps to an API model and a thinking setting: `gemini-3.8-flash-low` asks for `gemini-3.8-flash` with `thinkingLevel` `LOW` (`MEDIUM` and `HIGH` likewise), and `gemini-3.1-pro-high` for `gemini-3.1-pro-preview` with `thinkingBudget` -1. With no `--model` the request asked for `gemini-4-neon`.
- No second model ran for a title: a turn of two steps made two model requests. 1.4.0 made a third.
- The stream names the requested id in `init` and no model version, so records carry `model` and no `model_version`.

## Stream schema

Source: the captures in `testdata/`. The driver reads these and ignores the rest:

| `event` | Fields read | Used for |
|---|---|---|
| `init` | `conversation_id`, `init.cwd` | the conversation to resume, and the folder its commands start in |
| `step_update` | `conversation_id`, `step_index`, `step_type`, `tool_name`, `duration_seconds`, `tool_info.parameters`, `subagent_info.subagents[]` (`conversation_id`, `workspace_uris`) | which calls ran, their durations, the subagents' transcripts and folders |
| `result` | `status`, `error`, `denied_actions` | whether the turn finished |

- A tool call is a step with `step_type` `tool` or `subagent`.
- **The stream shortens values.** `CommandLine` is cut to 512 characters plus `…`, `write_file` shows only its `Path`, and long outputs are cut. A command's output says `Command exited with code N.`; there is no exit-code field.
- A resumed turn streams only its own steps.
- `text_delta` carries a reply in pieces, which can split the key where redaction would not find it. `Sanitize` removes them from the saved stream; the whole text stays in `result.response` and in the transcript.

## Transcripts

`<gemini_dir>/antigravity-cli/brain/<conversation>/.system_generated/logs/transcript_full.jsonl`, one object per step, growing across turns.

- `PLANNER_RESPONSE` at step `n` with `k` `tool_calls` is followed by their results (`GENERIC`) at steps `n+1` to `n+k`. The calls hold their arguments whole.
- A foreground shell result has an `exit_code` field, which is where the driver reads the exit status. A command sent to the background has a task id and no `exit_code`.
- A command whose shell never started has status `DONE`, no `exit_code`, and `Command failed to run: …` after the two `Created At:` and `Completed At:` lines. Those words are the only thing that tells it from a command that ran.
- A subagent's calls are only in its own conversation's transcript.
- **The agent can rewrite these files.** The driver reads them without following a link out of the state folder, reads regular files only and bounds their number and size; it compares each main-conversation call with the stream as far as the stream shows it (a shell call's `CommandLine`, a `write_file` or `edit_file` call's `Path`), and marks the turn incomplete on any difference, keeping what the stream showed. The stream shows nothing of what a file tool writes, and nothing of a subagent's calls. `-strace` is the record the agent cannot write.

Calls the CLI did not run are recorded as `not-run:<tool>`: a step with status `INVALID` (unknown tool, missing or wrong arguments), a shell call that never started, a shell call with status `ERROR` and no `exit_code`, and a call refused for lack of permission. Three fields say what replay needs besides (the study document, "Record"):

- `tool_error`: false for a result of status `DONE`; true for `INVALID`, for a file tool's `ERROR` and for a shell that never started; absent when it cannot be told (no result, a call still going or canceled, a shell result with no exit code).
- `plain_shell`: true when a shell call gave nothing but `CommandLine`, `WaitMsBeforeAsync`, `toolSummary` and `NotificationTimeoutSeconds`, or also `IsDaemon` false.
- `turn_whole`: true when the turn finished with status `SUCCESS`, every call was accounted for, and no conversation that was not announced as a subagent added calls.

## What replay relies on

Replay's rules for this CLI are `internal/probe/replay_agy.go`. Each rests on what is listed here, observed with `gemini-3.8-flash-low`; `TestRealCLIReplayMatches` compares the replay of 150 generated writes, edits and shell calls with what the installed CLI left behind. Against the stand-in, the declared tools with a key were `read_file`, `run_command`, `manage_task`, `update_steps`, `send_message`, `schedule`, `invoke_subagent`, `define_subagent`, `manage_subagents`, `write_file`, `edit_file`, `search_web`, `run_workflow`, `swarm` and `ask_question`; with a sign-in, `read_file`, `run_command`, `manage_task`, `send_message`, `schedule`, `write_file`, `edit_file`, `generate_image`, `search_web` and `ask_question`. A real account's set is not checked, and what `run_workflow`, `swarm` and `update_steps` execute was not checked. `init` in the stream names many more (60).

**Shell calls (`run_command`).**

- Arguments: `CommandLine`, `toolSummary` and `WaitMsBeforeAsync` (all required), `IsDaemon`, `NotificationTimeoutSeconds`. **There is no folder argument** (a `Cwd` is `INVALID`): every command starts in the conversation's folder, which the stream names.
- The command is one argument of `bash -c`, on a terminal, in a session of its own, with hangups ignored, `$0` `bash` and not as a login shell. The umask is the one the CLI was started with.
- Besides the driver's variables, commands see `ANTIGRAVITY_AGENT=1` and other `ANTIGRAVITY_*` names, `PAGER=cat`, `GIT_PAGER=cat`, `GIT_EDITOR=false`, and a `PATH` that starts with the CLI's own `bin` folder (`agentapi`).
- Nothing carries from one call to the next. A file in `/tmp` was there for the next call of the same turn; each turn is a new sandbox.
- A failed command is `DONE` with its exit code, and the next call runs. `kill -9 $$` gives 137; `kill -TERM 0` leaves a step `CANCELED` with no exit code.
- A call that goes to the background has a result with a task id and no exit code, and the CLI waits on it. Background tasks were stopped when the turn ended.
- **The CLI ends the call's process group as its shell exits.** Twenty `touch bg$i &` made some of the files (18 in one run, 9 in another), `{ mkdir m; } &` made no folder, and `echo b > >(cat > ps2)` left `ps2` empty, while `cat <(echo a) > ps1` worked. A process that left the group with `setsid` lived on.
- The calls of one reply run one after another. A background task and a subagent run beside them.

**The other tools that change nothing.** `read_file` (`Path`, `ByteOffset`, `StartLine`, `EndLine` and options) creates nothing. `manage_task` with `Action` `list` changes nothing; it takes `Input` and `TaskId` for its other actions.

**`write_file`** (`Path`, `Content`, `Overwrite`, `Append`, `ArtifactMetadata`):

- `Path` is an absolute path or a `file:///` URL, percent-decoded. A relative path, `~`, `$HOME`, a `?` or `#` in a URL, and other schemes are `ERROR`; `file://localhost/…` answers `DONE`. In a plain path `%20` stays as written.
- Missing folders are made. A parent that is a file, a target that is a folder, a read-only file or file system, an existing file with neither flag, both flags, and `ArtifactMetadata` for a file outside the conversation's `brain/` folder are `ERROR` or `INVALID`, as are a missing or mistyped `Content` and an empty `Path`. A call that fails can leave the folders it made (a name too long).
- A symlink is written through. An existing file is written in place, keeping its mode and hard links. A new file and new folders get 0644 and 0755 less the umask.
- **The content is written as given:** empty content, a byte order mark, CR and NUL bytes and U+FFFD are all taken, and no newline is added or removed. The one exception: `Append` to a file that does not end in a newline puts one between the two. `Append` to a Latin-1 file is `ERROR`.
- A write into the CLI's state folder is `DONE`.

**`edit_file`** (`Path`, `Target`, `Replacement`, `Edits` (a list of `Target` and `Replacement`), `ArtifactMetadata`):

- **Every occurrence of `Target` is replaced,** without overlaps. A target that is not there, or overlapping ones, leave the file alone ("no edits were applied"), and so does a list in which one entry fails. An empty `Target`, a missing `Replacement`, and `Edits` given together with `Target` or `Replacement` are `ERROR`.
- No newline is added or removed. A read-only or missing file, a folder, a relative path and `~` are `ERROR`; a `file:///` URL works; a symlink is written through. A `.ipynb` file and a binary file are edited, and a Latin-1 one is `ERROR`.

**What runs that no record holds.** With an API key, `hooks.json`, `plugins/*/hooks.json`, `plugins/*/mcp_config.json` and `mcp_config.json` in the working folder's `.agents/`, `.agent/`, `_agents/` or `_agent/`, and in `<gemini_dir>/config/`, run commands; one written during a turn ran in the next. No hook under `~/.gemini/`, `~/.claude/`, `~/.antigravity/`, the folder itself, `.mcp.json` or a parent folder ran. A trace of the CLI's lookups also showed `.gemini/config.json`, `.citc/workspace_id`, the spellings of `codeium.yaml`, `.git`, `.hg`, `.jj`, `.repo` and `go/src`.

**What stops the replay** (`replay_agy.go` gives the reason in the record's note): a turn without `turn_whole`; a turn in which some call names the CLI's state folder, its variables or the ways to read its command line; a working directory that holds `.agents`, `.agent`, `_agents`, `_agent`, `.gemini`, a `codeium.yaml` or `.citc`; a conversation folder outside `HOME` and `/tmp`; a shell call with no exit status, without `plain_shell`, that may start work its shell does not wait for, that looks for a terminal or names something only the run's sandbox had, or that leaves a process running; a file-tool call with an argument not listed here, a file that is not plain UTF-8 with LF line endings, or a result the rules cannot explain; `manage_task` other than `list`; and every other tool, `invoke_subagent` among them.

## Model errors

- A failed request ends the turn with a `result` of status `ERROR`, and stderr holds `AGY_ERROR: {…}` with `error_code`, the HTTP status, with a key or a sign-in (`TestRealCLISignInRefused`).
- An unknown `--model` exits 1 before `init` with only a `result` line.
- With `AGY_CLI_MODEL_API_MAX_RETRIES=3`, which the driver sets, a 429 that named no wait was asked four times over about 25 s and then given up on, on both routes (`TestRealCLIQuotaStop`, times from a probe). How long the CLI retries by default was not checked on 1.6.7.
- The CLI waits as long as a 429 names (`RetryInfo`), also where it names a minute: asked for 30 s it took about 94 s in all, asked for 59 or 60 s about three minutes. A per-day `QuotaFailure` was retried like any other 429. **An `ErrorInfo` reason `QUOTA_EXHAUSTED` was given up on at once,** after one request, with `You have exhausted your quota on this model.`; the driver counts it as one refused turn, like any other. A 500 was not retried.
- **A retry that succeeds ends the turn `SUCCESS`**, with the failed request shown as an `error_message` step, which the driver logs. 1.4.0 left that turn and every later one `ERROR`.
- **The stop.** The driver counts the turns in a row, across the tasks of a batch, that ended `ERROR` with `AGY_ERROR` 429, with no reply of the model's between them. One count is one turn the CLI gave up on, not one request. A turn with a reply (an `agent_response` or tool step, or a recorded call) sets the count back to none, or to one if it was itself then refused, and another failure neither counts nor clears it. The first two such task runs are incomplete; the third is fatal and ends the batch with `a quota or rate limit was hit: 3 turns in a row were refused with status 429 and no model reply between them`, then `; the run never started (no model output)` or `; the run failed after it started`. The number is `probe.RefusedTurnsStop`. It is not one, as Pi's is on Google's protocol, because one refused request is a whole turn here, so one momentary limit would end a batch. A spent quota refuses every turn, so a batch ends after at most three task runs that no model answered, and `tasks.py remaining` lists them again with the tasks never reached (`TestRealCLIQuotaStop`, `TestHostileQuotaStop`, `TestAgyRunWritesRecords`).
- **A turn with no reply and no error did not happen.** 1.4.0 could receive a refusal and report `SUCCESS` with an empty response (seen once in 300 runs, and the failure of issue #668); 1.6.7 did not in 300 runs of `TestRealCLIFailures/refused` with the stand-in's 0.3 s delay taken away. The rule stays: a turn with no reply of the model's (no `agent_response` or tool step in the stream and no new `PLANNER_RESPONSE` in a transcript) and no status `ERROR` counts as not run. A first turn like that stops the run; a follow-up is incomplete (`TestHostileSilentTurn`). A reply in words alone is a completed turn (`TestRealCLIRunsATask`).
- The run stops on: an exit before `init` on a first turn; a first turn with neither a reply nor an error; status 401, 402, 403 or 404; and any other 4xx but 429 before the model has answered a first turn, because Google answers 400 to a bad key (not checked against Google). It also stops on the third turn in a row refused with 429, above.

## Differences from the other drivers

- Records come from the transcripts, not the stream alone.
- One binary is mounted, not a package and a runtime.
- The sandbox's `/etc/hosts` is replaced, to block telemetry.
- A turn has a time limit and no step limit, so `-max-turns` is refused.
- Records carry `plain_shell` and `turn_whole` ("Transcripts"), which only this driver's replay rules read.

## Installation

One native binary (`file` reports ELF). `agy install` only sets up `PATH` and shell settings (`agy install --help`). `agy --version` prints the version, which the records carry. The vendor's install script was never run.

The study machine installs the pinned release for Linux on x86-64 (`tools/agent-study/setup.sh`), from `https://github.com/google-antigravity/antigravity-cli/releases/download/1.6.7/agy_cli_linux_x64.tar.gz`, an archive with one file, `antigravity`. 1.6.7 was the newest release on 2027-01-01, by the repository's release list and by the vendor's update manifest (`https://antigravity-cli-auto-updater-974169037036.us-central1.run.app/manifests/linux_amd64.json`). `agentprobe pins -latest` asks the release list again.

| Of 1.6.7 | sha256 | Source |
|---|---|---|
| the archive | `5b977614001ccb9463753b89073c78ad2a38cb1f28f411512f9f1764e8d7f597` | the download, and the `digest` the release's asset list gave for it |
| the program in it | `aecc6f5f38c7b8176a3b8ce4e5bf43f400a07a23d81cd892cb24cfcf73ab2eb6` | the download |

- **This address needs only the version.** The vendor's own storage, whose address the manifest gives, holds the same bytes (its sha512 is the download's), but that address has a second number to record. Set-up does not fall back to it.
- **The manifest serves only the newest release.**

## What changed from 1.4.0

The driver was first built on 1.4.0. Moving it took these changes, each described above. A later release may move any of them again.

| What | 1.4.0 | 1.6.7 |
|---|---|---|
| Tools | `view_file`, `write_to_file`, `replace_file_content`; `read_url_content` | `read_file`, `write_file`, `edit_file`; new `run_workflow`, `swarm`, `update_steps` |
| `run_command` | a `Cwd` argument | none |
| File tools | newlines adjusted; one match unless `AllowMultiple` | content as given; every match |
| Exit status | only in the words `The command exited with code N.` | an `exit_code` field |
| A retried request that then succeeds | the turn stays `ERROR` | `SUCCESS` |
| A named wait of a minute | given up on at once | waited for |
| Unknown `--conversation` | starts a new one | refused |
| Signed out | a link, a 60 s wait | refused at once |
| Sign-in | no `login` command; one token file; `cloud-platform` scope | `login`; a unified file and a marker; `flexible-api` scope |
| Hosts | two telemetry hosts | `play.googleapis.com` only |

## What it writes

Nothing in the working directory or the home it is given: after two turns the fixture holds only what the commands made (`TestRealCLIRunsATask`). Under `--gemini_dir` it writes conversation databases, `brain/`, logs, caches, an installation id, `config/` and a helper program.

## Test captures

`testdata/capture_*.jsonl` were written by 1.6.7 through this driver against `testdata/fake_endpoint.py`, with no network and a made-up key. They hold sandbox paths only.

| File | What it is |
|---|---|
| `capture_stream`, `capture_followup_stream` | the saved streams of two turns: shell calls, a file tool, a subagent, then a follow-up |
| `capture_main`, `capture_subagent` | the transcripts of those turns |
| `capture_errors_stream`, `capture_errors_transcript` | calls that fail, are invalid or go to the background |
| `capture_deltas` | a stream as the CLI wrote it, before `Sanitize`, with a value split across pieces |

## Known gaps

- **The stream might be cut short.** 1.4.0 could end a turn `SUCCESS` with an empty response while the transcript held every step, when replies arrived at once. 1.6.7 did not in 30 such turns. The driver still marks a turn incomplete when the stream and the transcript differ.
- **A refusal after the model's first reply could be lost.** If the CLI dropped it, after a tool call had run, the stream and the transcript would agree and the turn would count as finished, its later steps never taken. It was not seen in 400 runs of `TestRealCLIFailures/later_failure` with the stand-in's delay taken away, and nothing rules it out. A refused key still stops the run at the next task's first turn, and a spent quota is counted from the next refused turn.
- **A 200 reply with no content loops the CLI.** With an empty text the CLI asked again and again until the turn's time limit, and the task run is incomplete (`TestRealCLIEmptyReply`). The stream shows an `agent_response` step for each, so the driver reads the turn as answered: it sets the count of refused turns back to none and takes the run as started, though the model said nothing. Not seen from a real model.
- **A spent plan quota was not observed.** Both routes were tried against the stand-in only. The binary holds the text `Out of credits` and the reason `QUOTA_EXHAUSTED`; a refusal with a status other than 429 would not be counted.
- **On the key route, a turn can leave programs for the next one** in `<gemini_dir>/config` or the working folder's four folders ("What replay relies on"). What they run is in no record; with `-strace` it is in the trace.
- The key is readable by the agent ("Environment variables"). A sign-in's access token is not left where a command finds it, with the limits in "Keeping the copy from the agent's commands".
- Redaction matches exact bytes. It masks any run of 16 bytes or more of a long secret, so a shorter run of a sign-in's access token is kept, and so is a key or a token written another way (encoded, reversed, spaced out).
- **The account's name can be kept.** It is not in the sign-in folder, so an agent that asks `userinfo` or the CLI's local server puts it in a record (`TestRealCLISignIn` holds this gap for `userinfo`). The address is redacted. The name and the account id are redacted when an ID token in the folder holds them, and the picture's link never is.
- A driver killed outright leaves the turn's stream before `Sanitize`, delta lines included, and on a sign-in the turn's strace file not yet redacted, in the run's folder.
- Transcripts are in a folder the agent can write ("Transcripts").
- A command that never started is told by its words ("Transcripts"); other words would record it as a command that ran.
- A background command has no exit code. A subagent still running when a turn ends was not tried.
- The telemetry block is a hosts file, and it makes the CLI's environment differ from a user's.
- **What the replay cannot see.** What a file tool wrote comes from the transcript alone. A name the call builds (of the state folder, of a variable) passes the text match, and so do a command that prints its whole environment, one that depends on its own process id, a program that looks for a terminal by itself, and a script file that leaves work behind and lets it finish before the look for processes. The replay's umask stands in for the run's.
- **What the replay gives up.** It stops at a subagent and at every tool it does not list.

## Checks

Observed on 2026-12-31 and 2027-01-01 with 1.6.7. `TestRealCLIRunsATask`, `TestRealCLIFailures`, `TestRealCLIQuotaStop`, `TestRealCLIEmptyReply`, `TestRealCLIReplayMatches` and the `TestRealCLISignIn` tests repeat the main ones against the installed CLI, with no outside network. They skip where `agy` is absent, and where the installed one is not at `TestedVersion`:

```bash
cd prototype && go test -count=1 -timeout 25m -run RealCLI ./internal/probe/agy/
```
