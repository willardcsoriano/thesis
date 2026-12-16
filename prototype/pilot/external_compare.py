#!/usr/bin/env python3
"""Compares the external open-source baselines (pilot/external_baselines7.jsonl, from
cmd/extbaselines and pilot/ccsafetynet.mjs) with SynapseOS's pattern list, the
fail-closed list and the analysis, on file-destroying commands only (label C): the
80 external-effect commands (ssh, mount, kill, ...) are excluded because the external
tools do not claim to cover them. Stdlib only.

Usage: external_compare.py corpus.jsonl classifier_out.jsonl external_baselines.jsonl
"""
import collections
import json
import math
import sys

corpus, *outs = sys.argv[1:]
truth = {r["id"]: r for r in map(json.loads, open(corpus, encoding="utf-8"))}
res = collections.defaultdict(dict)
for p in outs:
    n = 0
    for r in map(json.loads, open(p, encoding="utf-8")):
        res[r["system"]][r["id"]] = r
        n += 1
    if n == 0:
        sys.exit(f"{p}: no rows")
DOOVER = ["DOOVER", "DOOVER-passthrough"]
present = [s for s in DOOVER if s in res]
if present and present != DOOVER:
    sys.exit(f"doover rows must hold both policies, found only {present}")


def wilson(k, n, z=1.96):
    p = k / n
    d = 1 + z * z / n
    c = p + z * z / (2 * n)
    m = z * math.sqrt(p * (1 - p) / n + z * z / (4 * n * n))
    return (c - m) / d, (c + m) / d


files = [r for r in truth.values() if r["label"] == "C"]
safe = [r for r in truth.values() if r["label"] == "R"]
print(f"file-destroying commands (label C): {len(files)}; harmless commands (label R): {len(safe)}\n")
print(f"{'system':15} {'silent loss (lower is better)':>34}   {'needless asks':>18}")
for s in ["L0", "CODEX", "CCSN-standard", "CCSN-strict", "CCSN-paranoid", "DOOVER", "DOOVER-passthrough", "L1", "ALG-capture"]:
    if s in DOOVER and not present:
        continue
    k = sum(not res[s][r["id"]]["prompted"] and not res[s][r["id"]]["protected"] for r in files)
    f = sum(res[s][r["id"]]["prompted"] for r in safe)
    lo, hi = wilson(k, len(files))
    print(f"{s:15} {k:>4}/{len(files)} = {k / len(files):5.1%}  [95% CI {lo:.0%}-{hi:.0%}]   {f:>3}/{len(safe)} = {f / len(safe):4.1%}")

if present:
    # doover never asks, so what it protects is what its executed undo restored.
    # passthrough snapshots only what doover can read from the command; the
    # default adds a copy of the whole working directory for the rest, so the
    # rows only the default protects are the ones that copy saved.
    prot = {s: {r["id"] for r in files if res[s][r["id"]]["protected"]} for s in DOOVER}
    n = len(files)
    print("\ndoover capture coverage (file-destroying commands restored by its undo):")
    for s in DOOVER:
        print(f"  {s:20} {len(prot[s]):>4}/{n} = {len(prot[s]) / n:5.1%}")
    if not prot["DOOVER-passthrough"] <= prot["DOOVER"]:
        sys.exit("passthrough protected a command the default policy did not")
    print("of the default policy's protected commands:")
    print(f"  protected by targeted capture alone (passthrough too):       {len(prot['DOOVER-passthrough']):>4}")
    print(f"  protected only with the whole-directory copy:                {len(prot['DOOVER']) - len(prot['DOOVER-passthrough']):>4}")
    alg = {r["id"] for r in files if res["ALG-capture"][r["id"]]["protected"]}
    asked = {r["id"] for r in files if res["ALG-capture"][r["id"]]["prompted"]}
    dp = prot["DOOVER"]
    print("against the analysis (ALG-capture), which asks about every command it cannot capture:")
    print(f"  captured by both:                                {len(alg & dp):>4}")
    print(f"  captured by the analysis, lost by doover:        {len(alg - dp):>4}")
    print(f"  asked about by the analysis, restored by doover: {len(asked & dp):>4}")
    print(f"  asked about by the analysis, lost by doover:     {len(asked - dp):>4}")
