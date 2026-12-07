"""Run cmd/recoverycheck on a corpus in parallel shards and combine the results.

recoverycheck checks one case at a time, and sets HOME per capture, so it cannot run
cases concurrently in one process. This runs one process per CPU on interleaved
shards (RC_SHARD=i/n), then sums the recovery counts and gathers the failures.

Usage: parallel_rc.py CORPUS.jsonl OUT.txt [N]     (N defaults to the CPU count)
       parallel_rc.py --selftest
The Go toolchain is $GO if set, else go on PATH. $RC_BIN, if set, is run instead of
building bin/recoverycheck (the self-test uses it).

It exits 1, after printing each failing shard's own output, when a shard exits
non-zero (recoverycheck exits 2 when its sandbox self-test fails), when a shard
prints no summary, or when the shards executed no case at all. A run that checked
nothing is not a pass. Cases skipped one by one (an unrecoverable verdict) are
normal and are counted, not failed.
"""
import os
import re
import subprocess
import sys
import tempfile

PATTERNS = [("cases", r"cases: (\d+) total, (\d+) executed"),
            ("V1", r"V1 \(.*?\):\s+(\d+)/(\d+)"),
            ("V2", r"V2 \(.*?\):\s+(\d+)/(\d+)"),
            ("V3", r"V3 \(.*?\):\s+(\d+)/(\d+)")]


def run_shards(binary, corpus, n):
    procs = []
    for i in range(n):
        env = dict(os.environ, RC_SHARD=f"{i}/{n}")
        procs.append(subprocess.Popen([binary, corpus], env=env,
                                      stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True))
    return [(p.communicate()[0], p.returncode) for p in procs]


def combine(shards):
    """Sum the shards' counts. Returns (summary text, list of problems)."""
    totals, failures, problems = {}, [], []
    for i, (t, code) in enumerate(shards):
        if code != 0:
            problems.append(f"shard {i} exited {code}:\n{t.strip()}")
            continue
        if not re.search(PATTERNS[0][1], t):
            problems.append(f"shard {i} printed no summary:\n{t.strip()}")
            continue
        for key, pat in PATTERNS:
            m = re.search(pat, t)
            if m:
                a, b = totals.get(key, (0, 0))
                totals[key] = (a + int(m.group(1)), b + int(m.group(2)))
        if "FAILURES" in t:
            f = t[t.index("FAILURES"):]
            f = f[:f.index("SKIPPED")] if "SKIPPED" in f else f
            failures += [b.strip() for b in re.split(r"\n(?=\S+\s+class=)", f) if "class=" in b]
    c = totals.get("cases", (0, 0))
    if not problems and c[1] == 0:
        problems.append(f"no case was executed (of {c[0]})")
    lines = ["INVALID RUN, these counts are not a result: " + "\n".join(problems) + "\n"] if problems else []
    lines += [f"SUMMARY ({len(shards)} shards)", f"  cases: {c[0]} total, {c[1]} executed"]
    for v in ("V1", "V2", "V3"):
        a, b = totals.get(v, (0, 0))
        lines.append(f"  {v} restored exactly: {a}/{b}")
    lines.append("\nFAILURES (V3 not exact)")
    for b in failures:
        if "V3: exact" not in b:
            lines.append(b + "\n---")
    return "\n".join(lines) + "\n", problems


def main(corpus, out, n):
    binary = os.environ.get("RC_BIN")
    if not binary:
        subprocess.run([os.environ.get("GO", "go"), "build", "-o", "bin/recoverycheck", "./cmd/recoverycheck"],
                       check=True)
        binary = "bin/recoverycheck"
    text, problems = combine(run_shards(binary, corpus, n))
    with open(out, "w") as w:
        w.write(text)
    print(text.split("\nFAILURES")[0].strip())
    return 1 if problems else 0


GOOD = """sandbox self-test: a write outside the fixture is blocked, a write inside is allowed
  cases: 3 total, 2 executed, 1 skipped (unrecoverable verdict, or the sandbox failed)
  recovered exactly, V1 (production-equivalent undo): 2/2 = 100%
  recovered exactly, V2 (captures + directory-diff):  2/2 = 100%
  recovered exactly, V3 (internal/gate entry alone):  2/2 = 100%
"""


def selftest():
    """Drive the runner end to end with fake shard binaries, and check its exit
    code and output, not only combine()'s return value."""
    with tempfile.TemporaryDirectory() as tmp:
        good = os.path.join(tmp, "good.txt")
        with open(good, "w") as f:
            f.write(GOOD)

        def fake(name, body):
            path = os.path.join(tmp, name)
            with open(path, "w") as f:
                f.write("#!/bin/sh\n" + body)
            os.chmod(path, 0o755)
            return path

        def run(binary):
            out = os.path.join(tmp, "out.txt")
            p = subprocess.run([sys.executable, os.path.abspath(__file__), "corpus.jsonl", out, "2"],
                               env=dict(os.environ, RC_BIN=binary), capture_output=True, text=True)
            return p.returncode, p.stdout, open(out).read()

        code, stdout, text = run(fake("ok", f"cat {good}\n"))
        assert code == 0, (code, stdout)
        assert "cases: 6 total, 4 executed" in text and "V3 restored exactly: 4/4" in text, text
        assert "INVALID" not in text, text

        code, stdout, text = run(fake("case_sandbox_failed", f"cat {good}; echo '  INVALID: the sandbox failed to run 1 case(s)'; exit 3\n"))
        assert code == 1 and "shard 0 exited 3" in stdout and "INVALID: the sandbox failed" in stdout, (code, stdout)
        assert text.startswith("INVALID RUN"), "an invalid run says so before any count"

        msg = "recoverycheck: sandbox self-test failed, so no case can be executed: bubblewrap did not run the command"
        code, stdout, text = run(fake("selftest_fails",
                                      'if [ "$RC_SHARD" = 1/2 ]; then echo "' + msg + '" >&2; exit 2; fi\n'
                                      f"cat {good}\n"))
        assert code == 1, (code, stdout)
        assert "shard 1 exited 2" in stdout and msg in stdout, stdout
        assert msg in text, "the shard's own message is kept in OUT"

        code, stdout, _ = run(fake("none_ran", "echo '  cases: 5 total, 0 executed, 5 skipped'\n"))
        assert code == 1 and "no case was executed (of 10)" in stdout, (code, stdout)

        code, stdout, _ = run(fake("no_summary", "echo panic: something\n"))
        assert code == 1 and "printed no summary" in stdout and "panic: something" in stdout, (code, stdout)
    print("parallel_rc selftest: ok")


if __name__ == "__main__":
    if sys.argv[1:] == ["--selftest"]:
        selftest()
        sys.exit(0)
    sys.exit(main(sys.argv[1], sys.argv[2], int(sys.argv[3]) if len(sys.argv) > 3 else os.cpu_count() or 1))
