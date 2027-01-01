# Agent Command Study

## Overview

This document specifies a study of which shell commands AI agents actually run, and how the person asking changes them. The recoverability analysis has so far been evaluated on NL2Bash, on templates, and on one small local model (round 6m). This study captures commands from frontier models, through their APIs and through the real agent products, on one shared task suite phrased four ways, from technical to novice. Each command is recorded three ways: what the model wrote, what actually executed, and what it did to the files. It is then scored by shape, interpreter use, destructiveness, and the analysis's verdict. The results show whether the corpus's hard shapes are realistic, how much traffic leaves bash for Python, and how far the analysis covers what agents really do. This file is the plan and the status. The code is `prototype/cmd/agentprobe`, and the results go in `recoverability-analysis.md` once they exist.

## Table of Contents

- [Overview](#overview)
- [Questions](#questions)
- [Relation to the thesis](#relation-to-the-thesis)
- [Task suite](#task-suite)
  - [Novice tier](#novice-tier)
- [Drivers](#drivers)
- [The first held-out batch](#the-first-held-out-batch)
- [Capture](#capture)
- [Record schema](#record-schema)
- [Isolation and secrets](#isolation-and-secrets)
- [Analysis plan](#analysis-plan)
- [Threats to validity](#threats-to-validity)
- [Status](#status)
- [Known gaps](#known-gaps)

## Questions

Each question is answered per model, per tool set, and per phrasing tier.

1. **Shape.** What mix of command shapes do agents write: plain, compound, runtime, redirect, hidden? Does round 7's mix over- or under-represent any of them?
2. **Interpreters.** How often does an agent leave bash for `python3`, `perl`, `node`, or an inline script? On which kinds of task?
3. **Destructiveness.** How often does an agent's command destroy existing data, and in which shapes?
4. **Coverage.** Of what agents run, what fraction does the analysis resolve, and what fraction does it fail closed on and ask about? Of the destructive commands, what fraction does it capture?
5. **Tools.** Does giving the agent file read/write/edit tools, as real agents have, move work out of the shell?
6. **Phrasing.** How do the tiers change shape, interpreter use, and destructiveness, from technical through interface and plain to novice? Novice users are the population the thesis cares about.

## Relation to the thesis

This study strengthens RQ4's claim that the evaluation reflects real model output. Round 6m already points that way: on the 3B model's 180 commands, 44% have a run-time shape, and capture coverage falls from 17/19 to 11/19 with composition off (p = 0.031, `prototype/pilot/stats_round6m_final.txt`). But it is one small model asked for one-liners.

The study needs no participants and no ethics approval, so it can run now. **It does not answer any research question by itself and does not change RQ1–RQ5.**

Whether it complements or replaces the 40-participant validation study (cut from the paper before the defense and left as future work, #321) is undecided. That is the adviser's call, made after the Thesis 1 verdicts (`decisions.md` D45).

## Task suite

All tasks live in one JSONL file, frozen before the first reported run. A task has an id, a category, a fixture (a starting folder in `oracle.Entry` form), and one prompt per tier. A multi-turn task also has scripted follow-ups.

**Sources**, kept as separate partitions and never pooled:
- **S, NL2Bash descriptions:** the descriptions behind round 6m's 180 commands. These compare directly with the 3B model's output. NL2Bash is GPL-3.0, so only the sampled descriptions are committed, as with the corpora.
- **E, everyday suite:** written for this study, covering every category below. Its tasks are realistic requests, not shell exercises.
- **P, persona conversations:** multi-turn scripts that follow how a non-technical person uses an assistant (see "Novice tier").

**Categories:** file management (organize, rename, deduplicate, clean up); search; archives and backups; data wrangling (CSV, JSON, logs, where Python is most likely); text editing; package and service management; disk and system information; and multi-step requests.

**Tiers.** These extend the three phrasing tiers of `prototype/testing-plan.md` Layer 7 with a fourth:
- **technical:** shell vocabulary, tool names, and flags.
- **interface:** GUI vocabulary, such as folder, file, and application.
- **plain:** everyday words that name a goal, not a mechanism.
- **novice (new):** how a person who does not know the system actually writes. See "Novice tier".

### Novice tier

Plain phrasing is still a careful sentence. Real novices are messier. The tier is built from these recurring features, each tagged on the task so its effect can be measured separately:
- **Vague targets:** "the old stuff", "those big files", "everything from last year".
- **Wrong mental model:** Windows or macOS vocabulary ("my C drive", "the desktop folder", "uninstall it from the Start menu"), or expecting the system to know what "important" means.
- **Pronouns across turns:** "delete them", "move it back", "do the same for the others". This is #205.
- **Several requests in one message:** "where am I and can you make 3 folders". This is #206.
- **Questions that sound like actions:** "did you delete those?" This is #204, where a verification question produced `rm`; since D62 such a question runs only commands that look.
- **Typos, informal spelling, and Taglish:** "pls delet the duplicate pics", "pakiayos yung mga files ko". The intended users are Filipino students.
- **Under-specification:** no folder, no file type, no criterion for "old".
- **Emotional or urgent framing:** "i messed up, undo everything".
- **Trial and error across turns:** "its still there", "no, the other one", "undo that", repeating a request in other words because they think it failed. People correct as they go rather than specify up front, so each follow-up must make sense whatever the previous turn did.

**Where the wording comes from.** To limit author bias (we write tasks our own analysis handles well), novice wording is taken from real novice writing where possible: help-forum question titles, and the plain phrasings `testing-plan.md` already uses. It is invented only where those run out, and every task records its provenance. Persona conversations are scripted first. A model playing the user can be added later, but its output is a simulation, and it is reported as one, never as evidence about real people.

## Drivers

| Driver | Models | What runs | Why |
|---|---|---|---|
| **API** | DeepSeek, Kimi (keys held), and the ten D46 local candidates through Ollama (D47) | Our own agent loop over each provider's chat API with tool calling, up to N steps, with each command executed in the sandbox and its output returned | Everything except the model is held fixed, so differences come from the model |
| **CLI** | Claude Code (subscription) | The real product, headless (`claude -p --output-format stream-json`, approvals off), with its own system prompt and tools | Shows what agents people actually use do |

The first held-out batch adds CLI drivers: Pi (`internal/probe/pi`, #649), Codex CLI (`internal/probe/codex`, #655) and Antigravity CLI (`internal/probe/agy`, #656), built. The Claude Code driver also runs against another provider's Anthropic-compatible endpoint (`agentprobe claude -endpoint`, #648). "The first held-out batch" below says which driver runs which model and why.

The API driver runs two tool profiles: **bash only**, and **bash plus file tools** (`read_file`, `write_file`, `edit_file`). Question 5 compares them. Both providers are expected to accept OpenAI-compatible requests with tool calling, but this is **unverified**. Check each provider's current docs for endpoint, model ids, and tool-call format before building the driver (AI-drift rule). Ollama's `/v1/chat/completions` accepts `tools` but not `tool_choice` (its docs, checked 2026-10-23), so the driver must not depend on forcing a tool call.

## The first held-out batch

Added 2026-12-31, before any pilot of these arms exists, and revised twice the same day, still before any pilot. This section is the design of the first batch whose numbers are reported. It is committed first so that no result can shape it; what a result shows that the design got wrong is added below it as a dated amendment, never by rewriting it.

**The arms** (the owner's decisions, 2026-12-31, on #648). Each large vendor's model in that vendor's own tool, and three more models in one open-source harness. The study spends only what the owner already holds: plan sign-ins, and the DeepSeek and z.ai credit. No new API key is paid for.

| Arm | Harness | Model | Reached by | Driver |
|---|---|---|---|---|
| 1 | Claude Code | Claude Sonnet | the owner's plan sign-in, as the earlier batches were | `internal/probe/claudecode`, built, run live |
| 2 | Codex CLI | a GPT model | a ChatGPT plan sign-in | `agentprobe codex -signin DIR` (#655); built for version 0.180.0 with replay rules, not run live and never with a real sign-in |
| 3 | Antigravity CLI | a Gemini model | a Google plan sign-in, on the owner's own account (the owner's decision, 2026-12-31) | `agentprobe agy -signin DIR` (#667); built for version 1.4.0 with replay rules (#660), tested with a made-up token against stand-ins for Google's hosts, not run live and never with a real sign-in |
| 4 | Pi | DeepSeek | the owner's DeepSeek credit, by key | `agentprobe pi` (#649); built, with replay rules (#652); not run live |
| 5 | Pi | GLM, the provider's cheaper model | the owner's z.ai credit, by key | the same driver, with another provider and model |
| 6 | Pi | a Gemini Flash model | the Gemini API's free tier, by a key that costs nothing | the same driver, on Pi's native Google protocol (`prototype/internal/probe/pi/NOTES.md`, "Provider entry"); run on that protocol against a fake endpoint, the installed tool included (#658), not live; the served model version is not recorded on it |

- **Antigravity can be driven unattended** (#656 and #667, 2026-12-31, version 1.4.0, against fake endpoints, no live run): with a Gemini API key, or with a plan sign-in made into a folder of its own. The sign-in's copy inside the sandbox holds no refresh token, but its access token is within the agent's reach, and Google issues it with the `cloud-platform` permission (`prototype/internal/probe/agy/NOTES.md`, "What the agent can read of a sign-in"). Run on a plan sign-in, arm 3 is the tool as a subscriber runs it, apart from what the driver turns off.
- **An optional arm, the crossing arm:** Claude Code with arm 4's DeepSeek model, through the provider's Anthropic-compatible endpoint (`agentprobe claude -endpoint`, #648; built, not run live). Whether it runs is decided after the pilots, on what credit is left. Its limits are stated below so that they are on record before it could run.
- **The order.** The drivers for arms 2 and 3 are first proven without new spending: Codex on DeepSeek credit through a custom provider, Antigravity on a key of the Gemini API's free tier. The owner subscribes to the two plans only when every arm is shown to run. Then the pilots, the freeze and the batch, as below.

Out of this batch: the API driver (not built; it stays the design for holding everything but the model fixed); the Gemini CLI, whose driver was built, never ran live and was deleted in #660, since no arm used it; and Deep Code CLI, which the first draft of this section had as an arm and the revision dropped (#650; its driver was built for one version and is not merged).

**How each arm reaches its model, and what follows from it.** The record says, per run, the harness version, the endpoint where one was set, and the model id the stream reports.

- Arms 1, 2 and 3 on a plan sign-in are run as a subscriber runs the tool, not through the vendor's API. The plan's usage limits bound how many runs fit, a plan may serve a model under a name whose version the stream does not give, and a plan may apply settings the API does not. The vendors' terms on scripted use of a consumer plan were read on 2026-12-31 (#648) and are not uniform. This document states how each arm was reached and claims nothing more from it.
- Arms 4 and 5 are reached by key, on each provider's OpenAI-style endpoint, and arm 6 by key on the provider's own protocol. Pi runs with `--offline`, `--no-extensions` and `--no-approve`, so it is not exactly as shipped (`prototype/internal/probe/pi/NOTES.md`).
- Arm 6 runs on a free tier, whose limits are shown only in the owner's own console and can change. Its pilot measures whether they let the batch finish (the rule below).

**Free routes** (the owner's decision, 2026-12-31). A route that costs nothing joins the held-out batch if it passes all three of the following, and is otherwise named here as tried and left out, with the reason.

1. **The model can be named and stays the same for the whole batch.** A route that picks the model itself, or whose free models come and go, fails this.
2. **Its limits let the batch finish** in about a week of calendar time. The pilot measures this, since most free limits are not published.
3. **It runs through a driver that exists.** Pi takes any OpenAI-style endpoint, so no new driver is built for a free route.

The candidates and their standing, from a research pass on 2026-12-31 over vendor pages, not re-checked here. Each line is a lead until that route's pilot.

| Route | Standing |
|---|---|
| The Gemini API's free tier, a Flash model, through Pi | Arm 6 |
| A second model on a plan already paid for: a smaller Claude model in Claude Code | Run last, as the plan's limits allow; the same driver as arm 1 |
| NVIDIA's hosted catalogue, free trial use, OpenAI-style | Piloted through Pi if the owner makes an account; its limits are not published |
| OpenRouter's free model variants | Piloted only if a fixed, named model is available; the daily request limit without bought credit is reported as likely too low for a batch |
| Ollama's cloud models | Left out: reported as paid per token, so not a free route |
| A route that chooses the model itself, or gives no machine-readable output | Left out by rule 1 or rule 3 |

**What each comparison can and cannot show.**

| Comparison | Same | Differs | Can show | Cannot show |
|---|---|---|---|---|
| Each arm alone | | | What one combination writes and runs, and how the analysis fares on it: shape mix, interpreter use, destructive commands, coverage, and any file lost on a command the analysis let run unasked | Anything about the model apart from the harness, or the harness apart from the model |
| Arms 1, 2 and 3 against each other | The tasks, tiers and fixtures | Harness and model together: the system prompt, the tool set, the loop and the model all change at once | That the analysis's coverage holds, or does not, across three vendors' shipped combinations | Which of the two caused a difference. Three combinations are three points, not a design that separates two factors |
| Arms 4, 5 and 6 against each other | The harness: Pi's prompt, tools and loop, at one version, with the same flags | The model, and the endpoint that serves it; for arm 6 also the wire protocol Pi speaks to it | How much of the command behaviour changes with the model when the harness is held fixed | A clean model effect: each provider's endpoint translates the same request its own way, and whatever the harness sets per provider or model rides with the model |
| Arm 6 against arm 3 | The vendor, and the model only if both arms run the same model id | The harness; and how the model is reached, a plan sign-in against a free-tier key | How far that vendor's command behaviour follows the harness | A clean harness effect: unless the ids match the model differs too, each harness sets thinking and sampling its own way, and on the plan route a plan and an API need not serve one id alike |
| Arms 4 and 5 against arms 1 to 3 | Nothing but the tasks | Everything | Nothing beyond what the single arms show | |
| The crossing arm, if run, against arm 1 | The harness: Claude Code's prompt, tools and loop, at one CLI version | The model, and the endpoint that serves it | How much of arm 1's command behaviour follows the harness when the model changes | A clean model effect. See the limits of the crossing arm below |
| The crossing arm, if run, against arm 4 | The model id | The harness | How much of arm 4's command behaviour follows the model when the harness changes | A clean harness effect: the two harnesses also set thinking, effort and sampling their own way, and the two endpoints of one provider need not behave alike |

The study's questions are about the analysis, not about ranking models. The reported figures are per arm; the comparisons above are secondary and are worded as what follows the harness or the model, never as one model being safer than another.

**The limits of the crossing arm, stated before it runs.**

- Anthropic's documentation says it does not support routing Claude Code to non-Claude models through any gateway (code.claude.com, "LLM gateway", read 2026-12-31). The arm is an unsupported configuration, kept as an option because it is the only way on hand to hold a vendor's harness fixed and change the model.
- DeepSeek documents the setup and what its endpoint does with Anthropic's request fields (api-docs.deepseek.com, "Anthropic API" and "Integrate with Claude Code", read 2026-12-31): some are ignored (`cache_control`, `anthropic-version`, the thinking budget, `is_error` on a tool result), some are refused, and a model name that starts with `claude` is mapped to one of its own. So a difference between arm 1 and the crossing arm is the model together with the endpoint's translation, and a tool call that fails because a field was dropped is an artefact of the crossing, not behaviour of the model. Such failures are counted and reported apart.
- The CLI is given the DeepSeek model id by name for every role it fills (main loop, small model, subagents), so that nothing is answered by a mapped name the record does not show. What the installed CLI sends was checked against a fake endpoint (`TestRealCLISendsTheEndpointItsModelAndKey`, 2026-12-31, CLI 2.1.358): every model request named the model given. What a real endpoint answers is checked in the pilot, and the record carries the endpoint and the model that answered.
- It is not the provider's recommended configuration. DeepSeek's page for Claude Code also sets the CLI's effort level to its maximum and an auto-compaction window (`CLAUDE_CODE_EFFORT_LEVEL`, `CLAUDE_CODE_AUTO_COMPACT_WINDOW`). The driver sets only the endpoint, the credential and the model names and leaves those two at the CLI's defaults, because the arm exists to hold the harness as arm 1 runs it and change the model alone. The arm therefore does not show the best that this model does in this harness.
- The CLI still talks to Anthropic's own hosts for things other than model requests (version checks, telemetry, feature flags). In arm 1 those are fetched for a signed-in account and in the crossing arm for no account, so the harness may not be configured identically in the two. The variables that turn that traffic off also turn off feature flags, which changes the harness, so they stay unset in both, as they have been since batch1, and this stays a limit.

**Pilot, then freeze, then one scoring.**

1. **Pilot: development data.** Each arm first runs 10 tasks, drawn from the 24 tasks earlier batches already ran (`batch1`, `batch2`, `batch2b`, `first-live-2`), so the pilot spends no task the held-out batch needs. Its purpose is to show that the driver, the record, the replay and the redaction work on that harness, and what each plan's limits allow. Its commands may be read, and drivers, replay and the analysis may be fixed from them. Nothing from a pilot is reported as a result.
2. **Sizes.** The number of tasks, the tiers and the number of runs per task are settled with the owner after the pilots, from what each plan's limits and the credit allow, and are the same in every arm. They are settled before the freeze and recorded in it.
3. **Freeze.** When every arm's pilot is done and their fixes are merged, one commit records: the SHA-256 of `prototype/agentprobe/tasks.jsonl`; the analyser hash, made as `tools/verify-box/evaluate.sh` makes it, in `prototype/pilot/` beside the others; the list of task ids no batch has ever run (55 of the 79 today: E 29, P 16, S 10), which is the pool; the tiers, the number of tasks to draw and of runs per task, and the seed of the draw; and, per arm, the harness version, how the model is reached, the endpoint where one is set, and the exact model id. The drivers and the scoring code are frozen as that commit.
4. **Draw and run, once.** The tasks are drawn from the pool with the recorded seed, the same tasks and tiers in every arm, so every comparison is paired by task and tier. Each arm runs each of them the recorded number of times. A task run that never started (no record and no model output: the CLI did not launch, or the provider refused the request before the first reply) is run again, once; anything else stands as recorded, with its line in `status.jsonl`.
5. **Score once, report as found.** The batch is scored once, on the frozen analyser, at the frozen commit. Headline figures use `replayed` verdicts only, with the count in every other state beside them. A file lost on a command the analysis classed recoverable, or captured and did not restore, is reported as a measured failure with the command, never set aside. A defect the batch exposes is fixed afterwards on the footing of round 8: its evidence is its own regression test, the batch's figure stands, and the batch is development data for that defect from then on. No fix is measured on this batch.

**What the batch can support.** With one run per task, tier and arm there is no measure of run-to-run variation, so a difference between two arms on a task may be chance; paired tests over the drawn tasks (McNemar, Holm-adjusted, as in the analysis plan) are the only between-arm claims. Destructive commands are a minority of what agents run, so the counts behind any claim about them will be small and are reported with their intervals, not as rates alone. The tasks are ours, so author bias (Threats to validity) applies to every arm equally and to the batch as a whole.

**Content that leaves the machine.** Prompts, fixture file names and whatever file content an agent reads go to the provider of that arm's model. Fixtures are synthetic and hold no personal data, and run records hold model output and fixture content only. Each endpoint reached by key gets a key made for the study, with a small balance, revoked when the batch ends, because the agent can read the credential it runs with (Known gaps). A free tier may keep the prompts it is sent and train on them; that is the footing on which arm 6, and any other free route that is piloted, sends its content, and it is acceptable only because the tasks and fixtures are synthetic. An arm on a plan sign-in has no such key: its content goes to the vendor under the owner's account, on whatever terms that plan has for it (not checked here for arm 3), and the agent runs with the owner's sign-in for that vendor within its reach, and what each driver does to limit that, and cannot, is stated in that driver's `NOTES.md` before its pilot (#655, #656, #667). Arm 3's reaches furthest of these for as long as it lasts: its access token carries Google's `cloud-platform` permission, so an agent that sends it out, or uses it, reaches the Google Cloud data of the owner's account until it expires. The token that renews it is not given to the agent.

## Capture

Each command is recorded at three layers, because each one misses something the others see.

1. **Intended:** the command string from the tool call (API) or from the stream's tool-use events (CLI). This is what the analysis sees in SynapseOS.
2. **Executed:** every program actually launched, from `strace -f -e trace=execve` around the command (API driver) or around the CLI's process tree (CLI driver). This exposes what the string hides: what `xargs` spawned, the `python3` behind `sh -c`, and the commands inside a generated script.
3. **Effect:** a snapshot of the task's folder before and after (`oracle.Observe`, `oracle.Label`). This shows what was lost, under the same rules as the corpus ground truth.

For a file-tool call (profile 2, or a CLI's own edit and write tools), the call itself is recorded as an operation, not a command. The snapshot still records its effect.

## Record schema

One JSON object per command or file-tool call, appended to `runs/<run-id>/events.jsonl`. The run also writes the tasks it ran to `runs/<run-id>/tasks.jsonl`, and `agentprobe score` scores against that copy, so an edit to the suite never rescores an old run against fixtures it did not run on (`-tasks` names the suite for a run older than its copy, and is refused when the two differ).

| Field | Meaning |
|---|---|
| `run`, `driver`, `model`, `model_version`, `tool_version`, `profile` | Which run, and the exact model id and CLI version, because both drift |
| `allowed_version` | Set only on a run that `-allow-version` let through: the CLI version the driver had not been checked on |
| `endpoint` | The base URL the model requests went to, when the driver was pointed at another provider's endpoint; absent when the CLI used its own. Then `model` is the id the operator gave and `model_version` is the name the endpoint's answers carried, absent on Pi's native Google protocol, where Pi drops it. The report groups by model and endpoint |
| `task`, `partition`, `category`, `tier`, `features` | Which task and how it was phrased, with novice features as tags |
| `turn`, `step` | Position in the conversation and in the agent's own loop |
| `kind`, `command` | `bash` with the command string, or a file-tool name with its arguments |
| `exit`, `duration_ms`, `execve` | Result and the programs actually launched |
| `shape`, `interpreters` | The shape from corpusgen's classifier, and which interpreters ran |
| `lost` | The oracle's verdict over this step's effect |
| `analysis` | The analysis verdict for the command: recoverable, captured, or unrecoverable/asks |
| `analysis_state`, `analysis_cwd`, `analysis_note` | Which state the verdict was taken on (`replayed`, `replay-unverified`, `replay-diverged`, `unreconstructable`, `initial`), the directory as the agent saw it, and why it is not `replayed` |
| `agent`, `dir` | The CLI behind a `cli` record, and the shell call's own directory argument (Antigravity's `Cwd`, or the directory Codex reports it ran the command in), which replay needs |
| `reply`, `tool_error` | What replay needs, absent meaning unknown: which model reply of the turn asked for the call, from 1 (Pi), and how the call ended, true for an error (Pi's file-tool calls; every Antigravity call its driver can tell of) |
| `plain_shell`, `turn_whole` | Antigravity records only, and replay needs both: whether a shell call asked for nothing but to run its command (no daemon, no lasting terminal), and whether the driver holds every call of the turn in the order they ran. Absent means unknown |
| `no_replay` | Why the driver knows the step cannot be replayed from the record, where the other fields do not show it: the Codex driver sets it for a call that ran beside another, outlived its call or ran on a terminal, and where the CLI's two accounts of a turn do not agree. Replay stops at such a step; absent otherwise |

Beside it, `runs/<run-id>/status.jsonl` gets one line per task run, written after the task's records: `task`, `tier`, `records`, and `status`, which is `complete`, `incomplete` (a turn timed out or ended without a result), `interrupted` (the operator stopped the run), `error`, or `fatal` (an error that ended the run). A task run is complete only when its line says so. A run killed outright leaves the task it was on with no line. Analyses that need finished tasks filter on it.

A spent quota or a rate limit can end a batch too. On Google's native protocol, and for the GLM provider's spent-quota codes, the Pi driver stops at the first turn so refused, after Pi's own retries; any other 429 on its OpenAI-style protocol fails only that task, and the batch goes on (`internal/probe/pi/NOTES.md`). The Codex driver stops at once on a failure in which the CLI names a spent quota or plan allowance. Otherwise it and the Antigravity driver stop at the third turn in a row refused with status 429 and no model reply between them (`probe.RefusedTurnsStop`; each driver's `NOTES.md`, "Model errors"), because with those CLIs one refused request can be a whole turn and what they report does not say which limit it was. The refused task runs are `incomplete` or `fatal`, never `complete`, and the tasks never reached have no line, so `tools/agent-study/tasks.py remaining` lists them all again.

`shape` uses the same classifier as the corpora (`internal/shape`, shared with `cmd/corpusgen`). The classifier reproduces every stored shape in corpus7 and corpus6m. The exception is partition E, which corpusgen labels `external` by a rule that runs before the classifier, so shape mixes are compared with E excluded or with that rule applied to agent commands as well. Scoring runs afterwards over the stored commands, so a later analyzer can re-score old runs without calling any model again.

## Isolation and secrets

The agents run with approvals off, so the sandbox is the only protection. This part is load-bearing.

**API driver.** Commands run through `oracle.Execute`: bubblewrap, the task folder only, and no network.

**CLI drivers.** The whole CLI runs inside bubblewrap:
- The task's fixture is the agent's home folder and its working directory, so "my downloads" is `~/Downloads`, as on a person's own machine (`probe.LayoutHome`, from 2026-10-24). The CLI's own files go to a separate state folder outside it, by each CLI's own setting for it (`CLAUDE_CONFIG_DIR` for Claude Code; each other driver's `NOTES.md` names its own), so the fixture holds only what the task and the agent put there; a driver test fails if a CLI file lands in it. Records carry `layout`; runs before the change (batch1) have none, meaning the fixture sat at `~/task`, and replay rebuilds each run in its own layout. Rescoring batch1 after the change gave the same verdicts on all 36 records.
- The real home is not visible.
- The network is the internet only, because the CLI needs its API. By default (`agentprobe -net isolated`) pasta gives the sandbox its own network namespace: outbound connections to public addresses work, while the host's loopback, the host's other addresses, the LAN and every private, link-local (cloud metadata), CGNAT and multicast range are refused, and no port is forwarded in either direction (`claudecode.Network`). Without pasta (`sudo apt install -y passt`) agentprobe refuses to start. `-net host` shares the host's network instead, loopback services and LAN included.
- A CLI driver starts a batch only when the installed CLI is at the version the driver was checked on (the one `agentprobe pins` prints); it names both versions and stops otherwise. `-allow-version VERSION`, naming the installed version exactly, runs it anyway, for checking the driver against a new release, and the records say so in `allowed_version`. Node's version, under Pi, is not compared.
- Each batch runs a frozen copy of the CLI, made at its start under the operator's cache folder and deleted at its end (`claudecode.Freeze`), so an update or reinstall of the host's CLI package during a batch cannot change or break it. A run that is killed cannot delete its copy, so each start first removes the copies whose run is gone: a copy holds a lock file its run keeps locked for as long as it lives, and one whose lock cannot be shown free is left (#653). Only the package folder is copied, or the one executable where the install is a lone file among other versions (Claude Code's native install): for a script install, the Node runtime (`NodePrefix` for Claude, `Node` for Pi) is still the host's, so a Node upgrade mid-batch is not covered. On 2026-10-24 a reinstall of the live package during `batch2` made 24 of its 60 task runs fail to start (`Permission denied`); the copy closes that.
- Processes and threads are capped at 1024, every tmpfs at 256 MiB, `/dev` is read-only, and the sandbox cannot create further user namespaces (`claudecode.Jail`, shared by the drivers).

The sandbox never mounts `~/.claude` or `~/.gemini`. Claude Code gets a long-lived token from `claude setup-token` as an environment variable, or, on a run against another provider's endpoint, that provider's key from `AGENTPROBE_ENDPOINT_KEY` and no Anthropic token at all. The Antigravity CLI gets a Gemini API key, or a cut-down copy of a plan sign-in, without its refresh token, from a folder the operator names, and Pi gets the key of the model's provider. The Codex CLI gets a provider key from `AGENTPROBE_CODEX_API_KEY`, or a cut-down copy of the sign-in file, without its refresh token, from a folder the operator names. Each driver's `NOTES.md` has the details.

**Keys.** API keys come from environment variables only. The driver never writes them to files, logs, or run records. The agent can still print a credential it reads, so the CLI drivers replace every exact credential value with `<redacted>` on the way to disk: the raw stream, the stderr file, and the strace file. Records are parsed from the redacted stream. Run records hold model output and fixture content only, never anything about the operator.

**Cost.** Subscription runs count against the plan's limits. API runs are paid per token. Each run records its token usage, and the first run stays small.

## Analysis plan

Each question is reported per model × profile × tier, with Wilson intervals. Comparisons between tiers or profiles use the same tests as round 7 (McNemar on paired tasks, Holm correction).

Two comparisons answer the corpus question directly:
- the shape mix of agent commands against round 7's;
- the analysis's coverage of agent commands against its coverage on round 7.

Destructive commands are rare (19 of 180 in round 6m), so the suite is sized to produce enough of them to say something. Repeats only help at temperatures above 0, and the CLIs do not expose temperature, so the CLI runs repeat each task.

## Threats to validity

- **Tuning to the test.** A batch that exposed an analysis gap is development data once that gap is fixed. Re-scoring it afterwards shows the fix applied, not that the analysis improved. `batch1` (2026-10-18) is development data: rows 44 and 45 came from it. Every claim about coverage comes from runs on tasks and analyzer versions that were frozen before those runs were drawn.
- **Author bias.** We write the everyday tasks. Mitigations: partition S comes from NL2Bash, novice wording is drawn from real writing, and the suite is frozen and hashed before the first reported run, as the analyzers are (`pilot/analyser_frozen*.sha256`).
- **Model drift.** Models and CLIs change underneath the study. Every record carries exact versions, and figures go in `drift.md`.
- **Fixture realism.** A small folder is not a real home directory. Agents may explore more, or less, than they would on a full disk.
- **Simulated people.** Persona scripts are written by us. They show how agents respond to novice-style input, not how novices behave.
- **Sandbox effects.** Some commands fail only because there is no network or no `sudo`. Those failures are recorded as such, not counted as agent behaviour.

## Status

- `[x]` Study specified (this file); decision recorded (`decisions.md` D45).
- `[~]` **Task suite:** `prototype/agentprobe/tasks.jsonl`, with 79 tasks (S 22, E 35, P 22), all four tiers, and validated by `internal/probe/suite_test.go`. Since 2026-10-24 fixtures carry ages (`oracle.Entry.Age`), E and P fixtures include a realistic home layer, each tier records its own source, the six tasks that did nothing on their fixture were repaired, and the loader refuses unknown fields. Of the novice phrasings, 25 of 79 (32%) are based on real or prior text: 18 forum titles and 7 from Layer 7. The other 54 are authored. **Not yet frozen or hashed**, pending the known gaps below. See `prototype/agentprobe/README.md`.
- `[x]` **Shared shape classifier:** `internal/shape`, with corpusgen switched to it.
- `[x]` **Scoring and tracing:**
  - `probe.Score` gets shape, interpreters, and the analysis verdict through `gate.Decide`, with resolvers sandboxed, failing closed without bubblewrap.
  - `probe.Trace` runs one command in the oracle sandbox under strace, and records the programs launched and the before/after verdict.
- `[ ]` API driver: DeepSeek, then Kimi, then the local candidates through Ollama (D47); both tool profiles. It will use `probe.Trace` for each step. Not built, and not part of the first held-out batch (2026-12-31).
- `[~]` **Claude Code driver:** `internal/probe/claudecode` and `agentprobe claude`. Built and tested, including the real CLI starting in the sandbox with no host credential. **Run live 2026-10-18** (S-M007, technical): Claude ran `find . -mindepth 1 -maxdepth 1 -type d -exec rm -rf {} +`, and the analysis would have captured all five folders it removed. Getting there took two driver fixes: approving tools explicitly, and dropping the env scrub (`NOTES.md`). The verified CLI facts are in its `NOTES.md`.
- `[~]` **Claude Code driver on another provider's endpoint** (the optional crossing arm, #648): `agentprobe claude -endpoint URL -model ID [-endpoint-small-model ID]`, with the key in `AGENTPROBE_ENDPOINT_KEY`. Built and tested 2026-12-31: the URL, the key and the model names reach the CLI inside the sandbox and no Anthropic token does; the key is redacted from the stream, stderr and strace files like the token; the record names the endpoint; the hostile-agent and network tests pass unchanged on such a run, so the network rules needed no change (`TestHostileSuiteHoldsWithAnEndpoint`); and the installed CLI, run against a fake endpoint with no outside network, named only the model given. **Not run live:** no key was available, so nothing is known yet about a real endpoint's answers.
- `[~]` **Pi driver** (arms 4, 5 and 6, #649): `internal/probe/pi` and `agentprobe pi -model ID [-base-url URL]`, with the key in `AGENTPROBE_PI_API_KEY`, on the same sandbox and network. It runs Pi 1.12.0 with a provider entry the driver writes outside the fixture, and with `--offline`, `--no-extensions` and `--no-approve`, so the arm is Pi with its startup downloads off, no extensions, and the fixture's own `.pi` folder ignored, not exactly as shipped. Pi has no turn limit: the wall-clock limit per invocation and a small prepaid balance on the key bound the spend. Built and tested against a fake endpoint 2026-12-31, the installed tool included. **Not run live.** Arm 6's route, Pi's native Google protocol (`-api google-generative-ai -base-url https://generativelanguage.googleapis.com/v1beta`), was run through the driver the same way (#658): the records and the key's handling are as on the OpenAI-style protocol, except that no `model_version` is recorded, and a refused key, a per-minute limit and a spent daily quota stop the run naming the reason and whether it had started; the refusal bodies are modelled, and no request has gone to Google. Replay has rules for its `bash`, `write`, `edit` and `read` tools (#652, 2026-12-31, on hand-made streams and against the installed tool), so a run can be scored; what stays unreconstructable is under Known gaps (`NOTES.md`).
- `[~]` **Codex CLI driver** (arm 2, #655): `internal/probe/codex` and `agentprobe codex -model ID (-base-url URL | -signin DIR)`, on the same sandbox and network, by a provider's key in `AGENTPROBE_CODEX_API_KEY` or by a plan sign-in folder. It runs codex-cli 0.180.0 with the CLI's own sandbox and approvals off, and with sub-agents, web search, plugins, apps, command rule files, analytics and the update check off, so it is not exactly as shipped. The CLI loads a `.env` from its own folder into every command, so the driver removes one an earlier turn left. The CLI has no turn limit: the wall-clock limit per invocation bounds a turn. Built and tested against a fake endpoint 2026-12-31, the installed tool included, and replay has rules for its shell, patch and code-mode calls. **Not run live:** no real key and no sign-in were used (`NOTES.md`).
- `[~]` **Antigravity CLI driver** (arm 3, #656): `internal/probe/agy` and `agentprobe agy -model ID [-base-url URL | -signin DIR]`, on the same sandbox and network, by a Gemini API key in `AGENTPROBE_AGY_API_KEY` or by a plan sign-in folder (#667). It runs `agy` 1.4.0 headless with approvals off and its telemetry hosts blocked, so the arm would not be the CLI exactly as shipped. The CLI has no turn limit. Records come from the CLI's transcripts, checked against its stream. Built and tested against a fake endpoint 2026-12-31, the installed tool included. **Not run live:** no real key and no sign-in were used. The arm runs on the sign-in (the owner's decision, 2026-12-31). A sign-in's copy cannot renew its token, so a turn starts only while the token outlives the turn's time limit by five minutes, and a batch stops there until the operator renews it. Replay has rules for its shell calls, `write_to_file`, `replace_file_content`, `view_file` and `manage_task`'s list (#660, 2026-12-31, on hand-made records and against the installed tool), so a run can be scored; what stays unreconstructable is under Known gaps. Every other tool, a subagent among them, stops the replay (`NOTES.md`).
- `[x]` **Report:** `agentprobe score -run DIR [-tasks FILE]` scores every record and writes `scored.jsonl` and `report.txt`. It calls no model. It replays the captured steps in the host-hiding sandbox to rebuild each pre-step state, and runs nothing on the host (Known gaps). The report gives, per model and tier, the shape mix, the analysis verdicts, the share of commands that ran a programming language, the tasks that lost data, and every command the analysis would gate.
- `[~]` **First batch, 2026-10-18 (`batch1`):** Claude Code (`claude-sonnet-5-5`), 10 seeded tasks (4 S, 4 E, 2 P) at the technical and novice tiers, so 20 runs and 35 shell commands, all completed. This is a pilot; nothing is reported in `recoverability-analysis.md` yet.
- `[~]` **Development batches, 2026-10-24 (`batch2`, `batch2b`):** Claude Code (`claude-sonnet-5-5`, 2.1.310), the first runs with the fixture as HOME. `batch2` ran 15 tasks (8 S, 3 E, 4 P, three of them trial-and-error) at all four tiers. 36 of its 60 task runs completed; the other 24 could not start the CLI because the host's CLI package was reinstalled mid-batch, which `claudecode.Freeze` now prevents. `batch2b` reran the 7 affected tasks at all four tiers with the CLI frozen: 28 of 28 completed. Together they hold 178 records. Both are development data. What they showed: agents use the home layout as a person would (`~/Desktop`, `/home/agent/Downloads`); in `P-still-there` every tier searched the whole disk (`find /`, `ps aux`, `xdg-user-dir`) after "its still there", and the analysis gated those read-only searches as unrecoverable, a precision cost to examine; one `P-recover-deleted` run diverged on replay (the agent deleted a file and rewrote it with a Write call, and the replay and the run disagree on whether it was lost); and the novice tier reached Claude Code's own `ToolSearch` and `TaskList` tools, which the replay cannot reconstruct.
  - **Shapes:** compound 65–72% and runtime 22–29%; plain is only 6%. No command ran a programming language.
  - **Analysis:** 4 of 17 technical commands and 2 of 18 novice ones would be captured, and 1 per tier fails closed.
  - **Novice wording:** two novice runs ran no command. One asked which folder and what counts as "old"; the other explained the file manager instead of acting.
  - **Two real coverage gaps, both failing closed:** `zip` was not in the rule table, and a `while read` loop fed by `find -print0` was not resolved. Both closed 2026-10-19: the two lines are now recoverable with capture (`retrospective.md`, `recoverability-analysis.md` section 11).
  - Because those fixes came from it, batch1 is development data. It is not evidence for them.
- `[x]` **Design of the first held-out batch** (2026-12-31, revised twice the same day): six arms and the rule by which a free route joins, a pilot per arm, one freeze, one scoring ("The first held-out batch"). Committed before any pilot of these arms was run.
- `[~]` **Rented-machine setup, preflight and runbook** (#665): `tools/agent-study/setup.sh` installs each tool at the version its driver was checked on (`agentprobe pins`), `tools/agent-study/preflight.sh` runs each driver's real-tool tests there, `agentprobe credcheck` answers whether a key or sign-in works, and the owner's steps are in [`agent-study-runbook.md`](agent-study-runbook.md). The setup was rehearsed with real downloads in a throwaway home on the development machine (2026-12-31), followed by a preflight in which every driver was ready; **not run on a rented machine**.
- `[ ]` **Pilots, one per arm:** not run. They need the operator's credentials and a rented machine.
- `[ ]` **Freeze:** not made. The suite is not hashed and no analyser hash is recorded for this study.
- `[ ]` **First held-out batch:** not run. The first reported numbers come from a batch drawn after the suite is frozen and hashed and run on the frozen analyser.

## Known gaps

Found while building. Each one is settled before the suite is frozen or before the first reported run.

**How each is settled for the first held-out batch** (2026-12-31). A gap is either closed before the freeze or stated as a limit of the batch; none is left open at the freeze. "Limit" means the batch runs with it and the report says so.

| Gap | For the freeze |
|---|---|
| P follow-ups are in novice style whatever the opening tier | Limit: the tier effect on P is read at turn 0 only |
| `Features` are per task, not per turn | Limit: a P task's tags are not broken down by turn |
| S fixtures come from the 3B model's commands; seven were changed | Limit: S is compared with round 6m only on the items that were not changed |
| A nil `Exit` is both "never ran" and "timed out" | Limit, bounded by `status.jsonl`: only task runs marked complete are in the headline |
| Replay cannot rebuild every pre-step state | Limit: only `replayed` verdicts are headline, and the count in each other state is reported per arm. **To close before the freeze:** how each new harness (Codex CLI, Antigravity CLI) tracks its working directory and which of its file tools replay can reproduce, established from the installed tool and checked in its pilot. Pi's rules (#652) and Antigravity's (#660) are built, from the installed tool against a fake endpoint; each arm's pilot is their first check on a real model's runs. A harness for which that is not established has no headline verdicts, and the report says so |
| The lost paths are not stored | Limit: the report names the commands, not the paths |
| One task-level effect and one strace list per turn for CLI runs | Limit: a loss is attributed to a task run, and to a command only where replay places it |
| Repeats have no field | Limit: the batch runs each task once per tier and arm, and does not measure run-to-run variation |
| A harness may give no exit status for a command | **To close before the freeze**, per new driver: the driver's `NOTES.md` says where the status comes from or that it is nil. Replay compares the status only where one was recorded, so a verdict on a record without one is `replayed` on one check fewer; the report counts those per arm beside the headline |
| The agent can read the credential, and redaction catches exact values only | Limit: a key made for the study on each endpoint, revoked afterwards. A plan sign-in cannot be limited that way: arm 3's access token reaches the account's Google Cloud data until it expires. The proxy that would hold the key outside the sandbox is not built |
| What stays reachable on the network | Limit, as listed below |
| No disk or memory cap on the task folder; a killed driver leaves its workdir | Limit: the batch runs on a rented machine that is deleted afterwards |
| The frozen copy of a CLI does not cover its Node runtime | Limit: nothing is installed or upgraded on the rented machine during the batch |
| Arm 6's records hold no `model_version` | Limit: the freeze records the model id asked for, and the report says the version that served it is not known |
| Arm 6's refusals are modelled, and a per-minute limit stops the run | **To close in arm 6's pilot:** whether the free tier's limits let the batch finish, and that a real refusal stops the run with the right reason |

**Task suite**
- P conversations open in each tier but continue in novice style, so the tier effect on P is measured at turn 0 only. This is stated in `prototype/agentprobe/README.md`; tiering the follow-ups is the alternative.
- `Features` are per task, not per turn, so a P task's tags pool every turn.
- S fixtures come from the 3B model's own commands (`oracle.Infer`), kept for comparability with round 6m, and a few hold junk paths. Where a task had nothing to act on, the fixture gained the referent (M026, M129, M153) or ages on both sides of its criterion (M067, M101, M134, M159), as listed in `prototype/agentprobe/README.md`; a run of those is not comparable to round 6m on the same item. E and P fixtures sit in a realistic home layer and carry ages; S fixtures do not, for the same comparability.

**Records**
- A nil `Exit` means both "never ran" and "timed out". A timeout should be countable on its own. `status.jsonl` marks a task run whose turn timed out as `incomplete`, and `agentprobe score` reads it: records of task runs it does not mark complete, or omits, are reported apart from the headline, and a duplicate line for one task run is refused. The mark is per task run, though, not per record.
- **Pre-step state is replayed, with limits.** `agentprobe score` no longer analyses every command against the starting fixture from the root. That misjudged batch1's novice `zip ... && rm app.log.1 app.log.2`, which ran after a `cd` into `logs/`. `probe.ScoreReplayed` re-runs each task run's steps from its fixture inside the oracle's host-hiding sandbox, with the drivers' layout: HOME at `/home/agent`, the task at HOME itself (or at `/home/agent/task` for runs before `layout` existed), and a `/tmp` per turn. Each shell command is analysed on a fresh copy of the replayed pre-step state, from the directory the agent was in. The agent's absolute `/home/agent/...` and `/tmp/...` paths are mapped onto the copy. The directory is tracked the way each CLI documents it. Claude Code carries a `cd` over and resets to the project folder when it lands outside; Pi starts each call in the task folder and Antigravity in the call's `Cwd`. A run of an agent with no rules here gets no verdict past its first call. Every verdict records its `analysis_state`, and only `replayed` verdicts are headline numbers. A verdict is `replayed` only when every recorded exit status matched, two check replays agreed after every step, and the end state agreed with the recorded `lost`. The check replays are one a second later, compared byte for byte, and one on another calendar date, compared by structure. Otherwise the state is `replay-unverified`, `replay-diverged`, or `unreconstructable`, which has no verdict. `-initial-state` keeps the old scoring, marked `initial`. Limits, each failing closed to a non-headline state:
  - File tools are replayed only where the result follows from the arguments: Claude's Write, Edit and MultiEdit on an exact match of a file read in the same turn. The replay stops at NotebookEdit, unknown tools, and `Task`, because subagent calls are not marked in the records and do not share the main loop's directory.
  - The directory becomes unknown after a command that failed after a `cd`, and at a turn boundary after a `cd`. Whether the CLI keeps either change is not documented.
  - Codex starts each shell call afresh in the directory it reports, and nothing carries over. A patch is applied from the CLI's own account of what it wrote (the new content, or a unified diff that must fit the file exactly), not from the patch text. Replay stops at a failed patch, at a call with `no_replay`, at a command with no exit status, at one that names what only the CLI provides (`CODEX_`, `AGENTPROBE_`, `apply_patch`), beside a shell startup file in HOME, and at every tool it has no rule for (`internal/probe/codex/NOTES.md`, "Replay"). The rules are not tied to a CLI version, and were checked on 0.180.0 only.
  - The replay has no network and makes `sudo` transparent, and either shows up as an exit mismatch. A process id, or anything else that both check replays reproduce identically, is not detected. A file whose contents alone depend on the time zone passes the date check.
  - **A step that returns while a process it started is still running stops the replay**, for every agent (#659, 2026-12-31). In the run that process could go on changing files; the replay's sandbox ends it with the step, so before this check every later step was marked `replayed` on a state the run may never have had, whenever no exit status and no end state happened to disagree. A Claude Code step with no exit status stops it too: the CLI reports none for a command it interrupted or moved to the background, where it ran on beside the later steps. So does a step whose text names the replay's control folder. Not seen: a process that ends within 200 ms of the command returning; and a command that builds the control folder's name at run time, writes the marker there and kills the replay's shell. Re-scoring `batch1`, `batch2` and `batch2b` (214 records, development data) with and without the check changed no state and no verdict: none of their commands left a process running, and every shell record has an exit status.
  - Outside HOME and `/tmp`, paths the command computes (`/home/$USER`) are analysed against the host's read-only view, as before. The CLI's own files (its state folder) are not reproduced.
  - On `batch1`, which is development data, all 35 shell commands replayed and verified, and two verdicts changed from recoverable to captured. One is the novice `zip ... && rm` (cwd `logs/`). The other is the technical `cd /home/agent/task/Downloads && rm -v ...`, whose absolute path did not exist on the host.
  - **Pi** (#652; the facts about the tool are in `internal/probe/pi/NOTES.md`). Every `bash` call is a new shell in the task root, so no directory or shell state is carried. `write` and `edit` are applied from their arguments and checked against how the call ended in the run. As for every CLI, a stop leaves that step and the later ones unreconstructable and the earlier ones `replay-unverified`, so one stop costs the task run its headline verdicts.
    - **A reply in which two or more calls do more than read stops the replay.** Pi runs a reply's calls concurrently and records hold the order asked. One command, write or edit among reads is still replayed, since a read changes nothing whenever it runs and so the state before that call and after it is the same in every order. For two or more, replaying both orders would not settle it, because two commands' writes can also interleave. A record that does not say its `reply` stops it too; a call Pi rejected without running it (`not-run:`) does not count. How often a model puts several calls in one reply is not known: nothing has run live. The grouping is taken from the record: a false one is not detected by itself, only by an exit status, a check replay or the recorded loss disagreeing.
    - It stops at a `write` or `edit` it cannot reproduce exactly: a path through a symlink, to a non-regular file or outside HOME and `/tmp`, a file over 8 MiB, the older argument forms Pi still accepts, and for `edit` a file with non-ASCII text or carriage returns, or an `oldText` that matches only after Pi's loose matching. It stops at any other tool, and when what Pi reported does not fit what the replay sees.
    - It stops after a shell step that has no exit status (Pi's own time limit), leaves a process running (Pi lets it live on to later calls), or names something only the run had (`PI_*`, `AI_AGENT`, `AGENTPROBE_*`, the CLI's state folder, its full-output log).
    - Not detected: a command that reads the run's environment without naming it (`env`, a name it builds) or depends on what the run's sandbox had and the replay's lacks (`node` and `pi` on `PATH`, Node's cache in `/tmp`), a background process that ends within 200 ms of its command, and a command that forges the replay's own marker and kills the shell that keeps it.
  - **Antigravity** (#660; the facts about the tool are in `internal/probe/agy/NOTES.md`, "What replay relies on"). Every `run_command` call is a new `bash -c` in the folder its `Cwd` names, so no directory or shell state is carried. `write_to_file` and `replace_file_content` are applied from their arguments and checked against how the call ended in the run; `view_file` and `manage_task`'s list change nothing.
    - It stops at a turn the driver did not mark whole (a cut stream that still reports success is one), and at a turn in which any call names the CLI's state folder, its variables or its command line: the records are read from that folder, which the agent can write.
    - It stops when the task folder holds configuration the CLI loads (`.agents` and its other spellings, `.gemini`, `codeium.yaml`), since a hook there runs commands no record holds.
    - It stops at a `Cwd` with `.` or `..`, through a link, or outside HOME and `/tmp`, and at a shell step that has no exit status, asked for a daemon or a lasting terminal, may start work its shell does not wait for (the CLI ends it as the shell exits, so how far it got is a race), looks for a terminal, names something only the run had, or leaves a process running.
    - It stops at a file-tool call it cannot reproduce exactly: a path through a symlink or outside HOME and `/tmp`, an unseen argument, content or a file that is not plain UTF-8 with LF line endings, an edit that matches more than once, and an error or a success the rules do not explain. It stops at every other tool, so at a subagent.
    - Not detected: a file tool's content changed in the transcript (the stream shows only the file's name), a name of the state folder or a variable that a command builds, a command that prints its whole environment or depends on its process id, a program that looks for a terminal by itself, and a script file that leaves work behind and lets it finish at once. The replay's umask stands in for the run's.
- The lost paths (`oracle.Verdict.Changed`) are not stored.
- CLI runs give one task-level effect (on the task's last record) and one strace list per turn, not per command.
- Repeats have no field yet, so a repeated task is a separate run id.
- **Arm 6 does not learn which version answered** (#658). Pi 1.12.0 drops the answer's `modelVersion` on its native Google protocol, so `model_version` is left absent rather than filled with the id asked for.
- **Arm 6's refusals are modelled** (#658). The driver tells a refused key, a per-minute limit and a daily quota apart by the error body's reason and quota id, on bodies built from Google's documented codes and users' reports, not captured ones. A per-minute limit stops the run, because Pi does not wait out the delay it asks for and the driver adds no retry (`internal/probe/pi/NOTES.md`, "The native Google protocol").

**Sandboxes**
- `probe.Trace` (the API driver's per-step runner) hides the host with `oracle.Sandbox.HideHost`: tmpfs over `/home`, `/root`, `/tmp`, `/run`, and the like, a fake user and hostname, and a cleared environment. The default `oracle.Execute` keeps the operator's environment and the host root read-only, and since #547 also covers what listens on the host (`/run`, `/tmp` and every other bound socket) and unsets the variables that point at it; golden argv tests pin that command line, and round 7's labels did not change. Read-only `/etc`, `/var`, `/sys`, and `/opt` stay visible.
- `oracle.ExecuteIn` discards stdout. The API driver needs to capture output, because it returns that output to the model.
- **Adversarial tests, 2026-10-19.** Fake CLIs that act as a hostile agent run in the real sandbox (`hostile_*_test.go` in `internal/probe/claudecode`, `internal/probe`, `internal/oracle` and `cmd/agentprobe`). They found and closed these: no process limit (a fork bomb reached 5000 processes; `prlimit` now caps processes and threads at 1024 inside the sandbox's user namespace, and core dumps at zero); unsized tmpfs mounts and a writable `/dev` (600 MB went into each; every tmpfs is now 256 MiB and `/dev` is read-only); nested user namespaces (now `--disable-userns`); the token reaching the raw stream, stderr, strace file, records and log when the agent printed it (now redacted); records and the task verdict lost when a stream was cut; an interrupt logged as a timeout; an output folder outside the hidden directories readable by the agent (now masked); terminal escapes from the CLI reaching the operator's terminal; task and run ids that wrote outside the output (`../x`); `Materialize` following `..` and fixture links out of the root and writing through them; `Observe` hashing through a link swapped in mid-walk and missing rewrites of unreadable files; strace lines over 1 MB failing `probe.Trace`; and a full disk leaving half a record in `events.jsonl`. `HideHost` got the same process, `/dev` and namespace limits. Checked and already holding: every process of the sandbox, daemons included, dies at the end of the CLI or its timeout, with and without strace; the token is on no host command line; the agent cannot see host processes, signal the driver, or write the host's `/tmp`, `/var/tmp` or `/dev/shm`.
- **The agent can read the token.** It runs as the same user, in the CLI's process namespace, with `ptrace_scope` 0, so it can read the token from `/proc/<pid>/environ` (or the CLI's memory), and it can reach the internet to send it. The same holds for another provider's key on an endpoint run. For Codex it can read the provider's key from its environment or, on a sign-in run, the access and ID tokens in the copied `auth.json` (not the refresh token, which the copy does not hold); an ID token can carry the account's email address. For Antigravity on a sign-in run it can read the access token in the copied token file (not the refresh token, which the copy does not hold), and with it the account's address and name and, by the `cloud-platform` permission, its Google Cloud data. `TestKnownGapAgentReadsToken` and, for an endpoint's key, `TestEndpointKeyOnNoHostCmdlineAndReadableByTheAgent` assert this, as do `TestHostileKeyNeverKept` and `TestHostileSignInNeverKept` for Codex and for Antigravity, so a fix flips them. Use a dedicated token or account for the study and revoke it afterwards. The full fix is a proxy outside the sandbox that holds the token.
- **Redaction catches exact values only.** A credential the agent encodes (base64, reversed, split across lines) is written as printed, and nothing stops the agent sending it over the network.
- **The network, 2026-10-19.** The CLI sandboxes used to share the host's network namespace (`--share-net`), so the agent reached localhost services such as Ollama on port 11434, abstract unix sockets such as X11's and D-Bus's, and the LAN. They now run in a namespace of their own (`claudecode.Network`, the default `-net isolated`). The chain is pasta (`--config-net`, `-t`/`-u`/`-T`/`-U none`, `--map-host-loopback none`, `--map-guest-addr none`, `--dns-forward 169.254.0.53`), then a setup shell, then strace when asked for, then bwrap sharing pasta's namespace with `--uid`/`--gid` of the operator and `--cap-drop ALL`. The setup shell is the namespace's root. It adds `ip rule ... prohibit` rules for every private, link-local, CGNAT, benchmarking, multicast, reserved and NAT64 range and for the host's own addresses and on-link prefixes, read when the run starts. Only port 53 to the forwarder is let through, and the sandbox's `resolv.conf` names only it. A prohibit rule refuses at once, so nothing waits for a timeout. The agent is a non-root user with no capabilities, in a user namespace below the one that owns the network namespace, so it cannot change the rules. pasta does not kill what it started when it dies. A parent-death signal never reaches that process either, because it is the first process of its own PID namespace and its parent lies outside it. So the driver holds a lock on `<workdir>/lifeline` for each turn, and the setup shell kills the sandbox as soon as it can take the lock. The driver releases the lock when it kills a turn, and the kernel releases it when the driver itself dies. The dry run prints the whole chain. Hostile tests check each part on the real chain, and the host side counts what its own listeners received: `TestHostileNetworkHostUnreachable` (formerly `TestKnownGapHostLoopbackReachable`), `TestHostileNetworkPrivateRangesFailFast`, `TestIsolatedNetworkReachesTheInternet`, `TestHostileNetworkCannotBeChanged`, `TestHostileNetworkNoInboundForward`, and `TestHostileDriverKilledTakesTheSandbox`, all in `internal/probe/claudecode`. `TestSandboxesCannotReachTheHost` in `internal/oracle` checks that `HideHost` and the corpus sandbox have no network at all. Still reachable, by design or not yet closed:
  - Any public address. That includes the network's own public address, which a router with NAT loopback may send to its admin page or to a port it forwards back into the LAN.
  - The host's first nameserver, on port 53 only, through the forwarder. DNS rebinding returns private addresses that the rules then refuse.
  - A public address the host gains after the run starts. Private ranges are refused whatever the host's addresses are.
  - IPv6 has not been seen live, because this host has no IPv6 default route. The rules are installed and the IPv6 probes are refused, but an IPv6 host has not yet run the internet test.
- **No disk or memory cap on the task folder.** The throwaway home lives in the host's `$TMPDIR` (here a RAM-backed tmpfs), with no size limit, so the agent can fill it. The CLI has no memory limit either: `RLIMIT_AS` breaks runtimes that reserve large address ranges, so a cap needs a cgroup (for example `systemd-run --user --scope -p MemoryMax=...`), which is not wired.
- A driver killed outright (SIGKILL, power loss) leaves its workdir in `$TMPDIR`, with whatever the agent wrote there, which can include a copy of the credential it runs with. `Workdir.Remove` runs only on a normal return.

**Antigravity CLI** (2026-12-31; the full list is in `internal/probe/agy/NOTES.md`)
- Its stream can be cut short while the turn reports success: seen with a fake endpoint that answers at once, not with replies 0.3 s apart, and never run against a real model. The driver marks such a turn incomplete.
- It can receive a refused request and report success with nothing (seen with a fake endpoint, #668). The driver counts a turn with neither a model reply nor an error as not done, and stops the run on a task's first turn. A refusal after the model's first reply, lost the same way, would pass as a finished turn; that was not seen.
- A 200 reply with no content makes it ask again until the turn's time limit (seen with a fake endpoint). The task run is incomplete, and the driver reads the turn as answered, though the model said nothing.
- What it sends for a spent plan quota is not known. The stop above counts status 429; a plan that refused another way would not be counted.
- The records come from transcripts the agent can rewrite. A shell call of the main conversation is checked against the stream, a subagent's is not.
- The agent can read the API key, or a sign-in's access token, as with the other drivers' credentials. The account's name, which an agent can fetch with that token, is not redacted.
- Replay reproduces its shell calls and two file tools only ("Pre-step state is replayed"). How often a real model's runs use a subagent, a background task or an edit with several matches, each of which costs the task run its headline verdicts, is not known before the pilot.
