# SynapseOS — Safety Model: Classification, Confirmation, and Undo

## Overview

This is the reference for how SynapseOS decides whether a proposed command runs automatically or needs a "yes," and — separately — which of those commands can actually be undone afterward. These are two different questions answered by two different mechanisms: `internal/classifier` assigns a Reversible/Irreversible verdict (`decisions.md` D19, D22), and `internal/undo` decides, independently, whether there's a safety net once a command runs (D21, D23, D24, D25). Not every command that runs has an undo path, and — directly answering the question this doc exists to settle — no, not everything is technically undoable within this architecture, though as of D25 the undoable surface covers every classified-Irreversible shape that has a bounded, nameable target at all: a content copy for something that mutates existing data in place, a hardlink into trash for something that only removes a directory entry, a metadata record for a permission/ownership change, or (for git specifically) a captured commit SHA. What's left genuinely has no such target — a full disk overwrite, an unreviewed script's unknown effects, a killed process — not because building their undo was skipped. Read this when deciding whether a new classifier rule needs a matching undo mechanism, or when explaining to someone why "the model asked for confirmation" and "I can undo it" are not the same guarantee.

## Table of Contents

- [Overview](#overview)
- [The two independent questions](#the-two-independent-questions)
- [Taxonomy: every currently classified shape, and its undo path](#taxonomy-every-currently-classified-shape-and-its-undo-path)
- [So — is everything technically undoable?](#so-is-everything-technically-undoable)
- [Known gaps and their status](#known-gaps-and-their-status)
- [The algorithmic contribution](#the-algorithmic-contribution)
- [The effect analysis, and what it does to this taxonomy](#the-effect-analysis-and-what-it-does-to-this-taxonomy)
- [Cross-references](#cross-references)

## The two independent questions

1. **Is this command safe to run without asking?** — `classifier.Classify`/`ClassifyForDir`. Reversible commands run immediately; Irreversible commands block on an explicit confirmation.
2. **If it runs, can it be undone afterward?** — `internal/undo`. This applies *after* a command has already been allowed to run (either because it was Reversible, or because the user confirmed an Irreversible one) — it has nothing to do with whether the confirmation gate fired.

A command can be Irreversible (needs confirmation) and still have no undo path at all — irreversible **is the classifier's honest name for that risk**, not a promise that gets contradicted by the existence of `undo`. Five undo mechanisms exist, each narrow by design:

- **Directory-diff undo** (`undo.Snapshot`/`BuildEntry`/`Apply`) — for Reversible commands. Snapshots the working directory before and after, diffs what appeared vs. disappeared, and reconstructs moves/creations. Automatic, no confirmation needed to trigger recording (the command already ran without asking).
- **Content-backup undo** (`undo.BackupContent`/`Apply`, D23) — for confirmed Irreversible commands that overwrite a known file's *content* in place: `sed -i`, `awk -i inplace`, `truncate`, a truncating redirect, `tee` without `-a`, `cp` onto an existing destination (`classifier.CpOverwriteTarget`), and `dd`/`mkfs` when their destination is an existing regular file rather than a block device (`classifier.RawWriteOverwriteTarget`, D25). A full copy of the target file (content + mode) is taken immediately before execution — necessary here specifically because these commands write into the target's existing inode rather than replacing it (verified empirically for `cp`, Session 25: its destination's inode number is unchanged after an overwrite).
- **Trash undo** (`undo.TrashPreserve`/`Apply`, D24) — for confirmed Irreversible commands that only ever *remove a directory entry* without touching the target's underlying data: `rm` (`classifier.TrashTargets`) and `git clean -f` (`internal/precapture` runs `git clean -n` with the same arguments, in the folder the line would run it in and with nothing else from the line, to learn targets the command doesn't name — D25. The copy is promised only for a line made of `cd`, `rm` and one `git clean` with literal arguments; any other line with `git clean` is asked about with the warning that undo will not bring things back). Because removing a directory entry never touches the data it pointed at, a hardlink taken beforehand keeps that data alive through the deletion at a cost independent of size — a gigabyte-sized tree costs the same to protect as an empty one, unlike a content backup. This is *not* interchangeable with content-backup: a command that mutates a target's content in place (like `cp`'s overwrite) would share the very data a hardlink is trying to protect, so a hardlink is only taken for a line made of nothing but `cd`, `rm` and `git clean`. Any other line can write into a file before removing it, so what it removes is saved as a real copy, at a cost that grows with size, and every file a redirect names is copied first. A line that writes a file its text does not name (`> $f`, a redirect inside a loop or a condition), or that moves something with `mv` and also removes, is asked about with the same warning (#309).
- **Metadata-backup undo** (`undo.BackupMetadata`/`Apply`, D25) — for a confirmed recursive `chmod`/`chown` (`classifier.RecursivePermissionTargets`). Records each affected file's mode/uid/gid — not its content, and not a deletion either — the cheapest of the four per-file shapes, since it's a few bytes regardless of the file's own size.
- **Git-reset undo** (`undo.CaptureGitHead`/`Apply`, D25) — for a confirmed `git reset --hard` (`classifier.IsGitResetHard`). No file-level backup at all: the commit HEAD pointed at before the reset is captured as a single string, and undo is `git reset --hard <that sha>` — git's own object store already holds everything else needed.

## Taxonomy: every currently classified shape, and its undo path

| Shape | Verdict | Undo mechanism | Why |
|---|---|---|---|
| Everything not listed below (default) | Reversible | Directory-diff | No known destructive pattern matched |
| `sed -i` / `awk -i inplace` / `truncate` / truncating redirect (`>`) / `tee` w/o `-a` / `cp` onto an existing destination / `dd`/`mkfs` onto an existing regular file | Irreversible | **Content backup** (D23, D25) | Known, single (or enumerable) file target that gets mutated in place — cheap and precise to back up before running |
| `rm` / `git clean -f` | Irreversible | **Trash** (D24, D25) | Removing a directory entry never touches the target's data — a hardlink is nearly free regardless of size, and the real command still runs afterward unmodified |
| `chmod -R` / `chown -R` | Irreversible | **Metadata backup** (D25) | Neither content nor a deletion — just mode/ownership, a few bytes per file to record and restore regardless of tree size |
| `git reset --hard` | Irreversible | **Git-reset undo** (D25) | Committed work is recoverable via the current `HEAD` commit SHA, captured before the reset — cheaper than any file-level backup since it's a single string, not a copy |
| `dd` / `mkfs` onto a raw block device | Irreversible | None | Not a filesystem-level file or directory entry at all; a meaningful backup would mean imaging the whole disk or partition first — not proportionate |
| `shred` | Irreversible | None, deliberately | The tool's entire purpose is making content unrecoverable; trashing or backing it up first would defeat the reason someone chose `shred` over `rm` |
| `eval` | Irreversible | None | The string being evaluated is dynamically constructed — there is no fixed target to identify before it runs |
| `pkill` / `fuser -k` / dynamic kill target (`xargs`-piped, command-substitution) | Irreversible | None | Process state, not filesystem state — there is no file to back up, and "undo" would mean relaunching a killed process from unknown prior state |
| Fetch-exec (`curl`/`wget` piped or chained into a shell) / decode-exec (`base64 -d` into a shell) | Irreversible | None | The risk is "arbitrary unreviewed code executed," not "this file changed" — there is no single target, the effects are unbounded and unknown in advance |

## So — is everything technically undoable?

No, but as of D25 the undoable surface covers every Irreversible shape that has a *bounded, nameable target of some kind* — content, a directory entry, or metadata. Four mechanisms now divide that space between them, each matched to what the command actually changes rather than treated as one generic "backup" concept. What's left fails for reasons no such mechanism can address, because there's no target to protect at all:

- **No fixed target** (`eval`, fetch-exec, decode-exec) — nothing to preserve in advance, because what gets affected isn't known until the unreviewed code actually runs.
- **Wrong kind of target entirely** (`dd`/`mkfs` writing raw block/device data, not a filesystem-level file or directory entry).
- **Wrong kind of state** (`pkill`, `fuser -k`) — process state isn't file content or a directory entry; there's nothing in the filesystem to preserve at all.
- **Deliberately unrecoverable by design** (`shred`) — even where preserving the data first is *technically* possible, doing so would contradict the command's own stated purpose.

A full filesystem journal (every byte of every write, forever) could in principle make even these recoverable — that's a fundamentally different, much heavier architecture (closer to a copy-on-write filesystem or transactional journal than a targeted safety net), and out of scope here by design, matching this package's stated trade of a narrow, auditable mechanism over a general one.

## Known gaps and their status

**Package and service management is unclassified by the list, and covered by the effect analysis.** `sudo apt purge nginx`, `sudo apt-get remove --purge git`, `sudo dpkg -r pkg`, and `sudo systemctl stop ssh` all classify **Reversible** and auto-execute with no confirmation. Verified 2026-09-09 by running the classifier directly; there is no rule for `apt`, `apt-get`, `dpkg`, or `systemctl` anywhere in `internal/classifier`. This matters beyond its own severity: "application and package management" is one of the four task categories the user study administers, so a participant will hit it. It was recorded here rather than patched in the list because the patch is the wrong response — see the sections below. With the effect analysis on by default the running system no longer auto-executes these: it models package and service state and can invert the change, described in the last section. The list itself is unchanged and still has no such rule.

The remaining unaddressed Irreversible shapes (`dd`/`mkfs` onto a block device, `shred`, `eval`, process-kill, fetch/decode-exec) are documented above as genuinely out of scope, not deferred. `eval` and process-kill still ask under the analysis; nothing is captured for them.

## The algorithmic contribution

The recoverability-analysis algorithm (D29) is specified in `algorithms.md`, which owns the design record for everything this project builds rather than adopts. It is not duplicated here: this document owns the *taxonomy* — which command shape currently gets which undo path, and why — which is the reference the algorithm has to subsume, and the baseline it is measured against.

The relationship between the two is worth stating plainly. Everything catalogued above is a hand-maintained list of named command shapes. It is the lower bound in `algorithms.md`'s evaluation, and the package-manager gap recorded in the previous section is the demonstration that the approach has reached its limit: closing it in the list would mean another hand-written rule per tool, while the analysis asks the package tools directly.

## The effect analysis, and what it does to this taxonomy

`prototype/internal/effects` is the successor to the pattern list in this document, built under `decisions.md` D29 and narrowed by D34. It derives a command's filesystem effects from its syntax rather than matching its name, sees through wrappers (`find -exec`, `xargs`, loops, substitutions, `sh -c`, `sudo`), resolves targets computed at run time with read-only dry runs (inside a bubblewrap sandbox; without bubblewrap resolution is off and such commands ask), and plans a minimal capture from the mechanisms catalogued above. It is joined to the confirmation gate by `internal/gate` and is **on by default in strict mode**: `SYNAPSE_ANALYSIS=strict|capture|off`, where `off` restores the list classifier alone. It was opt-in until 2026-09-20.

Four consequences for how this document should be read:

- **The list stays the baseline and the fallback, and the gate is a union for its command rules.** The list is always consulted. A command matching one of its command rules (`rm`, `dd`, `git reset --hard`, and the rest) asks whatever the analysis says. The exception is the list's two character scans, the truncating redirect `>` and `tee` without `-a`, which read the command as text, so a quoted `>` reads as an overwrite. The analysis clears those only when it is confident and finds the command recoverable with nothing to capture (D49). The list is also the lower bound in the evaluation (`algorithms.md`, "L0"), and its verdicts there are unchanged. What the list path backs up is read from a parse of the command's redirects (`internal/classifier/redirect.go`), so `2>/dev/null` is neither a file to restore nor a path to remove; before #210 it was both, and the baseline's round-7 "asked but no undo" figures were measured that way.
- **The package and service gap is closed by modelling, within limits.** `internal/effects/pkgstate.go` asks the system's own tools what a command would do (`apt-get -s`, `dpkg-query`, `apt-cache policy`, `dpkg-deb -f`) and derives an inverse command. Install inverts to purge, or to remove if configuration remains; remove or purge inverts to an install of the exact prior version if a repository still offers it, otherwise it is unrecoverable; upgrade inverts to a downgrade; start and stop, and enable and disable, invert each other; mask inverts to unmask (and enable); `service NAME ACTION` is mapped to `systemctl`. The unit-state query is refused under the real runner, so `systemctl` and `service` lines ask and record no inverse (#325); those inverse rules are tested against a scripted runner only. Purge also captures the configuration files it would remove, as removals. `undo.Entry` carries these as `Inverses`, and `undo.Apply` runs them after trash and before content restore, with elevated privilege if the original had it, and prints the command for the user to run if it fails. **Not modelled:** maintainer scripts and service start-up side effects, network mutations, and other package managers (pip, npm, snap and the like). Those stay unrecoverable unless plainly read-only, so they ask. Process, account, and firewall state also stay outside the model and always ask.
- **The undo mechanisms above are joined by inverse commands.** The analysis chooses among the mechanisms in this taxonomy for filesystem changes, and adds inverse commands for package and service state, where there is no file to capture.
- **The taxonomy above remains the reference for which capture mechanism fits which change.**

## Cross-references

- `decisions.md` D19 (classifier baseline), D21 (execution model), D22 (classifier scope widened), D23 (content-backup undo), D24 (trash undo), D25 (git-reset/git-clean/metadata/dd-mkfs undo) — the "why" behind each mechanism this doc catalogs.
- `prototype/internal/classifier/classifier.go` — `Classify`, `ClassifyForDir`, `ContentMutationTargets`, `CpOverwriteTarget`, `TrashTargets`, `RawWriteOverwriteTarget`, `RecursivePermissionTargets`, `IsGitResetHard`; `prototype/internal/precapture`; each rule's own comment explains its specific reasoning.
- `prototype/internal/undo/undo.go` — package doc comment covers the same mechanism split described here, from the code's perspective.
- `algorithms.md` — Entry 1, the recoverability-analysis algorithm that generalises this taxonomy.
