## Overview

SynapseOS is built on a deliberate two-language split: Go owns the runtime (everything the user touches), and Python 3.12 owns the build pipeline (fine-tuning and evaluation, which run offline). Ollama acts as the bridge — it serves Qwen2.5-Coder-3B-Instruct via a REST API that both languages can call identically, decoupling the application from the inference engine. No IPC between Go and Python is needed; they are entirely separate concerns that never run at the same time. The deployed artifact is a single Go binary. Python is invoked only during model training and data analysis. **Ollama's own role here is not fully settled** — `decisions.md` D8 raised an open, unresolved reconsideration of whether its full orchestration shell is worth keeping given SynapseOS's fixed single-model/single-target deployment, versus embedding the inference engine more directly; the description below reflects the current, not necessarily final, state.

## Table of Contents

- [Overview](#overview)
- [Stack](#stack)
  - [Inference Layer](#inference-layer)
  - [Go — Runtime](#go--runtime)
  - [Python 3.12 — Build / Evaluation Pipeline](#python-312--build--evaluation-pipeline)
- [Minimum Runtime Environment](#minimum-runtime-environment)
- [Data Flow (runtime)](#data-flow-runtime)

## Stack

### Inference Layer

| Component | Role |
|---|---|
| **Ollama** | Model lifecycle management; serves Qwen via REST API at `localhost:11434` |
| **Qwen2.5-Coder-3B-Instruct** | Intent parser — NL → bash translation. The default (`qwen2.5-coder:3b`), and the only model below the larger tier |
| **`qwen2.5-coder:14b`** (the 14B model of the same family) | The same role on the larger tier. At each start `synapse` reads the machine's memory and core count and uses `qwen2.5-coder:14b` when there are at least 15 GiB and 8 cores and that model is installed in Ollama; otherwise, or when either figure cannot be read, it uses the 3B model. `SYNAPSE_MODEL` overrides the choice either way, and the choice and its reason are printed at start (D58; `prototype/cmd/synapse/modelchoice.go`) |
| Quantization | Q4_K_M (~1.8 GB); CPU inference, no GPU required |
| Cloud opt-in | Any OpenAI-compatible API endpoint; user-supplied API key replaces Ollama endpoint |

---

### Go — Runtime

The session manager, TUI, and execution engine. Ships as a single binary.

| Concern | Library |
|---|---|
| TUI framework | [bubbletea](https://github.com/charmbracelet/bubbletea) — v2 line, module path `charm.land/bubbletea/v2` (moved off `github.com/charmbracelet/...`, confirmed via `go get`), the pinned version requires Go ≥ 1.26 (`prototype/go.mod` follows) |
| TUI styling | [lipgloss](https://github.com/charmbracelet/lipgloss) — v2 line, module path `charm.land/lipgloss/v2`, same Go ≥ 1.26 requirement |
| TUI scrollback | The terminal's own: finished lines are printed with `tea.Println` (bubbletea v2), no viewport component (D38) |
| Ollama client | HTTP to `localhost:11434/api/generate`, non-streaming today (`Stream: false`, `internal/ollama.Client.Generate`) — streaming (`stream: true`, newline-delimited JSON per token, `done: true` on the final line) is M5's step 4, not yet built; verified current wire format via Ollama's own API docs before planning that step, not assumed |
| Bash execution | `os/exec` — subprocess with stdout/stderr streaming |
| Confirmation gate | Custom: classifies command reversibility before dispatch |
| Undo log | Custom: records reversible operations for rollback, and confirmed irreversible ones too via dedicated per-shape mechanisms (content backup, trash, metadata backup, git-reset capture — see `safety-model.md`) |
| Session context | In-memory conversation history passed as prompt context |

**Why Go here:** goroutines are a natural fit for streaming model tokens into the TUI as they arrive. Single binary deployment — no virtualenv, no pip installs on the evaluation machine.

---

### Python 3.12 — Build / Evaluation Pipeline

Runs offline. Never executes during the user study.

| Concern | Library |
|---|---|
| LoRA fine-tuning | [Unsloth](https://github.com/unslothai/unsloth) + [PEFT](https://github.com/huggingface/peft) |
| Base model loading | [Transformers](https://github.com/huggingface/transformers) (HuggingFace) |
| Training dataset | NL2Bash corpus + verified InterCode subset + custom SynapseOS task suite |
| Evaluation (NL2Bash accuracy) | Execution-based scoring per Westenfelder et al. [2] |
| Statistical analysis | pandas, scipy, pingouin |
| Qualitative coding | Manual (Braun & Clarke reflexive thematic analysis) |

**Why Python here:** the ML fine-tuning ecosystem (Transformers, PEFT, Unsloth) is Python-only with no viable alternative.

---

## Minimum Runtime Environment

| Component | Minimum |
|---|---|
| OS | Debian 13 (Trixie) |
| CPU | x86-64 + AVX2; 2 vCPU minimum |
| RAM | 4 GB (CLI/TUI, D19) / 8 GB recommended (GUI, D12) |
| Storage | 10 GB |
| Filesystem | ext4 root, the Debian installer's default. It has no cheap snapshots or reflinks, which is why the capture plan exists rather than a copy before every command. Btrfs or XFS would make capture cheaper and is future work (`notes/future-features.md`). |
| Display | CLI/TUI: any terminal (SSH included; no display server required). GUI: XFCE desktop, X11 session (D12) — SynapseOS launches fullscreen within it, with a participant-accessible fallback back to XFCE (D20) |

The reference machine the prototype is developed and measured on is a 2015 MacBook Air (i5-5350U, 7.7 GiB RAM, SSD) running Debian 13, XFCE 4.20 on X11, kernel 6.12, ext4. It is a deliberately pessimistic rig: CPU-only, dual-core, and near the RAM recommendation for GUI mode.

SynapseOS presents its own identity regardless of mode; Debian (all three modes) and XFCE (GUI mode only) are the reused, unadvertised substrate underneath — see `layers.md` and decisions D12, D19, D20.

## Data Flow (runtime)

```
User
 │  natural language
 ▼
TUI (Go / bubbletea)
 │  prompt + context
 ▼
Ollama REST API  ──→  Qwen2.5-Coder-3B-Instruct
 │  shell command (streamed)
 ▼
Confirmation Gate (Go)
 │  approved / logged to undo stack
 ▼
Execution Engine (Go / os/exec)
 │  stdout / stderr
 ▼
TUI (Go / bubbletea)
 │  rendered response
 ▼
User
```
