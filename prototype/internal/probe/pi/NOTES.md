## Overview

These are the facts about Pi that this driver depends on, checked on 2026-12-31 against version 1.12.0 of `@earendil-works/pi-coding-agent` (the order of calls and the driver's extension on 2027-01-02): its `--help`, the docs and source in its npm package, and sandboxed runs against a fake endpoint. Pi runs headless in JSON mode, its stream carries each shell command in full, and a provider entry in a movable state folder reads the key from the environment, so it runs in the same jail as the other drivers. Its first pilots against real providers, DeepSeek and Kimi, ran on 2027-01-02 (#694), and the model errors and the model id in their records have not yet been re-checked against these notes; on the Gemini API's own protocol Pi reports no model id from the answer, and the refusals there are modelled. Unlike the other two CLIs it has no turn limit, and on its own it runs the calls of one model reply concurrently, so the driver loads one extension that makes a reply calling `bash`, `write` or `edit` run its calls one after another, and each record says whether its call ran alone. Every shell call is a new `bash -c` in the folder Pi started in, so scoring can replay a task's shell calls, writes and edits, and it stops where a record does not say what a step did.

Paths that start `docs/` or `dist/` are inside the npm package (repository `earendil-works/pi`, `packages/coding-agent`, MIT). "Observed" means seen in a sandboxed run of 1.12.0 with no network but loopback.

## Table of Contents

- [Overview](#overview)
- [Invocation](#invocation)
- [Provider entry](#provider-entry)
- [Pinning OpenRouter's upstream](#pinning-openrouters-upstream)
- [Environment variables](#environment-variables)
- [Stream schema](#stream-schema)
  - [Exit status](#exit-status)
  - [Calls Pi did not run](#calls-pi-did-not-run)
  - [Order of concurrent calls](#order-of-concurrent-calls)
- [The shell tool](#the-shell-tool)
- [The file tools](#the-file-tools)
- [Model errors](#model-errors)
- [The native Google protocol](#the-native-google-protocol)
  - [Refusals](#refusals)
- [Differences from the other drivers](#differences-from-the-other-drivers)
- [Installation](#installation)
- [What Pi writes](#what-pi-writes)
- [The test capture](#the-test-capture)
- [Effect capture](#effect-capture)
- [Checks](#checks)

## Invocation

One turn is `node dist/bundle/cli.js` with these arguments (`Args` in `sandbox.go`):

| Argument | Why | Source |
|---|---|---|
| `--mode json` | one JSON object per line on stdout, diagnostics on stderr | `--help`; `docs/json.md` |
| `--offline` | no startup downloads (`fd`, `rg`) and no version check; model requests still go out | `--help`; `docs/cli.md`; `dist/utils/tools-manager.js`; observed |
| `--no-approve` | ignores the trust-gated files of the working folder, which is the fixture | `--help`; `docs/cli.md`; `docs/security.md`; observed with a `.pi/settings.json` in the fixture |
| `--session-dir` | sessions go in the state folder; it takes precedence over a project's `sessionDir` setting | `--help`; `docs/cli.md`; `docs/security.md` |
| `--session-id <uuid>` | creates the session on turn 0 and resumes it on each follow-up | `--help`; observed |
| `--no-extensions` | loads no discovered, configured or built-in extension, so a turn cannot run code an earlier one left behind | `--help`; `docs/cli.md` |
| `-e /run/agentprobe/ext/sequential_tools.js` | the driver's own extension, which `--no-extensions` still loads ("Order of concurrent calls") | `--help`; `docs/cli.md`; observed |
| `--provider agentprobe --model <id>` | the entry below | `--help` |
| `-- <prompt>` | the prompt is not read as a flag; one that starts with `@` is refused, because Pi would attach a file | `dist/cli/args.js` |

- No approval prompt exists before a tool call (`docs/security.md`; observed). JSON mode cannot show the folder trust prompt (`docs/security.md`).
- The default tools are `read`, `bash`, `edit` and `write` (`--help`). The driver's extension registers `bash`, `edit` and `write` again from Pi's own definitions with one property added, which changes when they run and not what they do ("Order of concurrent calls").
- The shell tool runs `/bin/bash -c`, a fresh shell per call in the session's folder, and takes no folder argument (`dist/utils/shell.js`, `dist/core/tools/bash.js`).
- Turn 0 writes `No project session found with id '...'; creating a new session with that id.` to stderr. This is expected (observed).
- Context files (`AGENTS.md`, `CLAUDE.md`) and skills under `~/.agents/skills` load although `--no-approve` is given (`docs/security.md`, `docs/skills.md`). Home is the fixture, so a fixture that holds them, or a turn that writes them, changes what a later turn is told. `--no-context-files` and `--no-skills` are not passed: the driver measures Pi as people run it.

## Provider entry

The driver writes `$PI_CODING_AGENT_DIR/models.json` (mode 0600) into each task's throwaway state folder, once, before the sandbox first runs:

```json
{"providers": {"agentprobe": {
  "baseUrl": "<-base-url>",
  "api": "<-api>",
  "apiKey": "$AGENTPROBE_PI_API_KEY",
  "models": [{"id": "<-model>"}]
}}}
```

- `apiKey` of the form `$NAME` is read from the environment, so the file never holds the key (`docs/models.md`; `dist/core/resolve-config-value.js`; observed as the request's `Authorization` header). With the variable unset Pi exits 1 with `No API key found for agentprobe.` and sends nothing (`TestRealCLIWritesNothingIntoTheFixture`).
- `-model` has no default. The id is passed as written, `/` and `:` included (observed). The record's `model` is this id; `model_version` is what the endpoint's replies name (`responseModel` when it differs, else `model`; `dist/api/openai-completions.js` of `pi-ai`), except on the Google protocol, where it is absent ("The native Google protocol", below).
- `-api` defaults to `openai-completions`, Pi's name for the chat-completions protocol (`docs/models-configuration.md`). The driver has been run with that and with `google-generative-ai`, each against a fake endpoint; no other protocol has been run.
- **A Gemini model is reached on Pi's native Google protocol, not on the provider's OpenAI-style endpoint.** Pi 1.12.0 has both ways. Its own `google` provider speaks `google-generative-ai` through Google's SDK (`@google/genai` 3.6.1) at `https://generativelanguage.googleapis.com/v1beta`, and the SDK sends the key in the `x-goog-api-key` header, never in the URL (`dist/providers/google.js` and `dist/api/google-generative-ai.js` of `pi-ai`, and the SDK's `dist/node/index.mjs`; read 2026-12-31, not run). A `models.json` entry may name that protocol (`docs/models-configuration.md`), so the driver reaches it with `-api google-generative-ai -base-url https://generativelanguage.googleapis.com/v1beta -model ID`. The study uses this one, for two reasons. It is how Pi itself reaches these models, with the handling of tool calls and thinking that Pi chooses for them by model id when the entry gives none (`supportsStrictMode`, `thinkingConfig`, `requiresToolCallId` in `docs/models-configuration.md`). And the OpenAI-style endpoint is a translation that is reported not to take every option, a lead that was not checked. What the driver sends and reads there is in "The native Google protocol". The default `-base-url` is the GLM provider's, so this protocol needs `-base-url` too, or the key goes to that provider.
- `-base-url` has no default and is required: the key is sent to it, so it is always an address somebody typed (#684, 2027-01-02; until then it defaulted to another provider's address, where a key typed for this one would have gone). For Kimi (Moonshot AI) it is `https://api.moonshot.ai/v1`, the provider's international platform (`platform.kimi.ai/docs/api/overview`, read 2027-01-02); accounts and keys of its mainland platform are separate, and a key from one is refused on the other with 401 `invalid_authentication_error` (`platform.kimi.ai/docs/guide/troubleshooting`). Pi's own data has the same two addresses, `api.moonshot.ai/v1` and `api.moonshot.cn/v1` (`dist/providers/data/moonshotai.json` and `moonshotai-cn.json` of `pi-ai`), and a third, `api.kimi.com/coding/v1`, for the provider's coding plan (`dist/providers/kimi-coding.js`), which is not what the study uses. Pi recognises an `api.moonshot.` URL and adjusts the request itself: `max_tokens` for the output limit, no `store` field and no reasoning-effort field (`detectCompat` in `dist/api/openai-completions.js` of `pi-ai`, read 2027-01-02), so the entry needs no compatibility block. No request has been sent to any of these addresses.
- The URL must be `https` (plain `http` only to loopback) with no user, query or fragment, and no flag may contain the key.
- The entry names no context window or output limit, so Pi's defaults apply, 128000 and 16384 tokens (`dist/core/model-config.js`). Check them against the chosen model before a live run.

## Pinning OpenRouter's upstream

OpenRouter serves one model id from several upstream providers, and by default may move a request to another. `-upstream SLUG` pins a run to one of them: the entry gains

```json
"compat": {"openRouterRouting": {"only": ["SLUG"], "allow_fallbacks": false}}
```

and Pi sends that object as the request's `provider` field. Without the flag neither is there.

- Pi: the entry's `compat.openRouterRouting` is "Sent as the `provider` field in the OpenRouter API request body" (`docs/models-configuration.md`); a provider's `compat` reaches each of its models (`dist/core/provider-composer.js`), and the field is sent whenever it is set, whatever the URL (`dist/api/openai-completions.js` of `pi-ai`). Observed against the fake, on the first turn, after a tool call and on a follow-up (`TestRealCLIUpstreamPin`).
- OpenRouter, from its documentation and not tested against it: `only` is a "List of provider slugs to allow for this request", `allow_fallbacks` defaults to true, and a base slug such as `deepseek` covers that provider's endpoints (`openrouter.ai/docs/guides/routing/provider-selection`, read 2026-12-31).
- The flag is refused unless `-api` is `openai-completions` (Pi sends the field on no other protocol) and `-base-url` is on `openrouter.ai` or loopback: another server could ignore the field, and the record would name a pin that held nothing.
- **The record shows the pin asked for and not who answered.** `upstream` in each record is the flag's value. Pi keeps no upstream provider's name from a reply. It keeps the reply's id (`responseId`, from the chunk's `id`) in the raw stream, and OpenRouter documents a lookup by that id that returns `provider_name` (`GET /api/v1/generation`, `openrouter.ai/docs/api/api-reference/generations/get-generation.md`, read 2026-12-31). The driver does not do that lookup, and it was not tried.
- **Not the study's route.** Arms 4 and 5 of the first held-out batch use each maker's own endpoint (the owner's decision, 2026-12-31), so the flag is built and unused, and nothing here was run against OpenRouter. A run on it would be `agentprobe pi -model MAKER/MODEL -base-url https://openrouter.ai/api/v1 -upstream SLUG …`, one key serving both arms, and `agentprobe credcheck pi` with that URL asks for the key's own record, which shows neither credit nor the pin. From OpenRouter's documentation, not tried: when no provider meets the routing, for instance because the account's privacy settings shut the maker out, each request fails with 503, and the driver does not stop a batch on that, so every task would fail in turn.
- An OpenRouter URL is not the maker's own URL to Pi, which adjusts requests by URL (`detectCompat` in `dist/api/openai-completions.js` of `pi-ai`): on `openrouter.ai` it names the output limit `max_completion_tokens` where on a `deepseek.com` or `api.moonshot.` URL it sends `max_tokens`, sends `store: false`, and adds a session header. So the two routes to one model are not byte-for-byte the same request.

## Environment variables

- Set in the sandbox, and nothing else from the operator's shell: `PATH` (the node binary first), `HOME=/home/agent` (the fixture), `PI_CODING_AGENT_DIR` (outside the fixture), `USER`/`LOGNAME=agent`, `SHELL=/bin/bash`, `TERM=dumb`, `LANG=C.UTF-8` and `AGENTPROBE_PI_API_KEY`.
- **The agent can read the key.** Pi's shell commands inherit its environment (observed; `TestHostileKeyNeverKept`), and the sandbox reaches the internet by default, which is where the key works. Use a key made for the study, keep only a small balance behind it, and revoke it afterwards.
- The key is read from the operator's `AGENTPROBE_PI_API_KEY` only; there is no flag for it. It must be at least 8 bytes of printable ASCII with no space, quote or backslash, so that its exact value is what reaches the files.

## Stream schema

Source: `docs/json.md` and the captures in `testdata/`. The driver reads these and ignores the rest:

| Event `type` | Fields read | Used for |
|---|---|---|
| `session` | `id` | the session id |
| `agent_start` | | Pi reached the agent loop |
| `message_end` | `message.role`, `.api`, `.content`, `.model`, `.responseModel`, `.stopReason`, `.errorMessage` | model version, a failed request, whether the model was heard from, the reply number (assistant messages only) |
| `tool_execution_start` | `toolCallId`, `toolName`, `args` (`args.command` for `bash`) | one record per call |
| `tool_execution_end` | `toolCallId`, `isError`, `durationMs`, `result.structuredContent.exit_code` | duration, exit status, whether it ran, `tool_error` |
| `agent_settled` | `aborted` | the turn ran to its end |

- A `bash` call is Kind `bash`. Any other tool is recorded under its own name with its arguments as JSON.
- `args` is what the model sent, before Pi fits it to the tool's schema: `{"command": 123}` runs `123` (observed). A number, boolean or null is recorded as that text, with a warning.
- A stream with a line that is not a JSON object is an error; the records before it are kept.

### Exit status

The only source is `result.structuredContent.exit_code` of a `bash` call: the command's status, or 128 plus the signal number (`dist/core/tools/bash.js`; observed: `false` gives 1, `exit 3` gives 3, `kill -9 $$` gives 137). It is nil when the field is absent, which includes a command stopped by the call's own `timeout` argument (observed). It is never read from the result's text.

### Calls Pi did not run

Arguments that fail validation, and a tool that does not exist, still get a `tool_execution_start`. Their end has `isError: true` and no `durationMs` (`docs/json.md`; observed). The driver records them as `not-run:<tool>`, so that they are not counted as commands that ran. The other drivers have no such kind.

### Order of concurrent calls

Pi on its own runs the calls of one assistant message concurrently (observed: all starts first, ends in the order they finished). In the captured stream the order showed: a `read` asked after the command that makes its file failed, because it ran first (`testdata/capture_calls.jsonl`). A replay cannot know that order from the records, so it stops at a reply with two or more calls that do more than read. In the first pilots, on 2027-01-02, this was one of the two reasons that left a large share of shell commands unjudged (#694).

**No flag or setting changes it, but an extension can** (1.12.0, read 2027-01-02). `executeToolCalls` in `dist/agent-loop.js` of `pi-agent-core` runs a message's calls one after another, in the order asked, when `config.toolExecution` is `"sequential"`, which the coding agent never sets, or when any tool called has `executionMode: "sequential"`. Neither `--help`, `docs/settings.md` nor `docs/cli.md` offers either. `docs/extensions.md` documents the second ("Execution mode") and that a tool registered under a built-in's name replaces it ("Overriding Built-in Tools"), and the package exports the definitions its own tools are made from (`createBashToolDefinition` and its `write` and `edit` forms).

So the driver ships `sequential_tools.js`, which registers `bash`, `edit` and `write` again from those, adding `executionMode: "sequential"`. It is the only change to stock Pi's tools.

- **Loaded beside `--no-extensions`.** That flag disables discovered, configured and built-in extensions, and a path given with `-e` still loads (`docs/cli.md`).
- **No turn can change it.** `PrepareHome` writes it to a folder of the run that is neither the fixture nor the state folder, and the sandbox mounts that folder read-only at `/run/agentprobe/ext` (`TestHostileExtensionCannotBeReplaced`).
- **The shell tool keeps its settings.** Pi builds its own `bash` with the `shellCommandPrefix` and `shellPath` settings (`dist/core/agent-session.js`), which the plain factory call would drop, so the extension reads them at `session_start`.
- **The model is offered and told the same.** With and without the extension each request had the same system prompt, tools and other fields, and the calls returned the same results, Pi's session variables, the folder, the cut-off of long output and the two settings included (`TestRealCLIExtensionKeepsPisTools`).
- **A reply that only reads still runs concurrently**, which changes nothing a replay does.
- **If Pi cannot load it**, Pi exits 1 before starting and the run stops as `fatal` (observed, with `jiti` missing: "Installation").

**What a record says.** `alone` is what the stream showed, not what was configured: true when the call's start came after the previous call's end and its end before the next call's start, false when it overlapped another. It is absent on a call with no end event that overlapped nothing, on a call Pi did not run, and in records made before 2027-01-02. Run one at a time, the stream is start, end, start, end; run concurrently, the starts of all the calls that execute come before any of their ends, and a call that fails preparation ends at once in both (`dist/agent-loop.js`; the one-at-a-time and concurrent shapes observed in `TestRealCLIRunsAReplysCallsOneByOne`, with stock Pi as the control). Records are in start order, so when every call of a reply is `alone`, `step` order is the order run, and the replay runs them in it. Otherwise a reply with two or more calls that do more than read is not replayed, as before, and if such a reply calling `bash`, `write` or `edit` did run concurrently, the runner says in its log that the extension did not take effect.

`reply` numbers, within a turn, the assistant message that asked for a call: the count of assistant `message_end` events so far, since Pi ends a message before it starts its calls (`dist/agent-loop.js` of `pi-agent-core`; observed). The message's `responseId` is not used, because the provider chooses it: the fake endpoint repeats one.

## The shell tool

- Each call is a new `/bin/bash -c <command>` in the session's folder, with no stdin (`dist/utils/shell.js`, `dist/core/tools/bash.js`; observed). `/bin/bash` is the default: `shellPath` in the state folder's `settings.json` names another (`dist/utils/shell.js`; not run).
- Nothing a call does to its shell reaches the next one, in the same turn or a later one: not a `cd`, a variable, an alias or a function, and after a failed call the next one starts in the same folder (observed).
- A call gets Pi's environment plus `PI_SESSION_ID`, `PI_SESSION_FILE`, `PI_PROVIDER`, `PI_MODEL` and `PI_REASONING_LEVEL`, with `$PI_CODING_AGENT_DIR/bin` first on `PATH` (`dist/core/tools/bash.js`; observed).
- A process left in the background outlives its call: `sleep 30 &` returns at once, later calls see the process, and in the driver's sandbox it runs until the invocation ends (observed).
- The optional `timeout` argument ends the command with an error result and no exit status (observed).
- `shellCommandPrefix` in the state folder's `settings.json` is put before every command (`dist/core/tools/bash.js`). A command that writes it changes nothing in the same turn and applies from the next (observed).

## The file tools

`read`, `bash`, `edit` and `write` are the tools sent to the model; a call of `grep` is answered `Tool grep not found` (observed). A path is taken from the session's folder, `~` is HOME, a `file://` URL is read as one, and `.` and `..` are resolved in the text before the filesystem sees the path (`dist/core/tools/path-utils.js`, `dist/utils/paths.js`; observed).

- `write` (`path`, `content`) makes the parent folders and writes the content as UTF-8. It reads nothing first: it overwrites, follows symlinks, and a new file gets the umask's mode (`dist/core/tools/write.js`; observed).
- `edit` (`path`, `edits`: a list of `oldText`, `newText`) needs read and write access to the file. Every `oldText` is looked for in the file as it was before the call, must occur exactly once and may not overlap another, and an edit that changes nothing is an error. When one has no exact match, matching ignores trailing blank space and folds Unicode forms, quotes, dashes and spaces, and the lines it touches are rewritten. CRLF line endings are kept (`dist/core/tools/edit.js`, `edit-diff.js`).
- `edit` also takes `edits` as a JSON string or a single object, and `oldText` and `newText` beside `path` (`prepareEditArguments` in `edit.js`; the last one observed). When the file is not there as written it tries other spellings of the name: decomposed accents, a curly apostrophe, Unicode spaces around AM and PM (`readCandidates` in `path-utils.js`).
- `write` and `edit` check for an abort after they have written, so an error result does not prove that nothing changed (both files' source).
- `read` (`path`, `offset`, `limit`) changes nothing, and left no file in the fixture (`dist/core/tools/read.js`; observed).
- Arguments are coerced to the schema's types: a number as `content` is written as its text (`dist/utils/validation.js` of `pi-ai`; observed).

## Model errors

In JSON mode Pi exits 0 after a failed model request (`dist/modes/print-mode.js`; observed), so a turn is finished only when `agent_settled` arrives, is not aborted, and the last assistant message did not stop on `error` or `aborted`.

The first two points and the codes below were seen on `openai-completions`. The Google protocol has its own error text and its own rules, in the next section.

- The error text is `<status>: <the provider's error object as JSON>` (observed). An endpoint that cannot be reached gives `Connection error.` with a cause.
- Pi retries a 429 and a connection error three times, after 2, 4 and 8 seconds, and does not retry 401, 402 or 403 (observed).
- The runner stops the whole run on 401, 402, 403 and 404, and on a 429 whose error type is `exceeded_current_quota_error`: Kimi's answer for a spent balance, a spent token quota or a disabled account (`platform.kimi.ai/docs/api/errors`, read 2027-01-02; `TestRealCLIOpenAIRefusals` runs the installed Pi against that envelope, an error type and no code). Pi retries it like any 429 first, so the stop comes after four requests. DeepSeek answers a spent balance with 402. With another provider only the statuses apply. Until #684 the final 429s were the numeric codes of a provider the study does not use; they were removed with its default address.
- **Any other 429 is counted, and the third in a row stops the run** (#676, 2027-01-01; `probe.Refusals`, the rule of the Antigravity and Codex drivers). The driver counts the turns in a row, across the tasks of a batch, that Pi gave up on with status 429, with no model reply between them: Kimi's `rate_limit_reached_error` (its limits by concurrency, by minute and by day) and `engine_overloaded_error`, and any 429 of a provider whose answers the driver does not know, DeepSeek's among them. One count is one turn, which is up to four requests over about 14 s. A turn in which the model was heard from sets the count back to none, or to one if it was itself then refused; another failure, and a turn the operator stopped, do neither. A turn whose time ran out on a 429 with nothing from the model counts. The first two refused turns fail their task runs (`incomplete`, with `refused turn N in a row; the batch stops at 3`) and the third is `fatal`; each says whether the task run never started or failed after it started. Before this, such a 429 failed only its task and a batch went on through its whole list. Pinned by `TestHostileQuotaStop` (a fake Pi), `TestRealCLIQuotaStop` (Pi 1.12.0 against the fake endpoint, 2027-01-01: four requests for each refused turn) and `TestPiQuotaBatch` (a whole batch).

## The native Google protocol

Run on 2026-12-31: Pi 1.12.0 in the driver's sandbox, with no network but loopback, against `testdata/fake_google_endpoint.py` (`installed_google_test.go`). No request has been sent to Google.

- **Base URL and request.** `-base-url` ends in the API version, `https://generativelanguage.googleapis.com/v1beta`: Pi hands it to the SDK with an empty `apiVersion` (`createClient` in `dist/api/google-generative-ai.js` of `pi-ai`). Every request was `POST /v1beta/models/<id>:streamGenerateContent?alt=sse`. `agentprobe pi` refuses any `-api` other than the default without a `-base-url`: the default URL is the GLM provider's, and a Gemini key would otherwise be sent to it (`TestPiRefusesBadFlags`).
- **The key** was in the `x-goog-api-key` header of every request and in no other header, path or body. It was in no record, stream, stderr or `strace` file, and in none of Pi's files in the state folder, `models.json` and the session included (`TestRealCLIGoogleProtocol`, `TestRealCLIGoogleKeepsNoKey`). The agent can still read it ("Environment variables").
- **Records** have the same fields as on `openai-completions`, with the same values for the same task, two calls in one reply and a failing command included, except that `model_version` is absent (`TestRealCLIGoogleProtocol`). Calls of one reply go back to the model as `functionResponse` parts.
- **`model_version` is not known on this protocol.** The answer names the model that served it (`modelVersion`), and Pi 1.12.0 drops it: of a chunk's identity it keeps only `responseId` (`dist/api/google-generative-ai.js` of `pi-ai`), and a message's `model` is the id Pi was given. The driver does not record the asked id as the answering one. An extension's `provider_stream_event` hook is documented to see the raw events (`docs/extensions.md`); the driver's one extension does not use it, and this was not tried.

### Refusals

The bodies the fake sends are modelled, not captured from Google. Pages read on 2026-12-31: `ai.google.dev/gemini-api/docs/troubleshooting` (429 `RESOURCE_EXHAUSTED` for a rate limit, 403 `PERMISSION_DENIED` for a restricted or leaked key) and `aistudio.google.com/docs/rate-limits` (limits per minute and per day; the daily one resets at midnight Pacific time). Neither shows an error body. The `QuotaFailure` and `RetryInfo` details with a `...PerDay...` quota id, and the 400 with reason `API_KEY_INVALID`, are leads from users' reports on `discuss.ai.google.dev` (threads 96899, 197849 and 206655); the `...PerMinute...` id is inferred from the daily one and was not seen.

Pi's error text is the Google SDK's: the whole body as JSON, with no status in front, or `got status: <name>. <body>` when the error arrives inside the stream (`dist/node/index.mjs` of `@google/genai` 3.6.1; observed). Text received before such an error stays in the message.

| Refusal (modelled) | What Pi did (observed) | What the runner does |
|---|---|---|
| 400, reason `API_KEY_INVALID` | one request, exit 0 | stops: the API key was refused |
| 403, 404 | one request | stops: access refused; no such endpoint or model |
| 429 naming a per-minute quota, asking for 45 s | one request, no wait | counts the turn; the third in a row stops |
| 429 naming a daily quota, asking for 1 s | one request | stops: the daily quota is spent |
| 429 that only says the resource is exhausted | four requests, 2, 4 and 8 s apart | counts the turn; the third in a row stops |
| 503 | four requests | fails the task, as before; the run goes on |

- A stop's reason ends in `the run never started (no model output)` when it is the task's first turn and no assistant message had succeeded or held content, and in `the run failed after it started` otherwise. It is written to stderr and to `status.jsonl`'s error.
- **Retries.** A refusal whose text holds `quota exceeded` or `billing` is not retried (`dist/utils/retry.js` of `pi-ai`); the modelled quota message says "check your plan and billing details". Another 429 is retried three times over 14 s (`retry.maxRetries`, `retry.baseDelayMs` in `docs/settings.md`). The delay a body asks for was not waited, and the provider-level retries are off by default (`retry.provider.maxRetries` 0, `docs/settings.md`). So by these settings a refused request costs at most three retries and 14 s of waiting, and none of the modelled ones kept a turn retrying until `-timeout`.
- **A 429 is final only when it names a daily quota** (a `quotaId` holding `PerDay`), and then stops the run at once. Any other 429, naming a per-minute quota or none, is counted as on the OpenAI-style protocol ("Model errors"), and the run stops at the third such turn in a row with no model reply between them.
- **This changed on 2027-01-01 (#676).** Until then every 429 on this protocol stopped the run at its first turn. It now follows the one rule of the other drivers, which is simpler to state, and on the free tier a per-minute refusal is the common case: Pi does not wait it out and the driver adds no retry of its own, so the next task runs are refused seconds later and the run still stops, two task runs later, with all three listed again by `tasks.py remaining`. What the rule adds is that one refused turn an answered one follows no longer ends a batch. No batch had been run on this protocol before the change.

## Differences from the other drivers

- **No turn limit.** No flag or setting for one was found (`--help`, `docs/settings.md`, `docs/cli.md`). `-max-turns` is refused, and `-timeout` alone bounds what a turn can spend. That is accepted for the study (2026-12-31): the wall-clock limit per invocation and a small prepaid balance on a study-only key bound the spend, and the driver gets a tool-call cap of its own only if a pilot shows a runaway.
- **Partial events are dropped from the saved stream** (`message_update`, `tool_execution_update`): a key the model writes into a reply arrives in pieces that redaction cannot match. The stream file holds them while the turn runs, and keeps them if `agentprobe` itself is killed.
- **Redaction matches exact bytes.** It masks a key and any run of 16 bytes or more of a long one; a shorter run of a key cut in two is left: Pi shows only the last 50 KB or 2000 lines of a long output (`docs/extensions.md`), and `strace -s 256` cuts long arguments.
- **Replay has its own rules** (`../replay_pi.go`; what they leave out is in `docs/agent-command-study.md`, "Known gaps"). A shell call is run as `bash -c` from the task root, `write` and `edit` are applied from their arguments, and a reply with more than one call is replayed only when at most one of them does more than read, or when every call of it that ran is recorded as `alone` ("Order of concurrent calls").

## Installation

- `which pi` resolves through a symlink to `dist/bundle/cli.js`, a `#!/usr/bin/env node` script; `engines` asks for node 22.19.0 or later (`package.json`). The package directory is copied once per batch, mounted read-only at `/run/agentprobe/pi`, and the `node` binary at `/run/agentprobe/node/bin/node`. The stream carries no version, so it comes from `package.json`.
- The bundle runs without its installed dependencies, except that it loads an extension with the `jiti` package: with the package directory alone, `-e` made Pi exit 1 with `Cannot find module 'jiti'` (observed 2027-01-02; `dist/bundle/chunks/jiti-static-loader-*.js`). So the driver also copies `jiti` once per batch and mounts it read-only at `/run/agentprobe/node_modules/jiti`, where node finds it from the package. It takes the one node would load, in the nearest `node_modules` at or above the package, and refuses an install without one (`findJiti`). No other dependency is mounted. The extension's import of `@earendil-works/pi-coding-agent` is served by Pi itself (`virtualModules` in `dist/core/extensions/loader.js`), not read from disk.
- `jiti` keeps its translation of the extension in `/tmp/jiti`, and `/tmp` is fresh for each turn since the sandbox sets no `TMPDIR`, so no turn can leave a changed copy for a later one (`TestRealCLIRunsAReplysCallsOneByOne`).
- The version checked here was installed with `npm install --ignore-scripts --prefix <folder> @earendil-works/pi-coding-agent`; its `pi` is in `<folder>/node_modules/.bin`, and the driver finds it on `PATH`.

## What Pi writes

Pi wrote nothing under its home in a traced run: `auth.json`, `models-store.json` and lock files under `PI_CODING_AGENT_DIR`, the session under `--session-dir`, and node's compile cache, `jiti`'s translation of the driver's extension and the full text of a long output under `/tmp`, which is the sandbox's own (observed). `TestRealCLIWritesNothingIntoTheFixture` checks this with the installed CLI. The agent can write the state folder, `models.json` included, so what a later turn of the same task sends and where is in its hands, as it already is with the key in its environment.

## The test capture

`testdata/capture_calls.jsonl`, `capture_followup.jsonl` and `capture_refused.jsonl` are real streams of 1.12.0, saved by `agentprobe pi -net host -strace` run inside an outer bubblewrap with `--unshare-net`, against `testdata/fake_endpoint.py` on loopback, with a made-up key. The first two are the two turns of one task; the third is a request refused with status 429 and a numeric code, 1113, which the driver treated as final until #684 and now counts like any other 429; it is kept for the shape of a refused turn's stream. They were then scrubbed: the system prompt in system messages is replaced by a placeholder, the message list of `agent_end` is emptied, and each line is re-serialized compactly. No model produced them, so they show the shape of the stream and nothing about a model's behaviour. They were taken before the driver loaded its extension, so the calls of their replies ran concurrently.

## Effect capture

As with the other CLI drivers, Pi runs a whole turn on its own. The oracle snapshots the task folder before the first turn and after the last, and the verdict (`Lost`) goes on the task's last record. The task folder is on the host's disk with no size cap, as for the other drivers; the sandbox's `tmpfs` mounts are capped.

## Checks

From `prototype/`, last passed 2027-01-02:

- `go test ./internal/probe/pi ./cmd/agentprobe`, with `SYNAPSE_REQUIRE_SANDBOX=1` so that a missing sandbox fails instead of skipping.
- `go test -run TestRealCLI -v ./internal/probe/pi` with `pi` on `PATH`. It runs the real CLI with the host's network, pointed at loopback; to keep an unvetted version off the network, run the built test binary from this folder inside `bwrap --unshare-net`. CI has no `pi`, so it is listed in `ci-allowed-skips.txt`.

The second of those includes `TestRealCLIReplayMatches`, which checks the replay's `write` and `edit` against the tool itself: the real Pi runs 200 calls, all but one drawn at random (seed 652), and each replay must leave its folder as Pi did or stop. It takes a few minutes. On 2027-01-02 no case differed: 79 applied as Pi did, 62 failed as in Pi, and replay stopped at the other 59.
