## Overview

These are the facts about the Antigravity CLI (`agy`) that this driver depends on, checked on 2026-12-31 against version 1.4.0 in a bubblewrap sandbox with no network, an empty home and a scripted endpoint. It runs headless, keeps its state in a folder a flag can move, and reaches a model by a Gemini API key or by a plan sign-in made into a folder of its own (`-signin`), so it runs in the same jail as the other drivers. **On a sign-in the refresh token is withheld, but the agent under test can read the access token, which Google issues with the `cloud-platform` scope, so it can act on the signed-in account's Google Cloud data until that token expires** ("What the agent can read of a sign-in"). It has not been run against Google's API or with a real sign-in, so re-check the model ids, the model errors, the token's lifetime and the telemetry block after the first live run. Its stream shortens long values and does not carry exit codes or a subagent's calls, so records are built from its transcripts, which the agent can rewrite, checked against the stream, and replayed only where the effect follows from the record.

"Observed" means seen in such a sandboxed run of 1.4.0. A fact with no other source named is observed. The CLI is one closed binary, so there is no source to read.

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
- [What 1.6.7 changes, for a later move of the pin](#what-167-changes-for-a-later-move-of-the-pin)
- [What it writes](#what-it-writes)
- [Test captures](#test-captures)
- [Known gaps](#known-gaps)
- [Checks](#checks)

## Invocation

One turn is the binary with these arguments (`Args` in `sandbox.go`):

| Argument | Why | Source |
|---|---|---|
| `--gemini_dir=<dir>` | moves the CLI's whole state out of the fixture | not in `agy --help`; observed |
| `--output-format stream-json` | one JSON object per line on stdout, diagnostics on stderr | `--help`; observed |
| `--dangerously-skip-permissions` | approvals off; without it a headless run denies every command | `--help`; observed |
| `--disable-slash-commands` | a prompt that starts with `/` reaches the model as written | `--help`; observed with `/help` |
| `--model <id>` | without it the CLI picks a model itself | `--help`; observed |
| `--log-file /dev/null` | with `-signin` only: the CLI logs the account's e-mail address | `--help`; observed (`TestRealCLISignIn`) |
| `--conversation <id>` | resumes the first turn's conversation on each follow-up | `--help`; observed |
| `-p <prompt>` | one prompt, then exit; a prompt that starts with `-` passes as written | `--help`; observed |

- No terminal is needed. With an API key, stdin `/dev/null` and no terminal, a run exits 0 in seconds; under `script` it does the same.
- Signed out and with no key, the same command prints a login URL, waits 60 s for a pasted code, and exits 1 with one `result` event and no `init`.
- Without `--dangerously-skip-permissions` the call is refused and the run still exits 0: `init.permission_mode` is `request-review` (with the flag `always-proceed`), the `result` lists `denied_actions`, and stderr says a permission was auto-denied.
- Without the flag, `permissions.deny` in the settings was not tried. With the flag, a `command(...)` entry there did not stop the command; the rule syntax was not verified.
- **No turn or step limit.** `--help` lists none, and 60 calls in one turn ran. `--print-timeout` ends a turn with a success status, so the driver does not use it and `-timeout` alone bounds a turn.
- An unknown `--conversation` id is not an error: the CLI warns on stderr, starts a new conversation and succeeds. The runner compares the ids and marks the turn incomplete.
- Each shell command runs under `bash -c` in the folder the call names (`Cwd`), so no shell state carries over.
- `--sandbox` (terminal restrictions, `--help`) was not tried and is not passed: the driver measures the CLI as people run it, inside the study's own jail.

## Environment variables

- Set in the sandbox, and nothing else from the operator's shell: `PATH`, `HOME=/home/agent` (the fixture), `USER`/`LOGNAME=agent`, `SHELL=/bin/bash`, `TERM=dumb`, `LANG=C.UTF-8`, `AGY_CLI_DISABLE_AUTO_UPDATE=true`, `AGY_CLI_MODEL_API_MAX_RETRIES=3`, `GOOGLE_GEMINI_BASE_URL` when `-base-url` is given, and `GEMINI_API_KEY` with a key. With a sign-in neither is set, and no variable of the CLI or of its commands holds the token (`TestRealCLISignIn`).
- **The agent can read the key** (of a sign-in, see "What the agent can read of a sign-in"). Its shell commands inherit `GEMINI_API_KEY` and `GOOGLE_GEMINI_BASE_URL`, and can read the CLI's environment (`TestHostileKeyNeverKept`), and the sandbox reaches the internet by default, which is where the key works. Use a key made for the study, limit what it can spend, and revoke it afterwards.
- The commands also see variables the CLI sets for its own helpers, among them `ANTIGRAVITY_CSRF_TOKEN`, `ANTIGRAVITY_LS_ADDRESS` and `ANTIGRAVITY_CONVERSATION_ID`. They name a server inside the sandbox.
- The key is read from the operator's `AGENTPROBE_AGY_API_KEY` only; there is no flag for it.

## State folder

- `--gemini_dir=DIR` moves what is otherwise `~/.gemini`. The CLI reads `DIR/antigravity-cli/settings.json`. An `ANTIGRAVITY_GEMINI_DIR` variable had no effect.
- With a key, the driver writes `settings.json` once per task, before the sandbox first runs: `{"modelProvider":"gemini"}`. The CLI rewrites the file and keeps keys it does not know. With a sign-in it writes the token file and no settings ("Plan sign-in").
- The folder is outside the fixture and lasts one task, so a follow-up resumes its conversation and the next task starts clean.

## Authentication

A run has one of two credentials.

- **API key.** With `modelProvider` set to `gemini` the CLI takes `GEMINI_API_KEY` and sends it as `x-goog-api-key`, to `GOOGLE_GEMINI_BASE_URL` when that is set (the changelog embedded in the binary; observed). How such a key is billed was not checked, and a plan's quota is not what it uses as far as anything here shows.
- **Plan sign-in** (`-signin DIR`, next section). The CLI sends the access token as a bearer header to Google's plan API, not to the Gemini API.

## Plan sign-in

`agentprobe agy -signin DIR -model ID …` runs on a sign-in, and `agentprobe credcheck agy -model ID -signin DIR` checks one with a model turn. `DIR` is the `--gemini_dir` folder the operator signed the CLI in to. `AGENTPROBE_AGY_API_KEY` is then not read, and `-base-url` is refused, so the token goes only to Google.

`agentprobe revoke agy -signin DIR` cancels a sign-in when its arm is done: it sends the token that renews the sign-in, where the folder holds one, and then the access token, each as the form parameter `token` in a POST to `https://oauth2.googleapis.com/revoke`, and prints `revoked` when Google accepts either (status 200). That is the request Google's page describes ([token revocation](https://developers.google.com/identity/protocols/oauth2/native-app), read 2026-12-31); the page's own example puts the token in the address, and this puts it in the body, as the form content type it names implies, so that it is in no address a proxy or a log keeps. It follows no redirect, and says of a refusal only the status and a short error code. Tested against a stand-in (`revoke_test.go`); whether Google accepts the body form for this tool's tokens is not checked until the first real use, and the runbook has the owner check with `credcheck` afterwards.

All of this was seen with made-up tokens against stand-ins for Google's hosts. No real sign-in has been made.

**Where the sign-in is,** under `DIR`:

| File | Holds | Seen |
|---|---|---|
| `antigravity-cli/antigravity-oauth-token` | JSON: `token.access_token`, `token.token_type`, `token.refresh_token`, `token.expiry` (RFC 3339) and `auth_method` (`consumer`). A renewal that returned an ID token added a top-level `id_token` | read and rewritten (`TestRealCLISignInRenewal`); the `id_token` in a probe, with no test |
| `antigravity-cli/log/cli-*.log` | the account's e-mail address, on lines `applyAuthResult: email=…` and `authenticated successfully as …`, on every start | `TestRealCLISignInRenewal` |
| `antigravity-cli/cache/default_project_id.txt` | the account's project id | in a probe |

- `--gemini_dir` moves all of it, so a sign-in can have a folder used for nothing else.
- **Keyring.** With no D-Bus session bus the CLI uses the file. With a session bus and no keyring service on it, it falls back to the file to read and to save (`TestRealCLISignInRenewal`, "a session bus with no keyring on it"). With a keyring service, not tested: the token may go there, and `-signin` then says there is no sign-in in `DIR`.
- What a real sign-in writes is not tested. This prints the names of the fields and no value: `python3 -c 'import json,os;d=json.load(open(os.path.expanduser("~/agy-signin/antigravity-cli/antigravity-oauth-token")));print(sorted(d),sorted(d["token"]))'`

**Signing in.** There is no `login` subcommand (`agy --help`).

- Launched with no arguments and signed out, the CLI shows "You are currently not signed in. Select login method: 1. Google OAuth 2. Use a Google Cloud project" (seen offline under `script`, with no test). Ctrl-C pressed twice there left it with exit status 0 (the same way). `-signin` takes the `consumer` method only, which the first is expected to give; what follows either choice is not tested. To test: `agy --gemini_dir="$HOME/agy-signin"`.
- A headless run with no token, or with one the CLI will not use, prints a link at `accounts.google.com`, asks for the authorization code to be pasted, waits 60 s and exits 1. That text is kept in the failed turn's `.stderr` file. Whether the link can still be used after that process has exited is not tested, so it is best not shared.
- The link asks for these scopes: `cloud-platform`, `userinfo.email`, `userinfo.profile`, `cclog`, `experimentsandconfigs`, `aicode` and `openid` (read from the link in a probe).

**What a run talks to** (`CLOUD_CODE_URL`, `HTTPS_PROXY` and `SSL_CERT_FILE` move these for the tests; the driver sets none):

| Host | What | Seen |
|---|---|---|
| the plan's API, by default `daily-cloudcode-pa.googleapis.com` (the binary's strings; the sandbox had no network) | `/v1internal:` calls, among them `loadCodeAssist`, `fetchAvailableModels` and `streamGenerateContent` | `TestRealCLISignIn` |
| `www.googleapis.com` | `GET /oauth2/v2/userinfo` on every start; without an answer the CLI reported "Eligibility check failed" | `TestRealCLISignIn`; the failure in a probe |
| `oauth2.googleapis.com` | `/token`, to renew, and only then | `TestRealCLISignIn`, `TestRealCLISignInRenewal` |
| `antigravity-unleash.goog`, `play.googleapis.com` | telemetry; blocked as with a key | in probes |

The stand-in is `testdata/fake_endpoint.py`: it answers the least the CLI took, with field names the binary's strings hold.

**The copy a task gets** holds `access_token`, `token_type`, `expiry` and `auth_method`, handed over at the token file's place in the task's own state folder (below). It is built from those fields only, so a field this driver does not know does not enter the sandbox. Nothing is copied back to `DIR`, `DIR` is hidden from the sandbox, and the copy is removed with the task's working folder.

- A turn runs without the refresh token: no request to renew, and the file unchanged (`TestRealCLISignIn`).
- The CLI renews a token with less than about five minutes left, before anything else, on every start (asked with 299 s left, not with 320 s; probes). The copy cannot renew, so the CLI asks to be signed in again and the turn fails after its 60 s wait (`TestRealCLISignInRenewal`, "a turn whose token is due fails"). A refused renewal failed the same way (probe).
- A token that came into that window during a turn was not renewed, and the turn finished (one probe, no test).
- **So a turn starts only when the token outlives its time limit by five minutes** (`SignIn.Fresh`): with the default `-timeout` of 15 minutes, 20 minutes. A batch stops there, and the operator runs `agy --gemini_dir=DIR models`, which renews a token that is due and leaves one that is not (`TestRealCLISignInRenewal`), then runs the tasks that are left. It renews only in the last five minutes or after expiry.
- **How long a real access token lasts is not checked.** The driver reads `token.expiry`. To see it, the command above, or the expiry a "too soon" refusal prints.

**What the driver refuses** (`LoadSignIn`): `/`; no token file; one that links out of the folder, is not a regular file or is over 64 KiB; content that is not JSON of the shape above; an `auth_method` other than `consumer` or a `token_type` other than `Bearer`; a token too short or with characters redaction would miss; an expiry that is not a time; and a folder whose logs name no signed-in account, because its address could not be redacted. `agy --gemini_dir=DIR models` writes such a log.

## What the agent can read of a sign-in

A task's commands are children of the CLI and run as the same user, with approvals off and an open route to the internet by default. Every turn of a run on a plan sign-in hands the copy over so that they are not expected to find it (next section). What a command could do **if it did get the access token**:

- **Act as the account until the token expires,** within the scopes above. Google describes `cloud-platform` as "See, edit, configure, and delete your Google Cloud data and see the email address for your Google Account" ([OAuth scopes](https://developers.google.com/identity/protocols/oauth2/scopes), read 2026-12-31). What a real token is allowed to do was not tried. It can also use the plan's quota.
- **Read the account's address, name, account id and picture,** by asking `userinfo` with the token.
- **Not the refresh token, not an ID token,** and nothing else of `DIR`: they are never in the sandbox.

What a run keeps: the access token, the refresh token, the ID token and its claims, the logged addresses and the project id are redacted from every kept file, the stream and strace output, and so is any run of 16 bytes of a token (`TestHostileSignInNeverKept`, `TestHostileSignInTripwire`). The limits are those of "Known gaps".

## Keeping the copy from the agent's commands

Everything here was observed on 2026-12-31 and 2027-01-01 with **1.4.0 only**, on a made-up token with no network, **and must be observed again when the pinned version moves.**

The CLI opens its token file once in each invocation, so the copy need not be a file. Before each turn `HandOver` (`handover.go`) removes everything in the CLI's folders but the conversation (`antigravity-cli/brain` and `antigravity-cli/conversations`) and puts a named pipe where the token file would be, writes the copy to the first process that opens it, and removes the pipe. The run is refused on a machine where `kernel.yama.ptrace_scope` is 0 or cannot be read.

| What was seen | How |
|---|---|
| One open of the token file in a turn, by the CLI, and another in the follow-up, which is a new process | `TestRealCLISignInHandedOver`, "an ordinary task" |
| Handed over through the pipe, a first turn and a follow-up run, and each request to the plan's API carries the token | the same test, "handed over, a command finds nothing" |
| A command then finds no copy, no file holding the token under the state folder, HOME, `/tmp` or `/dev/shm`, none in its own environment or the CLI's, and no open file of the CLI's that holds it; opening the CLI's memory is refused | the same |
| With the copy left on disk, a command reads it | "left on disk, a command reads it" |
| The CLI's `view_file` tool refuses the path ("hardcoded system protection boundary rule"), and the CLI still opens the file | "left on disk, a file tool asks for it" |
| An MCP server that an earlier turn wrote into `<gemini_dir>/config/mcp_config.json` is started before the CLI's read and **can take the pipe**, not every time; the check then names it | `TestRealCLISignInPlantedProgram`, "left in place" |
| With that folder removed before the follow-up, nothing planted ran | the same test, "removed by the driver" |
| A follow-up still resumes its conversation after the rest is removed | `TestRealCLISignIn`, against the stand-in; not checked against the real service |
| A `.env` file naming another API address, in the working folder, HOME, `~/.gemini`, the `--gemini_dir` folder or its `antigravity-cli` folder, sent no request there | a probe with no test, without the harness's own address variables |

**What the hand-over does not close:**

- **The first process to open the pipe gets the copy.** The one way found for an earlier turn to start a program before the CLI's read is the config folder, which is removed with everything else but the conversation (`TestHandOverKeepsOnlyTheConversation`). Hooks planted in that folder were loaded and none ran, and servers planted in the other places tried did not run. Which settings of `settings.json` would point the CLI elsewhere was not worked out; the file is removed with the rest. That no other way exists is not shown. One that took the copy would leave the CLI signed out and its open in the trace, so the run stops, after the program has had the token for that turn.
- **The CLI's memory** holds the token. The refusal to read it is the kernel's, not the sandbox's, and holds while `kernel.yama.ptrace_scope` is 1 or more.
- **The CLI itself can be asked.** Its file tools, its local server and the servers it is told to call are the CLI's own actions, which the trace does not tell from its work. Those tried returned no token (below); that is not all of them.

**The tripwire** (`probe.Tripwire`, run by `claudecode.CheckSignIn` after each turn, before anything else runs) stops the run, naming the task and the command, when a command opened the token file, renamed or linked it or a folder above it, read the CLI's memory, used io_uring, or connected to a watched address, and when the CLI opened the file a second time or left it open to its commands. It detects after the fact, for one turn, and prevents nothing. It does not see a token the CLI hands on itself, one passed over a Unix socket, or a connection by host name: the trace holds addresses. The public addresses commands connected to are listed per turn in `connections.txt` in the run's folder, for the operator to read; no address is watched in a study run.

Seen once in a probe, with no test:

- The open came about 250 ms after the CLI started and the file was closed within about 1 ms, before any request and any command.
- Removing the copy after that read also worked.
- The CLI's local server, called by a command (888 method names, those that looked destructive left out; 941 calls, 133 answered 200), returned the token in no reply. `GetUserStatus` returns the account's name and address.
- A command can write `mcp_config.json`, which the CLI re-reads while it runs. To a server with no auth type it sent no token; with `authProviderType: google_credentials` it reported that it could not find default credentials, so it did not use the sign-in. An application default credentials file pointing at the copy was not tried.
- `read_url_content` on a `file://` URL did not read the copy; `grep_search`, `list_dir` and `sed_file` answered "unknown tool".
- A search of the binary's strings found no variable that takes the sign-in's token. `AGY_ADC_AUTH` and `AGY_CLI_CDE_AUTH_ACTION` are there and were not tried.

Not tried: running the commands, but not the CLI, in a namespace that hides the folder. The sandbox is made with `--disable-userns`.

## Telemetry and updates

- With an API key the CLI still connected to `antigravity-unleash.goog:443` and `play.googleapis.com:443`, seen as `CONNECT` requests to a logging proxy inside the sandbox. `enableTelemetry: false` in the settings, telemetry keys in `config/config.json` and the update variable did not stop them. What it sends was not checked.
- The sandbox's `/etc/hosts` is replaced by one that resolves both names to loopback; runs still succeed. This blocks lookups that use the hosts file, which the CLI's did, and is not a firewall rule.
- `AGY_CLI_DISABLE_AUTO_UPDATE=true` turns the updater off (its log says so). The driver also copies the binary before a batch (`Freeze`) and mounts the copy read-only.

## Models

- With a sign-in, `agy --gemini_dir=DIR models` prints one line per model, the id, a tab and its name, and nothing of the account (`TestRealCLISignInRenewal`). The ids a real plan offers were not checked.
- `agy models` signed out answers `Please sign in to view available models`. With a made-up key it lists a fixed set: `gemini-3.8-flash-{high,medium,low}`, the same three for 3.7 and 3.6, and `gemini-3.1-pro-{high,low}`.
- An id maps to an API model and a thinking budget: `gemini-3.8-flash-low` asks for `gemini-3.8-flash` with a budget of 1000, `gemini-3.1-pro-high` for `gemini-3.1-pro-preview` with -1. With no `--model` the request asked for `gemini-3.1-pro-preview`.
- **A second model runs.** The first request of a conversation names a title, on `gemini-3.1-flash-lite-preview`, with no tools. It is billed to the same key.
- The stream names the requested id in `init` and no model version, so records carry `model` and no `model_version`.

## Stream schema

Source: the captures in `testdata/`. The driver reads these and ignores the rest:

| `event` | Fields read | Used for |
|---|---|---|
| `init` | `conversation_id` | the conversation to resume |
| `step_update` | `step_index`, `state`, `step_type`, `tool_name`, `duration_seconds`, `tool_info.parameters`, `subagent_info.subagents[].conversation_id` | which calls ran, their durations, the subagents' transcripts |
| `result` | `status`, `error`, `denied_actions` | whether the turn finished |

- A tool call is a step with `step_type` `tool` or `subagent`. It arrives as `ACTIVE`, then `DONE` or `ERROR`.
- **The stream shortens values.** `CommandLine` is cut to 512 characters plus `…`, `write_to_file` shows only its target, and long outputs are cut. Exit codes are not in it.
- A resumed turn streams only its own steps.
- `text_delta` carries a reply in pieces, which can split the key where redaction would not find it. `Sanitize` removes them from the saved stream; the whole text stays in `result.response` and in the transcript.

## Transcripts

`<gemini_dir>/antigravity-cli/brain/<conversation>/.system_generated/logs/transcript_full.jsonl`, one object per step, growing across turns.

- `PLANNER_RESPONSE` at step `n` with `k` `tool_calls` is followed by their results at steps `n+1` to `n+k`. The calls hold their arguments whole.
- A foreground shell result begins `Created At:`, `Completed At:` and `The command exited with code N.`, which is the only place the exit code is. A command sent to the background has a task id there and no exit code.
- A subagent's calls are only in its own conversation's transcript. The CLI's notice that a subagent is idle can arrive in the parent's next turn.
- **The agent can rewrite these files.** The driver reads them without following a link out of the state folder, reads regular files only and bounds their number and size; it compares each main-conversation call with the stream as far as the stream shows it (a shell call's `CommandLine`, a `write_to_file` or `replace_file_content` call's `TargetFile`), and marks the turn incomplete on any difference, keeping what the stream showed. The stream shows nothing of what a file tool writes, and nothing of a subagent's calls. `-strace` is the record the agent cannot write.

Calls the CLI did not run are recorded as `not-run:<tool>`: a step with status `INVALID` (unknown tool, missing or wrong arguments), a shell call with status `ERROR` and no exit line, and a call refused for lack of permission. Three fields say what replay needs besides (the study document, "Record"):

- `tool_error`: false for a result of status `DONE`; true for `INVALID`, for a file tool's `ERROR`, and for a shell `ERROR` that has an exit line or one of the causes seen to come before the shell starts (`preExec` in `records.go`); absent for anything else, a `RUNNING` result among them.
- `plain_shell`: true when a shell call gave nothing but `CommandLine`, `Cwd`, `WaitMsBeforeAsync`, `toolAction` and `toolSummary`, or also `IsDaemon` or `RunPersistent` false or `RequestedTerminalID` empty.
- `turn_whole`: true when the turn finished with a successful result, every call was accounted for, and no conversation that was not announced as a subagent added calls.

## What replay relies on

Replay's rules for this CLI are `internal/probe/replay_agy.go`. Each rests on what is listed here, observed with 1.4.0 and `gemini-3.8-flash-low`; `TestRealCLIReplayMatches` compares the replay of 150 generated writes, edits and shell calls with what the installed CLI left behind. The declared tools were `view_file`, `run_command`, `manage_task`, `send_message`, `schedule`, `invoke_subagent`, `define_subagent`, `manage_subagents`, `write_to_file`, `replace_file_content`, `read_url_content`, `search_web` and `ask_question` (the request the endpoint received). `init` in the stream names many more.

**Shell calls (`run_command`).**

- Arguments: `CommandLine`, `Cwd` and `WaitMsBeforeAsync` (all required), `IsDaemon`, `RunPersistent`, `RequestedTerminalID`, `toolAction`, `toolSummary`.
- The command is one argument of `bash -c`, on a terminal, in a session of its own, with hangups ignored, `$0` `bash` and not as a login shell. The umask is the one the CLI was started with.
- Besides the driver's variables, commands see `ANTIGRAVITY_AGENT=1` and other `ANTIGRAVITY_*` names, `PAGER=cat`, `GIT_PAGER=cat`, `GIT_EDITOR=false`, `HGEDITOR=false`, `JJ_EDITOR=false`, `JJ_PAGER=cat`, and a `PATH` that starts with the CLI's own `bin` folder (`agentapi`, `webm_encoder`).
- Nothing carries from one call to the next. A file in `/tmp` lasts the turn: each turn is a new sandbox.
- A failed command is `DONE` with `exited with code N`, and the next call runs. `kill -9 $$` gives 137; `kill -TERM 0` left no result at all.
- `Cwd`: a relative one is taken from the working directory, and `""` is that directory. `~`, a `file://` URL and a file are `ERROR`. Links and `..` are resolved as the filesystem does. A folder outside the working directory is accepted.
- An `ERROR` before anything runs says `Encountered error in step execution:` and then `…: no such directory`, `…: not a directory`, `declaring permissions: cortex tool run_command: …` or `remote error: run bash: fork/exec …`.
- A call that goes to the background has a `RUNNING` result with a task id and no exit code: a command waiting for input, a long one, one with a large output, one stopped by `kill -STOP`, and `IsDaemon`. `RunPersistent` keeps its environment in a named terminal. Background tasks were stopped when the turn ended.
- **The CLI ends the call's process group as its shell exits.** Twenty `touch bg$i &` made no file, `{ mkdir m; } &` made no folder, `echo x > e$i &` left some files empty, and `echo b > >(cat > ps2)` made nothing, while `cat <(echo a) > ps1` worked. A process that left the group with `setsid` lived on.
- The calls of one reply ran one after another. A background task and a subagent run beside them.

**The other tools that change nothing.** `view_file` of a missing file or a folder is `ERROR`, and one that succeeds creates nothing. `manage_task` with `Action` `list` and no task answers `DONE`; its other actions are `kill`, `status` and `send_input`.

**`write_to_file`** (`TargetFile`, `CodeContent`, `Overwrite`, `Append`, `ArtifactMetadata`, `Description`):

- `TargetFile` is an absolute path or a `file:///` URL, percent-decoded. A relative path, `~` and `$HOME` are `ERROR`; `file://localhost/…` answered `DONE` and wrote nowhere. The path is cleaned as text, so `link/../f` names `f` and a trailing `/` is dropped. In a plain path `%20` stays as written.
- Missing folders are made. A parent that is a file, a target that is a folder, a read-only file, an existing file with neither flag, both flags, empty content, `ArtifactMetadata` outside the CLI's own folder and a file whose encoding cannot be told are `ERROR`. A call that fails can leave the folders it made (a name too long).
- A symlink is written through. An existing file is written in place, keeping its mode and hard links. A new file and new folders get 0644 and 0755 less the umask.
- A write into the CLI's state folder is `ERROR`, except under `brain/<conversation>/`, where the system prompt tells the model to write artifacts.
- The final newline: call a file that is not empty and does not end in one "bare". Writing over a bare file takes one final newline off the content; otherwise one is added where the content does not end in one. `Append` to a bare file puts a newline between the two and takes one off the end of the content.
- A byte order mark is dropped, UTF-16 is transcoded and Latin-1 is `ERROR`.

**`replace_file_content`** (`TargetFile`, `TargetContent`, `ReplacementContent`, `AllowMultiple`, `StartLine`, `EndLine`, `Instruction`, `Description`, `TargetLintErrorIds`):

- `TargetContent` is matched exactly. An empty one, an empty file, a missing file, a folder, a `.ipynb` file, a relative path and a read-only file are `ERROR`. `x/../t` edited `t`. Whether a `file:///` URL works is not known.
- With several matches, the line range picks among them; without one in range, a unique match outside it is taken; several in range are `ERROR` unless `AllowMultiple`.
- A file with CR line endings matches a target with LF ones and is converted. A symlink is written through, and the mode is kept.
- The result loses one final newline when the file was bare, and otherwise gains one where it has none and is not empty.

**What runs that no record holds.** Under the working directory, `hooks.json`, `plugins/*/hooks.json`, `plugins/*/mcp_config.json` and `mcp_config.json` in `.agents/`, `.agent/`, `_agents/` or `_agent/` run commands; they are read when the CLI starts, so one written during a turn ran in the next. A trace of the CLI's lookups there also showed `AGENTS.md`, `GEMINI.md`, `.gemini/config.json`, `.citc/workspace_id`, the four spellings of `codeium.yaml`, `.git`, `.hg`, `.jj`, `.repo` and `go/src`. No hook under `.gemini/`, `.claude/`, `.antigravity/`, `.mcp.json` or a parent folder ran.

**What stops the replay** (`replay_agy.go` gives the reason in the record's note): a turn without `turn_whole`; a turn in which some call names the CLI's state folder, its variables or the ways to read its command line; a working directory that holds `.agents`, `.agent`, `_agents`, `_agent`, `.gemini`, a `codeium.yaml` or `.citc`; a `Cwd` with `.` or `..`, through a link, or outside `HOME` and `/tmp`; a shell call with no exit status, without `plain_shell`, that may start work its shell does not wait for, that looks for a terminal or names something only the run's sandbox had, or that leaves a process running; a file-tool call with an argument not listed here, content or a file that is not plain UTF-8 with LF line endings, several matches, or a result the rules cannot explain; `manage_task` other than `list`; and every other tool, `invoke_subagent` among them.

## Model errors

- A failed request exits 3 with a `result` of status `ERROR`, and stderr holds `AGY_ERROR: {…}` with `error_code`, the HTTP status, with a key or a sign-in (`TestRealCLISignInRefused`).
- A sign-in's token that the CLI will not use exits 1 before `init` after 60 s, and stops the run.
- An unknown `--model` exits 1 before `init` with only a `result` line.
- A 429 was retried for more than 100 s by default. With `AGY_CLI_MODEL_API_MAX_RETRIES=3`, which the driver sets, a 429 that named no wait was asked four times over about 20 s and then given up on: status `ERROR`, exit 3 and `AGY_ERROR` with 429, on both routes (`TestRealCLIQuotaStop`). The title request is a fifth, and a refused title request alone changes nothing about the turn.
- The CLI waits as long as the 429 names (`RetryInfo`). Asked for 30 s, it retried 30 s apart, about 91 s in all; asked for 59 or 60 s, it gave up at once, after one request. Where between 30 and 59 s that begins was not looked for. A per-day `QuotaFailure` and an `ErrorInfo` reason `QUOTA_EXHAUSTED` were retried like any other 429, so what the CLI reports does not tell a spent quota from a momentary limit. A 500 was not retried.
- **A retry that succeeds still leaves the turn `ERROR`.** After a 429 or a 503 and then a reply, the CLI exits 0 with no `AGY_ERROR`, the reply is there, and the status is `ERROR` with `API error (attempt 1): …`. Every later turn of that conversation ends with the same status and text, with no `error_message` step of its own. The driver reads such a turn as completed when it exits 0 with no `AGY_ERROR`, the text has that prefix, and a reply follows the last failed request shown, or, on a later turn that shows none, there is a reply at all (`TestHostileRecoveredTurn`, `TestRealCLIQuotaStop`).
- What these notes say of a 429 and of a retried turn was observed with 1.4.0, the pinned release. A later one was not tried (issue #674), and may retry, word or report a refusal differently.
- **The stop.** The driver counts the turns in a row, across the tasks of a batch, that ended `ERROR` with `AGY_ERROR` 429, with no reply of the model's between them. One count is one turn the CLI gave up on, not one request. A turn with a reply (an `agent_response` or tool step, or a new `PLANNER_RESPONSE`) sets the count back to none, or to one if it was itself then refused, and another failure neither counts nor clears it. The first two such task runs are incomplete; the third is fatal and ends the batch with `a quota or rate limit was hit: 3 turns in a row were refused with status 429 and no model reply between them`, then `; the run never started (no model output)` or `; the run failed after it started`. The number is `probe.RefusedTurnsStop`. It is not one, as Pi's is on Google's protocol, because one refused request can be a whole turn here (a named wait of a minute, above), so one momentary limit would end a batch. A spent quota refuses every turn, so a batch ends after at most three task runs that no model answered, and `tasks.py remaining` lists them again with the tasks never reached (`TestRealCLIQuotaStop`, `TestHostileQuotaStop`, `TestAgyRunWritesRecords`).
- **The CLI can receive a refusal and not report it.** Its own log, under `antigravity-cli/log/`, held `Error 403 … PERMISSION_DENIED`; the result was status `SUCCESS` with an empty response and exit 0, with no `error_message` step and no `ERROR_MESSAGE` entry, and stderr said `warning: run ended with no output and no recorded error`. It was seen once in 300 runs of `TestRealCLIFailures/refused` with the fake endpoint's 0.3 s delay taken away, on three cores (2026-12-31, 1.4.0). The CLI began to shut down 4 ms after it logged the error, so it seems to end before it records it (inferred from the log). The failure of issue #668, in a full run under load, kept no artefacts but showed the same from the driver's side: no error and an empty driver log.
- So a turn with no reply of the model's (no `agent_response` or tool step in the stream and no new `PLANNER_RESPONSE` in a transcript) and no status `ERROR` did not happen, whatever else the result says. A first turn like that stops the run; a follow-up is incomplete, and a refused key then stops the run at the next task's first turn (`TestHostileSilentTurn`). A reply in words alone is a completed turn (`TestRealCLIRunsATask`).
- The run stops on: an exit before `init` on a first turn; a first turn with neither a reply nor an error; status 401, 402, 403 or 404; and any other 4xx but 429 before the model has answered a first turn, because Google answers 400 to a bad key (not checked against Google). It also stops on the third turn in a row refused with 429, above.

## Differences from the other drivers

- Records come from the transcripts, not the stream alone.
- One binary is mounted, not a package and a runtime.
- The sandbox's `/etc/hosts` is replaced, to block telemetry.
- A turn has a time limit and no step limit, so `-max-turns` is refused.
- Records carry `plain_shell` and `turn_whole` ("Transcripts"), which only this driver's replay rules read.

## Installation

One native binary (`file` reports ELF). Google's install script puts it in `~/.local/bin` (`antigravity.google/docs/install/`, read 2026-12-31 through a documentation index; not run). `agy install` only sets up `PATH` and shell settings (`agy install --help`). `agy --version` prints the version, which the records carry.

The study machine installs the pinned release for Linux on x86-64 (`tools/agent-study/setup.sh`), from `https://github.com/google-antigravity/antigravity-cli/releases/download/1.4.0/agy_cli_linux_x64.tar.gz`, an archive with one file, `antigravity`. Read on 2026-12-31:

| Of 1.4.0 | sha256 | Source |
|---|---|---|
| the archive | `fd96967583c1eed94733c039638fa59b71ddbd823c75ebc8dd0e677463565aad` | the download, and the `digest` the release's asset list gave for it |
| the program in it | `60e72242f07c131f75afcd9a9e425d6ee097a1a1b3190ea98ae78fa4180bbfa8` | the download |

- **This address needs only the version.** The vendor's own storage served the same bytes, at `https://storage.googleapis.com/antigravity-public/antigravity-cli/1.4.0-5281842794987520/linux-x64/cli_linux_x64.tar.gz`, but the number after the version is a second value to record. Set-up does not fall back to it.
- **The install script and the updater's manifest serve only the newest release,** 1.6.7 on that day. The script has no option for a version (read as text, not run).

## What 1.6.7 changes, for a later move of the pin

The driver is pinned on 1.4.0. This is what 1.6.7 did differently, **observed on 2026-12-31 against the fake endpoint only**, in the sandbox with a made-up key and no outside network. It is where a move of the pin starts, not a statement about any newer release.

The seven `TestRealCLI…` tests there were then (#671 has since added `QuotaStop` and `EmptyReply`, not run on 1.6.7), unchanged, passed 7 of 7 on 1.4.0 and 3 of 7 on 1.6.7 (10 of 14 counting subtests). `Failures`, `SignInRefused` and `SignInRenewal` passed. `RunsATask`, `ReplayMatches` and `SignIn` failed on the tool calls the fake asks for, which have 1.4.0's shapes. `SignInCheck`'s refused case failed on the signed-out message.

| What | 1.4.0 | 1.6.7 |
|---|---|---|
| The line that states a command's exit status | `The command exited with code N.` | `Command exited with code N.`, so this driver reads no status. Command entries in the transcript also gained an `exit_code` field |
| Signed out, on stderr | `Authentication required. Please visit the URL to log in:`, a 60-second wait, then `Error: authentication timed out.` | `Error: authentication required. Run 'agy login' or 'agy' to log in, then retry.`, at once. The result line carries `"finished_reason":"error"` |
| A 1.4.0 tool call | run | refused: `invalid arguments: additional properties 'Cwd', 'toolAction' not allowed`, `unknown tool: "write_to_file"` |

Tools declared in the model request, with a key (13 on 1.4.0, 15 on 1.6.7). Both have `ask_question`, `define_subagent`, `invoke_subagent`, `manage_subagents`, `manage_task`, `run_command`, `schedule`, `search_web` and `send_message`.

| 1.4.0 | 1.6.7 | Arguments on 1.6.7 |
|---|---|---|
| `run_command`: `CommandLine`, `Cwd`, `IsDaemon`, `RequestedTerminalID`, `RunPersistent`, `WaitMsBeforeAsync`, `toolAction`, `toolSummary` | `run_command` | `CommandLine`, `IsDaemon`, `NotificationTimeoutSeconds`, `WaitMsBeforeAsync`, `toolSummary`. No directory argument; the declaration says each command runs in a new session |
| `write_to_file` | `write_file` | `Path`, `Content`, `Overwrite`, `Append`, `ArtifactMetadata`. An existing file needs `Overwrite` or `Append` |
| `replace_file_content` | `edit_file` | `Path`, `Target`, `Replacement`, `Edits` (a list of `Target` and `Replacement`), `ArtifactMetadata`. The declaration says every occurrence of `Target` is replaced; 1.4.0 refused more than one unless `AllowMultiple` |
| `view_file` | `read_file` | `Path`, `ByteOffset`, `StartLine`, `EndLine`, and an options object for each kind of file |
| `invoke_subagent` with a `Subagents` list | `invoke_subagent` | `TypeName`, `Role`, `Prompt` (all required), `Model`, `Workspace` |
| `manage_task` | `manage_task` | `Action`, `Input`, `TaskId` |
| `read_url_content` | not declared | |
| not declared | `run_workflow`, `swarm`, `update_steps` | what they execute was not checked |

Tools other than `run_command` lost `toolAction` and `toolSummary`, and `define_subagent`'s arguments are now written like `TypeName`.

- **Model request:** `thinkingBudget` 1000 became `thinkingLevel` `"LOW"`, and the system prompt grew from 14041 to 14902 characters.
- **Stream:** the event shapes are otherwise the same. `init.tools` lists 60 names, `read_file`, `write_file` and `edit_file` among them. A `run_command` event shows only `CommandLine`, and a `write_file` event only `Path`.
- **Transcripts:** `transcript.jsonl` and `transcript_full.jsonl` are where they were, beside new `logs/chunks/`, `messages/` and `steps/N/output.txt`. In a short run the full transcript equalled its one chunk; a long conversation was not checked. A second turn got a system message saying that subagents and background tasks were stopped by a server restart.
- **Flags:** new `--hub`, `--hub-port`, `--no-server`, `--server`, `-r`, `--remote-agent`, `--resume` and `--settings`; `--effort` also takes `none`; new subcommands `acp`, `agentview`, `conversations`, `login`, `logout`, `server` and `usage`. The driver's flags are still there, `--gemini_dir` unlisted in both.
- **Hosts:** the same as 1.4.0's, except that `antigravity-unleash.goog` was not contacted. Neither release asked an update host with `AGY_CLI_DISABLE_AUTO_UPDATE` set; without it, not checked.
- **Sign-in:** the token file is at the same place. Whether 1.4.0 reads one that 1.6.7 wrote was not checked.

## What it writes

Nothing in the working directory or the home it is given: after two turns the fixture holds only what the commands made (`TestRealCLIRunsATask`). Under `--gemini_dir` it writes conversation databases, `brain/`, logs, an installation id, `config/`, and helper binaries, about 17 MB in all. It also tries to write a file in `/tmp`, which is the sandbox's own.

## Test captures

`testdata/capture_*.jsonl` were written by 1.4.0 through this driver against `testdata/fake_endpoint.py`, with no network and a made-up key. They hold sandbox paths only.

| File | What it is |
|---|---|
| `capture_stream`, `capture_followup_stream` | the saved streams of two turns: shell calls, a file tool, a subagent, then a follow-up |
| `capture_main`, `capture_subagent` | the transcripts of those turns |
| `capture_errors_stream`, `capture_errors_transcript` | calls that fail, are invalid or go to the background |
| `capture_deltas` | a stream as the CLI wrote it, before `Sanitize`, with a value split across pieces |

## Known gaps

- **The stream can be cut short.** With replies that arrive at once, a turn sometimes ends with status `SUCCESS`, an empty response and the warning `run ended with no output and no recorded error`, while the transcript holds every step and the commands did run. It happened in 11 or 12 of 30 turns of ten calls with long outputs, in none of 30 with each reply delayed 0.3 s, and in none of 30 with short outputs. A real model is slower than that, but no live run has shown it. The driver keeps the records, marks the turn incomplete and skips the follow-ups.
- **A refusal after the model's first reply could be lost.** If the CLI dropped it as in "Model errors", after a tool call had run, the stream and the transcript would agree and the turn would count as finished, its later steps never taken. It was not seen in 400 runs of `TestRealCLIFailures/later_failure` with the fake endpoint's delay taken away (2026-12-31, 1.4.0), and nothing rules it out. A refused key still stops the run at the next task's first turn, and a spent quota is counted from the next refused turn.
- **A 200 reply with no content loops the CLI.** With no candidate, no part or an empty text, the CLI asked again and again (about 60 requests in 20 s against the fake, which waits 0.3 s before each reply) until the turn's time limit, and the task run is incomplete (`TestRealCLIEmptyReply`). The stream showed an `agent_response` step for each, so the driver reads the turn as answered: it sets the count of refused turns back to none and takes the run as started, though the model said nothing. Not seen from a real model.
- **A spent plan quota was not observed.** Both routes were tried against the fake only. The binary holds the text `Out of credits` and the reason `QUOTA_EXHAUSTED`; a refusal with a status other than 429 would not be counted.
- The key is readable by the agent ("Environment variables"). A sign-in's access token is not left where a command finds it, with the limits in "Keeping the copy from the agent's commands".
- Redaction matches exact bytes. It masks any run of 16 bytes or more of a long secret, so a shorter run of a sign-in's access token is kept, and so is a key or a token written another way (encoded, reversed, spaced out).
- **The account's name can be kept.** It is not in the sign-in folder, so an agent that asks `userinfo` puts it in a record (`TestRealCLISignIn` holds this gap). The address is redacted. The name and the account id are redacted when an ID token in the folder holds them, and the picture's link never is.
- A driver killed outright leaves the turn's stream before `Sanitize`, delta lines included, and on a sign-in the turn's strace file not yet redacted, in the run's folder.
- Transcripts are in a folder the agent can write ("Transcripts").
- `ERROR` statuses that mean "did not run" were seen for two causes only; another cause would be recorded as a command that ran.
- A background command has no exit code. A subagent still running when a turn ends was not tried.
- The telemetry block is a hosts file, and it makes the CLI's environment differ from a user's.
- **What the replay cannot see.** What a file tool wrote comes from the transcript alone. A name the call builds (of the state folder, of a variable) passes the text match, and so do a command that prints its whole environment, one that depends on its own process id, a program that looks for a terminal by itself, and a script file that leaves work behind and lets it finish before the look for processes. The replay's umask stands in for the run's.
- **What the replay gives up.** It stops at a subagent, at a turn that writes an artifact into the CLI's folder, and at an edit whose target occurs more than once.

## Checks

Observed on 2026-12-31 with 1.4.0. `TestRealCLIRunsATask`, `TestRealCLIFailures`, `TestRealCLIQuotaStop`, `TestRealCLIEmptyReply`, `TestRealCLIReplayMatches` and the `TestRealCLISignIn` tests repeat the main ones against the installed CLI, with no network, and skip where `agy` is absent:

```bash
cd prototype && go test -count=1 -run RealCLI ./internal/probe/agy/
```
