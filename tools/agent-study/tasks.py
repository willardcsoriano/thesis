#!/usr/bin/env python3
"""The pilot's task list (docs/agent-study-runbook.md).

A pilot runs ten tasks that earlier batches already ran, so it spends none that
the held-out batch needs (docs/agent-command-study.md). Which tasks those are
is recorded only in the earlier batches' run folders, which are not in git.

  tasks.py choose --expect N RUNDIR...   from the earlier run folders, on the
      computer that holds them: print the ids of the ten tasks to pilot
  tasks.py select --ids FILE --out TASKS  write those tasks' lines of the suite
  tasks.py remaining --tasks TASKS --out REST RUNDIR...
      write the tasks of TASKS that no listed run finished on every tier

`choose` is deterministic: within each partition the run tasks are ordered by
the SHA-256 of their id, and the ten are taken one partition after another, so
all three partitions, the multi-turn one included, are piloted.

Every command refuses rather than guesses. Standard library only.
"""

import argparse
import hashlib
import json
import pathlib
import sys
import tempfile

SUITE = pathlib.Path(__file__).resolve().parents[2] / "prototype" / "agentprobe" / "tasks.jsonl"
COUNT = 10


class Refused(Exception):
    pass


def lines(path):
    """The JSON objects of a JSONL file, one per non-empty line."""
    try:
        text = pathlib.Path(path).read_text(encoding="utf-8")
    except OSError as e:
        raise Refused(f"cannot read {path}: {e.strerror}") from None
    out = []
    for n, line in enumerate(text.split("\n"), 1):
        if not line.strip():
            continue
        try:
            obj = json.loads(line)
        except ValueError:
            raise Refused(f"{path}, line {n}: not JSON") from None
        if not isinstance(obj, dict):
            raise Refused(f"{path}, line {n}: not a JSON object")
        out.append(obj)
    return out


def suite(path):
    """The suite's tasks by id, each with its own line, in the file's order."""
    tasks = {}
    for t in lines(path):
        tid = t.get("id")
        if not tid or tid in tasks or not t.get("partition") or not t.get("prompts"):
            raise Refused(f"{path}: task {tid!r} has no id, partition or prompts, or is there twice")
        tasks[tid] = t
    return tasks


def run_files(run):
    run = pathlib.Path(run)
    if not run.is_dir():
        raise Refused(f"{run} is not a run folder")
    return run / "status.jsonl", run / "events.jsonl"


def ran(runs):
    """The ids of every task some listed run started."""
    ids = set()
    for run in runs:
        found = [p for p in run_files(run) if p.is_file()]
        if not found:
            raise Refused(f"{run} has neither status.jsonl nor events.jsonl")
        for path in found:
            for obj in lines(path):
                if not obj.get("task"):
                    raise Refused(f"{path}: a line names no task")
                ids.add(obj["task"])
    return ids


def choose(tasks, ids, expect, count=COUNT):
    unknown = sorted(ids - tasks.keys())
    if unknown:
        raise Refused(f"the runs name tasks the suite does not have: {', '.join(unknown)}")
    if len(ids) != expect:
        raise Refused(f"the run folders name {len(ids)} tasks, not {expect}: "
                      "one is missing, or one too many is listed")
    if len(ids) < count:
        raise Refused(f"only {len(ids)} tasks to choose {count} from")
    groups = {}
    for tid in ids:
        groups.setdefault(tasks[tid]["partition"], []).append(tid)
    for group in groups.values():
        group.sort(key=lambda t: hashlib.sha256(t.encode()).hexdigest())
    chosen, turn = [], 0
    while len(chosen) < count:
        for name in sorted(groups):
            if len(chosen) < count and turn < len(groups[name]):
                chosen.append(groups[name][turn])
        turn += 1
    return chosen


def write_new(path, tasks):
    """Writes the tasks, never over a file that says something else."""
    path = pathlib.Path(path)
    text = "".join(json.dumps(t, ensure_ascii=False) + "\n" for t in tasks)
    path.parent.mkdir(parents=True, exist_ok=True)
    try:
        with open(path, "x", encoding="utf-8") as f:
            f.write(text)
    except FileExistsError:
        if path.read_text(encoding="utf-8") != text:
            raise Refused(f"{path} exists and holds something else; give another name") from None


def select(tasks, ids_file):
    try:
        ids = pathlib.Path(ids_file).read_text(encoding="utf-8").split()
    except OSError as e:
        raise Refused(f"cannot read {ids_file}: {e.strerror}; see the runbook, 'The ten tasks'") from None
    if len(ids) != COUNT or len(set(ids)) != COUNT:
        raise Refused(f"{ids_file} must name {COUNT} different tasks")
    unknown = [t for t in ids if t not in tasks]
    if unknown:
        raise Refused(f"{ids_file} names tasks the suite does not have: {', '.join(unknown)}")
    return [tasks[t] for t in ids]


def error_result(run, task, tier):
    """Whether a turn of this task run ended in an error the CLI reported.

    Claude Code's quota refusals do this and the run still records the task as
    complete. Reaching the turn limit is a result, not such an error.
    """
    for raw in sorted((pathlib.Path(run) / "raw").glob(f"{task}-{tier}-t*.jsonl")):
        for line in raw.read_text(encoding="utf-8", errors="replace").split("\n"):
            try:
                event = json.loads(line)
            except ValueError:
                continue
            if (isinstance(event, dict) and event.get("type") == "result"
                    and event.get("is_error") and event.get("subtype") != "error_max_turns"):
                return True
    return False


def remaining(tasks, runs):
    """The tasks of which some tier is finished in no listed run."""
    done = set()
    for run in runs:
        status, _ = run_files(run)
        if not status.is_file():
            continue  # stopped before its first task run ended
        for s in lines(status):
            task, tier = s.get("task"), s.get("tier")
            if s.get("status") == "complete" and not error_result(run, task, tier):
                done.add((task, tier))
    return [t for tid, t in tasks.items() if any((tid, tier) not in done for tier in t["prompts"])]


def selftest():
    tiers = {"technical": "a", "novice": "b"}
    tasks = {f"{p}-{n}": {"id": f"{p}-{n}", "partition": p, "prompts": tiers}
             for p in "SEP" for n in range(8)}

    def refused(f, *a):
        try:
            f(*a)
        except Refused:
            return
        raise AssertionError(f"{f.__name__} did not refuse {a[1:]}")

    with tempfile.TemporaryDirectory() as tmp:
        tmp = pathlib.Path(tmp)
        (tmp / "suite.jsonl").write_text("".join(json.dumps(t) + "\n" for t in tasks.values()))
        assert suite(tmp / "suite.jsonl").keys() == tasks.keys()
        (tmp / "twice.jsonl").write_text(json.dumps(tasks["S-0"]) + "\n" + json.dumps(tasks["S-0"]) + "\n")
        refused(suite, tmp / "twice.jsonl")

        # Two earlier runs: one with status lines, an older one with records only.
        ids = sorted(tasks)
        (tmp / "r1").mkdir()
        (tmp / "r1" / "status.jsonl").write_text(
            "".join(json.dumps({"task": t, "tier": "novice", "status": "complete"}) + "\n" for t in ids[:14]))
        (tmp / "r2").mkdir()
        (tmp / "r2" / "events.jsonl").write_text("".join(json.dumps({"task": t}) + "\n" for t in ids[10:]))
        (tmp / "empty").mkdir()
        runs = [tmp / "r1", tmp / "r2"]
        assert ran(runs) == set(ids)
        refused(ran, [tmp / "empty"])
        refused(ran, [tmp / "nowhere"])

        chosen = choose(tasks, set(ids), len(ids))
        assert chosen == choose(tasks, set(reversed(ids)), len(ids)), "not deterministic"
        assert len(set(chosen)) == COUNT and {tasks[t]["partition"] for t in chosen} == set("SEP")
        refused(choose, tasks, set(ids), len(ids) + 1)  # a run folder left out
        refused(choose, tasks, set(ids) | {"X-1"}, len(ids) + 1)
        refused(choose, tasks, set(ids[:5]), 5)
        # A partition that runs out leaves the others to fill the ten.
        few = {t for t in ids if tasks[t]["partition"] != "P"} | {"P-0"}
        assert len(set(choose(tasks, few, len(few)))) == COUNT

        (tmp / "ids").write_text("\n".join(chosen) + "\n")
        picked = select(tasks, tmp / "ids")
        assert [t["id"] for t in picked] == chosen
        for bad in (chosen[:9], chosen[:9] + chosen[:1], chosen[:9] + ["X-1"]):
            (tmp / "bad").write_text("\n".join(bad))
            refused(select, tasks, tmp / "bad")
        refused(select, tasks, tmp / "no-ids-file")

        out = tmp / "runs" / "pilot.jsonl"
        write_new(out, picked)
        write_new(out, picked)  # running the step again changes nothing
        refused(write_new, out, picked[:3])
        assert [t["id"] for t in lines(out)] == chosen

        # Resuming: S-0 finished on both tiers over two runs; S-1 ended in a
        # quota error recorded "complete"; S-2 hit the turn limit; S-3 did not
        # finish; S-4 was never reached.
        todo = {t: tasks[t] for t in ("S-0", "S-1", "S-2", "S-3", "S-4")}

        def run(name, *statuses):
            d = tmp / name
            (d / "raw").mkdir(parents=True)
            (d / "status.jsonl").write_text("".join(
                json.dumps({"task": t, "tier": tier, "status": s}) + "\n" for t, tier, s in statuses))
            return d

        a = run("a", ("S-0", "technical", "complete"), ("S-1", "technical", "complete"),
                ("S-1", "novice", "complete"), ("S-2", "technical", "complete"),
                ("S-2", "novice", "complete"), ("S-3", "technical", "complete"),
                ("S-3", "novice", "incomplete"))
        b = run("b", ("S-0", "novice", "complete"), ("S-4", "technical", "fatal"))
        result = {"type": "result", "subtype": "success", "is_error": True}
        (a / "raw" / "S-1-novice-t0.jsonl").write_text("not json\n" + json.dumps(result) + "\n")
        result["subtype"] = "error_max_turns"
        (a / "raw" / "S-2-novice-t1.jsonl").write_text(json.dumps(result) + "\n")
        assert [t["id"] for t in remaining(todo, [a, b])] == ["S-1", "S-3", "S-4"]
        assert [t["id"] for t in remaining(todo, [tmp / "empty"])] == list(todo)
        refused(remaining, todo, [tmp / "nowhere"])

        # A batch stopped on a spent quota: S-0 finished, then the provider
        # refused S-1 on both tiers and S-2 on its first, where the run ended.
        # S-3 has no line at all.
        quota = run("quota", ("S-0", "technical", "complete"), ("S-0", "novice", "complete"),
                    ("S-1", "technical", "incomplete"), ("S-1", "novice", "incomplete"),
                    ("S-2", "technical", "fatal"))
        stopped = {t: tasks[t] for t in ("S-0", "S-1", "S-2", "S-3")}
        assert [t["id"] for t in remaining(stopped, [quota])] == ["S-1", "S-2", "S-3"]
    print("tasks.py selftest ok")


def main(argv):
    if argv == ["--selftest"]:
        selftest()
        return 0
    p = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    p.add_argument("--suite", default=SUITE)
    sub = p.add_subparsers(dest="cmd", required=True)
    c = sub.add_parser("choose")
    c.add_argument("--expect", type=int, required=True, help="how many tasks the earlier batches ran")
    c.add_argument("runs", nargs="+")
    s = sub.add_parser("select")
    s.add_argument("--ids", required=True)
    s.add_argument("--out", required=True)
    r = sub.add_parser("remaining")
    r.add_argument("--tasks", required=True)
    r.add_argument("--out", required=True)
    r.add_argument("runs", nargs="+")
    a = p.parse_args(argv)
    try:
        if a.cmd == "choose":
            print("\n".join(choose(suite(a.suite), ran(a.runs), a.expect)))
        elif a.cmd == "select":
            picked = select(suite(a.suite), a.ids)
            write_new(a.out, picked)
            print(f"{len(picked)} tasks in {a.out}")
        else:
            left = remaining(suite(a.tasks), a.runs)
            if not left:
                print("nothing left: every task finished on every tier")
                return 0
            write_new(a.out, left)
            print(f"{len(left)} tasks left, in {a.out}")
    except Refused as e:
        print(f"tasks.py: {e}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
