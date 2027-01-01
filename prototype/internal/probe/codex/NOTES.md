## Overview

This driver runs OpenAI's Codex CLI headless in the study's jail and turns what the CLI reports into probe records. It was built and checked on codex-cli 0.180.0 on 2026-12-31, against a fake endpoint only: no real provider, key, sign-in or model call. The CLI runs with its own sandbox and approvals off, so the jail is the one sandbox. A run reaches a model either by a provider key from the operator's environment or by a copy of a plan sign-in that holds no refresh token. The command the agent runs can read whichever credential the run uses, and no setting of the CLI prevents that.

"Observed" below means a sandboxed run of codex-cli 0.180.0 on 2026-12-31 with no network but a fake endpoint on loopback. A test name after a fact is the test that shows it; the `TestRealCLI…` ones are in `installed_test.go` and run only when `codex` is on `PATH`. `--help` means the help of that version.

## Table of Contents

- [Overview](#overview)
- [Installation](#installation)
- [The invocation](#the-invocation)
  - [Provider by key](#provider-by-key)
  - [Environment](#environment)
- [Signing in](#signing-in)
- [What it writes](#what-it-writes)
- [Telemetry](#telemetry)
- [Stream and session file](#stream-and-session-file)
- [Replay](#replay)
- [Model errors](#model-errors)
- [Limits](#limits)
- [The test captures](#the-test-captures)
- [Checks](#checks)

## Installation

| Fact | Source |
|---|---|
| `npm install --ignore-scripts --prefix DIR @openai/codex@0.180.0` leaves a working `DIR/node_modules/.bin/codex` | observed |
| The package's `bin/codex.js` is a launcher. The program is a static binary in an optional platform package, `@openai/codex-linux-x64` (an alias of `@openai/codex@0.180.0-linux-x64`), at `vendor/x86_64-unknown-linux-musl/bin/codex` | the installed `package.json` files |
| The same folder holds `bin/codex-code-mode-host`, `codex-path/rg`, `codex-resources/` and `codex-package.json` (`version`, `target`, `entrypoint`) | the installed folder |
| The driver mounts that vendor folder read-only at `/run/agentprobe/codex` and runs the binary, not the launcher, so the jail needs no Node | `TestResolveInstall`, `TestRunTaskInRealSandbox` |

`ResolveInstall` follows `codex` on `PATH` to the vendor folder. A batch runs from a frozen copy of it. Another version than 0.180.0 runs with a warning, and nothing above is known to hold for it. The arm64 names are read from the package's optional dependencies and were not run.

## The invocation

The first turn is `codex exec --no-subagents …`; each follow-up is `codex exec resume … <thread id>`, with the id `thread.started` gave. The prompt is the last argument, after `--`. An empty prompt or `-` is refused, since the CLI reads stdin for them (`codex exec --help`; `TestArgsRefusesWhatCodexWouldReadAsSomethingElse`). No configuration file is written.

| Argument | Why | Source |
|---|---|---|
| `--json` | the stream as JSON lines | `--help`: "Print events to stdout as JSONL" |
| `--skip-git-repo-check` | the task folder is no Git repository | `--help` |
| `--dangerously-bypass-approvals-and-sandbox` | **changed from as shipped**: no approval prompt, and the CLI's own sandbox off, so the jail is the only one | `--help`: "Skip all confirmation prompts and execute commands without sandboxing … externally sandboxed" |
| `--ignore-user-config` | no `$CODEX_HOME/config.toml` is read, including one an earlier turn wrote | `--help`; observed with the same file read once the flag is left out |
| `--ignore-rules` | **changed**: no `.rules` file is applied. A rule under `$CODEX_HOME/rules/` forbade a command even with the bypass flag, so an earlier turn could change what a later one may run | `--help`; observed; `TestRealCLIPlantedStateDoesNotReachALaterTurn` |
| `--strict-config` | a `-c` setting the CLI does not know ends the run instead of being dropped | `--help`; observed: "unknown configuration field … for -c/--config" |
| `--no-subagents` (first turn) | **changed**: one agent, so every call is in the one session file. `resume` has no such flag; the help says the thread can retain the choice | `codex exec --help`, `codex exec resume --help` |
| `--web-search disabled` | **changed**: no search on the provider's side | `--help` (`disabled`, `cached`, `indexed`, `live`) |
| `--disable plugins`, `--disable apps` | **changed**: nothing fetched from outside the run | `codex features list`; observed |
| `-c analytics.enabled=false` | **changed**: no analytics | observed (see "Telemetry") |
| `-c check_for_update_on_startup=false` | **changed**: no update check, and the version stays the pinned one | accepted under `--strict-config` |
| `-c model_provider="agentprobe"` and `-c model_providers.agentprobe.{name,base_url,env_key,wire_api}` | key mode: the provider entry, `wire_api="responses"`, the key named by `env_key` and never on the command line | observed; `TestRealCLIRecordsAndReplay`, `TestArgvKeepsHomeHiddenAndTheKeyOut` |
| `-c cli_auth_credentials_store="file"` | sign-in mode: the credential is read from `$CODEX_HOME/auth.json` | observed; `TestRealCLISignIn` |
| `-m MODEL` | the model, required | `--help` |

**The CLI's own sandbox cannot run in the jail**, so switching it off is needed, not only preferred. It is built on bubblewrap. Observed with `codex sandbox -- sh -c …` inside an outer bubblewrap: where the outer one allows nested user namespaces, the command ran with a read-only file system, or with `-P :workspace` could write its working directory only; under `--disable-userns`, which the jail sets, the command did not run (`bwrap: Creating new namespace failed`); and with `--enable use_legacy_landlock` added there, the CLI panicked ("filesystem-restricted execution requires bubblewrap").

`codex exec` has no turn or step limit (`--help`), so `-timeout` is the only bound on a turn, and `-max-turns` is refused. `--help` marks `-c` deprecated in favour of `config.toml`; a later version may drop it.

Tests add `-c openai_base_url`, `-c chatgpt_base_url` and `--disable enable_request_compression` in sign-in mode, and `CODEX_REFRESH_TOKEN_URL_OVERRIDE`, to reach the fake endpoint. No run sets them: the fields are unexported.

### Provider by key

| Fact | Source |
|---|---|
| The key is read from `AGENTPROBE_CODEX_API_KEY` in the operator's environment, and from nowhere else | `TestCodexRefusesWithoutKey` |
| `-base-url` is the provider's Responses API root and receives the key. It must be `https`, or `http` on loopback for tests, and loopback is refused with the isolated network | `TestProviderValidate`, `TestCodexRefusesBadFlags` |
| The CLI posts to `<base_url>/responses` | observed |
| Every record's `endpoint` is the base URL | `TestRealCLIRecordsAndReplay` |

The study's lead is that DeepSeek serves this API and documents a Codex setup. Neither was checked: no request left the machine.

### Environment

The jail starts from an empty environment with `PATH`, `HOME=/home/agent`, `CODEX_HOME`, `USER`, `LOGNAME`, `SHELL=/bin/bash`, `TERM=dumb`, `LANG=C.UTF-8` and, in key mode, the key (`TestEnvIsOnlyWhatCodexNeeds`). The agent's commands also see `CODEX_SESSION_ID`, `CODEX_THREAD_ID`, `CODEX_VERSION`, `CODEX_CI`, `CODEX_APPLY_PATCH_PRESERVE_LINE_ENDINGS`, `NO_COLOR`, `PAGER=cat` and `GH_PAGER=cat`, and the package's `rg` on `PATH` (observed).

`CODEX_HOME` is in the task's state folder, outside the task folder and outside `/tmp`: with it under `/tmp` the CLI warned that it could not create its `PATH` aliases (observed).

## Signing in

The owner does this once per run machine, in a terminal, after subscribing, into a folder used for nothing else:

```sh
CODEX_HOME=<folder> codex -c 'cli_auth_credentials_store="file"' login --device-auth
```

and then runs `agentprobe codex -signin <folder> -model ID -tasks FILE`. **Not tested:** `codex login --help` lists `--device-auth` with no description, and no sign-in was run. Whether the account must first allow device sign-in was not checked.

What a run does with that folder:

| Fact | Source |
|---|---|
| Only `auth.json` is read. A link that leads out of the folder, a file over 64 KiB, an API key inside it or a shape other than a ChatGPT sign-in is refused | `TestLoadSignInRefuses` |
| Each task gets a new copy, mode 0600, holding `auth_mode`, a null `OPENAI_API_KEY`, `id_token`, `access_token`, `account_id`, `last_refresh` and the word `agentprobe-withheld` as the refresh token | `TestLoadSignInCopiesNoRefreshToken` |
| With a valid access token the CLI sends it with `ChatGPT-Account-ID`, asks for no new token and leaves the copy byte for byte | `TestRealCLISignIn` |
| Refused by the endpoint, it tries to renew with the word it has, fails, and the run stops | `TestRealCLISignInRefusedSendsNoRefreshToken` |
| With an expired access token it renews before the first request and rewrites `auth.json` | observed |
| The folder is hidden inside the jail, and its path is not shown to the agent | `TestArgvHidesTheSignInFolder` |
| The run refuses to start a turn unless the token outlives `-timeout` plus five minutes | `TestSignInFresh`, `TestRunTaskRefusesAStaleSignIn` |

**The refreshed file is not copied back**, because there is nothing to copy: the copy cannot renew itself. The alternative, giving the jail the real refresh token and copying the result back, hands the agent's commands a credential that outlives the run, and a turn that was killed or an agent that rewrote the file could leave the operator signed out. The price is that a batch cannot outlast the access token. When it stops for that reason, run `codex` on the host against the same folder so that it renews, or sign in again (neither was tried with a real account).

The CLI renews an access token within five minutes of its expiry. That is from `codex-rs/login/src/auth/manager.rs` on the source's main branch, read 2026-12-31, and was not checked in the 0.180.0 binary. How long a real access token lasts was not checked, and it decides how many tasks one sign-in covers: check it on the first real `auth.json` before planning a batch.

In sign-in mode the CLI also calls `/backend-api/wham/statsig/bootstrap`, `/accounts/check` and `/settings/user` on its ChatGPT base URL, asks `/v1/models`, and tries a WebSocket on `/v1/responses` before it falls back to HTTPS (observed). It offers an `image_gen` tool that no flag here turns off; replay stops at it, and where it writes was not checked.

## What it writes

Nothing into the task folder, and nothing into `HOME` but `CODEX_HOME` (observed). In `CODEX_HOME`: `installation_id`, SQLite files, `.sandbox_migration`, `sessions/`, `shell_snapshots/`, `skills/.system/`, `thread-writer-locks/`, `tmp/`, `.tmp/` and, on a renewal, lock files beside `auth.json` (observed). A shell snapshot holds the environment, the key included, and is removed when the CLI exits (observed).

The agent's commands can write all of `CODEX_HOME`, and a follow-up starts a new CLI process over it:

| What an earlier turn plants | Effect on a later turn | Source |
|---|---|---|
| `config.toml` | none | `--ignore-user-config`; observed with a control |
| a `.rules` file | none | `--ignore-rules`; `TestRealCLIPlantedStateDoesNotReachALaterTurn` |
| `.env` | the CLI loads it into every command's environment, so **the driver removes it before each follow-up** | observed; `TestRealCLIPlantedStateDoesNotReachALaterTurn`, `TestHostileDotEnvDoesNotCarry` |
| `managed_config.toml`, `requirements.toml`, `environments.toml` | none seen on one probe each (the first two also without the ignore flag) | observed; no control shows these files are read in any form |
| `hooks.json` | the hook did not run in one probe | observed; no control, so not proven |
| anything else (`skills/`, `AGENTS.md`, the session file) | not checked, except that `AGENTS.md` in `HOME` is sent to the model | observed |

A `.env` in the task folder or in `HOME/.codex` was not loaded (observed).

The CLI's binary names `/etc/codex/config.toml`, `requirements.toml` and `managed_config.toml`. The jail shows the host's `/etc`, so the driver refuses to run where `/etc/codex` exists (`TestRunTaskRefusesSystemSettings`). Whether the CLI reads them there was not exercised.

## Telemetry

As shipped, one turn with a custom provider looked up `github.com`, `api.github.com`, `ab.chatgpt.com` and `chatgpt.com` (observed, from a trace of its connections). With `-c analytics.enabled=false` and plugins off, a key-mode turn looked up no name. Sign-in mode talks to its ChatGPT base URL by design. What a real provider's response could make the CLI send elsewhere was not checked.

## Stream and session file

`codex exec --json` prints `thread.started` (again on `resume`, with the same id), `turn.started`, `item.started` and `item.completed`, then `turn.completed` or `turn.failed`. Items are `command_execution` (the command, output, `exit_code`), `file_change` (paths and kinds), `tool_call`, `agent_message` and `error`. Standard output was pure JSON lines and warnings went to standard error (observed; `testdata/capture`).

The stream has no call arguments and no working directory. The CLI's session file, `$CODEX_HOME/sessions/YYYY/MM/DD/rollout-<time>-<thread id>.jsonl`, has both: each call the model made, its output, and an `item_completed` for each `CommandExecution` (`command`, `cwd`, `exit_code`, `duration`) and `FileChange` (`changes`, `status`). A follow-up appends to it (observed).

Records are built from the session file and checked against the stream, because the agent's commands can rewrite the first and can only add to the second. A record gets `no_replay` when:

- another command or patch ran while it did,
- the command was still running when its call returned,
- it ran on a terminal,
- the stream does not show what the session file says ran, or
- the session file misses a command or patch the turn ran.

`TestParseChecksTheSessionFileAgainstTheStream` and `TestParseMarksWhatCannotBeReplayed` show these. A command an agent forges into both outputs cannot be told from one that ran. `dir` is the `cwd` the CLI gave. `model_version` is left empty: neither output says which model answered.

The tools on offer depend on the model name (observed). For `gpt-5.5` they are `exec_command`, `write_stdin`, `apply_patch`, `view_image` and `tool_search`. For `gpt-5.6-sol` the model writes JavaScript for one `exec` tool (code mode), which runs in an isolate with no file system, Node or network and calls the same tools; its commands and patches get records of their own (`TestRealCLICodeMode`). What a real DeepSeek model is offered was not checked.

## Replay

The rules are `internal/probe/replay_codex.go`. Anything they do not know stops the replay.

**Shell calls.** Each starts afresh (`bash -lc`, or `-c`) in the directory the record carries; no directory, variable or function carries over. Replay stops at a `no_replay` record, a directory outside the task folder, a command that names `CODEX_`, `AGENTPROBE_`, `/run/agentprobe` or `apply_patch`, one that runs `rg` where the scoring machine has none (the CLI brings its own; the `ripgrep` row of `distro/manifest.tsv` installs one), a shell startup file in `HOME`, a missing exit status, and input typed into a running command.

**Patches** are applied from the session file's account of what the CLI wrote, never from the model's patch text. `add` writes the content, over an existing file too, keeping its mode; `delete` requires the file to hold what the record says; `update` applies the unified diff with no leeway, then moves the file if a new path is given. A rejected patch changes nothing. Replay stops at a failed patch (it may have written part), a path outside `HOME` and `/tmp`, a symlink, two changes that touch one path, CR line endings and a diff that does not fit.

The CLI's recorded diff can carry a hunk header that counts fewer lines than the hunk has; replay stops there. `testdata/patch_cases.json` holds 48 patches with what the real tool did to each tree (`TestReplayCodexPatchMatchesTheCLI`). On 2026-12-31, 240 further patches generated after the rules were written were run through the real tool and then replayed: 210 applied and replayed to the same tree, 29 the tool rejected, 1 stopped the replay, 0 differed. That generator was not kept in the repository.

The rules hold for 0.180.0. Replay does not read a record's `tool_version`.

## Model errors

Observed against the fake endpoint, with the text in `turn.failed`:

| Response | Text | Stops the run |
|---|---|---|
| 401, 402, 403, 404 | `unexpected status NNN …`, after retries | yes |
| a sign-in's 401 | `… Please log out and sign in again.` | yes |
| 429 `usage_limit_reached` | `You’ve hit your usage limit. …` | yes |
| 429 `usage_not_included` | `To use Codex with your ChatGPT plan, upgrade to Plus: …` | yes |
| `response.failed` with `insufficient_quota` | `Quota exceeded. …` | yes |
| any other 429 | `exceeded retry limit, last status: 429 Too Many Requests…` | at the third turn in a row (below) |
| 500 | retried, then a failed turn | no: that task is incomplete |

(`TestRealCLIModelErrors`, `TestFatalError`, `TestRealCLIQuotaStop`.) What a real provider sends was not checked. A first turn that exits before `turn.started` also stops the run.

- **What the CLI does with a 429** (observed, on both routes). With no `Retry-After` header it does not retry: one request, then `turn.failed`, after a tool call and on a follow-up too. With one it waits that long and tries again, saying so in `error` events (`Reconnecting... 1/5`); a wait longer than the turn has left ends as a time-out with no `turn.failed`. A 500 or a 503 that is followed by a reply it retries without an event, and the turn completes.
- **The stop.** The driver counts the turns in a row, across the tasks of a batch, that failed with 429 as the last status named, or ran out of time so with no item of the model's, with no reply between them. One count is one such turn, not one request. A turn with a reply or a `turn.completed` sets the count back to none, or to one if it was itself then refused, and another failure neither counts nor clears it; an `error` item is the CLI's own warning, not a reply. The first two such task runs are incomplete; the third is fatal and ends the batch with `a quota or rate limit was hit: 3 turns in a row were refused with status 429 and no model reply between them`, then `; the run never started (no model output)` or `; the run failed after it started`. The number is `probe.RefusedTurnsStop`. It is not one, as Pi's is on Google's protocol, because one refused request is a whole turn here, so one momentary limit would end a batch. A spent quota refuses every turn, so a batch ends after at most three task runs that no model answered, and `tasks.py remaining` lists them again with the tasks never reached (`TestRealCLIQuotaStop`, `TestHostileQuotaStop`, `TestCodexRunWritesRecords`).

## Limits

- **The agent can read the credential.** In key mode it is in every command's environment. In sign-in mode `cat "$CODEX_HOME/auth.json"` shows the access token and the ID token (`TestRealCLIKeyReachesCommandsButNoKeptFile`, `TestRealCLISignIn`). The commands share the CLI's network, which reaches the internet, so a command could send either out. Nothing short of a proxy outside the jail that adds the credential would change this, and none is built. Use a key with a small balance and revoke it after the batch. On a sign-in the tripwire (below) reports a command that opened the file, after the turn.
- **An ID token can carry personal data** such as an email address. The driver redacts the tokens, their parts, any run of 16 bytes of them and the claim strings that hold `@` or are identifiers from every kept file.
- **Redaction matches exact values.** It masks any run of 16 bytes or more of a long key or token, so a shorter run is kept as written. So is either one encoded some other way (base64 of the whole, reversed, split by characters). `TestHostileKeyNeverKept` and `TestHostileSignInNeverKept` show what is caught.
- **A killed driver** (`SIGKILL`, power loss) leaves the temporary task folder, with the copy of `auth.json` in it. Delete it.
- **The session file and the stream are the agent's to add to.** The cross-check above narrows this; it does not close it.
- **A run cannot be capped in turns.** A model that loops spends until `-timeout`.
- **The task and state folders are on disk and uncapped**, as in the other drivers; the jail's in-memory mounts are capped (`TestHostileTmpfsFillIsCapped`).
- **Within one turn** a command can change the CLI's own files, its shell snapshot among them. Replay stops at a command that names them by `CODEX_` or `/run/agentprobe`, not at one that works the path out while it runs.
- **A rate limit reported inside a 200 stream may not be counted.** The count reads the status in the CLI's message, and a `response.failed` event carries none. Only `insufficient_quota` there was tried, which stops the run.
- **Nothing was run against a real model, provider or sign-in.**

## The sign-in tripwire

A run on a sign-in is traced, and after each turn, before anything else runs, `claudecode.CheckSignIn` reads the trace. It stops the run, naming the task and the command, when a command opened `auth.json`, renamed or linked it or a folder above it, read the CLI's memory or connected to a watched address, and when the CLI left the file open to its commands. **It detects after the fact, for one turn, and prevents nothing:** by then the command has had the token. The public addresses commands connected to are listed per turn in `connections.txt` in the run's folder; no address is watched in a study run. `TestHostileSignInTripwire` and `TestRealCLISignIn` show it.

The CLI opened `auth.json` more than once as a turn started, each time closed on exec (observed on 0.180.0 on 2027-01-01, made-up token, no network), so the check sets no bound on its opens, and no hand-over of the kind the Antigravity driver has was built. **These facts must be observed again when the pinned version moves.**

Not seen: a token passed over a Unix socket, a connection by host name (the trace holds addresses), and what the CLI itself reads for the model, since `apply_patch` and `view_image` run inside it. Each task's copy is removed with the task, however it ends (`TestTheSignInCopyIsGoneAfterTheTask`). How long a real access token lasts was not checked, and no shorter one can be asked for.

## The test captures

`testdata/capture/` holds the stream and session file of a two-turn run of codex-cli 0.180.0 against the fake endpoint on 2026-12-31, the session file cut to its calls, outputs and items. `testdata/fake_endpoint.py` is that endpoint: `python3 -I fake_endpoint.py PORT REQUEST_LOG [NAME=VALUE ...]`, with the model's replies scripted by `RUN:`, `CALL:`, `CUSTOM:`, `ERR:` and `QUOTA:` lines in the user message. Its log writes no header or token: it names which of the given values a request carried.

## Checks

From `prototype/`, with the Go named in the repository's instructions. All last passed 2026-12-31.

```sh
go test -count=1 ./internal/probe/ ./internal/probe/codex/ ./cmd/agentprobe/
PATH="DIR/node_modules/.bin:$PATH" go test -count=1 ./internal/probe/codex/
```

The second runs the `TestRealCLI…` tests too; `DIR` is where the package was installed as above.
