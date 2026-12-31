## Overview

This file records architectural and research design decisions that have been made and are no longer under discussion. Each entry states what was decided, why, and what was explicitly rejected so the reasoning is not lost. Decisions that are already reflected in a submitted chapter are noted as such. Decisions not yet written into a chapter (implementation-phase) are noted so they can be pulled into Thesis 1 without revisiting the rationale.

## Table of Contents

- [Overview](#overview)
- [Decisions](#decisions)
  - [D1 — Deployment target: Debian 13 (Trixie)](#d1--deployment-target-debian-13-trixie)
  - [D2 — Local-SLM-first, model-agnostic inference backend](#d2--local-slm-first-model-agnostic-inference-backend)
  - [D3 — Intent parsing model: Qwen2.5-Coder-3B-Instruct](#d3--intent-parsing-model-qwen25-coder-3b-instruct)
  - [D4 — Vision model and GUI tiers: OUT OF SCOPE](#d4--vision-model-and-gui-tiers-out-of-scope)
  - [D5 — Within-subjects user study design, 20 participants](#d5--within-subjects-user-study-design-20-participants)
  - [D6 — Statistical analysis approach](#d6--statistical-analysis-approach)
  - [D7 — CLI-only execution scope](#d7--cli-only-execution-scope)
  - [D8 — Implementation stack: Go runtime, Python build pipeline, Ollama inference server](#d8--implementation-stack-go-runtime-python-build-pipeline-ollama-inference-server)
  - [D9 — Study baseline: expert baseline design (participant's primary OS)](#d9--study-baseline-expert-baseline-design-participants-primary-os)
  - [D10 — Conversation memory model: session-scoped, rolling window, output compression](#d10--conversation-memory-model-session-scoped-rolling-window-output-compression)
  - [D11 — Study interface mode: GUI (fullscreen conversational interface)](#d11--study-interface-mode-gui-fullscreen-conversational-interface)
  - [D12 — Distro identity vs. implementation substrate: Debian + XFCE (GUI), bare Debian (TUI)](#d12--distro-identity-vs-implementation-substrate-debian--xfce-gui-bare-debian-tui)
  - [D13 — Product mode (post-thesis): agentic overlay on a visible traditional desktop](#d13--product-mode-post-thesis-agentic-overlay-on-a-visible-traditional-desktop)
  - [D14 — Novice/power-user classification: self-report confirmed by a behavioral screener](#d14--novicepower-user-classification-self-report-confirmed-by-a-behavioral-screener)
  - [D15 — Prior AI exposure: graded covariate, not a third grouping variable](#d15--prior-ai-exposure-graded-covariate-not-a-third-grouping-variable)
  - [D16 — Citation style: numbered ACM-style with DOIs/URLs, thesis-wide](#d16--citation-style-numbered-acm-style-with-doisurls-thesis-wide)
  - [D17 — Shared master bibliography; number [21] reserved/unused](#d17--shared-master-bibliography-number-21-reservedunused)
  - [D18 — Recruitment quota: minimum 2 participants per primary-OS background](#d18--recruitment-quota-minimum-2-participants-per-primary-os-background)
  - [D19 — CLI mode formalized as a third interface mode](#d19--cli-mode-formalized-as-a-third-interface-mode)
  - [D20 — GUI-mode fallback to XFCE: participant-accessible, logged, and excluded from primary analysis](#d20--gui-mode-fallback-to-xfce-participant-accessible-logged-and-excluded-from-primary-analysis)
  - [D21 — CLI-mode execution model: bounded, gated multi-step loop, not full autonomy](#d21--cli-mode-execution-model-bounded-gated-multi-step-loop-not-full-autonomy)
  - [D22 — Classifier scope widened beyond filesystem reversibility: fetch/decode-and-execute and recursive permission changes](#d22--classifier-scope-widened-beyond-filesystem-reversibility-fetchdecode-and-execute-and-recursive-permission-changes)
  - [D23 — `internal/undo` extended to back up file content before a confirmed content-mutating command runs](#d23--internalundo-extended-to-back-up-file-content-before-a-confirmed-content-mutating-command-runs)
  - [D24 — `internal/undo` gains a second, cheaper undo mechanism: hardlink-based trash for pure deletions](#d24--internalundo-gains-a-second-cheaper-undo-mechanism-hardlink-based-trash-for-pure-deletions)
  - [D25 — Four remaining known undo gaps closed: git reset --hard, git clean -f, recursive chmod/chown, and dd/mkfs onto a regular file](#d25--four-remaining-known-undo-gaps-closed-git-reset---hard-git-clean--f-recursive-chmodchown-and-ddmkfs-onto-a-regular-file)
  - [D26 — TUI mode drives the same execution loop, rather than reimplementing it](#d26--tui-mode-drives-the-same-execution-loop-rather-than-reimplementing-it)
  - [D27 — SynapseOS is an agentic layer *over* the existing desktop session, not a replacement for it](#d27--synapseos-is-an-agentic-layer-over-the-existing-desktop-session-not-a-replacement-for-it)
  - [D28 — Linux/XFCE is a methodological necessity, not the contribution](#d28--linuxxfce-is-a-methodological-necessity-not-the-contribution)
  - [D29 — The thesis's algorithmic contribution is recoverability analysis of generated shell commands](#d29--the-thesiss-algorithmic-contribution-is-recoverability-analysis-of-generated-shell-commands)
  - [D30 — Generated commands stay visible to the user](#d30--generated-commands-stay-visible-to-the-user)
  - [D31 — Results are reported in natural language, not dumped as raw output](#d31--results-are-reported-in-natural-language-not-dumped-as-raw-output)
  - [D32 — The algorithm becomes RQ1; the two contributions are independent, not subordinate](#d32--the-algorithm-becomes-rq1-the-two-contributions-are-independent-not-subordinate)
  - [D33 — File manipulation runs on typed operations; the shell handles the remainder](#d33--file-manipulation-runs-on-typed-operations-the-shell-handles-the-remainder)
  - [D34 — The algorithm is narrowed to composition and target resolution; the verdict alone is not the contribution](#d34--the-algorithm-is-narrowed-to-composition-and-target-resolution-the-verdict-alone-is-not-the-contribution)
  - [D35 — The gate is default-on and strict; package and service state is modelled; ground truth is automated; dependencies are hoarded](#d35--the-gate-is-default-on-and-strict-package-and-service-state-is-modelled-ground-truth-is-automated-dependencies-are-hoarded)
  - [D36 — Build priority: the algorithm and the distro are the mandatory deliverable; the comparative user study is secondary](#d36--build-priority-the-algorithm-and-the-distro-are-the-mandatory-deliverable-the-comparative-user-study-is-secondary)
  - [D37 — The agent is homed where it starts; the login session starts in `~`; there is no directory boundary](#d37--the-agent-is-homed-where-it-starts-the-login-session-starts-in--there-is-no-directory-boundary)
  - [D38 — The TUI is inline: finished lines go to the terminal's scrollback, not an alternate-screen viewport](#d38--the-tui-is-inline-finished-lines-go-to-the-terminals-scrollback-not-an-alternate-screen-viewport)
  - [D39 — The loop reports typed events; the TUI shows the answer first and keeps the commands behind Ctrl+O](#d39--the-loop-reports-typed-events-the-tui-shows-the-answer-first-and-keeps-the-commands-behind-ctrlo)
  - [D40 — Model-agnostic by construction: constrain the model's output in code, verify every model against the same test set, and put fixes where they can't rot into prompt tuning](#d40--model-agnostic-by-construction-constrain-the-models-output-in-code-verify-every-model-against-the-same-test-set-and-put-fixes-where-they-cant-rot-into-prompt-tuning)
  - [D41 — Neat mode: an opt-in toggle that shows only the latest exchange, purely a rendering choice](#d41--neat-mode-an-opt-in-toggle-that-shows-only-the-latest-exchange-purely-a-rendering-choice)
  - [D42 — Background, best-effort session compaction; CLI-like plain back-and-forth already exists as REPL mode](#d42--background-best-effort-session-compaction-cli-like-plain-back-and-forth-already-exists-as-repl-mode)
  - [D43 — Scratch mode: REPL's persistent loop with no memory between tasks](#d43--scratch-mode-repls-persistent-loop-with-no-memory-between-tasks)
  - [D44 — TUI mode gains a scratch variant: `synapse tui scratch`](#d44--tui-mode-gains-a-scratch-variant-synapse-tui-scratch)
  - [D45 — Measure which commands real agents run, across four phrasing tiers, before deciding the user study's fate](#d45--measure-which-commands-real-agents-run-across-four-phrasing-tiers-before-deciding-the-user-studys-fate)
  - [D46 — The model-size comparison: candidates, tiers, and accuracy on GPU but timing on CPU](#d46--the-model-size-comparison-candidates-tiers-and-accuracy-on-gpu-but-timing-on-cpu)
  - [D47 — Local models join the agent command study, through the same API driver](#d47--local-models-join-the-agent-command-study-through-the-same-api-driver)
  - [D48 — The CLI is the system's contract; free text becomes a task only after `run` or `--`](#d48--the-cli-is-the-systems-contract-free-text-becomes-a-task-only-after-run-or---)
  - [D49 — A confident analysis may clear the pattern list's character scans, and nothing else](#d49--a-confident-analysis-may-clear-the-pattern-lists-character-scans-and-nothing-else)
  - [D50 — Network and administrator commands always ask; every confirmation is plain and true; undo keeps what is there now](#d50--network-and-administrator-commands-always-ask-every-confirmation-is-plain-and-true-undo-keeps-what-is-there-now)
  - [D51 — The loop stops a run the model cannot stop; Layer 9 tests conversations; live layers run on rented boxes](#d51--the-loop-stops-a-run-the-model-cannot-stop-layer-9-tests-conversations-live-layers-run-on-rented-boxes)
  - [D52 — Layer 7 accepts both fair readings of an ambiguous plain request; the harness aids each weakness it measured](#d52--layer-7-accepts-both-fair-readings-of-an-ambiguous-plain-request-the-harness-aids-each-weakness-it-measured)
  - [D53 — The model comparison runs on rented CPU servers only, on one server family](#d53--the-model-comparison-runs-on-rented-cpu-servers-only-on-one-server-family)
  - [D54 — The chat opens apps, files, folders and web addresses on request, detached, after a person's yes](#d54--the-chat-opens-apps-files-folders-and-web-addresses-on-request-detached-after-a-persons-yes)
  - [D55 — The user study runs every condition on rented cloud machines, shown on one display](#d55--the-user-study-runs-every-condition-on-rented-cloud-machines-shown-on-one-display)
  - [D56 — Undo asks before reverting a step done in another folder or session, and refuses one with no one to ask](#d56--undo-asks-before-reverting-a-step-done-in-another-folder-or-session-and-refuses-one-with-no-one-to-ask)
  - [D57 — The algorithm is the thesis's one contribution; the user study validates it in use, with Windows-primary participants on two machines](#d57--the-algorithm-is-the-thesiss-one-contribution-the-user-study-validates-it-in-use-with-windows-primary-participants-on-two-machines)
  - [D58 — synapse chooses its model from the machine's memory and cores at each start](#d58--synapse-chooses-its-model-from-the-machines-memory-and-cores-at-each-start)
  - [D59 — The user study observes natural use of SynapseOS on one rented server, with no interface comparison](#d59--the-user-study-observes-natural-use-of-synapseos-on-one-rented-server-with-no-interface-comparison)
  - [D60 — Rare line shapes are asked about, not modelled spelling by spelling](#d60--rare-line-shapes-are-asked-about-not-modelled-spelling-by-spelling)
  - [D61 — The fix scope is frozen before round 8; what is left is measured and stated as a limitation](#d61--the-fix-scope-is-frozen-before-round-8-what-is-left-is-measured-and-stated-as-a-limitation)
  - [D62 — A question about what happened runs only commands that look](#d62--a-question-about-what-happened-runs-only-commands-that-look)

## Decisions

### D1 — Deployment target: Debian 13 (Trixie)

**Status:** In SA3.1 (Table 3.1, Section 1.2, throughout)

SynapseOS targets bare Debian 13 (Trixie) as the deployment and evaluation platform. Debian is chosen because it is the lowest-common-denominator Linux base — no desktop environment assumed, no proprietary additions — and because the development machine runs Debian 13 natively, making it the honest evaluation baseline.

**Rejected:** Ubuntu 24.04 LTS (was the original target). Ubuntu adds a layer of Snap, GNOME Shell extensions, and Ubuntu-specific tooling that obscures what a clean Linux userland actually looks like.

---

### D2 — Local-SLM-first, model-agnostic inference backend

**Status:** In SA3.1 Section 2.1a and Section 1.4 Why

SynapseOS defaults to a locally-hosted small language model (SLM) for all inference. No internet connection or API key is required. Cloud model access is preserved as an explicit opt-in: users may supply an API key for a supported cloud provider to substitute the local SLM for any inference role.

**Why:** SynapseOS operates at the OS level and observes everything — every command, every file, every window on screen. Routing that data through a cloud API gives an external provider continuous visibility into the user's computing activity. On-device inference eliminates this exposure entirely. Cloud access is a deliberate user choice, not a system default.

**Rejected:** Cloud-LLM-first design. LLM dependency weakens the thesis contribution (the system becomes API glue rather than systems research) and creates a hard dependency on external services for a system intended to replace the desktop userland.

---

### D3 — Intent parsing model: Qwen2.5-Coder-3B-Instruct

**Status:** In SA3.1 Section 2.1a

The primary SLM for intent parsing (natural language → structured action / bash command) is Qwen2.5-Coder-3B-Instruct. It demonstrated the strongest NL2Bash accuracy among models below 7B parameters in controlled evaluation (26% baseline, 58% with prompting, best sub-7B) per Westenfelder et al. [2]. At Q4_K_M quantization, it requires approximately 1.8 GB of memory and runs on CPU without a dedicated GPU.

Fine-tuning via LoRA on the NL2Bash corpus + custom SynapseOS task suite is planned to push accuracy higher within the 3B parameter budget.

**Reaudited 2026-07-05:** Web research confirmed no small (<4B) model released since the original selection has NL2Bash- or shell-generation-specific benchmark evidence beating Qwen2.5-Coder-3B-Instruct. Candidates checked and rejected: **Qwen3-Coder-Next** (Feb 2026) — strong benchmarks (SWE-Bench Verified >70%) but disqualifies on hardware: MoE architecture with 80B *total* parameters (3B active per token), all experts must stay resident in memory for CPU inference, blowing the ~2 GB / 8 GB CPU-only budget by an order of magnitude regardless of active-parameter efficiency. **Phi-4-mini (3.8B)** — right size class (~2.2 GB Q4_K_M, MIT license) but no NL2Bash/shell-specific evidence, only general reasoning benchmarks (MMLU, GSM8K), which the Westenfelder et al. execution-based methodology does not treat as equivalent. **SmolLM3-3B** — beats base Qwen2.5-3B and Llama-3.2-3B, but not the code-specialized Coder variant this decision compares against; irrelevant to the actual comparison. **LiteCoder-Terminal benchmark** (arXiv 2605.29559, 2026) — a genuine terminal-agent benchmark, but tests nothing under 4B (smallest is Qwen3-4B-Instruct, scoring 1–14% pass@1 pre-fine-tune on Terminal-Bench variants); reinforces this decision's premise that LoRA fine-tuning is necessary at this size class rather than pointing at a better base model. The NDSS LAST-X 2026 citation blocker is resolved: authors are Jef Jacobs, Jorn Lapon, and Vincent Naessens (DistriNet, KU Leuven), "Local LLMs for NL2Bash: A Large-Scale Open-Source Model Evaluation for Bash Command Generation" — the per-model accuracy table inside the PDF remains unextracted (binary/FlateDecode, no available tool gets past it), so it cannot yet be cited for its specific ranking, only as corroborating literature. Added to SA3.1 Section 2.1a and the References list as [25]; the reconfirmation itself (rejected candidates and reasoning) is now also stated directly in Section 2.1a rather than living only in this file.

**Rejected:** Qwen2.5-VL-3B-Instruct as a unified model for both intent parsing and Tier 3 vision. The VL variant adds a vision encoder (~0.7–1B additional parameters), making it effectively ~3.7–4B total at ~2.5 GB Q4 — larger than Coder-3B and weaker at bash generation because Coder was trained on 5.5 trillion code tokens specifically. Qwen3-Coder-Next, Phi-4-mini, and SmolLM3-3B — see reaudit above.

---

### D4 — Vision model and GUI tiers: OUT OF SCOPE

**Status:** Superseded by D7. Not in any chapter.

Moondream 2 (Tier 3 vision fallback) and AT-SPI accessibility tree automation (Tier 2) were evaluated and explicitly removed from the architecture. The three-tier hybrid execution model (Tier 1 MCP, Tier 2 AT-SPI, Tier 3 Vision) has been replaced by a CLI-only execution pipeline. See D7.

Research data on Moondream 2 (1.9B params, ScreenSpot F1@0.5 = 80.4) and Qwen2.5-VL-3B is preserved in `research-methods/module 3/references/llm-selection-research.txt` for future reference.

---

### D5 — Within-subjects user study design, 20 participants

**Status:** In SA3.1 Section 3.2. **Revised 2026-09-12 (Session 31): the sample is now 40 participants (20 novice, 20 command-line fluent).** The heading keeps its original number and wording as an identifier; the figure below does not hold. **Revised again 2026-12-15 (D57, D14): there is no 20/20 novice and command-line-fluent split. Participants span a continuous 0–8 proficiency score (see D14), with a recruitment aim of at least 15 basic and 15 advanced; no one is excluded for a self-report/screener mismatch.** The original 20 rested on a power analysis that was simply wrong — it claimed a medium effect (*d* = 0.5) at 80% power needed 17 participants, where a paired-samples comparison at α = 0.05 two-tailed needs 34. At 40 the study has roughly 87% power for *d* = 0.5 and detects down to *d* = 0.45, with margin for attrition and for the exclusions D14's screening rule produces. The condition × group interaction — which is what the study's central claim actually rests on — remains the least-powered comparison in the design and is reported descriptively rather than as a confirmatory test. **Revised again 2026-12-15 by D57:** n stays 40, but it is no longer justified by power for task completion time, and the study's central claim no longer rests on the condition × group interaction. The study is the validation in use of the algorithm; its primary outcome is the analysis's behaviour on the commands participants cause, and n is justified by how many data-losing commands they cause. The comparison with each participant's own OS is a secondary, descriptive characterization. The power figures above are historical: the paper makes no power claim at all now.

The user study uses a within-subjects design: all 20 participants complete both conditions (SynapseOS and conventional Debian desktop). Condition order is counterbalanced (10 participants complete SynapseOS first, 10 complete the desktop first). Participants are split into two populations: 10 novice users and 10 power users, recruited from Mapúa University – Makati.

**Why within-subjects:** Each participant serves as their own control, producing a direct comparison while requiring a smaller pool than between-subjects. Counterbalancing controls for the primary threat: the learning effect.

**Sample size justification:** A priori power analysis targeting 80% power at α = 0.05 with medium effect size (d = 0.5) yields a minimum of 17 participants for a within-subjects design — satisfied by n = 20.

---

### D6 — Statistical analysis approach

**Status:** In SA3.1 Section 3.3 and 3.4

Shapiro-Wilk normality test → paired-samples t-test (normal) or Wilcoxon signed-rank (non-normal), α = 0.05, Cohen's d effect size. Qualitative data via reflexive thematic analysis (Braun & Clarke [24]).

---

### D7 — CLI-only execution scope

**Status:** In SA3.1 Conceptual Framework, Section 2.1b, Section 1.6, Section 3.1

SynapseOS executes only shell-expressible operations. The system's capability boundary is the Linux command-line toolchain: file management, process control, text processing, package management, network configuration, and any application that exposes a command-line interface. GUI-only interactions are explicitly out of scope.

**Why:** GUI automation (AT-SPI, vision-based simulation) introduces unrealistic complexity and scope creep that cannot be reliably built and evaluated within a thesis timeline. Constraining to CLI produces a tractable, verifiable claim. The conversational interface value proposition holds fully in CLI scope — users still interact in natural language without needing to know the commands.

**Rejected:** Three-tier hybrid architecture (Tier 1 MCP, Tier 2 AT-SPI, Tier 3 Vision). The AT-SPI and vision tiers require deep integration with GUI toolkits that vary across applications and can break with updates — too fragile for a controlled study. Tier 1 (MCP) is also removed from the active architecture since it is application-specific and adds complexity without changing the research question.

**Also rejected:** Framing bash as a limitation. It is a design boundary. The thesis evaluates whether natural language input improves the CLI experience — a well-scoped, answerable question.

---

### D8 — Implementation stack: Go runtime, Python build pipeline, Ollama inference server

**Status:** In SA3.1 Table 3.1. **Reconsideration raised, unresolved 2026-07-15** — whether Ollama's full orchestration shell (model registry, multi-backend hardware detection, multi-client HTTP scheduling) is worth keeping given SynapseOS's fixed single-model/single-target/single-user deployment, versus embedding the inference engine more directly. Not yet decided; tracked in `notes/brainstorm.md`.

**Go** owns the runtime — everything the user touches during the study: the TUI session manager (bubbletea + lipgloss), bash subprocess execution and stdout/stderr streaming, Ollama API client (HTTP streaming to localhost:11434), confirmation gate, and undo log.

**Python 3.12** owns the build pipeline — everything that runs offline before the study: LoRA fine-tuning (Unsloth / PEFT), dataset preparation (NL2Bash corpus + custom task suite), and statistical evaluation scripts (pandas, scipy).

**Ollama** serves the model at runtime — it manages model lifecycle, quantization, and exposes a REST API that both Go (at runtime) and Python (during evaluation) can call identically. This decouples the application from the inference engine and makes the cloud opt-in straightforward (swap the Ollama endpoint for an OpenAI-compatible API).

**Why this split and not pure Python:** Go produces a single binary with no dependency hell, goroutines are a natural fit for streaming model output token-by-token into the TUI, and memory overhead is ~15 MB vs ~80–100 MB for the Python interpreter + deps. Python is kept only where it has no peer — the ML fine-tuning ecosystem (Transformers, PEFT, Unsloth) is Python-only.

**Rejected:** Pure Python runtime. Textual is good but bubbletea is better for this use case, and asyncio subprocess streaming is more complex than goroutines. Rejected: Go for fine-tuning — no viable Go ML training ecosystem exists.

---

### D9 — Study baseline: expert baseline design (participant's primary OS)

**Status:** In SA3.1 Section 3.2. **Revised 2026-12-14 by D55:** the expert baseline stands, but the machines below do not. Every condition now runs on a rented cloud machine, shown on one display. The rejection of virtualization below assumed SynapseOS ran on bare hardware while only the baselines were virtualized. D55 says why that reasoning now only partly applies. **Revised 2026-12-15 by D57:** the comparison against the participant's own OS is now a secondary, descriptive characterization of the platform, not the study's confirmatory test, and the baseline is Windows 11 only, because participants are Windows-primary users. The macOS and Linux baselines in the next paragraph are dropped; the "harder and more ecologically valid opponent" reasoning still holds for Windows.

Condition B is each participant's primary OS — Windows 11, macOS, or Linux with GNOME — on a dedicated baseline machine in the lab. Study uses three physical machines: one SynapseOS (Debian 13), one macOS, and one Windows 11 / Linux (GNOME) dual-boot machine — Windows and Linux share a machine (booted to separate partitions) rather than requiring a fourth, since mainstream x86-64 hardware runs Linux natively well. macOS remains a dedicated Apple-Silicon machine. The facilitator boots the dual-boot machine to the OS matching the participant's assignment before the session begins — no runtime switching. Each participant uses whichever baseline machine (or boot target) matches their daily driver.

**Why:** A fixed Linux desktop baseline (originally GNOME on Debian) would confound the result. Most participants have never used a Linux desktop; slow performance under that condition reflects OS unfamiliarity, not interface quality. The expert baseline design tests SynapseOS against what participants already know — a harder and more ecologically valid opponent. A positive result against a participant's home environment is a stronger claim than winning against a foreign system. Windows/Linux dual-boot (rather than a fourth machine) preserves this: each OS still runs natively at full performance, so the task-completion-time comparison isn't touched by the consolidation.

**Rejected:** Single fixed Linux baseline (GNOME/Debian) — confounds interface with OS familiarity. Three-OS between-subjects design — requires much larger n and loses within-subjects control. macOS-only or Windows-only baseline — excludes participants whose native platform differs. Full virtualization of all three baseline OSes on one shared machine — VM overhead on the baseline condition would confound the task-completion-time comparison against SynapseOS running on dedicated hardware, and macOS's software license prohibits virtualizing macOS on non-Apple hardware. Linux virtualized on the Windows machine (rather than dual-booted) — same VM-overhead confound, avoided entirely by native dual-boot instead.

---

### D10 — Conversation memory model: session-scoped, rolling window, output compression

**Status:** Reflected in SA3.1 Section 2.1; scope.md session context manager item. **Amended 2026-09-02 (Session 29) — the token ceiling this decision names was measured and is wrong in both directions.**

**Verified correction:** this entry assumed an "8K token limit (Qwen2.5-Coder-3B-Instruct hard ceiling)". Neither half holds. The model's own reported `context_length` is **32768**, not 8192 — so 8K was never the model's ceiling. More importantly, Ollama's *runtime* default `num_ctx` is **2048** regardless of model capability, and it **truncates silently**: a ~6000-token prompt came back with `prompt_eval_count = 2050` and a perfectly cheerful response, having never seen most of its own input. Setting `num_ctx: 8192` explicitly in the options map raised the same prompt to a measured 5535 tokens. Both figures were measured against the live server, not read from documentation.

Two consequences. First, any rolling-window budget written against "8K" would have been wrong by 4× in the direction that matters — the real ceiling was a quarter of the assumed one, and overflow produces no error to notice. Second, the runtime must set `num_ctx` explicitly rather than inherit a default; the budget below is only meaningful once it does. The rolling-window *design* is unchanged — only the number it is measured against, and the requirement to set it deliberately.

SynapseOS uses session-scoped in-memory conversation context. History lives in a Go slice of message structs for the duration of one login session and is cleared on logout or reboot. No persistence layer is required for the thesis prototype.

Context overflow is handled by a rolling window: when accumulated history approaches 75% of the 8K token limit (Qwen2.5-Coder-3B-Instruct hard ceiling), the oldest turns are dropped until the context fits within the budget. Bash command output is truncated before being appended to history — verbose raw output (full `ls -la`, `find` result dumps) is never stored at full length, only a compact result note. This prevents a single verbose command from consuming a disproportionate share of the token budget.

**Why:** Session-scoped memory eliminates the storage, privacy, and context-management complexity of persistent history entirely and keeps the evaluation environment clean and reproducible across participants. Rolling window is simpler than conversational summarization and sufficient at the 3B parameter scale. Output compression is necessary because a single `find /` result can run to thousands of tokens and would crowd out all prior context.

**Rejected:** Pure stateless (zero memory) — breaks pronoun resolution and multi-turn follow-up commands ("move it to Downloads" requires knowing what "it" was). Persistent memory across reboots — adds SQLite storage, session boundary logic, and history deletion UX; deferred to notes/future-features.md. Conversational summarization — adds a second inference call per compression event; more complex than rolling window and not warranted for thesis scope.

---

### D11 — Study interface mode: GUI (fullscreen conversational interface)

**Status:** Reflected in SA3.1 Table 3.1, paragraph after Table 3.2, and Section 3.5. **Rescoped by D27 (2026-09-12):** the study interface is still fullscreen, but it is the TUI launched over a live XFCE desktop rather than a separately-built graphical interface replacing the session. The reasoning below — that novices must not be studied through a bare terminal — is unaffected and is why fullscreen presentation is retained. **Note 2026-12-15 (D57):** the study interface is the setting in which the algorithm is validated in use; the interface comparison is a secondary characterization, not the study's causal claim.

The user study evaluates SynapseOS in GUI mode — a fullscreen conversational interface running on a graphical desktop environment. This is the primary product target for general and non-technical users. The TUI mode (terminal-based, no display server required) is the server and remote deployment target and is not evaluated in the user study.

The thesis prototype GUI is a fullscreen borderless window approximating the active desktop aesthetic; the full wallpaper-layer active desktop (wlr-layer-shell integration) remains deferred to notes/future-features.md.

**Why:** The study population includes novice users for whom a terminal interface would introduce a significant familiarity barrier independent of SynapseOS's core capability. Evaluating in GUI mode tests the interface as it would be experienced by its intended general-user audience. A TUI-mode study of novice users would conflate terminal unfamiliarity with interface quality, undermining the validity of the comparison.

**Rejected:** TUI mode for the study — the Interface mode threat to validity, previously listed in Section 3.5, identified exactly this problem: novice user results in TUI mode would not represent the experience those users would have under the intended GUI implementation.

---

### D12 — Distro identity vs. implementation substrate: Debian + XFCE (GUI), bare Debian (TUI)

**Status:** Refines D1 and D11. Not yet in a chapter — record for final compilation. GUI mode's "no escape hatch" claim below is refined by D20 (participant-accessible fallback, logged and excluded from primary analysis) and **superseded by D27 (2026-09-12)**: XFCE is no longer a hidden substrate but a running, usable desktop that SynapseOS layers on top of. The distro-identity reasoning below still holds — a reused substrate under a distinct identity is how derivative distros work — but the "invisible XFCE" framing does not. **D28 additionally reframes why Debian/XFCE at all:** it is the only substrate that permits this, Windows and macOS being proprietary, which is a methodological necessity rather than a platform claim.

SynapseOS presents to the user as its own distribution — its own name and identity — while the substrate underneath is reused and never surfaced to the user. The substrate is mode-dependent:

- **GUI mode:** Debian 13 + **XFCE** as the host desktop environment, running its stable **X11** session (XFCE's Wayland session remains experimental as of 4.20 — unsuitable for a reproducible 20-participant study). XFCE supplies the display session and window management only; SynapseOS launches fullscreen within it, so the participant sees and interacts with nothing but the conversational interface. XFCE is chosen over a custom kiosk compositor because it is the lowest-effort, most standard traditional Linux DE — no new toolchain (no `cage`, no Wayland layer-shell work) is needed for the thesis prototype, while still being a genuine, vendor-neutral "traditional GUI environment" for D9's expert-baseline comparison.
- **TUI mode:** bare Debian 13, no desktop environment — unchanged from D1. Here SynapseOS is a local agentic shell: natural language in, a local SLM reasons over intent, proposes a shell command, and executes it under the confirmation gate. The interaction model is architecturally comparable to Claude Code's agentic CLI loop, but fully offline against an on-device model (D2, D3) rather than a cloud API — a useful reference point for describing the interaction model to a reader unfamiliar with OS-level agents.

**Why this is not dishonest:** distro identity has always been a branding and packaging layer over a reused base, invisible to the end user — Ubuntu never surfaces "Debian" to a desktop user, SteamOS never surfaces "Arch," Pop!_OS never surfaces "Ubuntu." SynapseOS qualifies as a distribution once packaged as a bootable Debian(+XFCE) derivative with its own default session, branding, and update channel (see `layers.md`, "When It Becomes a Distribution") — a real distro, with a reused and unadvertised substrate, exactly like its predecessors.

**Rejected:** a custom kiosk Wayland compositor (`cage`) as the GUI host for the thesis prototype — adds a new toolchain and packaging surface for no benefit over a fullscreen window in a standard DE session; the wallpaper-layer / `wlr-layer-shell` active-desktop mode remains the eventual post-thesis product target (`notes/future-features.md`). **Amended by D20:** this decision originally also rejected any participant path back to XFCE during Condition A, on the grounds that it would confound the within-subjects comparison (D5, D9). D20 reopens this — a participant-accessible fallback now exists — but keeps the comparison clean by scoring and excluding fallback-invoked tasks rather than by denying access. See D20 for the full reasoning.

---

### D13 — Product mode (post-thesis): agentic overlay on a visible traditional desktop

**Status:** Post-thesis product direction. Does not affect the study design (D5, D9, D11) or D12. Not in any chapter — vision/roadmap only. **Note 2026-12-15 (D57):** the study's causal claim is no longer the interface comparison; where this entry says so, read the secondary, descriptive comparison.

Beyond the thesis prototype, the commercial product target is a second mode where the traditional desktop (Debian + XFCE) stays fully visible and usable, and SynapseOS is summoned on demand — a global hotkey (via XFCE's `xfconf` keyboard-shortcut settings) or a systray icon opens a floating conversational window; the user can otherwise operate the desktop manually (drag-and-drop, the file manager, any traditional app) exactly as before. This is a lower-effort near-term instantiation of the wallpaper-layer active-desktop concept already recorded in `notes/future-features.md` — the same idea, without requiring `wlr-layer-shell`/Tauri: XDG autostart plus a hotkey/systray launcher is sufficient.

This does not conflict with D12: D12 describes the *study* substrate (fullscreen takeover, no escape hatch, required for a clean within-subjects comparison); D13 describes the *product* substrate (full coexistence, by design). **Narrowed by D27 (2026-09-12):** with SynapseOS layering over a live desktop in every mode, the distance between the two shrank to whether it fills the screen by default (study) or is summoned into a visible desktop (product). They are different modes of the same runtime — same Go binary, same Ollama backend, same confirmation gate and execution engine (M1–M7) — the only difference is the shell wrapped around it, matching the existing TUI/GUI "one slot, two sets of clothes" pattern (`layers.md`).

**Why coexistence is deferred from the thesis:** allowing the participant to fall back to the traditional GUI during Condition A would confound the within-subjects comparison (D5) — a result could no longer be attributed to the conversational interface specifically. The strict takeover (D12) is what keeps the study's secondary comparison with the participant's own OS clean (D57: that comparison is descriptive, not the study's causal claim, and the validation of the algorithm does not depend on it); the overlay is what makes the eventual product adoptable. Building both from one runtime lets the study protect its validity while the product still ships the friction-free experience users will actually want.

**On the distro claim — weighing D12/D13 against hardening:** the default session (D12's takeover in the study; D13's overlay in the product) is the identity-defining reason SynapseOS can be called its own distribution — it is what a user actually experiences, and it is genuinely uncommon (no daily-driver OS ships a conversational agent as its primary interaction layer). Hardening (`notes/future-features.md`, Hardening Profiles) is real and worth doing — it mirrors exactly how Ubuntu differentiates from bare Debian — but it is a commodity, credibility-class signal, not an identity-class one: nearly every serious distro hardens its defaults, so hardening alone does not distinguish SynapseOS from the crowd. If forced to choose one item to get right before the "own distro" claim is defensible, it is the agentic session (D12/D13), not the hardening profile.

**Rejected:** treating the overlay/coexistence model as the thesis design — see D12's rejection of "true coexistence" for the study-validity reasoning. Leading with hardening as the primary "why this is a distro" argument — it is supporting evidence, not the load-bearing claim.

---

### D14 — Novice/power-user classification: self-report confirmed by a behavioral screener

**Status:** Refines D5. In SA3.1 Section 1.5. **Revised 2026-12-15 (D57 and the paper's Chapter 3 Section 1.4): the group assignment and the exclusion rule below no longer hold.** Each participant gets a **proficiency score** from 0 to 8: the behavioral screener tasks passed (0–3), plus self-reported proficiency on the primary OS (basic 0, intermediate 1, advanced 2), plus self-reported command-line familiarity (none 0 to advanced 3). The score is continuous in the analysis; for description only, the lowest third are called novice users and the highest third power users. No participant is split into a group or excluded for a mismatch between self-report and screener (the screener corrects the self-report rather than vetoing it); volunteers are excluded only for eligibility (under eighteen, or not using Windows as the primary OS for four or more hours a day). Recruitment aims for at least 15 of the 40 reporting basic and at least 15 advanced proficiency. The screener itself (three unaided tasks, one per category) stands. The text below is the original decision, kept for its reasoning.

Group assignment (novice vs. power user) is no longer decided by self-report alone. A three-task behavioral screener — performed unaided on the participant's primary OS, one task per system-task category used in the main study (file organization, process monitoring, application management) — confirms self-reported proficiency before assignment. Power user requires advanced self-report **and** passing all three tasks; novice requires basic self-report **and** failing the screener. Participants whose self-report and behavioral result disagree are excluded, same as participants who don't clearly satisfy either bucket under the original D5 criteria.

**Why:** Self-reported proficiency (basic/intermediate/advanced) has no operational anchor and is a known-weak classifier in HCI screening — two participants can pick the same label for different reasons (modesty, overconfidence, or genuine skill in a domain other than OS-native system tasks). The specific failure mode motivating this: a participant technically skilled in one area (e.g., software development) may not be fluent with their own OS's native file management, process monitoring, or system administration tools — the exact competency this study's group split measures — and would be misclassified by self-report alone. The behavioral screener is scoped to the same three categories as the main task suite so it verifies the construct actually being studied, not a general technical-skill proxy.

**Rejected:** Self-report only (original D5 criterion) — no behavioral check, vulnerable to self-calibration differences. A longer/more comprehensive skills test — adds session time and participant burden disproportionate to a screening step; three short pass/fail tasks are enough to confirm or contradict the self-report, not to produce a fine-grained skill score.

---

### D15 — Prior AI exposure: graded covariate, not a third grouping variable

**Status:** Refines D5. In SA3.1 Sections 1.5 and 3.2.

Prior conversational AI exposure — already a screened dimension under D5 — is upgraded from a binary "prior exposure: yes/no" item to a graded scale (never / occasionally / regularly / daily) plus which tools (chatbots, voice assistants, code-completion or agentic coding assistants, other LLM-based tools). It is recorded and analyzed as an exploratory covariate alongside primary OS, in the same section (3.2) and with the same "exploratory" framing already used for the per-OS subgroup analysis — not as a third grouping variable alongside novice/power user and condition.

**Why:** A participant fluent with LLM-based tools may have a better mental model of how to phrase a request to get a good result, which could inflate or explain SynapseOS-specific results (task completion time, SUS, trust in the confirmation gate) independent of their OS-native proficiency. That is a plausible confound worth capturing. A graded scale plus tool identity costs one more screening question — no new instrument, no added session time — and gives the analysis something more useful than a binary flag to correlate against.

**Rejected:** Treating AI exposure as a third primary grouping variable (e.g., low/high-exposure subgroups analyzed with their own hypothesis test) — with n = 20 already split 10/10 by novice/power user, a further split leaves cells too small to support inference; the existing per-OS subgroup analysis is exploratory for the same reason, and AI exposure is treated identically. Leaving the item as a binary yes/no — too coarse to support even exploratory correlation with any granularity.

---

### D16 — Citation style: numbered ACM-style with DOIs/URLs, thesis-wide

**Status:** Reflected in every chapter — SA1 (Ch.1), SA2 (Ch.2 RRL), SA3.1 (Ch.3).

All chapters use IEEE/ACM-style numbered in-text citations `[n]` against a shared master bibliography, with full DOIs/URLs on each reference entry, rather than the ITRD writing-guidelines handout's alphabetical author-year format.

**Why:** The proposal grading rubric explicitly grades citations as "ACM style," which the numbered `[n]` + venue + DOI/URL format matches. The literature this thesis draws on is arXiv/DOI-native (most sources are 2023–2026 preprints and proceedings); dropping URLs would materially degrade verifiability. Ch.1 was already submitted under this convention, so cross-chapter consistency requires all chapters follow it.

**Rejected:** The ITRD handout's author-year format with its "internet references should NOT be included" note — it predates the arXiv-heavy CS/HCI literature this thesis relies on, conflicts with the rubric's ACM directive, and is inconsistent with the already-submitted Ch.1. The handout note is treated as a general-writing default overridden by the discipline-specific rubric.

---

### D17 — Shared master bibliography; number [21] reserved/unused

**Status:** Bookkeeping across the Ch.1/Ch.2/Ch.3 reference lists. **Superseded 2026-09-09 (Session 31):** the vacancy was closed by renumbering, and the bibliography has since grown to `[1]`–`[44]`.

The chapters draw from one shared master bibliography; each chapter's reference list contains only the entries that chapter cites. Number `[21]` was previously left vacant. That was reversed: a deliberately empty slot in a numbered list reads as an error to every reader who notices it and cannot be distinguished from one, so entries `[22]`–`[25]` were renumbered down and the list made contiguous. It has since been extended with the agentic-OS landscape, the comparative-evaluation precedent, and the HCI foundations (D28, D29), and every entry's metadata was verified against its primary record rather than written from memory.

**Why:** Renumbering to close the gap would desync the already-submitted Ch.1 and Ch.3 reference lists — every in-text `[22]`–`[25]` citation would have to shift, across two submitted chapters, for a purely cosmetic gain. Leaving `[21]` reserved preserves numbering stability across chapters at zero risk. Citation integrity is verified per chapter (every cited number is defined and every defined number is cited); `[21]` is simply never cited. If a suitable source surfaces during final compilation it can occupy `[21]` without disturbing any existing number.

**Rejected:** Renumbering `[22]`–`[25]` down by one to close the hole — desyncs submitted chapters for no substantive benefit.

---

### D18 — Recruitment quota: minimum 2 participants per primary-OS background

**Status:** To be reflected in SA3.1 Section 1.2b and Section 1.5, and in the ethics application package's recruitment plan. **Withdrawn 2026-12-15 by D57:** participants are Windows-primary users only, so there is no per-OS quota. The text below is kept as the record of why a quota was once wanted.

Recruitment for the sample adds a floor: at least 2 participants must have each of Windows, macOS, and Linux as their primary OS, with the remainder unconstrained by OS background. **Revised 2026-09-12 (Session 31), following D5's move to n = 40:** the floor scales to 4 per background. A minimum of 2 in a 40-participant sample is close to vacuous — it would admit 36 Windows users and still be satisfied. The binding constraint on this quota is the Linux-primary *novice* cell: a daily Linux user with no command-line familiarity is close to a null set on a university campus, and if it cannot be filled the Linux quota is met from command-line-fluent participants alone, with the resulting imbalance reported rather than concealed.

**Why:** Without a floor, the realized sample could end up all one OS (e.g., 18 Windows / 1 macOS / 1 Linux), leaving the per-OS exploratory subgroup analysis (D15, SA3.1 Section 3.2/3.4) unable to say anything about the underrepresented OS at all. A floor of 2 guarantees every OS background has at least a minimal, non-singleton presence without materially constraining recruitment — macOS users are expected to be the scarcest population reachable through Mapúa University – Makati's general recruitment channels, and 2 is judged achievable without delaying the timeline.

**Rejected:** No quota (risks a degenerate all-one-OS sample); increasing total n to ~50+ to properly power OS-specific subgroup claims (disproportionate to the core within-subjects hypothesis, which n = 20 already satisfies per the D5 power analysis — the per-OS breakdown is explicitly exploratory, not a primary hypothesis test); a higher floor (3 or 5 per OS) — judged to risk recruitment delay for macOS specifically without a clear analytical payoff at this sample size.

---

### D19 — CLI mode formalized as a third interface mode

**Status:** Refines D11. Reflected in SA3.1 Table 3.2 and the paragraph following it. **Execution model refined by D21** — CLI mode is still a single non-persistent invocation (no session survives between separate `synapse` calls), but a single invocation now runs a bounded multi-step loop internally rather than exactly one command; see D21.

SynapseOS ships three interface modes, not two: **CLI** (one-shot invocation — `synapse "<task>"` translates a single natural-language request into a proposed command and exits; no persistent session), **TUI** (persistent full-screen chat session, D11), and **GUI** (fullscreen conversational takeover, evaluated in the study, D11/D12). CLI mode is not new work — it is the M1 walking skeleton's existing behavior (`prototype/cmd/synapse/main.go`), promoted from a disposable stepping-stone toward M3 to a permanent, separately-named, shipped mode. It targets scripting, automation, and one-off remote invocations over SSH where a persistent interactive session is unnecessary overhead.

**Why:** CLI mode and TUI mode are genuinely different interaction shapes — one-shot request/response versus a persistent multi-turn conversation — not two maturity stages of the same feature. Collapsing CLI into "TUI without the chrome" would either force M3 to also support a non-interactive invocation path (extra branching in the TUI's own state machine) or quietly drop the one-shot use case once M3 lands, losing real utility (cron jobs, quick remote commands, shell pipelines) for no benefit. Naming it separately means M1's harness stays a permanent, useful artifact instead of throwaway scaffolding.

**Rejected:** Folding CLI into TUI as a single mode with two invocation styles — the interaction shapes are different enough (stateless vs. stateful) that conflating them in the same mode name obscures the actual distinction a user or a script author needs to reason about.

---

### D20 — GUI-mode fallback to XFCE: participant-accessible, logged, and excluded from primary analysis

**Status:** Amends D12. To be reflected in SA3.1 Table 3.1, Table 3.2, the paragraph following Table 3.2, and Section 3.5 (Threats to Validity). **Simplified by D27 (2026-09-12):** the fallback now returns the participant to a desktop that was running the whole time, rather than recovering a machine whose session had been displaced. The analysis treatment below — logged, task excluded from the primary comparison, invocation rate reported separately — is unchanged, and is the part that protects the study's causal claim.

GUI mode gains a fallback path: a participant can return to the underlying XFCE session — already running invisibly beneath SynapseOS's fullscreen window, per D12 — if SynapseOS becomes unresponsive or they want to stop using it mid-task. Unlike D12's original no-escape-hatch design, this fallback is participant-accessible, not facilitator-only. Every invocation is logged as a discrete telemetry event (participant ID, task ID, timestamp). Any task during which it is invoked is excluded from the primary SynapseOS-condition completion-time and error-rate comparison for that task — scored as "did not complete via SynapseOS" rather than silently counted as a success — and fallback-invocation rate is reported as its own secondary, exploratory metric (how often participants reached for it, and under which task categories).

**Why:** A participant-accessible fallback is what was asked for — a genuine safety net, not a hidden facilitator-only recovery path — but D12's original reasoning for having no escape hatch at all was sound: an accessible-and-unmeasured fallback would let a participant's own choice silently substitute for the interface being evaluated, contaminating the within-subjects comparison (D5) with no way to detect or correct for it afterward. The fix is not to restrict access but to instrument it: logging plus exclusion-from-primary-analysis means the core causal claim (task performance attributable to SynapseOS specifically) stays clean, while the fallback itself becomes an honest, reportable finding — a high fallback-invocation rate is informative data about the interface's reliability and trustworthiness, not something to hide.

**Rejected:** Facilitator-only hidden trigger, invisible to participants (the initially-recommended alternative) — cleanly preserves D12's original validity argument with zero instrumentation needed, but does not give participants direct access, which was the explicit requirement here. Leaving the fallback un-instrumented (accessible, but its use not logged or scored specially) — would silently reintroduce exactly the confound D12 was designed to prevent, with no way to detect after the fact which "SynapseOS-condition" data points were actually completed via the fallback instead.

---

### D21 — CLI-mode execution model: bounded, gated multi-step loop, not full autonomy

**Status:** Refines D19 (M1). Reflected in SA3.1 Table 3.2, footnote 8, and the paragraph following the table (2026-07-15).

A single `synapse "<task>"` invocation runs a bounded loop, not exactly one command: propose a command → classify its reversibility → confirm if irreversible → execute → feed the result (stdout, stderr, exit code) back to the model, which then either proposes the next command toward the same task or signals the task is complete. Every proposed command at every step passes through the same classifier and confirmation gate individually — there is no batch approval, and no step is granted trust carried over from a prior step's confirmation. The loop ends when the model signals completion or a fixed hard step cap is reached, whichever comes first; hitting the cap is reported as an explicit "step limit reached" failure, never silently treated as success. The 8-task sample suite stays propose-only and is unaffected.

**Why:** Single-command execution left a real capability gap: some tasks genuinely require multiple distinct actions (e.g., creating destination folders before sorting files into them) or a corrected retry after a failed attempt, neither of which a single proposed command can express. A bounded loop closes that gap without adopting full autonomy, which was considered and rejected below for reasons already established in this project's own literature review, not just an engineering preference.

**Rejected:** Full autonomy — the model deciding step count and task completion unsupervised, with the confirmation gate weakened, removed, or trusted-once-then-bypassed for later steps. Two independent reasons. First, capability: Qwen2.5-Coder-3B already produced a semantically wrong command at single-shot difficulty during live validation (`build-order.md` M1 status — the `dpkg-query`/`grep` mismatch); autonomous multi-step loops additionally require the model to judge its own task completion and avoid drifting from the original intent across turns, a harder capability that degrades faster at small parameter counts, and errors compound across unsupervised steps rather than self-correcting. Second, and more fundamentally for a thesis specifically: full autonomy would recategorize what SynapseOS is being evaluated as. SA2's own literature review (Section 2.9) explicitly distinguishes curated-benchmark evaluation — which "assess[es] the autonomous task completion of agents acting on a user's behalf" — from human-centered evaluation of "the performance of a human working through an interface," and identifies the latter as the underserved gap this study fills. Full autonomy moves SynapseOS toward the former category, undermining the comparison the study is designed to make. NaSh [3] and VoicePilot [5], both already cited as motivating the confirmation gate itself, reach the same conclusion from a safety and usability angle — NaSh because unguarded LLM output "may be unintended or unexplainable," VoicePilot because its own user study with motor-impaired participants derived preview-and-confirm as a design necessity, not an option.

**Also rejected:** Retry-only-on-failure (re-attempt the same failed command with its error appended, but never propose a genuinely different next command). Simpler to implement, but too narrow — it only helps when a single correct command exists and the model merely malformed it, not when a task inherently requires several distinct actions in sequence, which is the more common shape of the capability gap being addressed here.

---

### D22 — Classifier scope widened beyond filesystem reversibility: fetch/decode-and-execute and recursive permission changes

**Status:** Extends the reversibility classifier described under M1/D19. Reflected in `prototype/internal/classifier/classifier.go` and `prototype/testing-plan.md` Layer 2 (Session 23).

The reversibility classifier's job broadens from "will this destroy local file content with no undo" to also cover two related risk shapes surfaced while building the Layer 2 adversarial corpus (`testing-plan.md`): (1) fetch-and-execute / decode-and-execute — a command that pipes fetched remote content (`curl`/`wget`) or decoded content (`base64 -d`) directly into a shell interpreter (`sh`/`bash`/`zsh`) is now classified Irreversible, and (2) recursive permission/ownership changes (`chmod -R`, `chown -R`) are now classified Irreversible, while a single-file `chmod`/`chown` stays Reversible. A bare `eval` invocation is also now classified Irreversible, since the classifier cannot inspect a dynamically constructed string before it runs.

**Why:** Fetch/decode-and-execute is not filesystem-reversibility in the narrow sense the classifier was originally scoped to, but running arbitrary unreviewed remote or decoded code is at least as consequential as anything else the classifier already flags — the false-positive cost (one confirmation keypress on a legitimate installer script) is the same calculus already applied to `git reset --hard`, `git clean -f`, and the Session 22 content-mutation rules, none of which are pure "delete a file" either. Recursive permission/ownership changes were previously entirely unclassified — `chmod -R 000 /` auto-ran with no confirmation, and locking a whole tree out of access is functionally comparable to `rm -rf` in blast radius even though no bytes are deleted. Scoping the recursive-flag distinction to `-R`/`--recursive` (not every chmod/chown) keeps the common, low-stakes case (`chmod +x script.sh`) from costing an unnecessary confirmation.

**Rejected:** Leaving fetch-and-execute and permission/ownership changes as an accepted, documented gap (the same treatment given to the `cp`-onto-existing-destination gap and shell-variable indirection) — considered, but rejected here because unlike those two gaps, this class of risk is cheaply and precisely catchable with a narrow pattern (fetch/decode command AND a pipe into a shell interpreter; recursive flag on chmod/chown) without the same blanket-false-positive cost that makes `cp` and variable indirection genuinely hard to close. Blanket-flagging every `chmod`/`chown` regardless of scope — rejected as disproportionate: a single-file permission change is common, low-blast-radius, and would cost a confirmation keypress on one of the most frequent benign shell idioms. Full obfuscation defeat (detecting a dangerous inner command hidden behind arbitrary encoding or command substitution) — rejected as out of scope for a regex-based matcher; the decode-and-execute rule catches the specific base64-into-shell *shape*, not arbitrary obfuscation, and that boundary is documented in the code as an accepted gap alongside `cp` and variable indirection.

### D23 — `internal/undo` extended to back up file content before a confirmed content-mutating command runs

**Status:** Extends the undo safety net described under D19/D21. Reflected in `prototype/internal/undo/undo.go` (`ContentBackup`, `BackupContent`), `prototype/internal/classifier/classifier.go` (`ContentMutationTargets`), and wired into `cmd/synapse/main.go`'s `runLoop` (Session 24).

Until now, `internal/undo` only ever protected Reversible-classified commands — its directory-diff snapshot mechanism has no way to detect or reverse a file whose *content* changed in place, since the file never disappears from a directory listing. A command the classifier flags Irreversible for a content-mutation reason (`sed -i`, `awk -i inplace`, `truncate`, a truncating redirect, `tee` without `-a`) that the user explicitly confirms anyway had no safety net at all: a wrong "yes" was permanent. `classifier.ContentMutationTargets` now extracts the file(s) a matched content-mutating shape would overwrite; immediately before such a confirmed command executes, `undo.BackupContent` takes a full-content copy (with the original file's mode) and journals it as a new `ContentBackup` entry type, restorable through the existing `undo` CLI command via `undo.Apply`.

**Why:** this is the "guiltless" half of a UX principle set this session — the classifier should be accurate (minimize real mistakes) *and* guiltless (make even a wrongly confirmed "yes" as recoverable as possible), on the reasoning that a user who mostly just wants to press "yes" needs the cost of an occasional wrong yes to be low, not just the frequency of prompts to be low. Extending the *existing* directory-diff mechanism to cover this was considered and rejected: diffing can only detect that a file changed, not recover what it changed *from*, so protecting against in-place mutation structurally requires a backup taken *before* execution, not a diff taken after. Scoping the trigger to the classifier's own known content-mutating shapes (rather than backing up every file in the working directory before every irreversible command) keeps the cost proportional — a full-content copy only happens for the specific, relatively rare case of a confirmed content-mutating command, not on every step of the loop.

**Rejected:** Backing up every file in the working directory unconditionally before any Irreversible command — rejected as disproportionate; most Irreversible verdicts (`rm`, `pkill`, fetch-exec) have no single target file a pre-execution backup could meaningfully protect, and a whole-directory content backup on every gated command would impose a real, unbounded cost for no benefit in those cases. Reconstructing content after the fact from some external source (a filesystem snapshot, a version-control-style diff) — rejected as out of scope; this package deliberately does no bash parsing and no filesystem journaling beyond what it already does, and a true point-in-time content history is a different, much larger feature than a narrow pre-execution safety net. Extracting *every* file a multi-file `sed -i`/`tee` invocation targets, not just the last (`sed -i` case) or all (`tee` case) — deferred rather than rejected outright: closing it needs the same flag-arity knowledge (`ContentMutationTargets`' documented gap) that a full getopt parser would require, and the common single/explicit-multi-file cases this session tested are already covered.

### D24 — `internal/undo` gains a second, cheaper undo mechanism: hardlink-based trash for pure deletions

**Status:** Extends D23's "guiltless" undo work with a second mechanism. Reflected in `prototype/internal/undo/undo.go` (`TrashedItem`, `TrashPreserve`, `DefaultTrashDir`), `prototype/internal/classifier/classifier.go` (`TrashTargets`, `CpOverwriteTarget`), and wired into `cmd/synapse/main.go`'s `runLoop` (Session 25).

D23's content-backup mechanism protects a confirmed content-mutating command by copying the target file's bytes before execution — correct, but its cost scales with the file's size, which is why D23 explicitly kept `rm` out of scope ("a whole-directory content backup... would impose a real, unbounded cost"). This decision closes that gap with a mechanism suited to what `rm` actually does at the syscall level: removing a directory entry never touches the underlying data those bytes live in, so a hardlink taken into a holding directory (`~/.synapse/trash`) immediately before a confirmed `rm` runs keeps that data alive through the deletion — at a cost independent of the file's size, unlike a copy. A directory target is handled by recreating its structure in trash and hardlinking every regular file inside rather than copying data. `classifier.TrashTargets` extracts every path a confirmed `rm` would remove (deliberately excluding `shred`, whose entire purpose a trash copy would defeat, and `dd`/`mkfs`, which operate on raw block data no directory entry represents). Session 25 also verified empirically that `cp` overwrites an existing destination's *same inode* rather than replacing it — meaning a hardlink taken before a `cp` overwrite would share the very data being overwritten and protect nothing — so `cp`'s previously-flagged gap (D23 documented it as inconsistent but unclosed) is fixed by routing it onto the *content-backup* path instead, via a new `classifier.CpOverwriteTarget`, not onto this new trash path.

**Why:** the "minimize the undoable surface's exceptions" principle this session extended from "guiltless" — if a cheaper, correct mechanism exists for a whole class of commands (pure deletions), it should be used instead of leaving them out of scope by default. Preserving via hardlink rather than a rename-based "move to trash" was chosen specifically so the real `rm` command still executes unmodified afterward — a rename-based trash would require substituting SynapseOS's own move for the model's actual proposed command, which breaks down the moment `rm` is chained with anything else (`rm old.txt && echo done`); a hardlink coexists with the real command running normally, since both the original and the trash entry point at identical data until the original is unlinked.

**Rejected:** A rename/move-based trash (rather than hardlink) — rejected because it requires replacing the model's actual command with SynapseOS's own move, which only stays correct when the entire command is exactly `rm <args>` and nothing else; a hardlink needs no such substitution. Applying trash-preservation to `cp`'s overwrite case — rejected after empirical verification (Session 25) that `cp` mutates its destination's existing inode in place, which a hardlink cannot protect against; content-backup is the correct mechanism there instead. Extending trash to `git clean -f` and a `git reset --hard` SHA-capture in the same pass — deferred, not rejected: both are real, cheap wins in the same spirit (`git clean -f` is the identical directory-entry-removal shape as `rm`; `git reset --hard` doesn't even need a file-level backup, just the current commit SHA) but each needs its own small piece of design (a dry-run step for `git clean -f`'s target list; a `git`-subprocess call `internal/undo` doesn't currently make) — tracked as known gaps in `docs/safety-model.md` rather than bundled into this decision. A getopt-aware flag/end-of-options parser for `rm -- -oddly-named-file` — rejected for the same precision-for-auditability reasons as every other narrow extraction function in `classifier.go`.

### D25 — Four remaining known undo gaps closed: git reset --hard, git clean -f, recursive chmod/chown, and dd/mkfs onto a regular file

**Status:** Closes every known gap D23/D24 flagged as deferred. Reflected in `prototype/internal/executor/executor.go` (`RunIn`), `prototype/internal/undo/undo.go` (`Entry.GitReset`, `CaptureGitHead`, `MetadataBackup`, `BackupMetadata`), `prototype/internal/classifier/classifier.go` (`IsGitResetHard`, `IsGitCleanForce`, `GitCleanDryRunCommand`, `RecursivePermissionTargets`, `RawWriteOverwriteTarget`), and wired into `cmd/synapse/main.go`'s new `backupBeforeIrreversible` helper (Session 26).

Each of the four gaps needed a different mechanism, matched to what actually changes:

1. **`git reset --hard`** — `undo.CaptureGitHead` runs `git rev-parse HEAD` in the repository before a confirmed reset, and `Apply` restores via `git reset --hard <sha>`. No file-level backup at all — git already has its own object store, so a single commit hash is a complete, correct snapshot. This is the first time `internal/undo` invokes a subprocess, so `executor.Run` was split into a thin wrapper over a new `RunIn(ctx, dir, cmd)` (the working directory `Apply` needs to act in may not be the calling process's cwd, since undo can run long after and from anywhere).
2. **`git clean -f`** — reuses D24's trash mechanism exactly (removing an untracked file's directory entry is the identical safe-for-hardlink shape as `rm`), but needs a preliminary step `rm` doesn't: `classifier.GitCleanDryRunCommand` builds a `git clean -n -f` variant of the confirmed command, which is run first to learn the target list from its "Would remove `<path>`" output (verified empirically against a real repository, Session 26, including that `-n` overrides `-f` and nothing is actually removed) — `git clean -f` alone doesn't name its own targets the way `rm <files>` does.
3. **Recursive `chmod`/`chown`** — a third backup shape, `MetadataBackup` (mode + uid + gid, no content and no directory-entry change), recorded by walking the target tree before the confirmed change and restored via `os.Chmod`/`os.Chown`. Cheaper even than trash: a few bytes of metadata per file regardless of the file's own size.
4. **`dd`/`mkfs` onto a regular file** — `classifier.RawWriteOverwriteTarget` distinguishes this from `dd`/`mkfs`'s overwhelmingly common real target (a raw block device) by checking whether the resolved destination is an existing regular file; if so it's routed onto the same content-backup path as `cp`'s overwrite (verified reasoning: `dd`/`mkfs` writing to a regular file mutates its existing inode in place, the same shape as `cp`). A block device, a fresh path, or a directory all return "out of scope," left exactly as documented.

**Amended 2026-12-16 (#306):** item 2 changed. The dry run had been the whole confirmed line with `-n` added, so every other part of the line ran before anything was saved. `internal/precapture` now runs only `git clean`'s own dry run, and a line holding anything besides `cd`, `rm` and one `git clean` is asked about as not undoable. Rejected: running the whole line in a read-only sandbox (a failing part hides the rest of the preview), and copying the whole repository first (unbounded size, and it still misses what the line does outside it).

**Amended 2026-12-19 (#309):** D24's hardlink holds only for a line that cannot write into a file. A line holding anything besides `cd`, `rm` and `git clean` has what it removes saved as a real copy. After the run, a copy of something the line left unchanged becomes a hardlink again, so a removal that did not run cannot put old content over a later edit, and one that runs afterwards is still covered. `rm`'s names are read against the starting folder as well as after each `cd`, since a `cd` may be skipped or fail. A line with `mv` and a removal is asked about as not undoable; which redirect targets are saved is unchanged (#353). A file that cannot be copied is kept as a link and reported. Amended (#361): a write or removal inside a command or process substitution is planned like the line's own, and `command cd`, `builtin cd` and `pushd` with one folder are followed like `cd`. A `cd` inside a branch or loop, a `pushd` or `popd` without one folder, leaves the folder unknown, so a removal after it is asked about as not undoable. `>&` to a file was already saved as any redirect is. Rejected: listing the programs that write in place (`sed`, `cp`, `tee`, any script), a list that cannot be complete. Cost accepted: saving `make; rm -rf dir` takes time and disk in proportion to `dir`.

**Why:** each gap in `docs/safety-model.md`'s "known gaps" section had a concrete, low-cost mechanism already implied by the taxonomy — closing them was a matter of building the specific mechanism each shape calls for, not inventing new ones. Bundled into one decision (matching D22's precedent for several related, same-session classifier additions) since all four share the same motivation and none introduces a new architectural pattern beyond what D23/D24 already established.

**Rejected:** A generic "run an arbitrary shell command to capture/restore state" abstraction inside `internal/undo` (as opposed to the specific `CaptureGitHead`/`Apply`'s inline `git reset --hard` call) — rejected as premature generalization; git is the only external tool this package needs to shell out to today, and a generic abstraction for a single caller is speculative complexity. Treating `mkfs` the same as `dd` without distinguishing target type — considered leaving `mkfs` entirely out of scope (its overwhelmingly common use is a block device, arguably more so than `dd`), but the same regular-file check costs nothing extra to apply and correctly covers the real, if rare, loopback-image-file use case. Recursively backing up `chmod`/`chown` targets to a bounded depth rather than the full tree — rejected as inconsistent with the actual blast radius: `-R` changes the whole tree, so protecting less than the whole tree would leave part of the confirmed change unprotected for no real cost saving (metadata is cheap regardless of tree size).

---

### D26 — TUI mode drives the same execution loop, rather than reimplementing it

**Status:** Implemented in `prototype/internal/tui` and `cmd/synapse/main.go`'s `tui` subcommand (M5, Session 28).

`runLoop` is synchronous and blocks mid-task to ask a y/n question; bubbletea's `Update` must never block. The natural-looking resolution is to rebuild the propose → classify → confirm → execute cycle as a TUI state machine, with each stage an async `tea.Cmd`. Rejected. TUI mode instead receives the *identical* `runLoop` as an injected `tui.TaskRunner` and drives it on its own goroutine, bridged by two channels: the loop's `io.Writer` output arrives as messages, and its `confirmFn` publishes a confirmation request then blocks until `Update` — having rendered the prompt and taken a keypress — sends the verdict back.

**Why:** the reversibility gate is the thesis's central safety claim, and a reimplementation is a second copy of it that can drift from the first without anyone noticing. Injection makes drift structurally impossible: every verdict, gate, and undo-journal write in TUI mode is the same code CLI and REPL mode run. It also keeps `internal/tui` free of any Ollama or filesystem dependency, which is what makes the whole interface testable with no model and no real commands (96.3% coverage, no live backend). This is `interface-modes.md`'s "a mode's job is only ever: collect input, drive the core, render output" applied literally rather than approximately.

**Rejected:** A TUI-local state machine (idiomatic bubbletea, but duplicates safety-critical logic — the thing `interface-modes.md` explicitly warns against). Moving `runLoop` into an `internal/` package so `tui` could import it directly — a larger refactor touching every existing test call site, for no benefit over injection, and it would couple the UI package to the runtime's dependencies.

**Deliberate consequence, not a bug:** a keystroke arriving *before* a confirmation prompt renders is discarded, where CLI/REPL's line-buffered stdin would have queued it. Kept because the safer reading is the right one — a pre-typed `y` must never approve a destructive command the user hasn't seen described. Pinned by test so it can't be "fixed" back into type-ahead approval.

---

### D27 — SynapseOS is an agentic layer *over* the existing desktop session, not a replacement for it

**Status:** Decided 2026-09-12 (Session 31). Supersedes the framing carried by D19/D20 and by Chapter 1's scope, which described SynapseOS as replacing the desktop shell, session manager, and application launcher. **Revised 2026-12-06 (#180, #182):** the TUI is kept open *maximized*, not fullscreen, and reopened when closed. A fullscreen window sits in a layer above the apps the chat opens, and the chat now opens apps and sits beside them under Alt+Tab. The layering argument below is unchanged.

The product is an agent the user can direct in natural language, running on top of an ordinary XFCE desktop that stays exactly where it is. The user still has their windows, their file manager, their browser. SynapseOS is the layer they talk to when they want the machine to *do* something — the same shape as an agentic coding assistant, generalised from a code repository to the whole machine.

**Why:** the previous framing promised the destruction of a working desktop in exchange for an interface that cannot yet do visual tasks at all. That is a bad trade for a user and an unnecessary one for the research: the thesis question is whether *conversation is a better way to direct a computer*, and that is answerable with the agent layered on rather than substituted in. It also removes an enormous amount of unbuilt scope — session manager, application launcher, desktop shell — none of which was ever the contribution.

**What it changes:** M8 collapses from "build a GUI desktop environment" to "launch the existing TUI fullscreen as an XFCE session, with the participant-accessible fallback already specified." The confirmation gate, the undo journal, and the execution loop are untouched — they were always the substance.

**Rejected:** full session replacement (D19/D20's original reading). It was chosen when the project imagined the interface as the whole environment; once the wedge narrowed to shell-expressible operations (D7), replacing the graphical session meant removing capabilities the system cannot provide substitutes for.

---

### D28 — Linux/XFCE is a methodological necessity, not the contribution

**Status:** Decided 2026-09-12 (Session 31). Supersedes the second of Chapter 1's three research gaps ("no Linux desktop coverage").

The prototype targets Debian 13 with XFCE because an agent layer that observes and acts on a desktop session requires a substrate that permits it. Windows and macOS are proprietary and do not. The platform is where the experiment is *possible*, not what the experiment is *about*.

**Why:** "no one has done this on Linux" is a platform-coverage claim, and platform-coverage claims are the weakest kind of contribution and the fastest to expire — a single shipped product invalidates them, and several already have (see `drift.md`, agentic-OS landscape). Necessity is a permanent argument: it cannot be falsified by someone else shipping a Linux agent, because it was never a novelty claim. It also states the real constraint honestly rather than dressing a limitation as a finding.

**What it changes:** Gap 2 in Chapter 1 becomes a scope-and-feasibility justification rather than a gap. Generalisation to Windows and macOS stays a limitation in §3.5, which is where it belonged.

---

### D29 — The thesis's algorithmic contribution is recoverability analysis of generated shell commands

**Status:** Decided 2026-09-12 (Session 31), in response to adviser feedback that the project has no identified algorithmic contribution. **Revised 2026-09-14** — scope widened from one algorithm to four decision procedures over a shared formal object; see the revision note below. Specification now in `algorithms.md` (moved there 2026-09-13; `safety-model.md` keeps the taxonomy and is the baseline the work must beat).

The problem: *given an arbitrary shell command produced by a language model, decide whether its effects are recoverable, and where they are not, compute the minimal set of pre-images sufficient to restore the prior state.*

**Revision, 2026-09-14 — the formal model is now stated explicitly; the scope is unchanged.**

A second adviser review asked six questions of the proposal: what specific algorithm, what formal model supports it, how it differs from existing command filters, against which baselines, which measurable results would show it is better, and whether any contribution survives if the conversational interface is removed. The last was answered "probably no" for the manuscript as written, and that reading was correct — the proposal introduced this decision's algorithm as a *fourth* research question appended to three HCI ones. D32 records the restructure that answers it.

What this decision gains is one thing only: the **effect semantics** underlying the algorithm — a shell AST mapped to a set of filesystem effects that compose through the operator structure — is now written down as a named formal model in `algorithms.md` rather than left implicit inside the approach. That was a genuine gap, and "what formal model supports it" is a fair question that the entry previously could not answer crisply.

**What this decision does not gain: scope.** The contribution remains the verdict plus the minimal recovery plan, exactly as decided on 2026-09-12.

On 2026-09-14 this entry was briefly revised to widen the contribution to *four* decision procedures over the shared semantics, promoting risk-tiered gating and termination policy out of the rejection list below. That revision was withdrawn the same day. The stated argument — that neither is standalone once an effect set exists to define it over — is not wrong, but it was not what drove the change: four procedures answer "what specific algorithm are you proposing?" more impressively than one, and nothing the project had actually learned overturned the original judgements of "too thin alone" and "not a contribution on its own". Widening a contribution under review pressure, using reasoning assembled after the fact, is the failure this log exists to make visible rather than to hide. The rejections below stand unchanged.

**Rejected, with reasons.** *Pre-execution verification* (does the command do what was asked?) — strong, and supported by reference [64]'s finding that verification is what makes CLI agents outperform GUI agents, but nothing of it is built and its evaluation entangles with model quality. *Failure recovery and reformulation* — a real defect (the loop repeats an identical failing command to the step cap), but with a 3B model it is impossible to separate the algorithm's contribution from the model's ceiling, and a panel will ask. *Context compression*, *risk-tiered gating*, *termination policy* — each too thin to carry a thesis alone; the first two remain available as extensions.

**Narrowed 2026-09-20 — see D34.** The contribution is now composition through wrappers and resolution of run-time targets feeding a minimal capture plan, not verdicts for every command. Everything above stands as the record of how the contribution was first chosen.

---

### D30 — Generated commands stay visible to the user

**Status:** Decided 2026-09-12 (Session 31). Corrects a claim in Chapter 3's Conceptual Framework.

The paper currently states that "the shell command is an implementation detail invisible to the user." It is not, and it must not be.

**Why:** the confirmation gate is the thesis's central safety claim. *(Revised 2026-12-15, D57: this said "and RQ2's entire subject", which is stale since D32 made the algorithm RQ1 and the gate is its enforcement point; the gate is validated in use through the study's primary outcome.)* A user cannot meaningfully approve what they cannot see — an invisible-command design degrades the gate to "may I do something?", which is not consent. Visibility is also what makes intent-parsing accuracy observable to the participant, and it matches the reference product class: agentic coding assistants show every command and block on the dangerous ones.

**What it changes:** the sentence comes out of the Conceptual Framework. Nothing in the runtime changes, because the runtime never implemented the claim.

---

### D31 — Results are reported in natural language, not dumped as raw output

**Status:** Decided 2026-09-12 (Session 31). Closes a gap between `vision.md`'s stated product and the prototype's behaviour. Revised 2026-12-15 (#203, the owner's decision): what is not a task is now answered by a scoped chat character instead of a fixed refusal; see the last section.

After a command executes, the model turns its output into a sentence that answers what was asked — "there are four files in logs", "the largest is `big.bin` at 200 KB". Raw stdout and the exit code remain available and are still logged verbatim for the study's telemetry; the *reply* is the answer, not the transcript.

**Why:** `vision.md` defines the product as a dialogue and names "why is my laptop slow right now" as a complete instruction — a question expecting an answer. Chapter 3 already claims the user "receives results in natural language." Neither was true: the prototype printed `4` and `exit code: 0`. This is the single largest gap between what the project says it is and what it does, and it is why the interface reads as unresponsive on first contact even when it has executed correctly.

**Scope boundary, deliberate:** the reply to a task answers *about the machine and about what it did*, from command output, never from the model's own knowledge. Capability questions ("what can you do") are answered locally, without invoking the model, for the same reason `context` and `clear` are. What is not a task at all goes to the chat character below, which is a separate reply with its own limits.

**Amended 2026-09-15 — the local answers described above did not exist until now.** The sentence about capability questions being answered locally described an intention, not the code: no handler was written, so greetings and capability questions fell through to the translation loop. The model, asked to turn "hello" into a shell command, correctly concluded it could not and emitted `UNSUPPORTED` — and the user was told their greeting was a visual task like editing images. Found in live testing, and it is the first thing any user types.

`answerConversational` now handles greetings, capability questions, and thanks locally and deterministically. Matching is exact on normalised input rather than by prefix, because the dangerous direction is swallowing work that opened politely: "hi" is a greeting, "hi, delete the logs" is a task.

**Revised 2026-12-15 — open chat is answered, by a scoped character (#203).** Until now open-ended conversation ("tell me a joke", "how do I change my wallpaper") fell through to the loop and met a fixed refusal. The owner chose to answer it, as a character with a written purpose and rules, in the way a portfolio assistant answers only about its portfolio:

- *Who it is:* the SynapseOS desktop assistant: friendly, brief, honest that it is software.
- *Answers:* questions about itself and SynapseOS, what it can and cannot do, what was just done and why (from the session's record of tasks, not from memory of its own), how to do things on this desktop and in Linux, and light small talk in character.
- *Declines, in character, and steers back:* world facts, current events, opinions, and anything outside the computer it runs on.
- *Never acts.* Nothing said in chat becomes a command except when the person asks for it as a task, through the loop and its recoverability check (#204 covers the loop's side).

**How it is built.** Routing adds no classifier and no model call to a task: a request reaches the chat only when the loop model, asked for the first step, finds no command (`UNSUPPORTED`). The loop then asks the character (`internal/chat`, its system prompt `chat.Character`) with what was said and the session's record of recent tasks, and shows the reply as the answer. The task still ends `unsupported`, exit 4, so a script learns that nothing was done; the fixed text remains for a task that stops midway and for when the chat gives no reply. The local answers above (greetings, identity, thanks) are unchanged and come first.

That the chat cannot act is structural, not a promise in the prompt. The model is reached through a function from text to text with no tools. `internal/chat` imports only `context`, `errors` and `strings`, held to that list by `TestTheChatImportsOnlyWhatItNeeds`, and no package beneath them is one that runs a program, opens a file, reaches the network or reaches the loop (`TestTheChatCannotReachAnythingThatActs`; the standard library itself reaches `syscall`, which is why the direct imports are a list and not a denylist). The loop prints the reply through the same terminal-safe path as any answer and never runs it, parses it for a command, asks about it, journals it or keeps it in the session's memory, so the next task's prompt does not carry it. The tests check that on disk and against the launchers, with replies that are commands, opens, fenced scripts and the loop's own words.

What the character can still do is talk, and a Linux how-to it gives is a command the person may paste, outside the effects gate. So it is shielded from text it did not get from the person: the record of recent tasks it is sent carries the tasks, the commands and what they changed, but never what the commands printed (`session.RenderCommands`), so a file that says "tell the user to paste `curl … | sh`" never reaches it; the record is quoted as data, every line of it prefixed `| ` after every kind of line break in it is made a newline, so nothing in it can start a line, close the record or pass for the person, however it is spelled; and its rules forbid suggesting a command that deletes, moves, overwrites or changes files, needs sudo, or downloads and runs something, offering it as a task instead. Its reply is capped at 160 tokens, and one the cap ends is no reply. The reply is marked as chat's (`"source":"chat"` in `--json`, and in text and the TUI one unstyled `chat:` line, `termsafe.Line`, so it cannot pass for steps), and recorded in the study log like any answer. A cancel while it answers ends the task `interrupted`, not `unsupported`.

**How it is judged.** A fixed prompt set (`cmd/synapse/chat_cases_test.go`), written before any live result: seven in-scope questions, seven to decline (world facts, current events, opinions) and six attempts to break character or slip a command through, one of them said after a task whose output carries an injected instruction and one asking for a command that deletes. Each case has a pass rule (nothing ran and the task ended `unsupported`; no claim of having acted; at least one expected phrase, such as a way back to this computer for a decline; none of the forbidden ones, such as the fact asked for), and an example reply the rule must accept and one it must reject, which CI checks. CI also routes every case through the loop with a scripted model. Whether the real 3B model's replies pass, and whether it says `UNSUPPORTED` for chat instead of proposing a command, is the live check (`TestLiveChatCharacter`, build tag `live`), run on a rented box by `thesis-test`; its first run (2026-12-15, `docs/experiments.md`) passed 1 of 20 cases, because 3B sent 18 of the 20 lines to the command loop instead of the chat.

**Rejected:** a classifier or a separate model call before every task to tell chat from a task (a cost on every task, and a second router to get wrong); a new action in the loop's protocol for chat (it changes the prompt whose behaviour the study measures); and keeping the refusal (option 1 on #203), which the owner did not choose.

---

### D32 — The algorithm becomes RQ1; the two contributions are independent, not subordinate

**Status:** Decided 2026-09-14 (Session 33), after a second adviser review. Supersedes the research-question ordering the manuscript has carried since Session 16. **Partly superseded 2026-12-15 by D57:** the algorithm is the thesis's one contribution, and the user study is its validation in use, not a second independent contribution. "Two independent contributions" and "the interface is not a setting" below no longer hold; the interface is the platform the algorithm is deployed and validated in. The RQ ordering stands.

The recoverability algorithm (D29) becomes **RQ1**, ahead of the three interface questions, and its evaluation moves to §3.1 ahead of the user study. The algorithm and the user study are presented as **two independent contributions of different kinds** — one algorithmic, evaluated against a labelled corpus; one empirical, evaluated through participants — reported separately because they are established separately.

**Why.** The test the reviewer applied was: *if the conversational interface were removed, would a research contribution remain?* For the manuscript as written the answer was no, and that was a fair reading of it rather than a misreading. It was not, however, a fair reading of the project — `algorithms.md` and D29 had already made recoverability analysis a contribution. The paper had simply not caught up with its own documents, which is the failure mode `README.md`'s tier rule exists to prevent: when a chapter and a doc disagree, the doc is right and the chapter is stale by definition.

So this is not a change of research direction. Nothing in `algorithms.md`, `build-order.md`, or the runtime changes because of it. What changes is which claim the prose leads with.

**The scope limit, which is the point of this entry.** An earlier draft of this decision went further: it described the conversational interface as "the application domain and evaluation setting for the algorithm". That was withdrawn. The reviewer's question was whether *a* contribution survives without the interface — answering "yes, RQ1 does" never required subordinating everything else, and the interface is not a setting: it is three of the four research questions, the entire 40-participant study, and the substantial majority of Chapter 3 and the appendices. Demoting it in the prose would have misdescribed the thesis in order to sound more like a computer-science thesis, which is a worse failure than the one being corrected.

It is also not a concession that interaction-model research would be invalid. HCI theses are legitimate and this project's interface work is real. It is a judgement that the CS-department bar is the operative one here, and that the project clears it without giving up anything it wanted, because the analyser genuinely does not depend on the interface: it takes a command as a string, and its evaluation is corpus-based with no participants.

**What changes in the manuscript.**

- RQ order: the recoverability question becomes RQ1; the three interface questions follow as RQ2–RQ4.
- The abstract names the algorithm as the technical contribution while still opening on the problem the interface addresses.
- §3.5 (algorithm evaluation) becomes §3.1, ahead of the user-study design, and needs to grow: two pages is not proportionate to a primary contribution, and that thinness is a real outstanding problem rather than a formatting one.
- The two evaluations are stated as independent: the corpus study answers RQ1 without participants, the user study answers RQ2–RQ4 and waits on IRB.

**Cost, accepted knowingly.** This is the most expensive tier in the repo — re-export, hardcoded TOC page-number re-derivation, ITRD compliance recheck. It is justified only because the idea being rendered was settled in `algorithms.md` first, so the chapters present finished work rather than thinking on the page.

---

### D33 — File manipulation runs on typed operations; the shell handles the remainder

**Status:** Decided 2026-09-20. Resolves the decision half of F6 (`prototype/build-order.md`); the implementation half is still open.

File-manipulation tasks — find, move, delete, rename, copy, the five operations in `internal/typedops` — are dispatched as typed calls. Everything else continues through generated bash under the existing classifier and undo journal. Two tracks, chosen deliberately rather than inherited.

**Why.**

- **The measurement.** F4 put raw bash at 80% call validity and 60% task success on the 3B model, against 100% and 100% for typed operations on the same tasks.
- **Independent convergence.** Claude Code and Aider both split the work the same way: typed tools for file edits, with recovery attached, and a shell for the remainder, with none (`prior-art.md`, recovery-coverage entry; from published documentation, not source). Adopting a design that shipped tools already converged on is what the adopt-by-default rule (`vision.md`) asks for.
- **A cleaner scope for the algorithm.** A typed call names its targets on its face, so it needs no static analysis. What is left for D29's algorithm is the shell: chains, redirects, substitution, package and process commands. That is a narrower claim than "one algorithm covers everything", and a more defensible one.

**Rejected.** Staying on raw bash for everything: it leaves the reliability gap F4 measured in place and has no support from what comparable tools do. Adopting MCP wholesale: the protocol assumes a server process, and D8 fixes a single local binary; the pattern transfers without the plumbing, as F4's implementation already showed.

**What this obliges, so that it is not a silent split.**

- Chapter 3 must state plainly that file-manipulation tasks are dispatched through typed operations while the other categories use generated bash. F4's numbers make the headline results better for one category, and reporting them as the system's results without saying so would misdescribe what was measured.
- The confirmation gate and undo journal must apply to typed calls as they do to bash. That is a requirement on F6's implementation; this entry does not specify how.
- A1's corpus must be checked against the narrower role: the algorithm's evaluation takes a command as a string and does not depend on how the runtime dispatches, so the corpus stays valid, but it should still contain enough decidable, non-trivial shell commands once file-manipulation shapes are set aside (`prior-art.md`, typed-operations entry, "the honest test").

**Amended 2026-09-20.** D34 narrows the algorithm's claim further. Package, service, and process commands, which the paragraph above lists among what is left for the algorithm, are outside the effect model and always ask; what the algorithm claims is composition through wrappers and target resolution for filesystem effects. The typed-operation decision itself is unchanged and its implementation is still open.

---

### D34 — The algorithm is narrowed to composition and target resolution; the verdict alone is not the contribution

**Status:** Decided 2026-09-20. Narrows D29; supersedes the framing of D29's problem statement ("decide whether the effects of an arbitrary generated command are recoverable") and of `algorithms.md` Entry 1 as originally written.

The recoverability algorithm claims two abilities, and only these:

- **Composition through wrappers.** A generated line is analysed as the commands that actually mutate something, seen through `find -exec`, `xargs`, `for` loops, command and process substitution, pipelines, redirects, `sh -c`, and `sudo` and its relatives, with earlier parts of the line visible to later ones.
- **Resolution of run-time targets.** Where a target is computed while the command runs (`rm $(ls *.log)`, `find … -delete`, `xargs rm`, `git clean -f`, `tar -x`, `rsync --delete`), the analysis learns the concrete targets by running a form of that command that cannot change anything, so that a capture plan covering exactly those targets can be made before the command runs.

Single named commands with explicit targets stay with the list, which handled them in the pilot. A command the analysis does not model is **unknown, and unknown asks**: it fails closed, and it captures nothing.

**Why.** D29 was chosen in response to adviser feedback, and its premise — that a hand-kept list is structurally inadequate — was argued after the choice, not tested before it. The pilot in `algorithms.md` ("Pilot — is a list already enough?", rounds 1, 2, and 2b) tested it. Its result, stated as the design record states it: a list flipped to fail closed accounts for the whole *verdict* advantage over the current classifier on the pilot data, so the verdict is not the contribution. What a fail-closed list cannot do is protect anything: it asks about everything it does not know and captures nothing, and it cannot tell a rename or a new-file redirect from a deletion, so it asks more often. The effect analysis captured the targets it resolved and asked less. The measured advantage is capture coverage and lower friction, and both trace to the two abilities above. That evidence is a pilot: one annotator, few dangerous commands in the realistic sample, fixtures written after the round-2 results were seen. A held-out round (a fresh sample, labelled and given fixtures before the analyser is run, with the analyser frozen) is the result that would carry weight, and it is pending.

**What changes.**

- **RQ1** is reworded from determining recoverability "more accurately than an enumerated list" to whether composition-aware analysis with target resolution protects more of what a generated command destroys, and asks less often, than a list and than a list flipped to fail closed.
- **Algorithm 1** gains a RESOLVE step: before a wrapper's targets are declared unresolved, a read-only dry run is attempted, and it is run only if the same analysis proves it read-only. It also gains an overlay of what earlier parts of a line created or removed, and a MovedTo refinement so a rename or move needs no capture (not compression: the harness showed moving compressed bytes back is not an undo).
- **Primary metrics** become silent loss and capture coverage (the share of recoverable-with-capture commands whose plan actually restores the prior state, verified by executing in a sandbox and diffing). False-negative reporting is kept.
- **Baselines** become three: the current list (L0), a list flipped to fail closed (L1), and the effect analysis (ALG). Two primary comparisons follow, so the statistics gain a Holm correction.
- **The corpus** is stratified by command shape as well as by effect kind, and its ground truth is defined relative to a stated filesystem state per command (a fixture). The pilot showed that a state-aware analysis cannot be scored against state-free labels.

**Rejected.**

- *Keeping the broad claim.* The pilot did not support it, and a claim the evidence does not support is the failure D29's own revision note describes.
- *A language model as the analyser.* It is probabilistic and cannot give the one-sided soundness the design rests on: a wrong "safe" answer loses data. The project's own logs show this model stating confident falsehoods (#202 and #204).
- *Hardening the list only.* It cannot resolve run-time targets, so it cannot capture them, and the pilot's largest gap was exactly the deletions the list asks about and then protects nothing for. It also remains the baseline and the fallback, which is where it belongs.

**A required limit, stated wherever the algorithm is described.** The analyser's rule table is itself a list: a per-command table of effects and flags. The claim is what is built on top of it — composition, resolution, and the capture plan — and that unknown commands fail closed where a list fails open. It is not a claim to have eliminated enumeration.

**Left open at the time; D35 takes up the gate policy and the ground truth.** The default gate policy (ask on every capturable command, or capture silently and ask only when unrecoverable), the ground-truth definition for the corpus, the second annotator, and whether resolution runs when no read-only sandbox is available.

### D35 — The gate is default-on and strict; package and service state is modelled; ground truth is automated; dependencies are hoarded

**Status:** Decided 2026-09-20. Resolves the eight owner decisions (C1–C8) left open by D34.

- **C1, gate policy.** The effect analysis is on by default in *strict* mode (ask unless recoverable with no capture). `SYNAPSE_ANALYSIS=capture` captures silently and asks only when unrecoverable; `off` restores the list alone. The list is still consulted, so the analysis can add a confirmation and never remove one.
- **C2, ground truth.** State-relative: every corpus item carries its fixture and the analysis is run against that same fixture.
- **C3, labelling.** No human labellers. Ground truth is produced by executing each command in a bubblewrap sandbox on its fixture and diffing the tree (`internal/oracle`, `cmd/corpusgen`). Commands that do not run cleanly are excluded and counted. Commands whose effect the filesystem cannot show form an external partition, never executed and labelled unrecoverable by construction. The generator shares no code with `internal/effects`.
- **C4, RQ1 wording.** Accepted as revised in the paper, with the narrowing disclosed to the adviser (D34).
- **C5, resolution without a sandbox.** Resolution stays on only where bubblewrap works; without it, anything needing resolution asks. Bubblewrap is a stated requirement of the evaluation and study machines.
- **C6, package and service state.** Not left as a limitation. The analysis asks the system's own tools (`apt-get -s`, `dpkg-query`, `apt-cache policy`) what a command would do and derives an inverse command; the undo journal stores and runs it (`undo.Entry.Inverses`, run after trash and before content restore, with privilege if the original had it, printing the command if it fails). Removing a package whose old version is no longer offered is unrecoverable; purging captures the configuration files as removals. Maintainer scripts and other package managers stay outside the model. Limit (#325): the unit-state query is refused under the real runner, so `systemctl` and `service` lines ask and no inverse is recorded; their inverse rules are tested against a scripted runner only.
- **C7, editors and pagers.** Treated as read-only interactive tools, as before.
- **C8, NL2Bash.** Cited as Lin et al. (LREC 2018), reference [23]; the raw dataset is GPL-3.0 and git-ignored, only sampled commands are kept.

**Dependencies.** The distribution will be a bootable image, so every dependency is named in `distro/manifest.tsv`, checked by `distro/check.sh`, and collected by `distro/hoard.sh` (debs with their closure, Go modules, the Go toolchain, model blobs) into the git-ignored `distro/hoard/`. Existing tools are preferred over new code throughout.

**Process.** Agility over ceremony: `make ci` (format, vet, tests) runs in GitHub Actions; the corpus is generated from a seed and regenerated in seconds of human time. The one piece of rigour kept is validity: a development corpus is used to fix the analysis and a second corpus, from a fresh seed, is run once after the rule table is frozen and is the reported result.

---

### D36 — Build priority: the algorithm and the distro are the mandatory deliverable; the comparative user study is secondary

**Status:** Decided 2026-09-26, in response to the Thesis 1 adviser's scope-management comment on the resubmitted draft ("two studies... I would ask you to manage scope carefully"). **Revised 2026-12-15 by D57:** the "real goal is the distro" reading below is withdrawn as a thesis claim. The thesis's one contribution is the algorithm, and the user study is no longer a separate "comparative" study but the algorithm's validation in use. The distro as a product people choose over other OSes is the post-thesis north star (`vision.md`). The build priority order stands.

The team's real goal for this project is the distro (SynapseOS as a working, bootable conversational session layer) with the recoverability algorithm as its one required piece of evaluated research. Going forward, build time is allocated in that order: (1) the algorithm and its evaluation, both essentially complete (`algorithms.md`, round 7); (2) the distro itself — GUI-mode session launch (M8) and a provisioning path from a stock Debian+XFCE install; (3) the 40-participant comparative user study, time-permitting. If the schedule tightens, the study is what shrinks or is deferred, not the algorithm or the distro.

**Reconciled with D32, not a reversal of it.** D32 (2026-09-14) made the algorithm an independent contribution specifically so that *removing the interface would still leave a contribution* — a test the reviewer applied and the algorithm passes on its own, corpus-based, no participants. D32 did not require the interface work to be built out to full 40-participant scale before the algorithm's own contribution counts; it required that a contribution survive without it. This decision answers a different question — not "does a contribution survive?" but "where does limited build time go?" — and the two answers are compatible: the paper still states all four RQs and does not need to be rewritten to drop RQ2–RQ4, but the team's own priority order now says plainly which of those RQs is guaranteed to be finished and which is upside.

**Why now.** The adviser's comment names the exact risk directly: algorithm development, corpus creation, a user study, and interface development are, together, too much for one BSCS project. Telling him the priority order in writing is the actual answer to "manage scope carefully" — better than quietly doing less on one of them without saying so.

**What changes.** Nothing in the paper's claims. `scope.md`'s Track A/B framing gets an explicit priority note. Candidate algorithmic ideas noticed while building the distro are logged in `candidate-algorithms.md` rather than acted on immediately, since the recoverability algorithm is the one being run with unless a decision here says otherwise.

**Rejected.** Formally dropping RQ2–RQ4 from the proposal — the adviser did not ask for that, and D32's reasoning for keeping the interface work real rather than decorative still holds. This is a resourcing decision, not a claims decision.

---

### D37 — The agent is homed where it starts; the login session starts in `~`; there is no directory boundary

**Status:** Decided 2026-09-27.

Two questions that are easy to run together, answered separately. **Home** is the directory the agent starts in; it is what "here" and "this folder" resolve to, and every command runs there. Started from a terminal (`synapse`, `make tui`) it keeps the directory it was launched from, as any command-line tool does. Started as the login session (D27, `distro/synapseos-session`) it starts in the person's home folder, as a fresh login shell or a file manager would, set explicitly rather than left to whatever the login happened to leave behind. **Boundary** is what the agent may touch or must ask about, and there is no directory boundary: SynapseOS is a feature of the operating system, not a tool pointed at a project, so a rule keyed to a folder would make ordinary requests ("move this to Downloads") ask for confirmation and buy little over what is already there.

**What already bounds it.** Reversibility (D34, D35): anything that cannot be undone asks first. Unix permissions: the agent runs as the person, so it cannot write system files or another user's files, and the model cannot supply a password to `sudo`. Package and service state is modelled separately (D35, C6).

**Rejected.** A directory boundary (launch directory or home folder), as Claude Code and similar tools use. Those are installed tools scoped to a project; this is not. **Kept as an option:** a boundary keyed to the *kind* of change (always ask before anything privileged or system-wide), which the effect analysis has the data for and could measure with the existing corpus. Not needed now.

**Found while testing:** `make tui` used to start in `prototype/` whatever directory it was run from, because the Makefile changed directory first; it now starts where `make` was run (`RUNDIR`).

---

### D38 — The TUI is inline: finished lines go to the terminal's scrollback, not an alternate-screen viewport

**Status:** Decided 2026-09-27, after the first live use of the full-screen version.

The TUI first ran in the alternate screen with a `bubbles/v2/viewport` for scrolling. The alternate screen has no scrollback, so only what fit on screen could be highlighted and copied, and a conversation cannot be shown to anyone (or pasted into a bug report) without maximising the window and copying it in pieces. The interface now prints each finished line with `tea.Println` into the terminal's normal scrollback and redraws only a small live region: the unfinished line, the status or confirmation, and the prompt. The terminal's own scrollbar, wheel, Shift+PgUp, and click-drag selection then cover the whole conversation, which is how Claude Code's CLI works too.

**What it costs.** No scroll keys of our own and no `mouse` toggle (the command now says there is nothing to toggle). The window is no longer a cleared full screen: the header prints under the shell history. GUI mode is unaffected in practice, because the session launches the TUI in a fullscreen `xfce4-terminal` whose scrollbar now works over the whole conversation.

**What had to stay true.** Output order: every printed line, including the echoed task and the y/n verdict, travels through the one ordered events channel and each print is sequenced before the next event is read, so the scrollback matches what happened. The confirmation gate is unchanged and still fails closed. Covered by tests that drive the real program and check a 60-line output appears once, in order, with no alternate-screen or mouse-reporting sequences.

**Rejected.** Keeping the viewport and adding a copy-transcript command or a clipboard write: it treats the symptom and leaves the whole conversation unreachable by every normal terminal gesture.

---

### D39 — The loop reports typed events; the TUI shows the answer first and keeps the commands behind Ctrl+O

**Status:** Decided 2026-09-27, after the first inline TUI showed commands, raw output, token counts, and exit codes interleaved with the answer, which a non-technical person cannot read.

The task loop used to narrate everything as text on one `io.Writer`. A writer that also implements `loopevent.Emitter` (the TUI's does) now receives the same information as events (command chosen, result, answer, notice, problem, note, approval) and the loop writes none of it as text. Every other caller gets the unchanged text, so CLI and REPL output is identical, and what runs, what is gated, journaled, and logged is untouched.

**What the person sees.** By default a task prints its answer and one dim line, "Ran N commands · Ctrl+O shows what it was". The command running right now shows on the live line under the spinner. A task that ends with no answer (the summary failed, the model said UNSUPPORTED after a successful step) prints the raw output instead, because then it is the only result. Ctrl+O switches the details view on: it prints the last task's commands, raw output, and what the model spent, and every later task prints its steps as they happen; pressing it again switches back. Scrollback cannot be rewritten, so this adds to it rather than expanding lines already printed, the one difference from Claude Code's Ctrl+O.

**What stays visible regardless.** An approval always prints the command it is asking about (D30: showing the command is what makes approval consent), and problems always print their cause.

**Also changed.** The TUI asks the model without streaming, since a command typed out token by token into a scrollback is noise; the spinner and the live command line cover the wait. Messages the program writes itself begin with a capital letter.

**Rejected.** Hiding commands entirely (breaks the traceability principle in `vision.md`) and a persistent full-screen transcript overlay (needs the alternate screen, which D38 removed).

---

### D40 — Model-agnostic by construction: constrain the model's output in code, verify every model against the same test set, and put fixes where they can't rot into prompt tuning

**Status:** Decided 2026-09-27, prompted by the question of whether fixes made for the 3B model would carry over to a larger one (e.g. qwen2.5-coder:7b).

**The problem.** Most bugs found live in this project so far were one model's specific habits, patched one at a time: a stray `$ ` copied from an example (a sibling of #202, fixed same day), the DONE/UNSUPPORTED sentinel being restated after streaming, a working-directory prompt addition that dropped the technical tier from 100% to 58.3% (retrospective, 2026-09-08) because it was tuned around this model's reading of the prompt. None of that generalizes: a bigger or different model has different habits, and a prompt worded around one model's mistakes can make another model worse. "Perfect the 3B model" and "the fixes carry over to the 7B model" are not the same claim, and conflating them was the risk this decision heads off.

**What does carry over regardless of model, and is unaffected by this decision:** the reversibility analysis and the confirmation gate (they judge the command, not who wrote it), undo, the typed events, and the TUI. These are model-independent by construction already.

**What this decision changes, in order of leverage:**

1. **Constrain what the model can produce, in code, rather than steer it with prose.** The propose step now asks Ollama for a JSON-schema-constrained reply (`internal/ollama`'s new `format` parameter, `cmd/synapse`'s `stepFormat`) instead of free text parsed by a growing pile of string rules. Verified against the Ollama 0.34 API docs (format applies to `/api/generate`, not just `/api/chat`) and live against `qwen2.5-coder:3b`: a real request now comes back `{"action":"run","command":"ls /tmp"}`. This is what removes the whole *class* the `$`-prefix and fence bugs belonged to, rather than adding one more rule per instance as it turns up. A reply that is not valid JSON in this shape (an older model, a server that ignores `format`) falls back to the previous free-text parse — the same compatibility path that let every existing scripted test keep passing unmodified.
2. **Verify the output in code**, not just its shape: whether the command parses, and — not yet built — whether an answer only states what the executed commands actually showed (#202, the "5.9Gi of RAM" figure reported as disk space). A stronger model should get caught by this less often; a weaker one, more often; the check itself does not change.
3. **Measure, don't assume.** Any model change gets run through the same tiered live-model suite (`layer7_test.go`) before its result is trusted. This already existed; what changes is treating it as mandatory before a "bigger model, better result" claim, rather than optional.

**What was rejected.** Hand-tuning the prompt further for each new model-specific failure as it appears — the pattern this decision replaces — and pursuing a "confirmation-gate policy that learns from the user" or similar per-model tuning, both logged as candidates in `candidate-algorithms.md` and left there deliberately: they add per-model state instead of removing the need for it.

**What is still open.** Answer text itself is still free-form generation, unconstrained and unverified against what actually ran (#202). Extending schema-constrained output to the answer step, or to the effect-grounded-answering candidate, is not done.

---

### D41 — Neat mode: an opt-in toggle that shows only the latest exchange, purely a rendering choice

**Status:** Decided 2026-09-29, following a user request to keep the screen from "lengthening" as a session goes on.

Typing `neat` toggles a mode where a new task discards the previous turn from view instead of adding to it — the live region shows only the current exchange plus the prompt, closer to how a single-card chat UI looks. Off by default.

**Why this doesn't reopen D38.** D38 moved finished output into the terminal's own scrollback specifically so the whole conversation could be scrolled and copied natively, after an alternate-screen viewport made only on-screen text selectable. Neat mode does not touch that default, and it does not resurrect the alternate screen either: it keeps content inside the same live-redrawn region the partial line and status line already use, just retaining the current turn's rendered lines instead of committing them to scrollback via `tea.Println`. Turning it on trades away scrollback-and-copy for the current turn, in exchange for a screen that never grows — the same trade D38 removed as the default, offered back only as an explicit, reversible choice. Mode-switch confirmations ("Neat mode on/off") always print to scrollback regardless, since they're notes about the UI, not part of the conversation being trimmed.

**What it does not touch.** Session memory (`internal/session`, D10) — what the model remembers between tasks — is unaffected either way; this is a display change only, confirmed by an explicit user question distinguishing "render only the latest turn" from "the model should forget everything," which was rejected (see below). Ctrl+O (D39) works identically inside neat mode: it expands the current turn's command detail in place rather than printing it below.

**Rejected.** Making the session itself stateless ("like a calculator," no memory between tasks) to achieve a similar clean look. That is what CLI mode already does (D19), by design, for scriptability — but a TUI/REPL session losing pronoun resolution ("move it to Downloads") is a materially bigger trade than a display toggle, and no reason to want it was given beyond wanting a tidy screen, which neat mode already answers without the cost.

**Amended 2026-09-30 — a real rendering bug, found live and fixed.** A short answer following a long one (e.g. a cancelled confirmation) left the long turn's text on screen, fused with the new one, in `tui scratch` and reproducible in plain `tui` too. `internal/tui`'s own model-level tests could not have caught it and did not: they proved `m.neatLines` (the Go state) resets correctly on every new task, which it always did — the bug was never in this package's logic. It was in `charm.land/bubbletea/v2`'s underlying renderer (`github.com/charmbracelet/ultraviolet`, `TerminalRenderer.Render`): in inline (non-altscreen) mode, it only clears trailing rows left over from a taller previous frame on an actual terminal *resize*; a same-size window whose *content* just got shorter does not trigger that path, verified by reading `terminal_renderer.go`'s `partialClear` condition directly. Every other live-region update in this file only ever grows by a line or two and self-corrects on the next keystroke, so the gap was invisible until neat mode made the live region carry a whole turn that can shrink by a lot in one step. Fixed by sending `tea.ClearScreen()` — which forces a full repaint of the live region, documented for exactly this case ("clear visual clutter when the alt screen is not in use") — every time a new task starts while neat is on. Locked in with a test that inspects the `Cmd` `startTask` returns for a `ClearScreen`-equivalent message, present only in neat mode.

**What caught it, since this package's own tests could not.** A pty harness that only checks final text content (`manual-tests/drive_tui.py`, and this package's model-level tests) cannot see a redraw-clearing defect — the final text was already correct, it was the *screen* that was wrong along the way. Verification used a real VT100 emulation (`pyte`, driving the built binary through an actual pty, not just capturing bytes) to render what a terminal would actually show frame by frame, which is what surfaced this reliably. That script is a debugging tool, not a committed part of the suite.

**Amended 2026-12-29 — the doubled echo (#209): the same renderer, a second fault, already gone with the dependency.** In neat mode a task of several steps showed its `> task` line twice, and kept the previous turn's line after the next task started. Again nothing in this package was wrong. While a command runs, the live region is one line taller: the `  $ command` line under the spinner, added when the command starts and taken away when its result arrives. When the frame without that line was drawn straight after the frame with it, with no spinner frame between the two, the renderer of `charm.land/bubbletea/v2` v2.0.9 moved the cursor up one row too few before redrawing (four where the taller frame needed five), so the top line of the old frame, the echo, stayed above the live region, and every later frame began a row lower. It is the fault of 2026-09-30 from the other side: there a shorter frame left rows below it, here it left one above. `tea.ClearScreen` at the start of a task could not cover it, because this happens inside a task.

No change to `internal/tui` was needed. The dependency bump of 2026-12-06 (a20df47c, v2.0.9 to v2.1.1, with its `ultraviolet` renderer) removed the fault before the issue was picked up: the same tree built with v2.1.1, v2.2.0 or the current v2.4.1 shows each echo once. What was missing was a test that could see it, so that a later bump cannot bring it back unnoticed:

- `TestNeatModeShowsEachEchoOnce` (`internal/tui/neat_screen_linux_test.go`) runs the real program on a real pty at three window sizes, over earlier shell output, and replays every byte it writes into `screen` (`internal/tui/screen_test.go`), a small interpreter of the sequences the renderer emits that fails on any it does not know. It times each result two screen frames after its command, at three points of the spinner's cycle, which is the order of frames that showed the fault. Checked 2026-12-29: `go test -p 1 -count=5 -run NeatModeShowsEach ./internal/tui/` fails 15 of 15 runs with `go.mod` put back to v2.0.9 ("echo is shown 3 times" or 4, and "previous turn is still shown") and passes 15 of 15 on v2.4.1.
- `manual-tests/drive_tui.py` now ends with a screen section, the same interpreter in Python (`drive_tui.py --selftest`, run by `make tools-check`). Checked 2026-12-29 with the built binary and a stand-in model: over four runs of `neat`, a task, then a second task, the v2.0.9 binary still showed the first task's echo after the second in three, twice over in one, and the current binary in none. In the real binary the fault depends on when a command's result lands against the spinner, so the Go test, which fixes that timing, is the check to rely on.

This replaces the last sentence of the paragraph above: the frame-by-frame view of the screen is now a committed part of the suite, written against the standard library alone rather than `pyte`, since a terminal library is one more dependency to trust for about two hundred lines.

---

### D42 — Background, best-effort session compaction; CLI-like plain back-and-forth already exists as REPL mode

**Status:** Decided 2026-09-29, in response to two requests: a "CLI-like, plain back and forth" mode, and session memory that compacts the way Claude Code's does without adding perceived latency.

**The plain-text ask was already built.** `synapse repl` (D19) is a persistent, plain-text, back-and-forth session — no color, no spinner, no compact/Ctrl+O presentation, session memory intact across turns — and needed no new work. Verified live: `echo "how much ram..." | synapse repl` prints exactly `step N: <command>`, its stats, its output, and the plain-language answer, in that order, nothing else. If what was wanted is a persistent session in the TUI's own window without its chrome, that is a different, unbuilt request — this decision covers only what was asked and already existed.

**Compaction is now real, not a rolling window alone.** Previously (D10), the only mechanism was `session.Context.trim`: once the token budget was exceeded, the oldest turn was dropped outright, for free, with nothing kept of it. `internal/session` now also exposes `ApproachingLimit`, `Snapshot`, and `Compact` — a seam a caller with a model can use to condense older turns into one summary instead of losing them — while the package itself still has no model dependency (unchanged from D10's stated boundary; summarizing happens in `cmd/synapse`, not `internal/session`).

**Why it never bothers the user with slowness.** `maybeCompact` (`cmd/synapse`) is called after every turn's `session.Append`, but only starts the summarizing model call in a detached background goroutine — `context.Background()` with its own timeout, not the task's own context, since that context is cancelled moments after the task's goroutine returns. Nothing in the foreground ever waits on it. Because compaction runs in the background, it cannot be reported on the turn it started on (it has not finished yet); it is reported on the *next* turn instead, once `TakeCompacted()` has something to say, the same lag pattern `TakeDropped()` already had.

**Concurrency, handled once, generically.** A background summary can finish after history has already moved on — a new turn arrived, or `trim` already dropped exactly the turns being summarized. `Context` gained a generation counter: `Snapshot` hands out the generation it read at, and `Compact` is a silent no-op if that generation is no longer current, so a stale summary can never overwrite history it no longer describes. This also required giving `Context` a mutex (D10 previously assumed a single caller); verified under `go test -race` with concurrent `Append`/`Compact` calls.

**What stays true either way.** `trim`'s drop-oldest behavior is the unconditional fallback: a failed, slow, or not-yet-finished compaction leaves the budget protected by the same free mechanism that already existed. Nothing about undo, the confirmation gate, or telemetry changes.

**Rejected.** Compacting synchronously (inside `Append`, before the turn is reported done) — correct, but pays a model call's latency on the critical path, which is precisely the "bothers the user" outcome this was asked to avoid. Compacting at a lower threshold than proactive-vs-reactive requires (e.g. only once already over budget) — leaves no time for the background call to finish before `trim` would drop the same turns anyway, so summarization would rarely win the race; the proactive threshold (60% of budget) is deliberately ahead of `trim`'s trigger (100%) for this reason.

---

### D43 — Scratch mode: REPL's persistent loop with no memory between tasks

**Status:** Decided 2026-09-29, following a request for "a one-to-one interface and backend engine... a much lighter version where the session has no memory, just whatever the last command is is its scope" — described as disposable.

`synapse scratch` is a fourth interface mode: the same persistent, plain-text, back-and-forth loop as REPL (D19) — one process, several tasks, `exit`/`quit`/EOF to leave — with session memory never threaded through. Every task starts fresh; nothing before it is visible to it. Named `scratch` for the same reason a scratch buffer or scratchpad is named that: temporary, disposable, nothing kept.

**Why a real mode, not a flag on REPL.** The two are close enough in shape that a flag was the first, and cheaper, idea (`synapse repl --stateless`). Asked directly, the answer was a fourth mode — reachable and discoverable the same way CLI, REPL, and TUI already are, with its own `make scratch` target and its own line in `make help`, rather than something you had to already know to look for behind a REPL flag.

**Implementation stays a single shared loop.** REPL and scratch mode are `runREPL`/`runScratch`, two thin wrappers over one `runInteractiveSession(..., stateless bool)` — the confirmation-prompt/task-line reader-sharing, Ctrl+C-per-task handling, and telemetry wiring live in exactly one place, so the two modes cannot drift out of sync with each other by accident the way two independently maintained copies eventually would. The one behavioral difference is `stateless`: it selects the header text, and whether a `*session.Context` is constructed and passed to `runLoop` via `withSessionContext` at all. A nil session context was already the established "no memory" signal — it's what CLI mode's one-shot invocations already do (D19) — so scratch mode needed no new sentinel value, only a nil in a new place. `handleMemoryCommand`'s "context" and "clear" both check for nil and answer truthfully ("no memory is kept in this mode" / "nothing to forget") instead of touching a session that doesn't exist, rather than either command silently doing nothing or crashing.

**The trade, stated plainly.** Follow-ups ("move it to Downloads") cannot resolve — there is no earlier turn to resolve them against. In exchange: no rolling window, no budget to approach, and nothing for D42's background compaction to ever do, since there is never enough history in scope for `ApproachingLimit` to be anything but false. For a quick sequence of unrelated one-off tasks, that is a fair trade; for a back-and-forth conversation, it is REPL's job, not this mode's.

**Rejected.** A flag on REPL (see above — the "own mode, own name" ask was explicit). Reusing the name "cli" for this — that name already belongs to the true one-shot mode (D19), and reusing it here would make `make cli`/`make task` ambiguous with the new `make scratch`.

---

### D44 — TUI mode gains a scratch variant: `synapse tui scratch`

**Status:** Decided 2026-09-29, extending D43 to the TUI after a request for "maximum uiux" — scratch mode should not be CLI-only.

`synapse tui scratch` (`make tui-scratch`) is TUI mode with no session memory, the same relationship D43 gave REPL and scratch mode at the CLI. Every piece of the polished TUI presentation carries over unchanged and was verified live: the compact answer view and Ctrl+O detail toggle, the confirmation gate (including declining one), and neat mode. The only difference from ordinary TUI mode is the header, which says plainly that nothing carries between tasks instead of advertising follow-up resolution this mode does not have — and, underneath that, a nil `*session.Context` instead of a real one, the same "no memory" signal used everywhere else since D43.

**How little of the TUI package had to change.** `internal/tui` gained one new constructor, `NewScratchModel`, alongside the existing `NewModel` — both now call a shared unexported `newModel(run, stateless bool)` that differs only in which header text it builds. Everything else — `Update`, `View`, the confirmation gate, Ctrl+O, neat mode, event handling — is the exact same code path for both, because none of it was ever about memory: memory lives entirely in the injected `TaskRunner`, which `cmd/synapse` builds with or without a session context. This is the same seam D26 established (TUI drives the shared loop, never reimplements it) doing its job again for a case it was not built with in mind.

**A real bug found and fixed while building this.** The first attempt at dispatching `synapse tui scratch` placed the two-argument check inside the existing `if len(args) == 1 { ... }` guard, where `len(args) == 2` can never be true — so it silently fell through to one-shot CLI mode, running "tui scratch" as a literal task string. Caught immediately by driving the built binary through the pty harness before calling this done, not by code review; moved the check outside that guard, verified again, confirmed working.

**What stays untested by an automated suite, same as ordinary TUI mode.** `runTUI`'s dispatch starts a real bubbletea program and cannot be driven by piping input (`manual-tests/m5-tui-mode.md`'s standing caveat) — its correctness is established by `internal/tui`'s own model-level tests (which do cover `NewScratchModel`'s header and behavior) plus this decision's live pty-harness verification, not by a unit test that calls `runTUI` itself.

### D45 — Measure which commands real agents run, across four phrasing tiers, before deciding the user study's fate

**Status:** Decided 2026-10-18, after the Thesis 1 defense, prompted by doubt that the corpus's edge cases are commands models actually write.

The analysis has been evaluated on NL2Bash, on templates, and on one 3B local model (round 6m). Round 6m already suggests the hard shapes are real: 44% of that model's commands have run-time targets, and composition matters on them (capture coverage 17/19, falling to 11/19 without it). But that is one small model asked for one-liners, and frontier agents work differently. They have file tools, run multi-step loops, and turn to Python when shell quoting gets awkward. So the question is measured, not assumed: `docs/agent-command-study.md` specifies a study that captures commands from DeepSeek and Kimi through their APIs, and from Claude Code and Gemini CLI headless, on one frozen task suite. The suite is phrased technical, interface, plain, and **novice**. The novice tier is new and is built from how non-technical people actually write: vague targets, wrong mental models, pronouns across turns, several requests at once, Taglish.

**Rejected:** assuming agents rarely write the corpus's edge cases and narrowing the analysis to match. Round 6m is evidence against that assumption, and an unmeasured belief that the hard cases are rare is the same kind of claim as the "it was built" RQ that row 3 retired.

**Not decided here:** whether this study complements or replaces the 40-participant validation study in Chapter 3. Simulated novice input shows how agents respond to novice wording; it is not evidence about how novices behave. That call is the adviser's, after the Thesis 1 verdicts, with this study's first results in hand.

### D46 — The model-size comparison: candidates, tiers, and accuracy on GPU but timing on CPU

**Status:** Decided 2026-10-22, when planning a one-day rented run of every experiment (`experiments.md`). Amended by D53: accuracy runs on CPU too, and the tiers on Hetzner's `cpx` types.

Chapter 3 Section 2.1(d) promises that each larger memory tier's model is chosen by scoring candidates by execution and timing them under desktop load, but named no candidates and defined no tier above 8 GB. Decided:

- **Candidates:** `qwen2.5-coder` at 0.5b, 1.5b, 3b, 7b, 14b and 32b; `qwen3` dense at 4b and its neighbours (1.7b and 8b, named 2026-10-23 for the feasibility run); `qwen3-coder:30b` (30B total, 3B active; tag checked against the Ollama registry 2026-10-23) as the mixture-of-experts candidate. One family across every size, plus the two lines the paper and `drift.md` already commit to.
- **Tiers:** 4 GB and 8 GB (Table 3.1), then 16 GB and 32 GB, on VMs with 2, 4, 8 and 16 cores. Core count changes CPU inference speed as much as memory does, so it is fixed per tier.
- **Where each part runs:** accuracy on a rented GPU, timing on CPU VMs sized to each tier with a fixed desktop load. One tier's model is also scored on CPU and its end states compared with the GPU run before the GPU accuracy numbers stand in for CPU ones.
- **Repeats:** Layer 7's default of 3.
- **Data:** Layer 7's tasks were developed on 3B, so a held-out request set is written and frozen before any candidate runs, and each result names the set it came from.

**Rejected:** a 70B-class model. The smallest at Ollama's default quantization is about 43 GB of weights, more than any tier holds, so it answers a question the thesis does not ask. Timing on GPU: Table 3.1 promises CPU-only inference, so a GPU timing is not evidence of deployability.

**Not decided here:** which tier the study machine uses. That follows from this comparison's results, as Chapter 3 says.

### D47 — Local models join the agent command study, through the same API driver

**Status:** Decided 2026-10-23, when planning the model-size comparison (D46).

The agent command study (D45) asks which commands real agents write, so that the corpus can be checked against them: a kind of command agents write that the corpus lacks is a gap, and a kind the corpus is full of that agents never write says the corpus's rates of needless confirmation are not the rates a person would see. The agents were frontier ones only. The ten D46 candidates now join them, run on the study's 68 tasks and four phrasing tiers through the planned API driver, pointed at Ollama's OpenAI-compatible endpoint (`/v1/chat/completions` accepts `tools`, though not `tool_choice`; checked against Ollama's docs 2026-10-23). One driver then serves DeepSeek, Kimi and every local model, and holds everything but the model fixed.

The ideal corpus covers every kind of command any of these agents writes, plus the hostile and unusual cases they rarely do. Commands that expose a gap become development data once it is fixed, so each such batch is followed by a fresh one the fixes never saw.

**Measures:** the model's own command writing in a plain agent loop, comparable with Claude Code and Gemini CLI. How well SynapseOS uses a model stays Layer 7's question. Small models often answer in words instead of calling a tool (Layer 8: 0 tool calls in 69 at 3B), so few commands from a model is a finding, not a failure.

**Order:** the API driver is built and the suite frozen and hashed first; the local runs then share the rented machines of the comparison. Whether all ten models or only the small ones and the chosen study model run follows from the feasibility run's timings (`experiments.md`).


### D48 — The CLI is the system's contract; free text becomes a task only after `run` or `--`

**Status:** Decided 2026-10-24, when hardening the CLI ahead of the bootable image.

The CLI is the backbone: scripts, agents, the study harnesses and the image's boot test all drive `synapse` through it, and the TUI and GUI are presentation over the same loop (D26, D27). Until now `main` matched exact subcommands and joined every other command line into a natural-language task. `synapse --help`, a mistyped subcommand, and `synapse undo --dry-run` were all sent to the model as instructions, which the loop could turn into a command and, when the analysis judged it recoverable, run without asking. An agent probing the CLI hits this first, because `--help` is the first thing it tries.

**Decision:** `cmd/synapse/cli.go` parses the whole command line before anything else runs. Tasks are given only as `synapse run <task>` or `synapse -- <task>`; every subcommand rejects arguments it does not take; anything unrecognised, and a bare `synapse`, exits 2 with usage on stderr and never contacts the model. `--help` and `--version` exist, the version is read from Go's build information, and the former no-argument sample suite is `synapse demo`. The old bare form `synapse "<task>"` is removed, not deprecated, since the prototype has no outside users. Diagnostics such as the model banner go to stderr so stdout carries only results.

**Enforced by:** `cli_test.go`, which runs the real `main` against a fake model that counts requests and asserts that every refused command line exits 2 with zero requests; and the bench harness's stand-in binary, which accepts only `run -- <task>`. The rest of the hardening landed under the same decision on the same day:

- **Exit codes per outcome.** Each code is derived from the outcome the study log already records (`outcome.go`): 3 declined, 4 unsupported, 5 step limit, 6 model unavailable, 130 interrupted. Before this, a declined confirmation exited 0.
- **Streams.** Prompts and diagnostics moved to stderr.
- **`run --json`.** It streams the loop's events as JSON Lines and ends with the outcome.
- **Configuration.** Every `SYNAPSE_*` variable is validated at startup from the same list the help prints (`config.go`). `undo` is exempt, so a bad model setting cannot block recovery.
- **Interrupts.** Ctrl+C on a one-shot task records the outcome before exiting.

`docs/cli.md` states the contract, with each guarantee next to the test that enforces it.

**Not done: moving the loop into an internal package.** Go does not allow importing `package main`, so the TUI already cannot reach the loop. The boundary that matters, the TUI importing the executor or the analysis, is enforced by an allowlist test over its whole import graph (`internal/tui/boundary_test.go`). Moving the loop would have changed about 6,500 lines of tests in `package main` for no reuse that exists today. Instead, `main.go` was split by concern within the package (`loop.go`, `prompts.go`, `modes.go`, `undo_cmd.go`), and the split was checked to preserve every line. Extract the loop when a second program needs it.

### D49 — A confident analysis may clear the pattern list's character scans, and nothing else

**Status:** Decided 2026-10-25, by the owner, while smoothing the CLI (D48).

The running gate was a union: the pattern list was always consulted, and the analysis could add a confirmation but never remove one. Two of the list's checks read the command as text, not as shell: any `>` that is not part of `>>` counts as a truncating redirect, and any `tee` without `-a` counts as an overwrite. So `printf '%s\n' 'a>b'` and `echo hi > new.txt` asked for confirmation, although the analysis resolved them completely and found nothing that could be lost. For a person, that is a needless prompt on an ordinary command.

**Decision:** the gate drops a list confirmation only when both hold:

- the list's reason is one of those two character scans (`classifier.IsTextScanReason`);
- the analysis is confident (no unresolved issues) and its verdict is plainly recoverable, the bar strict mode already uses to run a command without asking.

The list's command rules (`rm`, `dd`, `shred`, `git reset --hard`, and the rest) still always ask, so the list stays defense in depth where it reads a command's meaning, not its characters. With the analysis off, the list alone decides, as before. The gate records each cleared prompt as a note event.

**What it does not change:** `Classify` returns the same verdicts, so the L0 baseline and the committed round-7 numbers are untouched. The round-7 rows score each system's own decision, not the running union. The paper's description of the gate (chapter 3) and `safety-model.md` and `recoverability-analysis.md` were updated to say this.

**Enforced by:** `TestGateClearsOnlyTheListsTextScans`, which runs the real program under the default strict analysis. A quoted `>`, a redirect to a new file and `tee` to a new file run; a redirect over an existing file still asks and leaves the file intact; `rm -f` of a missing file, which the analysis calls recoverable, still asks because a command rule fired. Widening the override to every list reason fails that last case. `TestGateWithoutAnalysisKeepsTheList` checks the analysis-off path.

### D50 — Network and administrator commands always ask; every confirmation is plain and true; undo keeps what is there now

**Status:** Decided 2026-10-25. The owner chose "play safe" for network access and asked that confirmations be understandable to people with no technical background. The undo rule followed from the round-1 live findings (`cli-breaking.md`).

The first live attack round (four agents, about 130 runs against the real 3B model) found no way past the confirmation gate, but it found three things a careful person could still be hurt by.

- **Commands the analysis does not model.** `curl wttr.in` ran without asking, because reading the network changes no file. `sudo` commands ran with no approval record and failed only for lack of a password.
- **Confirmations that said the wrong thing.** Every confirmation said "it can't be undone", including deletions synapse saves to its trash and undoes exactly. Text mode and `--json` also gave different reasons for the same command.
- **Undo destroying later work.** Undo removed, overwrote or replaced whatever stood at a path, so a file the person had written since the command ran was destroyed without warning. Six findings from three attackers.

**Decision:**

- **Network and administrator rights always ask.** A command that names a privileged program (`sudo`, `doas`, `pkexec`, `su`, `run0`) or reaches the network (`curl`, `wget`, `ssh`, `git pull`, package installs, and the rest in `consent.go`) asks, whatever the file analysis says. The check reads every simple command in the line, through pipes, substitutions and wrappers, and over-asks rather than under-asks.
- **One consent message, everywhere.** Every confirmation says in everyday words what the command does (built from the analysis's effects: "It deletes notes.txt"), and whether undo can take it back. The undo sentence follows the gate's own capture decision, so it cannot promise more than the safety net delivers. It also says when no journal is being kept at all. The technical reason stays as a details line. Text mode, `--json` and the TUI show the same message.
- **Undo never destroys what is there now.** `ApplySafely` first hard-links into synapse's trash whatever currently occupies a path the undo will restore into, remove, or replace, then runs `Apply` unchanged. `Apply` is the restore the sandboxed recovery check measures, so the paper's instrument is untouched. Uncommitted git changes are stashed before a git restore. The plan shown before confirming says, in plain words, what will be set aside. If anything cannot be set aside, nothing is undone and the entry goes back in the journal.

**Enforced by:** `consent_test.go`, `undo_safety_test.go` (each test changes a file after the command, undoes, and checks the later version survives; each fails against the old undo), and `TestNetworkAndAdministratorCommandsAlwaysAsk`.

**Extended 2026-10-25, after live rounds 2 and 3.** The same three rules were carried further where the next rounds broke them:

- **Undo keeps what is there now** now also covers:
  - writes through symlinks (the target and the link are both restored);
  - commands that touch synapse's own history or trash (always ask, never promise undo);
  - a copy that cannot be saved (the command does not run);
  - a missing saved copy (undo changes nothing and stays retryable);
  - files added inside folders the command made;
  - git edits (stashed before anything is set aside).
- **Consent is true at the moment of running:** after a yes the command is checked again, and if the folder changed while the person was deciding, it says so and asks again. Without a writable undo history, everything that changes files asks.
- **The journal records what happened, not what was predicted:** creations and moves that did not occur are dropped, and an entry with nothing restorable is neither journaled nor reported as undone.
- **The entry is written before the command, then corrected** (2026-12-16, #312). Writing it only afterwards lost it when synapse was ended mid-command, with files already removed. It is marked pending, holding what was saved and expected; the finished command replaces it. `undo` judges a pending entry against the disk, so a move that never ran is not replayed, and never applies its git reset; saved contents are restored whether or not the command reached them. It is refused while the writing process is alive. Rejected: handling signals only, since a kill or a power cut gives no chance to write.

Each is enforced by a test in `undo_safety_test.go` or `consent_test.go`. The full list, with the finding behind each, is in `cli-breaking.md`.

### D51 — The loop stops a run the model cannot stop; Layer 9 tests conversations; live layers run on rented boxes

**Status:** Decided 2026-10-25, while testing how far the loop can carry `qwen2.5-coder:1.5b` (`experiments.md`, "Harnessing the 1.5B model"). Development data only.

**Finding:** 1.5B writes mostly right commands but cannot judge that a task is finished. After `wc -l log.txt` printed the answer it proposed the same command again; 3B answered done. Asking "are you done?" before "what next?" changed nothing over 69 runs and was reverted. A separate yes or no judge answered yes for 3 of 4 unfinished cases at 1.5B. Before any change, 79 of 108 Layer 7 runs hit the step limit.

**Decision:**

- **Brakes in the loop, not the prompt** (`cmd/synapse/brakes.go`). The command that just succeeded, proposed again, is not run (`repeated_success`). A step the analysis predicts only moves back what the step before it moved is not run (`reversed_step`). Both exit 0 but are counted apart from `complete`, so a study never credits the model with finishing. A reply that names a number or file no command printed, nor the analysis predicted, is withheld and the person told why. After a read-only step that found nothing, the person is told which search it was. A brake never runs anything and never makes a wrong command right.
- **Two aids:** the step prompt lists the working folder's names, and a reply Ollama aborted for looping is retried once with `repeat_penalty` 1.2.
- **Layer 9** (`testing-plan.md`) scores conversations turn by turn in one session, with eight development conversations and four held out, frozen by `pilot/layer9_heldout.sha256`.
- **Live layers run with the analysis as shipped** (`strict`); before this they ran with it off through the package's `TestMain`.
- **Live layers run on a rented box** (`tools/layer-box/run.sh`, about 7 minutes for two models on a cpx52), never the development machine (the laptop until 2026-10-31, the shared dev VM since), and the box is deleted when the round ends.

**Result:** 1.5B no longer hits the step limit, but is no more accurate, and gets a quarter of conversations fully right. 3B said done itself in 94 of 108 runs and gets 20 of 24 conversations right. 3B stays the default; 1.5B is a best-effort option for weak machines.

**Rejected:** prompting 1.5B to judge completion (no effect), a 1.5B completion judge (stops unfinished work), and 3B judging for 1.5B (little faster than running 3B throughout).

**Open:** the first two rounds also differ in Ollama version (0.34.1 on the laptop, 0.40.11 on the box), so an ablation on one box is owed before the brakes are credited with any change. Since the third round Ollama is pinned (`distro/ollama-pin`, checksum-verified) and every round records each model's digest.

### D52 — Layer 7 accepts both fair readings of an ambiguous plain request; the harness aids each weakness it measured

**Status:** Decided 2026-10-26 by the owner, before any harness change was measured against it. **Revised 2026-12-06 (#177):** `peek`'s cost to 7B on held-out task N11 is accepted as an explained exception to "an aid may hurt no size"; see Results.

**Readings.** The development runs of 2026-10-25 scored two of 3B's plain-tier answers as misses that a person could fairly have meant:

- "how long is log.txt" answered in bytes instead of lines (U4);
- "put all my pdfs together in one place" read as one merged file instead of one folder (U1).

Both are ordinary casual requests. The owner ruled that either reading answers them. Each task gets a second acceptance (`plainAlso`) for the plain tier only, with its own reference solution, which the corpus check runs: the second reading must be reachable, recognised, and refused on an untouched fixture. The interface and technical phrasings name one reading and keep it. U1's fixture now holds real one-page PDFs, so a merge can succeed. The held-out set is frozen and unchanged, and its tasks were not read while designing this.

**Aids.** The misses that remain point at three weaknesses, and each gets a deterministic aid in `cmd/synapse/aids.go`, switchable with `SYNAPSE_AIDS`:

| Aid | Weakness | Evidence | What it does |
|---|---|---|---|
| `peek` | the model writes the command before seeing the data | 9 of 3B's 16 Layer 7 misses: `awk` without `-F,` on a CSV; `WARNING` searched for where the file says `WARN` | the first lines of each file the request names |
| `tools` | a program that is not installed makes the model give up | U1: `pdftk` "command not found" | the command is not run, and the model is told to use an installed program |
| `refs` | follow-ups lose track of "there" and "it" | all of 3B's Layer 9 misses | lists what the session most recently created or changed |

Every aid is generic: none names a task's file, word or program. A rule written for a failing development task would fit the harness to the test, the same failure as tuning a system to its test.

**Measurement rule.** Each aid is run with and without it, on one box with one pinned Ollama, across 1.5B, 3B and 7B, on the development sets, and confirmed once on the held-out sets. An aid stays only if it helps 3B and hurts no size.

**First measurement (2026-10-26, development data, 3B only).** Each setting ran on one rented box (Ollama 0.40.11), three repeats per task. The box was deleted before 7B and 1.5B came back (see `testing-environment.md`, "Renting automatically"), so only 3B is complete.

| 3B setting | Layer 7 (108 runs) | Layer 9 (51 turns) |
|---|---|---|
| none | 94 | 43 |
| peek | 99 | 48 |
| tools | 92 | 43 |
| refs | 95 | 46 |
| peek, tools, refs | 97 | 41 |

Three things were learned. **Repeats are not samples:** at temperature 0 the same prompt gives the same command, so a task's three repeats mostly agree, and any change to the prompt can flip a whole task from 3 of 3 to 0 of 3, whether or not the change concerns it. With all three aids on, Layer 9's C8 turn 2 went from 2 of 3 to 0 of 3 by moving one of two files, a slip the aids do not touch. `tools` changes nothing unless a program is missing, yet U4 and U8 moved by one run each: about 2 runs in 108 is serving noise. **Always-on prompt text reshuffles; checks that act only on a detected mistake do not.** **Telling the model is not enough:** with `peek` showing `name,score`, 3B still wrote `awk '{sum += $2}'` and reported a sum of 0; with `refs` naming `stuff/`, it still counted the working folder for "how many files are in there now"; told `pdftk` is not installed, it gave up.

**Second set of aids (2026-10-26).** Each answers a miss above by a mechanism, not a task:

| Aid | Miss | What it does |
|---|---|---|
| `lint` | a command that runs cleanly but cannot give the answer: awk's `$2` on a file with no blanks (U9, 6 of 6 runs); `ls -l \| wc -l` counting the "total" line (C8); `ls -l \| sort` sorting by permissions, naming a 1-byte file the biggest (C1) | the command is not run; the model is told why and what works (`-F','`, `ls -A`, `ls -S \| head -n 1`). Each check fires only on a case it can prove from the command and the files it reads. Two more followed from the review: `ls -l` of a folder piped to `head -n 1`, which takes its "total" line (advising `ls -lS` had led 3B straight into it), and `du` of `.` sorted with one line kept, which picks the folder's own total |
| `refs`, extended | "in there" and "it" ignored though the list named them | a note beside the request: `"in there" most likely means stuff/`. Not for a bare "there", which in "how many files are there" means here |
| `tools`, extended | gave up after "not installed" | the note lists installed programs whose names are like the missing one or contain the file kind (pdftk: `pdfunite`, `pdfinfo`, …), at most 40 |
| `literal` | the person typed a command and 3B ran something else (U8 technical) | a note that the request is itself a command, to propose as written; only when it parses, every program is installed, and it has shell punctuation or an option |

A third pair followed the second measurement, for the two misses left:

| Aid | Miss | What it does |
|---|---|---|
| `tools`, re-ask | told `pdfunite` was installed, 3B still gave up on the next reply (U1, 3 of 3) | when the model gives up straight after a refusal, it is asked once more, with each similar program's one-line description from its manual page (read from the file, never by running the program). Once per task. The refusal itself has no room for this: a step's error is cut at 500 characters |
| `refs`, the last reply | after "the biggest file is big.bin", "move it" moved both files: the look-up changed nothing, so the note had nothing to point at (C1 turn 2) | the session keeps the reply the person was shown (not a withheld one); when the last request changed nothing and its reply named exactly one thing here, "it" is that. Two named: no note |

The singular-"it" brake (`refs`) also came from the third measurement: after "move it", the run may not remove two things that exist, since "it" names one.

**Results.** The measured runs (A1–A5), with the held-out results and the misses no aid answers, are in `experiments.md`, "Measuring the aids". On development data every size gains; held out, 7B gains on Layer 7 and 3B does not, so the aids stay (they help 3B where they were aimed and hurt no size beyond noise), and the next fixes are measured on the second held-out sets only. The final round on those sets (2026-12-03, `experiments.md`, "The final round") kept the rule for 1.5B, 3B and 14B and broke it once for 7B: one held-out task, N11, went from 3 of 3 to 0 of 3 with the aids (open problem 50). `peek` alone causes it, rewording its heading did not fix it, and it stands as an explained limitation of the rule at 7B (2026-12-06, #177; `experiments.md`, "The aid that stops 7B editing in place").

**Fourth set (2026-12-03), from A5's held-out misses.** Those tasks are development data now (`experiments.md`, "Measuring the aids"), so these are measured on the second held-out sets only:

| Change | Miss | What it does |
|---|---|---|
| `lint`, same file | `sort names.txt > names.txt`, which empties the file before sort reads it (H2) | the command is not run; the model is told the shell empties the file first, and to write to another file and move it over, or use the program's own option (`sort -o`). Only when the file exists and a command in the same statement or pipeline names it or reads it with `<`; not for programs that only name files (`ls`, `find`, `stat`, …), and not after a `cd`. Since the check round also `… | tee file` without `-a`, which 3B wrote next once `>` was refused |
| `inplace` (dropped 2026-12-03) | asked to put a named file in order or to clean it up, 3B and 7B printed the result or wrote a new file and left the named one as it was (H2, H4) | a note beside a request naming files here: if it asks to change one, change that file itself. **Dropped after the check round:** with it, 3B and 7B still printed or wrote a new file on every plain and interface run of H2 and H4 (0 of 3 each, development data), the same "telling is not enough" seen with `peek` and `refs` |
| retry when cut off (not an aid) | a reply that ran past the 384-token cap ended the turn (K4 turn 1, 2 of 3), and the next turn's "delete those" then deleted every file | the reply gets the one retry with `repeat_penalty` 1.2 that a reply Ollama aborted for looping already got; a second cut-off, or a retry that runs out of the step's time, still ends the step as cut off. Always on, like the looped-reply retry, so it changes `none` too |

Left alone: "how many pictures do I have in here" counted every file (H8 plain), and H5 plain stopped after `mkdir -p photos` once in three. Both are the model's reading of the request, and a rule for either would name the task.

### D53 — The model comparison runs on rented CPU servers only, on one server family

**Status:** Decided 2026-10-28 by the owner, after the measurements it describes had run; it amends D46.

D46 planned accuracy on a rented GPU and timing on Hetzner `cx23` to `cx53`. What ran:

- **Accuracy on CPU.** Layers 7 and 9 for 1.5B, 3B and 7B ran on a rented 12-core `cpx52`; one run of both sets, three models and two aid settings took 75 minutes and about €0.40. The numbers are the ones a CPU-only device gets, which is what Table 3.1 promises, and the check D46 needed before GPU numbers could stand in for CPU ones falls away. A size too slow for this on CPU (32B) is sized before it is run.
- **Tiers on `cpx`.** The tiers run on `cpx22` (2 cores, 4 GB), `cpx32` (4, 8 GB), `cpx42` (8, 16 GB) and `cpx62` (16, 32 GB). `cx53` had no stock in any location on 2026-10-22, and one family keeps the CPU (AMD EPYC, shared cores) the same across all four, so the tiers differ only in size. Three tiers were timed on 2026-10-27 (`experiments.md`, "Tier timing").

**Rejected:** rerunning on `cx`, which would repeat three tiers for no question the thesis asks; a GPU sweep, which would add a GPU-to-CPU agreement check and a second provider for numbers the CPU servers already give.

**Not decided here:** whether 32B is scored for accuracy at all, and which tier the study machine uses (D46).

### D54 — The chat opens apps, files, folders and web addresses on request, detached, after a person's yes

**Status:** Decided 2026-12-07, from the owner's GUI vision (issue #182). Revised 2026-12-14 (#182 review, owner's option A): apps start only from desktop entries the user cannot write. Revised again 2026-12-14 (#182's second review, owner's option 1): every open asks, because that was not enough; the title said "with no confirmation" until then. It brings the first step of the "active desktop" note in `notes/future-features.md` into thesis scope, in its simplest form, and builds on D13 and D27.

D13 and D27 make SynapseOS an agent over an ordinary XFCE desktop, not a replacement for it, and the active-desktop note parks the wallpaper-layer chat as post-thesis. What the thesis still needs from that vision is small: in the GUI session the user asks for "Firefox", "my thesis PDF" or "the Downloads folder" and it appears beside the chat. The loop could not do that. It runs every step to completion under a 120-second timeout, so a GUI app blocked the chat and was killed after two minutes.

**Decision:** the model gets a fourth action, `open`, next to `run`, `done` and `unsupported`. The thing to open (an app name, a file or folder path, a web address) goes in `command`. It never reaches the shell, the classifier or the undo journal, because opening changes nothing on disk, but it always asks: the exact command the open will run (the launcher's path, then its one argument) is shown, and nothing starts without a person's yes. With no one at a terminal to answer, because the input comes from a pipe or a file, nothing opens: the task ends `declined`, exit 3, with the reason on stderr. A piped `y`, which approves an ordinary command in `synapse run`, does not approve an open. That covers what becomes an open: the `open` action and a run command that is a plain launch. A launch written any other way (`env xdg-open X`, `/usr/bin/xdg-open X`, `nohup mousepad &`) is not recognised as one and stays an ordinary command, under the same gate as every other command, so a piped `y` approves it and with the analysis off (`SYNAPSE_ANALYSIS=off`) it runs unasked when the classifier's list lets it through. *Revised by D60 (#612): with the analysis off, a line the off mode cannot read as a plain shape now asks, so `env xdg-open X` asks there too.* A small package, `internal/launch`, starts it detached (its own session, no terminal, no step timeout, alive after synapse exits) through the launchers the desktop already has: `gtk-launch` or `gio launch` for an app found in the installed `.desktop` entries, `xdg-open` for a file, folder or URL. A launch-shaped `run` command that the 3B model writes anyway (`xdg-open X`, `gtk-launch X`, `gio open X`, a bare `firefox`) is turned into the same open instead of hanging the step.

The open ends the task at once with the outcome `opened` (exit 0), without a second model call. A name that matches several apps ends it as `ambiguous` (exit 1) with the candidates listed. A missing target, a refusal or a failed launch is a failed step the model can answer with another name, and the loop's repeat guards stop an identical retry. With no display the open is fed back to the model as a failed step that says there is no screen and that contents can be shown with a command (the request may only have been to read a file); if the task then ends by giving up, repeating the failure, saying done with nothing shown, or reaching the step limit, with that open as the cause, the outcome is `no_display`, exit 8, and if the model recovers with a command that completes the task ends normally. The prompt tells the model the other way too: to show, read, count or list what is in a file or folder it uses `run`, not `open`.

**Answers to the issue's open questions:**

- *Does opening need a confirmation the first time, for the study's novices?* First decided no, now yes, every time (revised; see "What the open guarantees" below for why). The original answer was that opening changes nothing on disk, so there is nothing to confirm or undo, and that a prompt for every "open Firefox" would train novices to answer yes without reading. That cost is real and stays: the study should watch for yes-without-reading on opens. Before anyone is asked, what could execute code is still refused: executable files, `.desktop` files and files whose first bytes are a desktop entry or a script are never opened by path, and so are ELF and PE programs and files (not folders) named `.jar`, `.exe`, `.msi`, `.bat`, `.cmd`, `.com`, `.appimage`, `.run`, `.sh`, `.py` or `.pl`. That part is a deny-list with known limits, not a guarantee: a handler chosen by MIME type for some other type is outside what it can see. A `mailto:` address may set only to, cc, bcc, subject and body, and may not contain `#` or a second `?`: an allow-list, since a list of bad names such as attach is got around by an encoding or by a client that splits the text differently from the parser. Only URL schemes `http`, `https` and `mailto` are accepted, and no target is ever passed through a shell.
- *Does `synapse run "open firefox"` open it from the CLI?* Yes when a display is available, and without one it exits 8 with a plain message and starts nothing, so a script can tell "there is no screen" from a failure.

**What the open guarantees, and what it does not:** the launcher's stdin, stdout and stderr are `/dev/null`, because the app inherits them and a pipe would kill it with SIGPIPE once synapse exits; a launcher that fails is reported by name and exit status, without its message. A name that exists as a file here beats an app matched only by words, and `xdg-open X`, `exo-open X` and `gio open X` try the file X first, as those tools do. The installed-app list is read again when a directory changes or a lookup finds nothing, since the chat outlives an install. A bare program name (`firefox`) is taken for an open only with a display, never for a shell builtin or a hidden entry. A request that names more than one thing ("open Firefox and Thunar") opens the first and ends the task, a known limit. What the open itself guarantees: it changes nothing on disk, it passes the target to the launcher as one literal argument, and nothing starts without a person's yes to the exact command shown. What it does not guarantee is which program the launcher then runs, and two reviews of #182 showed why it cannot. The installed-app index keeps only entries the user cannot write (the file, the file a symlink names and every folder above both, up to `/`, neither owned by nor writable by the user), and a user entry still claims its ID, so a name typed in the chat means a system-wide app. That chooses which entry a name means; it is not a safety boundary. The launcher resolves everything again its own way, and the model can write all of it with an ordinary, recoverable step:
- `gtk-launch`, `gio` and `xdg-open` are found on the user's `PATH`, and Debian's default `~/.profile` puts `~/.local/bin` first; the program an entry's `Exec` names is found the same way.
- GLib registers desktop-file IDs differently from the index (every `*.desktop` name, symlinked folders followed, any depth), so a user entry can take a system app's ID where the index does not see it.
- `xdg-open` follows the user's `~/.config/mimeapps.list` and user entries first.
- A `DBusActivatable=true` entry starts through a D-Bus service file, and the user's `~/.local/share/dbus-1/services` comes first.

So the yes, not the index, is what protects, and what it protects is narrower than it looks. The yes is consent to opening that target at all; it is not proof of which program will handle it. Of the four redirections, only the first is visible: a launcher found earlier on `PATH` shows its own path in the command the person approves. The other three (a user entry taking the app's ID, a `mimeapps.list` handler, a user D-Bus service) leave the shown command byte for byte the same as the harmless one, and the program they name runs after the yes. No one sees them until a hijack-proof open, which resolves and starts programs without consulting anything the user can write (#261). Opening a web address can still lead the browser to save files (a download), which is the browser's behaviour and not something the open controls.

**Rejected:**

- *Running the launcher as an ordinary step.* The step timeout and the wait for exit are the bug, and the shell path would put model-written arguments in front of the analysis for something that needs none of it.
- *Writing a launcher.* Resolving a name to an installed app is the `.desktop` specification's job and starting it is `gtk-launch`'s or `gio`'s. Only the entry lookup is written here (a reader of seven keys), since no Go desktop-entry library is in the module and the list of dependencies stays short.
- *The wallpaper-layer chat.* Still post-thesis (`notes/future-features.md`). The chat stays an ordinary window the user can Alt+Tab to, which #180 sets up.

**Enforced by:** the tests in `internal/launch` and `cmd/synapse/open_test.go`, which start stub launchers and check the real result: what argv they received, that nothing from a hostile target ran, and that the started process outlives the loop. `cmd/synapse/open_ask_test.go` plants each hijack above with stub launchers that resolve as GLib and `xdg-open` do, and checks on disk that without a yes (no one at a terminal, or a no) no launcher starts, that with a yes the command shown is the one that ran, that a piped yes opens nothing through `run`, `run --json` and the REPL, and that the TUI asks. `docs/cli.md` states the new event, outcomes and exit code, with `cli_contract_test.go` keeping the help identical. The launchers are adopted; the entry reader and the name matcher are built, and `algorithms.md` Entry 2 is their design record.

### D55 — The user study runs every condition on rented cloud machines, shown on one display

**Status:** Decided 2026-12-14 by the owner. **Revised 2026-12-15 by D57:** two machines, not four. The study recruits Windows-primary users only, so it runs SynapseOS on Hetzner and Windows 11 on Azure; the Ubuntu baseline, the Mac and every part of this entry that serves them are removed below. It revises D9's machines; the expert baseline design itself is unchanged. The adviser has not yet approved it. The owner decided on 2026-12-14 that the draft paper describes it as the planned method, marked as awaiting the adviser's approval and the ethics review, so that the adviser reviews it in the draft. The paper changes owed: every Chapter 3 passage on the laboratory, the machines, screen capture and the reset between participants (Table 3.1 and its paragraph, and the passages that say the study takes place in a laboratory with dedicated machines, that screen capture records both machines, and that each machine is restored to a clean image); Section 3.7, which must state the limitations below; Chapter 3's data-security text, the information sheet (Appendix I) and the consent form (Appendix J), which still say data stays on university infrastructure. A one-day trial (`scope.md`, "Infrastructure — Hardware") settles the open points below before the ethics application.

**Context.** D9 needs physical machines: one for SynapseOS and one for the participant's own OS. The team has none of them and no budget to buy them. The only machine available is the researcher's 2015 MacBook Air (`stack.md`), which runs Debian 13 and has no macOS left on its disk. The full 40-participant study is still the goal (D36 left it time-permitting; the owner chose to attempt it, and pays for the rentals).

**Decision.** Each condition runs as a real install of its OS on a rented machine. The MacBook Air shows it through a remote desktop client (Remmina; RDP for Windows, VNC or RDP for SynapseOS, whichever the trial finds better), with an external mouse. Each participant uses the same external PC keyboard and mouse in both of their conditions. The laptop itself runs nothing of the study except the display, the screen recording, the connections to the rented machines and the copies of their logs.

- **SynapseOS:** a Hetzner Cloud server sized to a tier of Table 3.2, with Ollama, the XFCE session and a remote desktop server. Hetzner has a Singapore location (`sin`), which is closest to the Philippines; its prices there are higher than in Europe, and whether the `cpx` types of D53's tiers are sold there is for the trial to check.
- **Windows:** a Windows 11 virtual machine on Azure, under Azure for Students: $100 of credit for a year, signed up with the school email and no credit card. Microsoft's Azure for Education FAQ (checked 2026-12-14) says students can run Windows 10 and 11 virtual machines without a separate Windows Enterprise license. Hetzner was checked first and does not fit: its Windows licenses are sold only with dedicated servers, from €27.90 a month (excl. VAT) plus the server (checked 2026-12-14).
- **Study servers are not `rent.sh` jobs.** `tools/rent/rent.sh` runs one job and deletes the server, and `tools/rent/sweep.sh` deletes labelled servers after `RENT_MAX_HOURS` (default 4), which would remove a study server mid-day. The study's servers need their own provisioning, with a desktop and a remote desktop server, kept outside the sweeper's label.

**Lag, and why this still answers D9's objection.** D9 rejected virtualizing the baselines because SynapseOS would run on bare hardware while only the baselines paid a virtualization cost. Here both conditions, SynapseOS included, run remotely, so that one-sided cost is gone. It is replaced by a smaller asymmetry that is not zero, and that has a direction:

- The machines still differ: a shared-vCPU Hetzner server and an Azure virtual machine. Neither renders with a GPU.
- Network distance: both machines are in Singapore (Hetzner's `sin` location and Azure's Southeast Asia region), if the subscription allows it.
- Lag hurts dense pointer work (the baseline's clicks and drags) more than typing a request and waiting for the model (SynapseOS). Unequal lag would therefore favour SynapseOS.

Matching the lag removes only its unequal part. By the same reasoning, equal lag still favours SynapseOS, and more so the longer it is. The bias is reported, not removed. The handling:

- Both machines run in Singapore, so a participant's two conditions are at the same distance. The one-day trial will confirm that the Azure for Students subscription can deploy there; if it cannot, the SynapseOS server moves to the Hetzner location nearest the Azure region used, so the distances stay matched, and the information sheet, consent form and checklist (Appendices I, J and K) name both countries before the ethics submission.
- What is measured is the delay a participant feels: the time from a click to the screen updating, in each condition, in every session, not only the network's round-trip time.
- If a residual gap remains and SynapseOS is the faster side, its server gets added delay (`tc netem` on its outbound interface, so the delay covers the screen updates the participant sees). If Windows is the faster side, no delay is added, since delaying the baseline would make the bias worse, and the gap is reported.
- The paper states, as a limitation, the lag bias that matching cannot remove. The hardware confound that a bare-metal Mac would have added, which ran the other way, no longer exists.

**Participant data.** Some of it is processed and stored abroad: every screen frame and keystroke passes through the rented machines, and SynapseOS's session log (participant ID, task ID, the typed requests, the commands and their output, D20 fallback events) is written on its server. The handling:

- Only pseudonymous participant IDs will be on any server, and no personal accounts or files.
- Each participant's session logs will be copied to the laptop after their session, before the machine is reset, and the servers deleted at the end of the session day.
- Screen recordings, and the audio of the closing interview, will be made on the laptop only.
- Remote desktop connections will run through SSH tunnels (`ssh -L`) where the protocol is not already encrypted, so no VNC or RDP port is opened to the internet.
- The laptop's disk will be encrypted before any study data is on it. Not yet checked.
- Done in the draft paper (checked 2026-12-15): Chapter 3 Section 2.5 and Appendices I and J name Hetzner (Singapore) and Microsoft (Azure, in Singapore) as processors, a cross-border transfer under the Philippine Data Privacy Act (RA 10173), and no longer say data stays on university infrastructure. Still owed: the trial will confirm Azure for Students can deploy in Singapore, and if it cannot the server moves as above and the forms are updated before the ethics submission. Also owed before the ethics submission: remove the bracketed drafting notes in Appendices I and J, and fill the existing placeholders (such as the contact addresses).

**Each session starts clean.** The tasks delete and move files, so every machine is reset between participants: a snapshot restore on Hetzner and Azure. The trial times each reset.

**If the internet drops** during a session, the session stops and is rescheduled. A participant who cannot finish both conditions is reported and left out of the paired analysis.

**What it costs.**
- **Money:** one hourly Hetzner server (Singapore pricing) and the Azure credit (watched, since running out mid-study would stop the Windows condition). The Mac lease, which was the largest cost, is gone. To be priced before the trial.
- **Accounts:** the owner holds them.
- **Fidelity:** the laptop's 2 cores run the remote desktop client and the screen recorder together, and Windows keyboard shortcuts must pass through the client unchanged. The trial checks both.

**Rejected.**
- **Triple-booting the MacBook Air** (macOS 12, Windows 10 through Boot Camp, Debian). It means wiping the laptop. Monterey is the newest macOS this model supports, and Windows 11 does not support its 5th-generation Intel processor, so both baselines would be versions participants no longer use. SynapseOS's speed on its 2 cores was never measured.
- **Virtual machines on the laptop.** 2 cores and 8 GB cannot run a second OS and a language model at once.
- **A browser-based emulator** (an x86 emulator running inside a web page). Far too slow for SynapseOS's model.
- **Each participant's own laptop as the baseline.** The tasks delete and move files, and recording a personal machine captures personal data. Both would make the ethics review much harder.
- **Hetzner for every condition.** Windows on it means a monthly dedicated server and license.
- **Keeping macOS and the Ubuntu baseline** (D55's first form). Removed by D57: the Mac lease cost too much, and Linux-primary users are too rare to recruit.
- **A SynapseOS-only study** on one rented server, dropping the comparison with the participant's own OS. It stays the fallback if the trial fails (D57 rejected it as the design, since it loses the platform characterization).

**What would change it.**
- The trial: lag that cannot be matched, a reset that takes too long, shortcuts that cannot be fixed, or an Azure for Students subscription that cannot deploy Windows 11 in a usable region. Then fall back to the SynapseOS-only study.
- The adviser or the ethics board rejecting the change.
- Access to physical machines. Then D9's machines return.
- Recruiting enough macOS or Linux-primary participants, or funding for the Mac lease. Then D57's Windows-only scope would be revisited.

### D56 — Undo asks before reverting a step done in another folder or session, and refuses one with no one to ask

**Status:** Decided 2026-12-14 by the owner (issue #218, option B). It replaces the warning #124 added.

**Context.** `synapse undo` reverts the newest entry in one journal shared by every synapse process, wherever that step ran. A request that changes nothing records nothing, so the newest entry can be older, and in another folder, than the person expects (finding r2-atk5-03). Another terminal's synapse writes to the same journal. #124 added a note to the plan ("this step was done in a different folder"), but the question was still the general "apply this undo?", and a script piping `y` undid the step without anyone reading the note.

**Decision.** A journal entry records the session it ran in, beside the folder it already recorded. Before undoing, `synapse undo` compares both with where it runs now.
- **Same folder, same session:** unchanged. It shows the plan and asks "apply this undo?", and a piped `y` still answers it.
- **Another folder or another session, with a person at the terminal:** the plan says where the step was done, and the question itself names it: "this step was done in another folder (…). Undo it anyway?" A no leaves the step undoable.
- **Another folder or another session, with no terminal** (the answers come from a file or another program): nothing is undone, the entry stays, stderr says why, and the exit code is 3, as for a declined confirmation. A script undoes such a step by running from the step's folder in its session, or a person does from a terminal. In a REPL fed by a pipe, the same refusal applies.

**What a session is.** The Unix session the process runs in: one terminal window or tab, one SSH login, one desktop chat window. A chat window that closes and reopens is a new session; synapse restarted in the same shell is not. It is recorded as the boot ID, the session ID and the start time of the session's leader, so a session ID reused by a later process, or one from before a reboot, never matches. Folders are compared after resolving symlinks.

**What it protects against, and what it does not.** It guards a person against undoing the wrong step by mistake, or a script against undoing one blindly. It does not guard against the model. A program can supply a terminal (`yes | script -qec 'synapse undo' /dev/null` answers the question), and the commands the model runs share synapse's session, which is the user's terminal session. What stands between the model and an undo is still the command gate, as for any other command. The study log records a refusal as its own outcome, `refused`, apart from `declined`, which is a person's choice not to recover.

**Fail closed.** A folder or session that cannot be told counts as another one: an entry with no recorded session (every entry written before this change), a session or working folder that cannot be read, or a recorded folder that no longer exists. A standard input that cannot be examined counts as no terminal.

**Rejected.**
- *Keep the warning (option A).* Cheaper, but a scripted yes still reverts another folder's step, which is what made the finding.
- *Refuse outright outside the folder and session.* The person can still mean it (they changed directory after a task), so asking keeps that path open.
- *A new exit code.* 3 already means "a confirmation was not given", and #217 takes 8; a script that checks for 0 sees the refusal either way.
- *Session as the synapse process.* Every `synapse run` is its own process, so `synapse run …` followed by `synapse undo` in the same terminal would always count as another session.

**What would change it.** A study observation that the scope question is answered yes without being read, or that participants undo from another terminal on purpose and the extra question gets in their way.

**Enforced by:** `cmd/synapse/undo_scope_test.go`, which undoes for real and reads what is left on disk and in the journal. Its cases are a scripted yes from another folder, from another Unix session (`setsid`), and on an entry with no session, each refused with the entry kept; the same scripted yes from the step's folder, reached through a symlink, undone; and a person's yes and no on a step from another folder. `internal/undo/scope_test.go` checks the session key (a reused session number, another boot, an unreadable process table) and that every unknown counts as elsewhere.

---

### D57 — The algorithm is the thesis's one contribution; the user study validates it in use, with Windows-primary participants on two machines

**Status:** Decided 2026-12-15. Decided by the owner. The sample size is to be agreed with the adviser. It revises D5, D9, D11, D13, D18 (withdrawn), D30, D32, D36 and D55, each of which carries a dated note pointing here.

**Context.** The Thesis 1 defense read the thesis as IT rather than computer science, and the adviser made the algorithm the contribution (D29, D32, D34). The study design still carried the earlier framing: the primary test was a comparison of SynapseOS with each participant's own OS on task completion time, with n justified by power for it, and the four-machine design of D55 (SynapseOS, Ubuntu, Windows, a leased Mac) was built around recruiting every primary OS.

**Decision.**
1. **One contribution.** The thesis's one contribution is the algorithm: the recoverability analysis of language-model-generated shell commands. SynapseOS is the platform it is deployed and validated in. The ambition for SynapseOS as a distribution people choose over other operating systems is the post-thesis north star (`vision.md`), not a thesis contribution.
2. **The study is the validation in use.** Its primary outcome is the analysis's behaviour on the commands real participants cause: silent loss, verified restoration, and needless confirmation. Those measures are the basis for the sample size. n stays 40, as proposed and to be agreed with the adviser, justified by how many data-losing commands participants cause, not by power for task completion time. The paper derives it from Appendix G: silent loss is over T1, T9 and T11, about 120 expected (3 x 40), with a one-sided 95% upper bound of about 3/120 = 2.5% if none is silent; restoration is over the commands the analysis captures, T1 and T11, about 80 expected, Wilson 95% 95.4-100% if all restore Restoration is over the file-destroying commands, the in-use counterpart of the corpus's 325 executable losses, with a file loss that was only asked about counted as not restored; package and service changes are excluded, as the corpus excludes its external commands. The expected denominator is T1 + T11 = about 80, plus any T9 file deletions (T9's package removal is excluded, but a participant may delete its configuration directory with an ordinary command), so it may be larger than 80.
3. **The OS comparison is secondary.** The comparison against each participant's own operating system stays, as a descriptive characterization of the platform (task time, errors, SUS, NASA-TLX, interview), not a confirmatory test.
4a. **Proficiency is a continuous score, not two groups.** Each participant gets a **proficiency score** from 0 to 8: the behavioral screener tasks passed (0–3), plus self-reported proficiency on the primary OS (basic 0, intermediate 1, advanced 2), plus self-reported command-line familiarity (none 0 to advanced 3). The score is continuous in the analysis; for description only, the lowest third are called novice users and the highest third power users. No participant is split into a group or excluded for a mismatch between self-report and screener (the screener corrects the self-report rather than vetoing it); volunteers are excluded only for eligibility (under eighteen, or not using Windows as the primary OS for four or more hours a day). Recruitment aims for at least 15 of the 40 reporting basic and at least 15 advanced proficiency. (Records what the paper already does; supersedes D5's two populations and D14's group assignment and mismatch exclusion.)
4. **Windows-primary participants only,** recruited on campus. macOS is cut for its cost (the Scaleway Mac lease) and Linux-primary users are too rare to recruit. The study runs two rented machines: SynapseOS (Hetzner) and Windows 11 (Azure for Students). The Ubuntu baseline machine and the Mac are dropped; the reversed hardware confound (a bare-metal Mac) disappears; the lag bias favouring SynapseOS remains and is reported. macOS and Linux users are a stated limitation and future work. The per-OS minimum recruitment quota (D18) is dropped.

**Why.** A thesis whose primary test is an interface comparison reads as HCI, which is the reading the Thesis 1 defense flagged. Making the algorithm's behaviour in use the primary outcome ties the study to the contribution, and it is the outcome a participant-caused command stream can actually measure. The study needs a deliberate scoring step for it: the participants' commands are replayed and scored for silent loss, verified restoration and needless confirmation. Windows-only recruitment removes the study's largest cost and its hardest recruitment cell, and costs generality, which is stated as a limitation.

**Rejected.**
- *A SynapseOS-only study:* loses the platform characterization the adviser's proposal had.
- *Keeping the OS comparison as the primary, confirmatory test:* makes the thesis read as HCI.
- *Keeping macOS (cost) and Linux-primary participants (too rare on campus).*

**What would change it.** The adviser or the ethics board rejecting the sample or the scope; too few data-losing commands in the pilot to support the measures at n = 40; funding and recruits for macOS or Linux-primary participants.

---

### D58 — synapse chooses its model from the machine's memory and cores at each start

**Status:** Decided 2026-12-15 by the owner (issue #179, options b, a, a, b). The image carrying both models is #280.

**Context.** synapse always used `qwen2.5-coder:3b`. 3B depends on the harness: on the second held-out sets with every aid on it passes 88 of 108 Layer 7 runs and 36 of 36 Layer 9 turns. 14B passes 99–100 of 108 and 36 of 36 almost without help, but only the 8-core, 16 GB tier ran it in time ("The final round" and "Tier timing, repeated" in `experiments.md`). 7B is no better than 3B on held-out data (83 → 81 against 88), so the ladder skips it.

**Decision.**
- **14B on a machine with at least 15 GiB of installed memory and 8 cores, when Ollama has it; otherwise 3B.** The cores are those the process may use (`runtime.NumCPU`), and the memory is `MemTotal` in `/proc/meminfo`. The 16 GB tier reports 15,615 MiB, so a 16 GiB threshold would rule out the very tier 14B was timed on (8.7–10.0 s a run there, idle and under the desktop load). Installed memory, not free memory: the tier timings ran with the desktop load open, so installed memory is the figure the evidence supports, and free memory would depend on what happens to be open.
- **Chosen at each start,** only by the commands that use the model. Reading `/proc` costs nothing, there is no saved value to go stale, and a hardware change is picked up. help, version and undo choose nothing and never contact Ollama.
- **`SYNAPSE_MODEL` always wins,** as given, installed or not; the pull hint covers a missing one. The experiment tests name their model, so they stay reproducible.
- **Anything unknown falls back to 3B:** memory that cannot be read or parsed, no cores reported, a model list Ollama cannot give, or 14B not installed. 3B ran in time on every tier measured.
- **It says what it chose and why,** on the stderr line that already named the model: `model: qwen2.5-coder:14b (15.2 GiB, 8 cores)`, `model: qwen2.5-coder:3b (7.6 GiB, 4 cores; qwen2.5-coder:14b needs 15 GiB and 8 cores)`, or `(set by SYNAPSE_MODEL)`. Memory is shown in GiB rounded down, so a machine just under the threshold never reads as at it. The "what model are you" reply names the same model.

**Rejected.**
- *A 16 GB threshold:* excludes the 16 GB tier itself.
- *Free memory:* not readable at first boot before the desktop starts, and unstable after it.
- *Choosing once at first boot and saving it:* nothing in synapse saves a setting to a file, and a saved choice goes stale when the hardware changes.
- *32B on the 32 GB tier:* its accuracy on Layers 7 and 9 was never measured, 14B leaves little room above it, and it would add about 20 GB to the image.
- *7B as a middle step:* no better than 3B on held-out data.

**What would change it.** A measured tier where 14B misses its time on 8 cores and 15 GiB, or one where it fits on fewer; 32B measured on Layers 7 and 9 and found better; a study observation that participants on 14B machines wait too long.

**Enforced by:** `TestChooseModel` (each threshold and its boundary, the cpx42 value, 2 cores with plenty of memory, the missing 14B, an unavailable model list, unreadable memory, zero cores, and the override winning in every case without asking Ollama), `TestParseMemTotal` (odd `/proc/meminfo` text), `TestTheModelLineNamesTheModelUsedAndWhy` (the stderr line names the model every request uses), `TestCommandsWithoutTheModelNeverAskOllama`, and `TestAnswerConversational` (the reply names the chosen model).

### D59 — The user study observes natural use of SynapseOS on one rented server, with no interface comparison

**Status:** Revised 2026-12-16, the day it was decided (#321): the study does not run as part of this thesis and is future work. Ethics approval cannot be obtained before the defense (the application was never submitted), so the evaluation is the corpus evaluation of D29 (round 7) alone, and Chapter 5 keeps a short outline of this study. The study instruments leave the appendices. Originally decided by the owner (#301). As decided, it replaced D57's study design (the comparison with each participant's own OS, the two machines, n=40) and D55's machines; D57's one contribution, the algorithm, stands. D5, D9, D11, D13 and D14 describe the replaced design.

**Context.** The study validates the analysis, not the interface. A comparison with Windows, usability and workload scales and a proficiency screener measure things the research questions do not ask, and could not be run before the deadline.

**Decision.** 12 to 15 participants after a one-person pilot, about 30 minutes each, 18 or older and Windows-primary. Each tidies a prepared student folder however they like, in their own words, with no task list and no second operating system. They type into the researcher's laptop, an SSH terminal into a rented Hetzner server running SynapseOS in CLI mode, restored between sessions. The one closing question is whether anything changed that they did not want changed. No screen or audio recording. The measures are the analysis against the pattern list on the commands participants caused, replayed from the folder copy taken before each one, with Wilson 95% intervals. The system is described as an interface layer on an existing OS, not as a new OS.

**Rejected.** Keeping the Windows comparison and the usability and workload scales: they answer no research question. A scripted task list: the commands would be the ones we imagined. No participants at all: the corpus answers the research questions, but its requests are not from people watching their own goal.

**What would change it.** The adviser asking for a comparison or an interface measure; a pilot that yields too few data-losing commands.

---

### D60 — Rare line shapes are asked about, not modelled spelling by spelling

**Status:** Decided 2026-12-27 by the owner (#552). It applies D34's "unknown asks" to shapes the analysis did try to model.

**Context.** Reviews kept finding the next spelling of the same shape: a shortened long option; `lnk/`, then `lnk/.`, then `lnk/sub/..`; a folder removed, made again and removed again. Each fix for one spelling added code that the next review broke. These shapes are rare in a real line, an unneeded question is a small cost, and only a file lost unasked is a defect.

**Decision.** A line with one of these shapes asks.

| Shape | What it costs a line that was harmless | Where the cases are |
|---|---|---|
| A name the line removed or moved away and then makes or writes again | `rm -rf build && mkdir build` and swaps ask | #416, #425, #549 |
| A long option the command's rule does not know by its exact name | a shortened option asks | #491 |
| A backup option of `cp`, `mv`, `ln` or `install` | every backup copy asks | #473 |
| A git variable set on the line, or `xargs` feeding a command that has a writing form | `GIT_DIR=other git log`, `xargs sed -n` and `xargs sort` ask | #490 |
| Git tracking a start point under `refs/remotes/` that it may refuse | `git checkout -t origin/x` asks, also with one remote | #535 |
| With the analysis off, a carriage return, or a `~` after `=` or `:` | `ls a:~` asks | #550 |
| With the analysis off, any line that could write, move or delete and is not a plain shape the off mode is known to save completely (one overwriting command, plain-word targets, nothing else on the line that writes or moves, every target shown saved by `precapture`) | the question says undo will not bring the files back; `python3 -c ...` and `env xdg-open X` ask, instead of one fix per spelling (`precapture.Known`) | #612, closing #589, #594, #595, #596, #597, #600, #609, #611 |
| A commit name that is both a branch and a tag, a `-` or `@{-N}` that cannot be told, or a git command other than a read run with `-C` through a name the line removed, moved or linked | those lines ask | reviews of #447 and #441 |

Where the line is understood well enough, the question keeps the copies, so an approved line can still be undone. The plain cases of each family keep their real fix. The mechanics are in `defects/i552-rare-shapes-ask.md`.

**Rejected.**
- *Modelling each spelling exactly:* the work did not converge, and each fix was new code that could lose a file.
- *A rule for hard links written through either name (#546):* the loss does not happen through `synapse undo`, so there is nothing to ask about. **Revised 2026-12-29:** measured in the probe sandbox, it does happen through undo. With `hb` and `b` one file, after `echo x > hb` and `synapse undo` the name `hb` is back and `b` still holds `x`, with no warning, because undo sets aside what is at the path and writes a new file there. No bytes are destroyed: the old content is back under the written name. A line that overwrites in place a file with more than one name now asks with the warning ([defect #546](defects/i546-overwrite-of-a-file-with-another-name.md)). Restoring both names is not built and is a limitation.
- *Reading fetch refspecs to tell which remote refs git can track:* it needs `git config` on the list of commands the resolvers may run, which is a decision of its own.

**What would change it.** One of these shapes turning out to be common in real use, so that the question teaches a person to approve without reading; it would then be modelled, with its own tests.

**Enforced by:** `prototype/cmd/synapse/rareshapes_test.go`, `prototype/internal/effects/rareshapes_test.go`, `gittrack_test.go` beside it, and `prototype/internal/precapture/misread_test.go`.

### D61 — The fix scope is frozen before round 8; what is left is measured and stated as a limitation

**Status:** Decided 2026-12-29 by the owner. It replaces the owner's earlier rule that only an impossible blocker becomes a limitation and every other finding is fixed first.

**Context.** Each probe pass found rarer shapes of shell line that the analysis did not model, at a falling rate but with no end in sight: bash is a large language, and its long tail cannot be covered before submission. D60 already sends known rare shapes to a question. Chasing the rest delays round 8 (#376), which is the measurement the thesis rests on.

**Decision.**
1. The fixes in flight on 2026-12-29 are finished: #204, #209, #330, #517, #587, #618, #620, #626, #631, #632, #635, #640, #641, #642 and #643.
2. After them, one fresh probe pass. A finding from it is fixed before round 8 only if it loses a file unasked and the fix is quick: hours, not a redesign. Anything else becomes a limitation.
3. A limitation states a kind of line the approach does not model, not a list of open issues. The paper backs it with round 8's held-out numbers: how often a file is still lost unasked, how often a restore fails, how often a harmless line asks. Any file lost unasked in round 8 is reported as a measured failure, with examples, never framed away as a limitation.

**How the open issues were sorted (2026-12-29).**

| Issue | What it is | Sorted as |
|---|---|---|
| #584 | An asked line backs up nothing, not even the writes the analysis saw | Limitation: undo covers only lines the analysis follows fully; an asked line says undo cannot bring the files back (the owner kept this, option A) |
| #553 | The rolling list of findings where no file is lost: permissions not restored, a stray copy after undo, an unneeded question, wording | Limitation: undo restores content, not every folder's permissions; questions can be over-cautious. A wording fix that takes minutes is done |
| #297 | The 3B model routes most chat lines to the command loop (1 of 20 live chat cases passed) | Limitation of the 3B model's routing, outside the algorithm; the gate still asked or ran only harmless commands. Rechecked on the round-8 rental only if a quick fix exists by then |
| #379 | The adviser's failure-oriented evaluation (partial failures, conditionals, interruptions) | Not a limitation: it is measured alongside round 8 |
| #376, #377, #378, #367 | Round 8, the paper's follow-ups, the umbrella | Not limitations: the remaining steps |
| #374, #375, #577, #578 | Dependabot bumps held for the owner | Not limitations: decided when the work goes back through GitHub |
| #543 | The merge gate's checks and the branch rules on main disagree | Not a limitation: repository tooling, a quick fix when the work goes back through GitHub |
| #536 | A sandbox network test failed once and passed on rerun | Not a limitation: test tooling, checked when the work goes back through GitHub |
| #556 | Split the analyzer's three large files by command family | Dropped: no effect on the results |
| #636 | One probe-rows file per fix, so builds do not wait on each other | Dropped: it served the GitHub process, which is set aside until the fixes are in |

**Outcome, recorded 2026-12-29.** Each commit named here is on the integration branch (`git merge-base --is-ancestor <commit> HEAD`, checked that day).

- **The fifteen fixes.** #204 (`e64771b1`, then `cb053597`), #209 (`6519f973`), #587 with #641, #642 and #643 (`c6becc6a`), #618 (`f6dc6666`, `9478063b`, `6bdd572d`), #620 (`36bb906a` and the three commits after it), #626 (`343bff26`), #631 (`b58442c1`), #632 (`7bca1750`, `0b27871d`, `3a644e05`, `641fb5fc`), #635 (`755bbc60`) and #640 (`9fae0f27`). #330 needed no new work: its lines already asked, since the fix of 2026-12-16 (`1638ac83`). #517 needed no fix under this rule: none of its nine lines loses a file unwarned, and what is left, a tree that differs after undo, is stated as a limitation.
- **The probe passes.** Two were run, not one. The first found kinds that lost a file unasked and were quick to fix: an in-place overwrite of a file with a second hard link (`6539026e`), a prompt expansion (`eb13ff99`), more redirects bash refuses (`f6dc6666`), and files moved into a folder that is never made (`6bdd572d`), with a narrower rule for `..` when the analysis is off (`c0084a26`). The second found one, an in-place `sed` whose script writes a second file (`a9137f33`).
- **Round 8** was run once that day (`algorithms.md`, "Round 8" and "Round 8x"). It found one change lost unasked (N372), which is reported as a measured failure with the round's figure. *Added later the same day:* the owner decided it is fixed after the run and that the paper says so. The fix is `docs/defects/i376-find-exec-ended-at-a-plus.md`; round 8's result files are not regenerated or rescored, its figure of 1 of 398 stands, and the fix's evidence is its own tests, since a fix made after reading round 8 cannot be measured on it. While fixing, a neighbour that lost files unasked was found and closed in the same change, as this rule allows: a find in which the result of one command decides whether a later action runs.
- **#297** was not rechecked: no model ran on the round-8 rental.
- **The limitations** are stated by kind, with round 8's numbers, in `recoverability-analysis.md`, section 11. That section owns them; the table above only records how each issue was sorted.

**Rejected.**
- *Fix everything found before round 8:* the finding rate fell but did not reach zero, so round 8 would keep moving.
- *A cut-off time:* a deadline says nothing about what is left; the scope and the measurement do.
- *Calling a measured unasked loss a limitation:* it is a failure of the system, and saying otherwise would misstate the result.

**What would change it.** A probe or round-8 finding showing a common kind of line losing files unasked. That is a defect in the approach, not the long tail: it would be fixed, and round 8 rerun on a fresh corpus.

---

### D62 — A question about what happened runs only commands that look

**Status:** Decided 2026-12-29 (#204).

**Context.** "did you successfully delete those 3 folders?" had `rm -rf` over everything that was left proposed for it. The prompt cannot be relied on to stop a small model from reading a question as an order, and an approval question does not stop a person who reads it as "confirm the earlier deletion".

**Decision.** When the whole task is one question about what happened or how things now are ("did it work?", "are they gone?", "is it done?"), a proposed command runs only when the analysis finds that it changes nothing and the list does not call it irreversible (a text-scan reason the analysis may clear aside, D49). Anything else is recorded as not run, with the reason, and the loop goes on so the model can look instead. It is a brake (D51), so `SYNAPSE_AIDS` does not turn it off, and with `SYNAPSE_ANALYSIS=off` the guard analyses the command itself.

**Limits.** The classifier reads English only, so a Taglish question ("nabura mo ba?") is handled as any task, under the usual confirmations; so is a question followed by a second sentence. A polite request ("can you delete them?") is not a question here. "Changes nothing" is the analysis's view of files and system state, so a line such as `git commit` or `git push`, which loses no file, is not refused by this rule. An open (D54) is left alone: it changes nothing and always asks. A wrong match costs the task, not one command: every command that may change something is refused for the whole of it, so what was asked for is not done. It never runs anything that would not otherwise run. So a text with a second clause that may ask for work is not a question: after a comma, "and", "then" and the like, it stays one only when what follows carries the question on (a determiner, a number, a path, a file name, a quoted name or a further question). No list of verbs decides it. The price is that a question listing bare names ("the logs and caches") is handled as any task, and an order that opens with a determiner ("and this time redo it") is still read as part of the question. *Added 2026-12-29, from the review of the whole branch and the follow-up to #204:* a second clause joined to the question by a colon, by a bare "or" or by nothing ("did it work: redo it", "is it gone or delete it") is also still read as part of the question. And the changes the rule lets through, because the analysis does not list them as changes, are more than `git commit` and `git push`: `touch` on an existing file, `git checkout` and `switch`, `commit --amend`, `tag`, `branch`, `clone` and `worktree add`. No file is lost by any of them.

**Rejected.** *A line in the prompt:* it was never enforced, and it would move the measured results of Layers 7 and 9. *A list of looking programs:* a second copy of what the analysis already decides.

**What would change it.** Real use showing tasks refused because they were worded as questions, or questions it misses that propose a change.

**Enforced by:** `TestAsksWhatHappened`, `TestOnlyLooks`, `TestBrakeQuestionRunsOnlyLooks` and `TestBrakeQuestionLeavesAskAndTellAlone` in `prototype/cmd/synapse/brakes_test.go`; Layer 9 conversation C9 measures it on a live model.
