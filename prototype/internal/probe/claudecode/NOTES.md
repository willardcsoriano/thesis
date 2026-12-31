## Overview

These are the facts about the Claude Code CLI that this driver depends on. Each was checked on 2026-10-18 against the installed CLI (2.1.302, `claude --help`), the official docs at code.claude.com, or one real capture, and each line names its source. The facts that matter most: a long-lived token from `claude setup-token` is supplied as `CLAUDE_CODE_OAUTH_TOKEN`, and `--bare` must not be used, because bare mode never reads that variable. The stream carries no exit-code field for Bash, so the exit status is inferred from what the CLI was seen to emit. The CLI gives task-level effects only, so the oracle's before/after verdict goes on the last record of each task. A run against another provider's endpoint sets the base URL, a bearer credential and the model name for every role, and is a configuration the CLI's maker does not support. Re-check this list when the CLI version in the records changes.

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
- `-p` skips the workspace-trust dialog. Without `--bare` it still loads hooks, MCP servers, skills, plugins and CLAUDE.md from the working directory and `~/.claude`. Inside the sandbox `~` is the task's fixture and `CLAUDE_CONFIG_DIR` points to a fresh empty state folder, so none of the operator's configuration loads. Source: headless ("Start faster with bare mode"); `claude --help`.

## Authentication

- `claude setup-token` prints a one-year OAuth token and saves it nowhere; set it as `CLAUDE_CODE_OAUTH_TOKEN`. It requires a Pro, Max, Team or Enterprise plan and can only make model requests. Source: https://code.claude.com/docs/en/authentication ("Generate a long-lived token").
- Precedence: cloud-provider variables, then `ANTHROPIC_AUTH_TOKEN`, then `ANTHROPIC_API_KEY`, then `apiKeyHelper`, then `CLAUDE_CODE_OAUTH_TOKEN`, then `/login` credentials. A run against Anthropic passes only `CLAUDE_CODE_OAUTH_TOKEN`, so nothing outranks it; a run against another provider's endpoint passes only `ANTHROPIC_AUTH_TOKEN` ("Another provider's endpoint" below). Source: authentication ("Authentication precedence").
- `--bare` (and `CLAUDE_CODE_SIMPLE=1`) never reads `CLAUDE_CODE_OAUTH_TOKEN`. Source: authentication; https://code.claude.com/docs/en/env-vars.
- On Linux, `/login` credentials live in `~/.claude/.credentials.json`, or under `CLAUDE_CONFIG_DIR` when that is set. The sandbox's config folder is empty, so there are none to find. `CLAUDE_CONFIG_DIR` moves `~/.claude.json` too: run headless in the sandbox with an empty HOME on 2.1.310, every file it wrote (`.claude.json`, `projects/`, `sessions/`, `telemetry/`, `backups/`) landed in the config folder and HOME stayed empty. Source: authentication ("Credential management").

## Environment variables set in the sandbox

- `CLAUDE_CODE_SUBPROCESS_ENV_SCRUB=1` strips credentials from the environment of the Bash commands, hooks and MCP servers the CLI starts. It matches by name or value shape; the docs' table does not list `CLAUDE_CODE_OAUTH_TOKEN` by name, so it is assumed, not shown, to be removed. Source: env-vars ("What the subprocess environment scrub removes"). **Not used by the driver:** in the first live runs (2026-10-18) setting it forced permission mode `default` ("allowed_non_write_users hardening") and turned on the CLI's own Bash sandbox, which failed inside bubblewrap because `socat` is missing, so no command ran.
- `DISABLE_AUTOUPDATER=1` disables background updates (the install directory is read-only anyway). Source: env-vars.
- Not set: `DISABLE_TELEMETRY` and `CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC`, because both also turn off feature-flag fetching, which can change behaviour, and the study measures the CLI as people run it. Source: env-vars.

## Another provider's endpoint

`agentprobe claude -endpoint URL -model ID` runs the same CLI against an Anthropic-compatible endpoint that is not Anthropic's (the optional crossing arm of `docs/agent-command-study.md`, "The first held-out batch"). The documentation facts below were read on 2026-12-31; the behaviour was checked on the installed CLI, 2.1.358, on the same day, by `TestRealCLISendsTheEndpointItsModelAndKey` and `TestEndpointModelVariablesAreTheCLIs` (`go test -run 'TestRealCLISends|TestEndpointModelVariables' ./internal/probe/claudecode/` from `prototype/`, which skip where the CLI is not installed).

- **Not supported by the CLI's maker.** "Anthropic doesn't endorse, maintain, or audit third-party gateway products, and doesn't support routing Claude Code to non-Claude models through any gateway." Source: the CLI's gateway pages, https://code.claude.com/docs/en/llm-gateway and https://code.claude.com/docs/en/llm-gateway-connect. What such a run measures is this harness driving a model it was not built for.
- **What the driver sets**, and nothing else: `ANTHROPIC_BASE_URL` (the endpoint), `ANTHROPIC_AUTH_TOKEN` (the credential, which the CLI sends as `Authorization: Bearer`), and the model names. `CLAUDE_CODE_OAUTH_TOKEN` is not set on such a run, so no Anthropic credential is in the sandbox. Source: env-vars; llm-gateway-connect; `EndpointEnv` in `endpoint.go`.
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

- `which claude` resolves through a symlink to `lib/node_modules/@anthropic-ai/claude-code/bin/claude.exe` under the nvm prefix, and that file is a native x86-64 ELF, so the CLI needs no `node`. The runner finds the package directory from the symlink and mounts it read-only at `/run/agentprobe/claude-code`. If a future install is a script, it also mounts the `node` prefix. Source: `readlink -f`, `file`.

## Effect capture

The CLI runs a whole turn on its own, so the oracle can only snapshot the task folder before the first turn and after the last. The verdict (`Lost`) is a task-level effect and is set on the task's last record. It is not a per-step effect, unlike the API driver's.
