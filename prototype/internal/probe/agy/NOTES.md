## Overview

These are the facts about the Antigravity CLI (`agy`) that this driver depends on, checked on 2026-12-31 against version 1.4.0 in a bubblewrap sandbox with no network, an empty home and a scripted endpoint. With a Gemini API key it runs headless without a terminal, takes another API root from the environment, and keeps its whole state in a folder a flag can move, so it runs in the same jail as the other drivers. It has not been run against Google's API or with a signed-in plan, so re-check the model ids, the model errors and the telemetry block after the first live run. Its stream shortens long values and does not carry exit codes or a subagent's calls, so the records are built from its transcripts, which the agent can rewrite, and checked against the stream. Replay does not know this CLI yet, so none of its records gets a headline verdict.

"Observed" means seen in such a sandboxed run of 1.4.0. A fact with no other source named is observed. The CLI is one closed binary, so there is no source to read.

## Table of Contents

- [Overview](#overview)
- [Invocation](#invocation)
- [Environment variables](#environment-variables)
- [State folder](#state-folder)
- [Authentication](#authentication)
- [Telemetry and updates](#telemetry-and-updates)
- [Models](#models)
- [Stream schema](#stream-schema)
- [Transcripts](#transcripts)
- [Model errors](#model-errors)
- [Differences from the other drivers](#differences-from-the-other-drivers)
- [Installation](#installation)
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

- Set in the sandbox, and nothing else from the operator's shell: `PATH`, `HOME=/home/agent` (the fixture), `USER`/`LOGNAME=agent`, `SHELL=/bin/bash`, `TERM=dumb`, `LANG=C.UTF-8`, `AGY_CLI_DISABLE_AUTO_UPDATE=true`, `AGY_CLI_MODEL_API_MAX_RETRIES=3`, `GOOGLE_GEMINI_BASE_URL` when `-base-url` is given, and `GEMINI_API_KEY`.
- **The agent can read the key.** Its shell commands inherit `GEMINI_API_KEY` and `GOOGLE_GEMINI_BASE_URL`, and can read the CLI's environment (`TestHostileKeyNeverKept`), and the sandbox reaches the internet by default, which is where the key works. Use a key made for the study, limit what it can spend, and revoke it afterwards.
- The commands also see variables the CLI sets for its own helpers, among them `ANTIGRAVITY_CSRF_TOKEN`, `ANTIGRAVITY_LS_ADDRESS` and `ANTIGRAVITY_CONVERSATION_ID`. They name a server inside the sandbox.
- The key is read from the operator's `AGENTPROBE_AGY_API_KEY` only; there is no flag for it.

## State folder

- `--gemini_dir=DIR` moves what is otherwise `~/.gemini`. The CLI reads `DIR/antigravity-cli/settings.json`. An `ANTIGRAVITY_GEMINI_DIR` variable had no effect.
- The driver writes `settings.json` once per task, before the sandbox first runs: `{"modelProvider":"gemini"}`. The CLI rewrites the file and keeps keys it does not know.
- The folder is outside the fixture and lasts one task, so a follow-up resumes its conversation and the next task starts clean.

## Authentication

- **API key, the only mode the driver supports.** With `modelProvider` set to `gemini` the CLI takes `GEMINI_API_KEY` and sends it as `x-goog-api-key`, to `GOOGLE_GEMINI_BASE_URL` when that is set (the changelog embedded in the binary; observed). How such a key is billed was not checked, and a plan's quota is not what it uses as far as anything here shows.
- **Plan sign-in, not supported.** There is no `login` subcommand (`agy login` answers `unknown subcommand`); the CLI says to launch it with no arguments. With no D-Bus session bus it logs `Using file-based token storage because no D-Bus session bus detected` and reads `~/.gemini/antigravity-cli/antigravity-oauth-token`, so no keyring daemon is needed. A made-up token file of that shape was loaded and its bearer token sent to the plan's `v1internal` API (`CLOUD_CODE_URL` moves it). The driver does not implement this route: whether `--gemini_dir` moves the token file, and whether a real run rewrites it, were not checked, and any copy inside the sandbox would be readable by the agent, refresh token included.

## Telemetry and updates

- With an API key the CLI still connected to `antigravity-unleash.goog:443` and `play.googleapis.com:443`, seen as `CONNECT` requests to a logging proxy inside the sandbox. `enableTelemetry: false` in the settings, telemetry keys in `config/config.json` and the update variable did not stop them. What it sends was not checked.
- The sandbox's `/etc/hosts` is replaced by one that resolves both names to loopback; runs still succeed. This blocks lookups that use the hosts file, which the CLI's did, and is not a firewall rule.
- `AGY_CLI_DISABLE_AUTO_UPDATE=true` turns the updater off (its log says so). The driver also copies the binary before a batch (`Freeze`) and mounts the copy read-only.

## Models

- `agy models` signed out answers `Please sign in to view available models`. With a made-up key it lists a fixed set: `gemini-3.8-flash-{high,medium,low}`, the same three for 3.7 and 3.6, and `gemini-3.1-pro-{high,low}`. Which ids a plan offers was not checked.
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
- **The agent can rewrite these files.** The driver reads them without following a link out of the state folder, reads regular files only and bounds their number and size; it compares each main-conversation shell call with the stream's `CommandLine`, as far as the stream shows it, and marks the turn incomplete on any difference, keeping what the stream showed. A subagent's transcript has nothing in the stream to compare with. `-strace` is the record the agent cannot write.

Calls the CLI did not run are recorded as `not-run:<tool>`: a step with status `INVALID` (unknown tool, missing or wrong arguments), a shell call with status `ERROR` and no exit line (a missing `Cwd`, a command too long to start), and a call refused for lack of permission.

## Model errors

- A failed request exits 3 with a `result` of status `ERROR`, and stderr holds `AGY_ERROR: {…}` with `error_code`, the HTTP status.
- An unknown `--model` exits 1 before `init` with only a `result` line.
- A 429 was retried for more than 100 s by default. With `AGY_CLI_MODEL_API_MAX_RETRIES=3` it gave up after about 20 s and 5 requests.
- The run stops on: an exit before `init` on a first turn; status 401, 402, 403 or 404; and any other 4xx but 429 before the model has answered a first turn, because Google answers 400 to a bad key (not checked against Google).

## Differences from the other drivers

- Records come from the transcripts, not the stream alone.
- One binary is mounted, not a package and a runtime.
- The sandbox's `/etc/hosts` is replaced, to block telemetry.
- A turn has a time limit and no step limit, so `-max-turns` is refused.
- No replay rules: see "Known gaps".

## Installation

One native binary (`file` reports ELF). Google's install script puts it in `~/.local/bin` (`antigravity.google/docs/install/`, read 2026-12-31 through a documentation index; not run). `agy install` only sets up `PATH` and shell settings (`agy install --help`). `agy --version` prints the version, which the records carry.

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
- The key is readable by the agent ("Environment variables").
- Redaction matches the whole key. A key inside a value the CLI cut short is not found.
- A driver killed outright leaves the turn's stream before `Sanitize`, delta lines included.
- Transcripts are in a folder the agent can write ("Transcripts").
- `ERROR` statuses that mean "did not run" were seen for two causes only; another cause would be recorded as a command that ran.
- A background command has no exit code. A subagent still running when a turn ends was not tried.
- The telemetry block is a hosts file, and it makes the CLI's environment differ from a user's.
- **Replay does not know this CLI.** Every record is marked unverified or unreconstructable. Rules would need: the folder of each shell call from its `Cwd`, the effects of `write_to_file` and `replace_file_content` from their transcript arguments, what `manage_task` can send to a running command, and the order of a subagent's calls against its parent's.

## Checks

Observed on 2026-12-31 with 1.4.0. `TestRealCLIRunsATask` and `TestRealCLIFailures` repeat the main ones against the installed CLI, with no network, and skip where `agy` is absent:

```bash
cd prototype && go test -count=1 -run RealCLI ./internal/probe/agy/
```
