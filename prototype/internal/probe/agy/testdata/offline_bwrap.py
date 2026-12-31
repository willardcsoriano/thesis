"""Stands in for bwrap in the installed-CLI tests: the driver's own sandbox with
no network at all, and the scripted endpoint started inside it, on its
loopback: offline_bwrap.py [--plan=PLAN] BWRAP TESTDATA LOGDIR PORT KEY
<bwrap arguments>. KEY is the made-up key or access token the endpoint expects
(letters, digits, ., - and _ only).

PLAN is a folder holding what a plan sign-in's run needs: ca.pem, leaf.pem and
leaf.key (a throwaway CA and its certificate for Google's sign-in hosts),
address (the account's) and renewed (the token a refresh returns). With it the
CLI is pointed at the endpoint for the plan's API (CLOUD_CODE_URL) and, as its
proxy, for the sign-in hosts, and told to trust that CA. Only tests set these:
the driver passes the CLI none of them.
"""

import os
import sys

args = sys.argv[1:]
plan = args.pop(0).removeprefix("--plan=") if args[0].startswith("--plan=") else None
bwrap, testdata, logdir, port, key, *args = args
if not key.replace("-", "").replace("_", "").replace(".", "").isalnum():
    sys.exit("offline_bwrap.py: the made-up key must be shell-safe")
# --unshare-all without --share-net: a network namespace holding loopback only.
args = [a for a in args if a != "--share-net"]
end = args.index("--")
cli = args.index("/run/agentprobe/agy", end)
launcher = ("python3 -I /run/agentprobe-fake/src/fake_endpoint.py " + port +
            " /run/agentprobe-fake/log/requests.jsonl " + key + (" /run/agentprobe-fake/plan" if plan else "") +
            " >/tmp/fake.out 2>&1 & "
            "for _ in $(seq 100); do grep -q ready /tmp/fake.out 2>/dev/null && break; sleep 0.1; done; "
            'exec "$0" "$@"')
args[cli:cli] = ["/bin/bash", "-c", launcher]
args[end:end] = ["--ro-bind", testdata, "/run/agentprobe-fake/src", "--bind", logdir, "/run/agentprobe-fake/log"]
if plan:
    url = "http://127.0.0.1:" + port
    args[end:end] = ["--ro-bind", plan, "/run/agentprobe-fake/plan",
                     "--setenv", "CLOUD_CODE_URL", url, "--setenv", "HTTPS_PROXY", url,
                     "--setenv", "NO_PROXY", "127.0.0.1,localhost",
                     "--setenv", "SSL_CERT_FILE", "/run/agentprobe-fake/plan/ca.pem"]
os.execv(bwrap, [bwrap] + args)
