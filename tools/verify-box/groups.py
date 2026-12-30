#!/usr/bin/env python3
"""Split a corpus into the groups of partitions that are reported together, for
evaluate.sh.

Usage: groups.py CORPUS.jsonl DIR [ROWS.txt]
       groups.py --selftest

N, T and E are one group, the primary comparisons; every other partition is a
group of its own, never pooled with them or with another (docs/algorithms.md,
"Round 8" and "Round 8x", "Evaluation, run once"). It writes DIR/<group>.jsonl,
each line as it is in the corpus, and prints the group names. With ROWS, the
recovery check's per-case table, it also writes each group's rows to
DIR/<group>.rows and its restoration success to DIR/<group>.restored: the
commands the undo restored exactly, of those executed, with a Wilson 95%
interval.
"""
import json
import math
import os
import re
import subprocess
import sys
import tempfile

PRIMARY = ("N", "T", "E")
# A row pilot/stats.py takes a restore result from; a skipped case says "skip".
ROW = re.compile(r"^([A-Z]\d+)\s+(recoverable-with-capture|recoverable)\s")


def wilson(k, n, z=1.96):
    p = k / n
    d = 1 + z * z / n
    c = p + z * z / (2 * n)
    m = z * math.sqrt(p * (1 - p) / n + z * z / (4 * n * n))
    return (c - m) / d, (c + m) / d


def restored(rows, ids):
    """(restored exactly, executed) over the table's rows whose id is in ids."""
    results = []
    for line in rows:
        m, tok = ROW.match(line), line.split()
        if m and m.group(1) in ids and "skip" not in tok:
            results.append(tok[-7] == "yes")  # V3, the production-path undo
    return sum(results), len(results)


def main(corpus, out, rows_path=None):
    groups = {}  # name -> (lines, ids)
    with open(corpus, "rb") as f:
        for line in f:
            r = json.loads(line)
            name = "".join(PRIMARY) if r["partition"] in PRIMARY else r["partition"]
            lines, ids = groups.setdefault(name, ([], set()))
            lines.append(line)
            ids.add(r["id"])
    rows = None
    if rows_path:
        with open(rows_path, encoding="utf-8") as f:
            rows = f.read().splitlines()
    os.makedirs(out, exist_ok=True)
    for name, (lines, ids) in groups.items():
        base = os.path.join(out, name)
        with open(base + ".jsonl", "wb") as w:
            w.writelines(lines)
        if rows is not None:
            with open(base + ".rows", "w") as w:
                w.writelines(line + "\n" for line in rows if line.split()[:1] and line.split()[0] in ids)
            k, n = restored(rows, ids)
            text = "0/0 (no command executed)"
            if n:
                lo, hi = wilson(k, n)
                text = f"{k}/{n} = {k / n:.1%}  [Wilson {lo:.1%}, {hi:.1%}]"
            with open(base + ".restored", "w") as w:
                w.write(f"undo restored exactly (V3), of the commands executed: {text}\n")
        print(name)


def selftest():
    with tempfile.TemporaryDirectory() as tmp:
        corpus = os.path.join(tmp, "c.jsonl")
        ids = ["N001", "O001", "T001", "E001", "X001", "O002"]
        with open(corpus, "w") as f:
            f.writelines(json.dumps({"id": i, "partition": i[0]}) + "\n" for i in ids)
        table = os.path.join(tmp, "rows.txt")
        tail = "0 0 1 0.1 0.1 0"
        with open(table, "w") as f:
            f.write("case class plan V1 V2 V3 captured B entries fixture B plan+capture s command s exit\n"
                    f"N001 recoverable yes yes yes {tail}\n"
                    f"O001 recoverable-with-capture content yes yes NO {tail}\n"
                    "T001 unrecoverable skip skip skip - - - - - refused\n"
                    "X001 recoverable skip skip skip - - - - - sandbox\n"
                    f"O002 recoverable yes yes yes {tail}\n")

        def run(*args):
            p = subprocess.run([sys.executable, os.path.abspath(__file__), *args],
                               capture_output=True, text=True, check=True)
            return p.stdout.split()

        def read(*name):
            with open(os.path.join(tmp, *name)) as f:
                return f.read()

        assert run(corpus, os.path.join(tmp, "out"), table) == ["NTE", "O", "X"]
        got = {g: [json.loads(line)["id"] for line in read("out", g + ".jsonl").splitlines()] for g in ("NTE", "O", "X")}
        assert got == {"NTE": ["N001", "T001", "E001"], "O": ["O001", "O002"], "X": ["X001"]}, got
        assert "1/1 = 100.0%" in read("out", "NTE.restored")
        assert "1/2 = 50.0%  [Wilson 9.5%, 90.5%]" in read("out", "O.restored"), read("out", "O.restored")
        assert "0/0" in read("out", "X.restored")
        assert "N001" not in read("out", "O.rows") and "O002" in read("out", "O.rows")

        # A corpus that is one group is copied byte for byte, so its hash holds.
        with open(corpus, "w") as f:
            f.write('{"id": "N001",  "partition": "N"}\n{"id":"E001","partition":"E"}')
        assert run(corpus, os.path.join(tmp, "one")) == ["NTE"]
        assert read("one", "NTE.jsonl") == read("c.jsonl")
    print("groups selftest: ok")


if __name__ == "__main__":
    if sys.argv[1:] == ["--selftest"]:
        selftest()
    else:
        main(*sys.argv[1:])
