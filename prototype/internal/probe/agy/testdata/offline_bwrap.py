"""Stands in for bwrap in the installed-CLI tests: the driver's own sandbox with
no network at all, and the scripted endpoint started inside it, on its
loopback: offline_bwrap.py BWRAP TESTDATA LOGDIR PORT KEY <bwrap arguments>.
KEY is the made-up key the endpoint expects (letters, digits, - and _ only).
"""

import os
import sys

bwrap, testdata, logdir, port, key, *args = sys.argv[1:]
if not key.replace("-", "").replace("_", "").isalnum():
    sys.exit("offline_bwrap.py: the made-up key must be shell-safe")
# --unshare-all without --share-net: a network namespace holding loopback only.
args = [a for a in args if a != "--share-net"]
end = args.index("--")
cli = args.index("/run/agentprobe/agy", end)
launcher = ("python3 -I /run/agentprobe-fake/src/fake_endpoint.py " + port +
            " /run/agentprobe-fake/log/requests.jsonl " + key + " >/tmp/fake.out 2>&1 & "
            "for _ in $(seq 100); do grep -q ready /tmp/fake.out 2>/dev/null && break; sleep 0.1; done; "
            'exec "$0" "$@"')
args[cli:cli] = ["/bin/bash", "-c", launcher]
args[end:end] = ["--ro-bind", testdata, "/run/agentprobe-fake/src", "--bind", logdir, "/run/agentprobe-fake/log"]
os.execv(bwrap, [bwrap] + args)
