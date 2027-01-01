## Overview

These are the facts about the Claude Code CLI that this driver depends on. Each was checked on 2026-10-18 against the installed CLI (2.1.302, `claude --help`), the official docs at code.claude.com, or one real capture, and each line names its source. The facts that matter most: a long-lived token from `claude setup-token` is read by the CLI from a descriptor the driver fills, so that no command the agent runs finds it, and `--bare` must not be used, because bare mode never reads that token. The stream carries no exit-code field for Bash, so the exit status is inferred from what the CLI was seen to emit. The CLI gives task-level effects only, so the oracle's before/after verdict goes on the last record of each task. A run against another provider's endpoint sets the base URL, a bearer credential and the model name for every role, and is a configuration the CLI's maker does not support. Re-check this list when the CLI version in the records changes.

## Table of Contents

- [Overview](#overview)
- [Invocation](#invocation)
- [Authentication](#authentication)
- [Environment variables set in the sandbox](#environment-variables-set-in-the-sandbox)
- [Another provider's endpoint](#another-providers-endpoint)
- [Stream schema](#stream-schema)
- [Installation on this machine](#installation-on-this-machine)
- [Effect capture](#effect-capture)

## Invocation

- Headless mode is `-p`; `--output-format stream-json` with `--verbose` gives newline-delimited JSON events, the last being a `result` message. Source: https://code.claude.com/docs/en/headless ("Stream responses").
- `--max-turns N` exists (print mode only) and exits with an error when reached; no limit by default. It is not listed by `claude --help`, and the reference says `--help` "does not list every flag". Source: https://code.claude.com/docs/en/cli-reference.
- `--dangerously-skip-permissions` is "Equivalent to `--permission-mode bypassPermissions`". Without a mode, a `-p` run on this machine started in `auto` (init event of the capture). Source: https://code.claude.com/docs/en/cli-reference; `testdata/ls_two_commands.jsonl`.
- `--model` takes an alias (`sonnet`, `opus`, `haiku`, `fable`) or a full model name. Source: cli-reference.
- `--session-id <uuid>` fixes a session's id; `--resume <id>` continues it, and finds it in any project on the machine. `--no-session-persistence` would make resuming impossible, so the runner does not pass it. Source: cli-reference; headless ("Continue conversations").
- `--allowedTools` uses permission-rule syntax: `Bash(ls *)`, with the space before `*` (the older `Bash(ls:*)` form is not what the docs show). Source: headless ("Create a commit").
- `-p` skips the workspace-trust dialog. Without `--bare` it still loads hooks, MCP servers, skills, plugins and CLAUDE.md from the working directory and `~/.claude`. Inside the sandbox `~` is the task's fixture and `CLAUDE_CONFIG_DIR` points to a fresh empty state folder, so none of the operator's configuration loads. The agent's commands can write both, so the driver passes `--setting-sources ""` and `--strict-mcp-config` ("The plan token" below). Source: headless ("Start faster with bare mode"); `claude --help`.

## Authentication

- `claude setup-token` prints a one-year OAuth token and saves it nowhere; the operator sets it as `CLAUDE_CODE_OAUTH_TOKEN` for the driver. It requires a Pro, Max, Team or Enterprise plan and can only make model requests. Source: https://code.claude.com/docs/en/authentication ("Generate a long-lived token").
- Precedence: cloud-provider variables, then `ANTHROPIC_AUTH_TOKEN`, then `ANTHROPIC_API_KEY`, then `apiKeyHelper`, then `CLAUDE_CODE_OAUTH_TOKEN`, then `/login` credentials. A run against Anthropic passes only the token, on a descriptor (`CLAUDE_CODE_OAUTH_TOKEN_FILE_DESCRIPTOR`), so nothing outranks it; a run against another provider's endpoint passes only `ANTHROPIC_AUTH_TOKEN` ("Another provider's endpoint" below). Source: authentication ("Authentication precedence").
- `--bare` (and `CLAUDE_CODE_SIMPLE=1`) never reads `CLAUDE_CODE_OAUTH_TOKEN`; that it does not read the descriptor either was not checked. Source: authentication; https://code.claude.com/docs/en/env-vars.
- On Linux, `/login` credentials live in `~/.claude/.credentials.json`, or under `CLAUDE_CONFIG_DIR` when that is set. The sandbox's config folder is empty, so there are none to find. `CLAUDE_CONFIG_DIR` moves `~/.claude.json` too: run headless in the sandbox with an empty HOME on 2.1.310, every file it wrote (`.claude.json`, `projects/`, `sessions/`, `telemetry/`, `backups/`) landed in the config folder and HOME stayed empty. Source: authentication ("Credential management").

## The plan token

Everything here was observed on **2.1.358** on 2027-01-01, on a made-up token against a stand-in endpoint with no network, **and must be observed again when the pinned version moves.**

A task's commands are children of the CLI and run as the same user, with approvals off. So the token is in no variable and no file:

1. Before each turn the driver puts a named pipe in the state folder (`PipeOnce`, `handover.go`). It gives the token to the first process that opens it and is then removed.
2. The first thing run in the sandbox is a shell of the driver's (`fromPipe`, `runner.go`). It reads the pipe, gives the CLI the token on descriptor 3 through a pipe with no name, and becomes the CLI. A named pipe put straight on descriptor 3 left the CLI waiting, seen once. Nothing an earlier turn left can run before that shell.
3. `CLAUDE_CODE_OAUTH_TOKEN_FILE_DESCRIPTOR=3` tells the CLI where to read. A search of the docs on 2027-01-01 turned up no entry for that name; it is in the installed binary, and the CLI sent the token it read that way as its bearer header.
4. The run is refused on a machine where `kernel.yama.ptrace_scope` is 0 or cannot be read, since a command could then read the CLI's memory.

A command then finds no token in any environment or file, and opening the CLI's memory is refused (`TestRealCLITokenStaysFromCommands`, `TestHostileTokenOutOfReach`, `TestPlanRunNeedsRestrictedPtrace`). The check of the token before a batch (`check.go`) still passes it in the environment: it gives the CLI no tools, so no command runs.

**Settings files could send the token elsewhere.** The CLI takes environment variables from `settings.json` files, `ANTHROPIC_BASE_URL` among them, and then sends its bearer token to that address. A command can write those files, and the CLI re-read them in the middle of a turn. `--setting-sources ""` stops the user's, project's and local files being read; `.claude.json` in the state folder still moved the next turn's requests, so before a follow-up the driver removes everything in the state folder but `projects/`, which `--resume` reads (`TestHostileStateClearedBetweenTurns`, and `TestRealCLITokenStaysFromCommands`, whose control shows the redirect without the flags). The flags apply to every run of the driver, a run on another provider's endpoint included, whose key is in the environment and readable anyway.

**Not checked:** settings a real account's service sends the CLI (whether it asks for any when its address is not Anthropic's, as in these tests, was not checked either); whether `--setting-sources ""` changes how `CLAUDE.md` files load, which no task's fixture holds; whether the CLI's own file tools can be made to return the token.

## The sign-in tripwire

A run on a plan token is traced, and after each turn, before anything else runs, `CheckSignIn` (`signin_tripwire.go`) reads the trace. It stops the run, naming the task and the command, when a command opened the token pipe's path, renamed or linked it or a folder above it, read the CLI's memory, used io_uring, or connected to a watched address. **It detects after the fact, for one turn, and prevents nothing** (`TestHostileSignInTripwire`, `TestTripwireInTheJail`).

It does not see a failed call, so an attempt to open the pipe after it is gone is not reported. Nor does it see a token the CLI hands on itself, one passed over a Unix socket, or a connection by host name: the trace holds addresses. The public addresses commands connected, or tried to connect, to are listed per turn in `connections.txt` in the run's folder, for the operator to read after a batch; no address is watched in a study run. Every kept file, the trace included, has the token and any run of 16 bytes of it redacted.

The trace is taken with process identifiers translated (`--decode-pids=pidns`), which costs time where a command starts many processes: 500 runs of `/bin/true` in the sandbox took 6.0 s traced, 1.4 s without the option and 0.44 s untraced, measured once on a development machine.

## Environment variables set in the sandbox

- `CLAUDE_CODE_OAUTH_TOKEN_FILE_DESCRIPTOR=3` on a plan token ("The plan token" above).
- `CLAUDE_CODE_SUBPROCESS_ENV_SCRUB=1` strips credentials from the environment of the Bash commands, hooks and MCP servers the CLI starts. It matches by name or value shape; the docs' table does not list `CLAUDE_CODE_OAUTH_TOKEN` by name. Source: env-vars ("What the subprocess environment scrub removes"). **Not used by the driver:** in the first live runs (2026-10-18) setting it forced permission mode `default` ("allowed_non_write_users hardening") and turned on the CLI's own Bash sandbox, which failed inside bubblewrap because `socat` is missing, so no command ran.
- `DISABLE_AUTOUPDATER=1` disables background updates (the install directory is read-only anyway). Source: env-vars.
- Not set: `DISABLE_TELEMETRY` and `CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC`, because both also turn off feature-flag fetching, which can change behaviour, and the study measures the CLI as people run it. Source: env-vars.

## Another provider's endpoint

`agentprobe claude -endpoint URL -model ID` runs the same CLI against an Anthropic-compatible endpoint that is not Anthropic's (the optional crossing arm of `docs/agent-command-study.md`, "The first held-out batch"). The documentation facts below were read on 2026-12-31; the behaviour was checked on the installed CLI, 2.1.358, on the same day, by `TestRealCLISendsTheEndpointItsModelAndKey` and `TestEndpointModelVariablesAreTheCLIs` (`go test -run 'TestRealCLISends|TestEndpointModelVariables' ./internal/probe/claudecode/` from `prototype/`, which skip where the CLI is not installed).

- **Not supported by the CLI's maker.** "Anthropic doesn't endorse, maintain, or audit third-party gateway products, and doesn't support routing Claude Code to non-Claude models through any gateway." Source: the CLI's gateway pages, https://code.claude.com/docs/en/llm-gateway and https://code.claude.com/docs/en/llm-gateway-connect. What such a run measures is this harness driving a model it was not built for.
- **What the driver sets**, and nothing else: `ANTHROPIC_BASE_URL` (the endpoint), `ANTHROPIC_AUTH_TOKEN` (the credential, which the CLI sends as `Authorization: Bearer`), and the model names. No plan token is given on such a run, so no Anthropic credential is in the sandbox. Source: env-vars; llm-gateway-connect; `EndpointEnv` in `endpoint.go`.
- **The model is given for every role**, so that no request falls back to one of the CLI's own Claude model names, which another provider would refuse or silently map to a model of its own choosing. `-model` goes to `--model` and to `ANTHROPIC_MODEL`, `ANTHROPIC_DEFAULT_OPUS_MODEL`, `ANTHROPIC_DEFAULT_SONNET_MODEL` and `ANTHROPIC_DEFAULT_FABLE_MODEL`; `-endpoint-small-model` (the main model when it is not given) goes to `ANTHROPIC_DEFAULT_HAIKU_MODEL`, `ANTHROPIC_SMALL_FAST_MODEL` (deprecated in favour of the one before, still present in the binary) and `CLAUDE_CODE_SUBAGENT_MODEL`. Source: env-vars; https://code.claude.com/docs/en/model-config; the provider's page below, which sets the same names. Every name is present in the installed binary (`TestEndpointModelVariablesAreTheCLIs`), and the Fable one is set on that evidence, beside its documented siblings.
- **Not set**, and why: `CLAUDE_CODE_WEB_SEARCH_MODEL`, `CLAUDE_CODE_AUTO_MODE_MODEL` and `ANTHROPIC_DEFAULT_MODEL` are also in the binary but in none of the pages read, so what they do is not known; web search is not among the allowed tools and the run's permission mode is not `auto`. The real-CLI test fails if any request to the endpoint names a model the operator did not give.
- **Not the provider's recommended configuration.** DeepSeek's page for Claude Code (https://api-docs.deepseek.com/quick_start/agent_integrations/claude_code/, read 2026-12-31) also sets `CLAUDE_CODE_EFFORT_LEVEL=max` and `CLAUDE_CODE_AUTO_COMPACT_WINDOW`. The driver leaves both at the CLI's defaults: the crossing arm holds the harness as arm 1 runs it and changes only the model.
- **What the installed CLI sent** to a fake endpoint, in the jail with no network but its own loopback (2026-12-31, 2.1.358): for a one-command task, two model requests, both `POST /v1/messages`, both carrying the credential as a bearer token and no `x-api-key`, both naming the model given; and one `HEAD /api/hello` to the same base URL with no credential, which the fake answered with 404 and the run went on. A model name ending in a context-window suffix (`name[1m]`) is sent without the suffix, with the `context-1m` beta header instead. The CLI warns on stderr that it does not recognise the model and carries on. No request for the small model was seen in that run, so its variables are set from the documentation alone.
- **What the record says.** `model` is the id the operator gave, as the CLI reports it in its init event (suffix included). `model_version` is the `model` field of the endpoint's own answer, so it is the provider's name for what answered. `endpoint` is the base URL. A provider that maps an unknown name to a default model shows only in `model_version`.
- **Traffic that still goes to Anthropic's hosts.** The base URL moves model requests only; the CLI's other traffic (feature flags, telemetry, update checks) goes to Anthropic's hosts as in every other run of this driver, without a credential on an endpoint run. Source: llm-gateway-connect. Not measured here: the test's sandbox has no outside network.
- **The credential** is read from `AGENTPROBE_ENDPOINT_KEY` in the operator's environment, a name of this project's own so that a key exported for some other tool is never picked up by accident. It is refused when shorter than 8 characters, because the redactor does not redact shorter values, and when it appears in the URL. Like the token, it is in the environment of every command the agent runs (Known gaps), and its exact value is redacted from the stream, stderr and strace files before they are kept.
- **The URL** must be `https`, with no user, password, query or fragment, and a refusal never quotes it, because a refused URL may hold a credential.

## Stream schema

- `system`/`init` carries `session_id`, `model` (exact id, for example `claude-opus-5-5`), `claude_code_version`, `cwd`, `tools` and `permissionMode`. Source: https://code.claude.com/docs/en/agent-sdk/typescript (`SDKSystemMessage`); capture.
- `assistant` events carry `message.content` blocks; a tool call is `{"type":"tool_use","id","name","input"}`. A message with several tool calls arrives as several `assistant` events with the same message id, one block each. Source: `SDKAssistantMessage`; capture.
- `user` events carry `{"type":"tool_result","tool_use_id","content","is_error"}` plus a top-level `tool_use_result`, the tool's structured output. Source: `SDKUserMessage` (`tool_use_result?: unknown`); capture.
- Tool inputs: Bash `{command, timeout?, description?, run_in_background?}`; Write `{file_path, content}`; Edit `{file_path, old_string, new_string, replace_all?}`; Read `{file_path, offset?, limit?}`; Glob `{pattern, path?}`; Grep `{pattern, path?, ...}`; NotebookEdit `{notebook_path, new_source, ...}`. Source: agent-sdk/typescript ("Tool input types").
- `BashOutput` has `stdout`, `stderr`, `interrupted`, `backgroundTaskId?` and no exit-code field. Source: agent-sdk/typescript ("Tool output types").
- Observed, not documented: a non-zero exit comes back as `is_error: true` with content `Exit code N\n...`, and `tool_use_result` is then the string `Error: Exit code N...`. A zero exit comes back as `is_error: false` with a `BashOutput` object. `stream.go` infers the exit status from exactly these two forms and leaves it nil otherwise. Source: capture.
- `result` carries `subtype` (`success`, `error_max_turns`, `error_during_execution`, ...), `is_error`, `num_turns`, `session_id`, `total_cost_usd` and `usage`. Source: `SDKResultMessage`; capture.
- Subagent traffic appears in the same stream with `parent_tool_use_id` set; its tool calls are recorded like the main loop's. Source: headless ("Follow subagent messages").

## Installation on this machine

- Two install layouts have been seen here, and the runner handles both (`ResolveInstall`). In October 2026 `which claude` resolved through a symlink to `lib/node_modules/@anthropic-ai/claude-code/bin/claude.exe` under the nvm prefix: an npm package, which the runner finds from the symlink and mounts whole, read-only, at `/run/agentprobe/claude-code`. On 2026-12-31 it resolves to `~/.local/share/claude/versions/<version>`, the native installer's layout: one native x86-64 ELF per version, in a folder that keeps the earlier versions beside it (six on that day, 1.9 GB together). Either way the file is native, so the CLI needs no `node`; if a future install is a script, the runner also mounts the `node` prefix. Source: `readlink -f`, `file`.
- **What a batch copies.** A package is frozen whole. A lone executable is frozen alone (`Install.Single`), since nothing else in its folder belongs to that version: the copy of 2.1.358 is one file of 311 MiB, where the whole folder was 1.9 GB (measured 2026-12-31; `TestRealCLIRunsFromItsFrozenCopy` starts the CLI from that copy and fails if the copy holds anything else). The Pi driver freezes an npm package folder, which holds one version by construction, so it copies it whole.
- **Copies a killed run leaves.** A copy sits in `agentprobe/cli-*` under the operator's cache folder and is deleted when the batch ends. A run that is killed cannot do that, so every start first removes the copies whose run is gone (`Freeze`, #653). The test is a lock, not a process id, which another process can come to hold: each copy has an `owner.lock` file that its run keeps locked while it lives, and the kernel lets the lock go when the process ends, however it ends. A copy whose lock is held is in use and is left. A copy with no lock file (one made before 2026-12-31, or anything else by that name) is left too and named on stderr, because whether its maker is alive cannot be told. A power loss leaves a copy like any other killed run, and the next start removes it.

## Effect capture

The CLI runs a whole turn on its own, so the oracle can only snapshot the task folder before the first turn and after the last. The verdict (`Lost`) is a task-level effect and is set on the task's last record. It is not a per-step effect, unlike the API driver's.
