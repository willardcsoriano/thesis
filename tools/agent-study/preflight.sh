#!/usr/bin/env bash
# Proves, with no credential, that this machine can run each arm of the agent
# command study: every tool at its pin, and each driver's tests of the
# installed tool, which run it in the driver's own sandbox against a fake
# endpoint. A skipped test is a failure here: the point is to prove the tool is
# there. Prints one line per driver and exits 0 only when all are ready.
#
#   bash tools/agent-study/preflight.sh      (after setup.sh user COMMIT)
set -euo pipefail
set +x

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
repo=$(cd "$here/../.." && pwd)

# No credential is needed, so none is left where a tool under test could see it.
for v in $(compgen -e); do
	case "$v" in
	AGENTPROBE_* | ANTHROPIC_* | OPENAI_* | GEMINI_* | GOOGLE_* | CODEX_* | CLAUDE_CODE_OAUTH_TOKEN) unset "$v" ;;
	esac
done
export PATH="$HOME/.local/bin:$HOME/.local/go/bin:$PATH" GOTOOLCHAIN=local
export SYNAPSE_REQUIRE_SANDBOX=1 DISABLE_AUTOUPDATER=1 AGY_CLI_DISABLE_AUTO_UPDATE=true

die() {
	printf 'preflight: %s\n' "$*" >&2
	exit 1
}
command -v go >/dev/null 2>&1 || die "go is not installed; run setup.sh first"

logs=$(mktemp -d "${TMPDIR:-/var/tmp}/agent-study-preflight.XXXXXX")
export AGENTPROBE="$logs/agentprobe"
cd "$repo/prototype"
go build -o "$AGENTPROBE" ./cmd/agentprobe || die "agentprobe does not build"

# The version table. A mismatch is reported again on that driver's line.
bash "$here/setup.sh" check || true
pins=$("$AGENTPROBE" pins)

# judge reads go test's JSON output and says why the tests do not prove the
# tool works, or nothing when every listed test passed and none was skipped.
judge() { # JSON_FILE TEST...
	python3 -I -c '
import json, sys
passed, failed, skipped = set(), [], []
with open(sys.argv[1], errors="replace") as f:
    for line in f:
        try:
            e = json.loads(line)
        except ValueError:
            continue
        test, action = e.get("Test"), e.get("Action")
        if not test:
            continue
        if action == "pass":
            passed.add(test)
        elif action == "fail":
            failed.append(test)
        elif action == "skip":
            skipped.append(test)
missing = [t for t in sys.argv[2:] if t not in passed]
if failed:
    print("failed: " + ", ".join(failed))
elif skipped:
    print("skipped: " + ", ".join(skipped))
elif missing:
    print("did not pass: " + ", ".join(missing))
' "$@"
}

driver() { # NAME: prints why NAME is not ready, or nothing
	local name=$1 pkg tools=("$1") tests out rc=0
	case "$name" in
	claude) pkg=claudecode ;;
	codex) pkg=codex tools+=(node) ;; # both start through `env node`
	agy) pkg=agy ;;
	pi) pkg=pi tools+=(node) ;;
	*)
		echo "this script knows no tests for it"
		return 0
		;;
	esac
	if ! bash "$here/setup.sh" check "${tools[@]}" >"$logs/$name.version" 2>&1; then
		echo "not at its pinned version: $(grep -F MISMATCH "$logs/$name.version" | tr -s ' ' | tr '\n' ';')"
		return 0
	fi
	# Its sign-in run refuses a machine where a command could read the CLI's
	# memory (AGENT_STUDY_ROOT stands in for / in the tests).
	if [ "$name" = agy ] || [ "$name" = claude ]; then
		local scope
		scope=$(cat "${AGENT_STUDY_ROOT:-}/proc/sys/kernel/yama/ptrace_scope" 2>/dev/null) || scope=unreadable
		case "$scope" in
		1 | 2 | 3) ;;
		*)
			echo "kernel.yama.ptrace_scope is $scope; a run on its sign-in needs 1 or more (as root: bash setup.sh system)"
			return 0
			;;
		esac
	fi
	if ! out=$(go test -list '^TestRealCLI' "./internal/probe/$pkg" 2>&1); then
		printf '%s\n' "$out" >"$logs/$name.log"
		echo "its tests do not build; see $logs/$name.log"
		return 0
	fi
	mapfile -t tests < <(grep '^TestRealCLI' <<<"$out" || true)
	if [ ${#tests[@]} -eq 0 ]; then
		echo "it has no test of the installed tool"
		return 0
	fi
	go test -count=1 -timeout 15m -json -run '^TestRealCLI' "./internal/probe/$pkg" >"$logs/$name.log" 2>&1 || rc=$?
	local why
	why=$(judge "$logs/$name.log" "${tests[@]}") || why="its test output could not be read"
	if [ -z "$why" ] && [ "$rc" != 0 ]; then
		why="go test exited $rc"
	fi
	if [ -n "$why" ]; then
		echo "$why; see $logs/$name.log"
	fi
}

bad=0
drivers=0
printf '\nrunning each driver against its fake endpoint (several minutes)\n'
while IFS=$'\t' read -r name _; do
	[ "$name" != node ] || continue
	drivers=$((drivers + 1))
	why=$(driver "$name" </dev/null)
	if [ -z "$why" ]; then
		printf '%-7s ready\n' "$name"
	else
		printf '%-7s not ready: %s\n' "$name" "$why"
		bad=1
	fi
done <<<"$pins"
[ "$drivers" -gt 0 ] || die "'agentprobe pins' names no driver"
[ "$bad" = 0 ] || exit 1
rm -r "$logs"
echo "preflight: every driver is ready"
