#!/usr/bin/env bash
# shellcheck disable=SC2016 # the fakes' own text is written here, unexpanded
# Tests setup.sh and preflight.sh without a machine: in throwaway home folders
# and a throwaway root, with every program that would fetch, install or need
# root replaced by a fake that records its calls, and with versions made up
# here, so the scripts can hold none of their own. Also checks, with a real
# bash and tmux, what the runbook says about typing a key.
#
#   bash tools/agent-study/test.sh      (make ci runs it)
#
# Without tmux or script the key check skips and says so; with
# SYNAPSE_REQUIRE_SANDBOX=1 (the repository's switch for "this host must have
# the tools") it fails instead.
set -uo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)

work=$(mktemp -d "${TMPDIR:-/tmp}/agent-study-test.XXXXXX")
sock=$work/tmux.sock
cleanup() {
	[ ! -S "$sock" ] || tmux -S "$sock" kill-server 2>/dev/null
	chmod -R u+w "$work"
	rm -r "$work"
}
trap cleanup EXIT

failures=0
pass() { echo "ok   - $1"; }
fail() {
	echo "FAIL - $1"
	failures=$((failures + 1))
}
check() { # DESCRIPTION COMMAND...
	local what=$1
	shift
	if "$@"; then pass "$what"; else fail "$what"; fi
}
exits() { # STATUS COMMAND...: it ends with exactly that exit status
	local want=$1 rc=0
	shift
	"$@" || rc=$?
	[ "$rc" = "$want" ]
}
has() { grep -qF -- "$2" "$1"; }
lacks() { ! grep -qF -- "$2" "$1"; }

# --- fakes -------------------------------------------------------------------

fakes=$work/fakes fix=$work/fixtures state=$work/state log=$work/calls
mkdir -p "$fakes" "$fix" "$state"
: >"$log"

script_file() { # PATH BODY: a bash script
	mkdir -p "$(dirname "$1")"
	printf '#!/usr/bin/env bash\n%s\n' "$2" >"$1"
	chmod +x "$1"
}

script_file "$fakes/id" 'case "$*" in
-u) echo "${FAKE_UID:-1000}" ;;
-nG*) echo "study" ;;
*) [ -e "$FAKE_STATE/user" ] ;;
esac'
script_file "$fakes/useradd" 'echo "useradd $*" >>"$FAKE_LOG"; touch "$FAKE_STATE/user"'
script_file "$fakes/chown" 'echo "chown $*" >>"$FAKE_LOG"'
script_file "$fakes/dpkg-query" 'grep -qxF "${!#}" "$FAKE_STATE/packages" 2>/dev/null && echo installed'
script_file "$fakes/apt-get" 'echo "apt-get $*" >>"$FAKE_LOG"
[ "$1" = install ] || exit 0
for a in "${@:2}"; do [[ $a == -* ]] || echo "$a" >>"$FAKE_STATE/packages"; done'
script_file "$fakes/curl" 'url=${!#} out=
while [ $# -gt 0 ]; do [ "$1" != --output ] || out=$2; shift; done
echo "curl $url" >>"$FAKE_LOG"
case "$url" in *"?mode=json"*) f=go.json ;; *) f=${url##*/} ;; esac
cp "$FIXTURES/$f" "$out"'
# Records what is unpacked.
script_file "$fakes/tar" 'echo "tar $*" >>"$FAKE_LOG"; exec /usr/bin/tar "$@"'
# The real bubblewrap is not what is under test here.
script_file "$fakes/bwrap" 'while [ $# -gt 0 ] && [ "$1" != -- ]; do shift; done; shift; exec "$@"'

# Made-up versions: nothing but the fake `agentprobe pins` names them.
go_v=1.2.3 node_v=5.6.7 claude_v=2.0.1 codex_v=0.1.0 agy_v=1.0.0 pi_v=3.4.5
claude_pkg=@anthropic-ai/claude-code-linux-x64 codex_pkg=@openai/codex
pi_pkg=@earendil-works/pi-coding-agent

script_file "$fix/agentprobe" '[ "$1" = pins ] && cat "$FIXTURES/pins"'

fake_go='case "$1" in
env) echo go'$go_v' ;;
build) [ ! -e "$FIXTURES/build-exits" ] || exit "$(cat "$FIXTURES/build-exits")"
	echo "go build" >>"$FAKE_LOG"; cp "$FIXTURES/agentprobe" "$3" ;;
esac'
# The fake npm installs a command that reports the version asked for, or the
# one FIXTURES/serves-NAME gives instead.
fake_npm='prefix= spec=${!#}
[[ " $* " == *" --ignore-scripts "* ]] || { echo "npm without --ignore-scripts" >&2; exit 9; }
while [ $# -gt 0 ]; do [ "$1" != --prefix ] || prefix=$2; shift; done
echo "npm $spec" >>"$FAKE_LOG"
pkg=${spec%@*} version=${spec##*@}
case "$pkg" in
*claude-code*) name=claude bin=node_modules/$pkg/claude ;;
*codex) name=codex bin=node_modules/.bin/codex ;;
*) name=pi bin=node_modules/.bin/pi ;;
esac
mkdir -p "$prefix/node_modules/$pkg" "$prefix/$(dirname "$bin")"
printf "{\"version\": \"%s\"}\n" "$version" >"$prefix/node_modules/$pkg/package.json"
says=$(cat "$FIXTURES/serves-$name" 2>/dev/null || echo "$version")
printf "#!/usr/bin/env bash\necho \"%s %s\"\n" "$name" "$says" >"$prefix/$bin"
chmod +x "$prefix/$bin"'

sum256() { sha256sum "$1" | cut -d' ' -f1; }
make_go() {
	script_file "$work/go-tree/go/bin/go" "$fake_go"
	tar -C "$work/go-tree" -czf "$fix/go$go_v.linux-amd64.tar.gz" go
	printf '[{"version":"go%s","files":[{"filename":"go%s.linux-amd64.tar.gz","sha256":"%s"}]}]\n' \
		"$go_v" "$go_v" "$(sum256 "$fix/go$go_v.linux-amd64.tar.gz")" >"$fix/go.json"
}
make_node() {
	local dir=node-v$node_v-linux-x64
	script_file "$work/node-tree/$dir/bin/node" "echo v$node_v"
	script_file "$work/node-tree/$dir/bin/npm" "$fake_npm"
	tar -C "$work/node-tree" -cJf "$fix/$dir.tar.xz" "$dir"
	printf '%s  %s\n' "$(sum256 "$fix/$dir.tar.xz")" "$dir.tar.xz" >"$fix/SHASUMS256.txt"
}
agy_file=agy_cli_linux_x64.tar.gz
make_agy() { # the pinned release, as its address serves it, and its checksums
	script_file "$work/agy-tree/antigravity" "echo $agy_v"
	# The same bytes every time, so that rebuilding it restores the release the
	# pins name.
	tar -C "$work/agy-tree" --mtime=@0 -czf "$fix/$agy_file" antigravity
	agy_archive=$(sum256 "$fix/$agy_file")
	agy_program=$(sum256 "$work/agy-tree/antigravity")
}
make_go
make_node
make_agy

pins() { # CODEX_VERSION: writes what the fake agentprobe prints
	{
		printf '%s\t%s\t%s\n' node "$node_v" native claude "$claude_v" "npm $claude_pkg" \
			codex "$1" "npm $codex_pkg"
		printf 'agy\t%s\tnative\t%s\t%s\n' "$agy_v" "$agy_archive" "$agy_program"
		printf '%s\t%s\t%s\n' pi "$pi_v" "npm $pi_pkg"
	} >"$fix/pins"
}
pins "$codex_v"

# The repository the fake machine clones: two commits.
export GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL=/dev/null
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE
src=$work/src
src_git() {
	git -C "$src" -c user.name=test -c user.email=test@example.invalid -c commit.gpgsign=false "$@"
}
mkdir -p "$src/prototype"
printf 'module x\n\ngo %s\n' "$go_v" >"$src/prototype/go.mod"
printf '/runs/\n' >"$src/prototype/.gitignore"
git init -q "$src"
src_git add -A
src_git commit -qm one
commit1=$(git -C "$src" rev-parse HEAD)
printf 'two\n' >"$src/prototype/two"
src_git add -A
src_git commit -qm two
commit2=$(git -C "$src" rev-parse HEAD)

# setup HOME [VAR=VALUE...] -- ARGS: setup.sh on a machine with only the fakes.
setup() {
	local home=$1 extra=()
	shift
	while [ "$1" != -- ]; do
		extra+=("$1")
		shift
	done
	shift
	mkdir -p "$home"
	env -i HOME="$home" PATH="$fakes:/usr/bin:/bin" FIXTURES="$fix" FAKE_STATE="$state" FAKE_LOG="$log" \
		GIT_CONFIG_NOSYSTEM=1 AGENT_STUDY_REPO_URL="$src" "${extra[@]}" \
		bash "$here/setup.sh" "$@" >"$work/out" 2>&1
}
fails() { ! "$@"; }
# Every file and link under a folder, with what would show a change to it.
snapshot() {
	(cd "$1" && find . \( -type f -o -type l \) ! -path '*/.git/*' -printf '%p %s %T@ %l\n' | sort)
}

# --- arguments and who runs what --------------------------------------------

h=$work/refused
for bad in '' main "${commit1:0:12}" "${commit1^^}x" "${commit1}0" "$commit1 " "--upload-pack=x"; do
	check "a COMMIT that is not a full id is refused: '$bad'" fails setup "$h" -- user "$bad"
done
check "a refused COMMIT leaves nothing behind" test -z "$(ls -A "$h")"
check "user refuses to run as root" fails setup "$h" FAKE_UID=0 -- user "$commit1"
check "  and says why" has "$work/out" "not root"
check "system refuses an ordinary user" fails setup "$h" -- system
check "  and says why" has "$work/out" "must run as root"
check "no arguments is an error" fails setup "$h" --
check "an extra argument is an error" fails setup "$h" FAKE_UID=0 -- system now

# --- system, in a stand-in root ----------------------------------------------

root=$work/root
system() { setup "$work/roothome" FAKE_UID=0 AGENT_STUDY_ROOT="$root" -- system; }
check "system refuses a server whose root has no ssh key" fails system
check "  and installs nothing" lacks "$log" apt-get
mkdir -p "$root/root/.ssh"
echo "made-up public key" >"$root/root/.ssh/authorized_keys"
: >"$log"
check "system succeeds on a fresh server" system
for pkg in bubblewrap passt strace util-linux ripgrep python3 git curl tmux rsync dbus-daemon; do
	check "  it installs $pkg" grep -qE "^apt-get install .* $pkg( |$)" "$log"
done
check "  it creates the user with no password" has "$log" "useradd -m -d /home/study -s /bin/bash -p * study"
keys=$root/home/study/.ssh/authorized_keys
check "  the user gets root's ssh key" cmp -s "$keys" "$root/root/.ssh/authorized_keys"
check "  with modes 700 and 600" test "$(stat -c %a "$root/home/study/.ssh") $(stat -c %a "$keys")" = "700 600"
before=$(snapshot "$root")
: >"$log"
check "system succeeds again" system
check "  without apt-get" lacks "$log" apt-get
check "  without useradd" lacks "$log" useradd
check "  changing no file" test "$before" = "$(snapshot "$root")"
rm "$keys"
ln -s "$work/elsewhere" "$keys"
check "system will not write through a planted link" fails system
check "  and leaves its target alone" test ! -e "$work/elsewhere"

# --- the ptrace setting a plan sign-in needs ---------------------------------

rm "$keys" # the link planted above
scope=$root/proc/sys/kernel/yama/ptrace_scope
conf=$root/etc/sysctl.d/90-agent-study-ptrace.conf
mkdir -p "${scope%/*}"
echo 0 >"$scope"
check "system raises ptrace_scope from 0" system
check "  at once" test "$(cat "$scope")" = 1
check "  and for later boots" test "$(cat "$conf")" = "kernel.yama.ptrace_scope = 1"
before=$(snapshot "$root")
check "system succeeds again" system
check "  changing no file" test "$before" = "$(snapshot "$root")"
rm "$conf"
check "system keeps a setting of 1 for later boots" system
check "  in its own file" test -f "$conf"
rm "$conf"
echo 2 >"$scope"
check "system leaves a stricter setting alone" system
check "  as it was" test "$(cat "$scope")" = 2
check "  and writes no file" test ! -e "$conf"
rm "$scope"
check "system goes on where the setting cannot be read" system
check "  saying a sign-in run will refuse" has "$work/out" "will refuse this machine"

# --- user ------------------------------------------------------------------

h=$work/home
: >"$log"
check "user succeeds on a fresh machine" setup "$h" -- user "$commit1"
[ "$failures" = 0 ] || cat "$work/out"
check "  the clone is at COMMIT" test "$(git -C "$h/thesis" rev-parse HEAD)" = "$commit1"
for row in "node $node_v" "claude $claude_v" "codex $codex_v" "agy $agy_v" "pi $pi_v"; do
	read -r name version <<<"$row"
	check "  the table shows $name at $version" grep -qE "^$name +$version +$version\$" "$work/out"
done
check "  npm is asked for exact versions" has "$log" "npm $pi_pkg@$pi_v"
check "  the login shell gets the PATH" has "$h/.profile" '$HOME/.local/bin:$HOME/.local/go/bin'
check "  the results folder is there for a release that ran no batch" test -d "$h/thesis/prototype/runs"
before=$(snapshot "$h")
: >"$log"
check "user succeeds again" setup "$h" -- user "$commit1"
check "  fetching nothing" lacks "$log" curl
check "  installing nothing" lacks "$log" "npm "
check "  building nothing" lacks "$log" "go build"
check "  changing no file" test "$before" = "$(snapshot "$h")"

mkdir -p "$h/thesis/prototype/runs/pilot"
: >"$log"
check "run records do not count as local changes" setup "$h" -- user "$commit2"
check "  the clone moves to the new COMMIT" test "$(git -C "$h/thesis" rev-parse HEAD)" = "$commit2"
check "  agentprobe is built again" has "$log" "go build"
check "  and nothing is fetched" lacks "$log" curl
echo edited >>"$h/thesis/prototype/go.mod"
check "a clone with local changes is refused" fails setup "$h" -- user "$commit2"
check "  and says so" has "$work/out" "local changes"
git -C "$h/thesis" checkout -q prototype/go.mod
check "a commit the repository does not have is refused" fails setup "$h" -- user "$(printf '0%.0s' {1..40})"
check "  and says it must be pushed" has "$work/out" "pushed"

pins 0.2.0
: >"$log"
check "a new pin is installed" setup "$h" -- user "$commit2"
check "  only that tool" test "$(grep -c '^npm ' "$log")" = 1
pins "$codex_v"

echo 9.9.9 >"$fix/serves-pi"
h=$work/mismatch
check "a tool at another version ends the setup with status 3" exits 3 setup "$h" -- user "$commit1"
check "  the table names it" grep -qE "^pi +$pi_v +9.9.9  MISMATCH\$" "$work/out"
check "  and the others are still installed" grep -qE "^codex +$codex_v +$codex_v\$" "$work/out"
check "  and says which state that is" has "$work/out" "everything installed, but"
check "  a second run says the same" exits 3 setup "$h" -- user "$commit1"
check "setup.sh check gives 3 for it too" exits 3 setup "$h" -- check
check "  but not for a tool that matches" setup "$h" -- check codex
check "  and fails on a tool no pin names" fails setup "$h" -- check nothing
# A mismatch is status 3 only when it is the one thing wrong.
echo tampered >>"$fix/$agy_file"
h=$work/mismatch-and-failure
check "a mismatch beside a failed step is status 1, not 3" exits 1 setup "$h" -- user "$commit1"
check "  with both shown" grep -qE "^pi +$pi_v +9.9.9  MISMATCH\$" "$work/out"
check "  and the failed one named" has "$work/out" "did not install: agy"
make_agy
echo nothing >"$fix/serves-pi"
h=$work/silent
check "a tool that reports no version is status 1, not 3" exits 1 setup "$h" -- user "$commit1"
check "  shown as missing" grep -qE "^pi +$pi_v +missing  MISMATCH\$" "$work/out"
rm "$fix/serves-pi"
echo 3 >"$fix/build-exits"
h=$work/build-three
check "a step that itself fails with status 3 is status 1" exits 1 setup "$h" -- user "$commit1"
rm "$fix/build-exits"

# Antigravity: the pinned release from its own address, checked before it is
# unpacked or run, and nothing else in its place.
release=https://github.com/google-antigravity/antigravity-cli/releases/download/$agy_v/$agy_file
agy_downloads() { [ "$(grep -c "^curl .*agy" "$log")" = "$1" ]; }
pinned_agy() { [ -x "$1/.local/bin/agy" ] && [ "$(sum256 "$1/.local/bin/agy")" = "$agy_program" ]; }
# 1.4.0 is the version pinned before this one, which a machine set up then
# holds. The file beside it is what a set-up that asked the vendor's manifest
# left.
other_agy() {
	script_file "$1/.local/bin/agy" "echo 1.4.0"
	printf 'left by an earlier set-up\n' >"$1/.local/agent-study/agy.sha512"
}

h=$work/agy
: >"$log"
check "user installs Antigravity" setup "$h" -- user "$commit1"
check "  from the release address of the pinned version" has "$log" "curl $release"
check "  and asks for no other agy download" agy_downloads 1
check "  the pinned program" pinned_agy "$h"
: >"$log"
check "a second set-up leaves the pinned version in place" setup "$h" -- user "$commit1"
check "  the same program" pinned_agy "$h"
check "  downloading nothing" agy_downloads 0
chmod a-x "$h/.local/bin/agy"
check "a program that cannot be run is installed again" setup "$h" -- user "$commit1"
check "  and can be" pinned_agy "$h"

other_agy "$h"
check "another installed version is a mismatch" exits 3 setup "$h" -- check agy
: >"$log"
check "  which set-up replaces" setup "$h" -- user "$commit1"
check "  with the pinned program" pinned_agy "$h"
check "  the table says so" grep -qE "^agy +$agy_v +$agy_v\$" "$work/out"

# A download that fails leaves what was there and tries nothing else.
other_agy "$h"
mv "$fix/$agy_file" "$work/agy.kept"
: >"$log"
check "a failed download is a failed set-up, not a mismatch" exits 1 setup "$h" -- user "$commit1"
check "  asked for once, at the pinned address" has "$log" "curl $release"
check "  and nowhere else" agy_downloads 1
check "  the old program is left" test "$("$h/.local/bin/agy")" = 1.4.0
h=$work/agy-unfetched
check "a failed download on a fresh machine" exits 1 setup "$h" -- user "$commit1"
check "  installs no agy" test ! -e "$h/.local/bin/agy"
mv "$work/agy.kept" "$fix/$agy_file"

echo tampered >>"$fix/$agy_file"
h=$work/agy-archive
: >"$log"
check "an archive that does not match its sha256 fails the set-up" exits 1 setup "$h" -- user "$commit1"
check "  saying so" has "$work/out" "checksum of $agy_file does not match"
check "  and is not unpacked" lacks "$log" "$agy_file antigravity"
check "  nothing installed" test ! -e "$h/.local/bin/agy"
make_agy
pins "$codex_v"

# The archive is the recorded one and the program in it is not. It says in a
# file that it was run.
agy_program=$(printf '0%.0s' {1..64})
pins "$codex_v"
script_file "$work/agy-tree/antigravity" "touch '$work/agy.ran'; echo $agy_v"
tar -C "$work/agy-tree" -czf "$fix/$agy_file" antigravity
agy_archive=$(sum256 "$fix/$agy_file")
pins "$codex_v"
h=$work/agy-program
check "a program that does not match its sha256 fails the set-up" exits 1 setup "$h" -- user "$commit1"
check "  saying so" has "$work/out" "checksum of antigravity does not match"
check "  nothing installed" test ! -e "$h/.local/bin/agy"
check "  and it is never run" test ! -e "$work/agy.ran"

tar -C "$work/go-tree" -czf "$fix/$agy_file" go
agy_archive=$(sum256 "$fix/$agy_file")
pins "$codex_v"
h=$work/agy-empty
check "an archive without the program fails the set-up" exits 1 setup "$h" -- user "$commit1"
check "  nothing installed" test ! -e "$h/.local/bin/agy"
make_agy
pins "$codex_v"

for sums in "" "$agy_archive" "$agy_archive	${agy_program:1}" "${agy_archive^^}	$agy_program" \
	"$agy_archive	$agy_program	more"; do
	printf 'agy\t%s\tnative\t%s\n' "$agy_v" "$sums" >"$fix/pins"
	h=$work/agy-sums
	: >"$log"
	check "an agy pin without two checksums installs nothing: '${sums//	/ }'" fails setup "$h" -- user "$commit1"
	check "  nothing downloaded" agy_downloads 0
	check "  nothing installed" test ! -e "$h/.local/bin/agy"
done
# A pin without checksums verifies nothing, whatever version is installed.
pins "$codex_v"
h=$work/agy-unsummed
check "set-up with the pinned program installed" setup "$h" -- user "$commit1"
printf 'agy\t%s\tnative\t\n' "$agy_v" >"$fix/pins"
check "  and an agy pin without checksums still fails it" fails setup "$h" -- user "$commit1"
check "  saying so" has "$work/out" "records no checksums for agy"
pins "$codex_v"

echo tampered >>"$fix/node-v$node_v-linux-x64.tar.xz"
h=$work/bad-node
check "a Node download that does not match its checksum is not installed" exits 1 setup "$h" -- user "$commit1"
check "  nothing of it" test ! -e "$h/.local/node"
check "  and says so" has "$work/out" "does not match"
make_node
echo tampered >>"$fix/go$go_v.linux-amd64.tar.gz"
h=$work/bad-go
check "a Go download that does not match its checksum is not installed" exits 1 setup "$h" -- user "$commit1"
check "  nothing of it" test ! -e "$h/.local/go"
make_go

printf 'node\t../../x\tnative\n' >"$fix/pins"
h=$work/bad-pins
check "a pin that is not a version is refused" fails setup "$h" -- user "$commit1"
check "  and says so" has "$work/out" "no exact version"
pins "$codex_v"

# --- preflight -------------------------------------------------------------

pf=$work/preflight
mkdir -p "$pf/tools/agent-study" "$pf/prototype"
cp "$here/setup.sh" "$here/preflight.sh" "$pf/tools/agent-study/"
ph=$work/preflight-home
for row in "node v$node_v" "claude $claude_v" "codex $codex_v" "agy $agy_v" "pi $pi_v"; do
	read -r name version <<<"$row"
	script_file "$ph/.local/bin/$name" "echo $version"
done
cp "$fakes/bwrap" "$ph/.local/bin/bwrap"
# go test, answering as FIXTURES/tests-PACKAGE says: one outcome, or none.
script_file "$ph/.local/go/bin/go" 'if env | grep -q made-up-credential; then echo "credential seen" >>"$FAKE_LOG"; fi
[ "$1" != build ] || { cp "$FIXTURES/agentprobe" "$3"; exit; }
pkg=${!#}; pkg=${pkg##*/}
how=$(cat "$FIXTURES/tests-$pkg" 2>/dev/null || echo pass)
if [ "$2" = -list ]; then
	[ "$how" != nobuild ] || { echo "build failed"; exit 1; }
	[ "$how" = none ] || printf "TestRealCLIOne\nTestRealCLITwo\n"
	echo "ok x 0.1s"
	exit
fi
echo "go test $pkg" >>"$FAKE_LOG"
event() { printf "{\"Action\":\"%s\",\"Test\":\"%s\"}\n" "$1" "$2"; }
event pass TestRealCLIOne
case "$how" in
pass) event pass TestRealCLITwo ;;
skip) event skip TestRealCLITwo ;;
subskip) event skip TestRealCLITwo/part; event pass TestRealCLITwo ;;
fail) event fail TestRealCLITwo; exit 1 ;;
missing) ;;
crash) event pass TestRealCLITwo; exit 2 ;;
esac'

pfroot=$work/preflight-root
pfscope=$pfroot/proc/sys/kernel/yama/ptrace_scope
mkdir -p "${pfscope%/*}"
echo 1 >"$pfscope"
preflight() {
	env -i HOME="$ph" PATH=/usr/bin:/bin TMPDIR="$work" FIXTURES="$fix" FAKE_LOG="$log" \
		AGENT_STUDY_ROOT="$pfroot" \
		CLAUDE_CODE_OAUTH_TOKEN=made-up-credential-1 AGENTPROBE_PI_API_KEY=made-up-credential-2 \
		AGENTPROBE_AGY_API_KEY=made-up-credential-3 GEMINI_API_KEY=made-up-credential-4 \
		bash "$pf/tools/agent-study/preflight.sh" >"$work/out" 2>&1
}
: >"$log"
check "preflight passes when every driver's tests pass" preflight
[ "$failures" = 0 ] || cat "$work/out"
for name in claude codex agy pi; do
	check "  $name is ready" grep -qE "^$name +ready\$" "$work/out"
done
check "  no credential reaches anything it runs" lacks "$log" "credential seen"
for how in skip subskip fail missing crash none nobuild; do
	echo "$how" >"$fix/tests-codex"
	check "preflight fails when a driver's tests end: $how" fails preflight
	check "  codex is not ready" grep -qE "^codex +not ready: " "$work/out"
	check "  the others still are" grep -qE "^pi +ready\$" "$work/out"
done
echo skip >"$fix/tests-codex"
preflight
check "a skipped test is named as the reason" grep -qE "^codex +not ready: skipped: TestRealCLITwo" "$work/out"
rm "$fix/tests-codex"

script_file "$ph/.local/bin/pi" "echo 9.9.9"
: >"$log"
check "preflight fails on a tool at another version" fails preflight
check "  naming the driver and both versions" grep -qE "^pi +not ready: not at its pinned version: pi $pi_v 9.9.9 MISMATCH" "$work/out"
check "  without running its tests" lacks "$log" "go test pi"
rm "$ph/.local/bin/pi"
check "preflight fails on a missing tool" fails preflight
check "  saying it is missing" grep -qE "^pi +not ready: .*missing MISMATCH" "$work/out"
script_file "$ph/.local/bin/pi" "echo $pi_v"
script_file "$ph/.local/bin/node" "echo v1.0.0"
check "preflight fails on the wrong Node" fails preflight
for name in codex pi; do
	check "  for $name, which runs on it" grep -qE "^$name +not ready: .*node $node_v 1.0.0 MISMATCH" "$work/out"
done
check "  and not for claude, which does not" grep -qE "^claude +ready\$" "$work/out"

script_file "$ph/.local/bin/node" "echo v$node_v"
echo 0 >"$pfscope"
check "preflight fails where a command could read the CLI's memory" fails preflight
for name in claude agy; do
	check "  $name is not ready" grep -qE "^$name +not ready: kernel.yama.ptrace_scope is 0" "$work/out"
done
check "  the others still are" grep -qE "^codex +ready\$" "$work/out"
rm "$pfscope"
check "preflight fails where the setting cannot be read" fails preflight
check "  agy is not ready" grep -qE "^agy +not ready: kernel.yama.ptrace_scope is unreadable" "$work/out"
echo 1 >"$pfscope"
check "preflight passes again" preflight

# --- the key typed at a hidden prompt ----------------------------------------

# wait_for COMMAND...: up to ten seconds for it to succeed.
wait_for() {
	local _
	for _ in {1..100}; do
		"$@" && return 0
		sleep 0.1
	done
	return 1
}

key_check() {
	local missing=''
	for prog in tmux script stty; do
		command -v "$prog" >/dev/null 2>&1 || missing="$missing $prog"
	done
	if [ -n "$missing" ]; then
		local msg="the typed-key check needs$missing, which is not installed"
		if [ "${SYNAPSE_REQUIRE_SANDBOX:-}" = 1 ]; then
			fail "$msg, and SYNAPSE_REQUIRE_SANDBOX=1 says this host must have it"
		else
			echo "SKIP - $msg"
		fi
		return
	fi

	local home=$work/keyhome key spid pid var=AGENTPROBE_PI_API_KEY
	key="made-up-key-$RANDOM$RANDOM$RANDOM"
	printf '%s\n' "$key" >"$work/pattern"
	mkdir -p "$home"
	script_file "$work/batch.sh" "echo \$\$ >'$work/batch.pid.new'
mv '$work/batch.pid.new' '$work/batch.pid'
exec sleep 120"
	t() { env -i HOME="$home" PATH=/usr/bin:/bin TERM=xterm tmux -S "$sock" -f /dev/null "$@"; }
	typed() {
		t send-keys -t batch -l "$1"
		t send-keys -t batch Enter
	}
	t new-session -d -s batch 'bash --noprofile --norc -i' || {
		fail "tmux starts a session"
		return
	}
	local tty
	tty=$(t display -p -t batch '#{pane_tty}')
	# `read -s` leaves the terminal reading whole lines with echo off; the
	# shell's own line editor does not.
	hidden_prompt() {
		local modes
		modes=" $(stty -a -F "$tty" | tr '\n' ' ') "
		[[ $modes == *" icanon "* && $modes == *" -echo "* ]]
	}
	typed "read -rs $var && export $var"
	check "the hidden prompt comes up" wait_for hidden_prompt
	typed "$key"
	typed "bash $work/batch.sh"
	if ! wait_for test -e "$work/batch.pid"; then
		fail "the batch starts after the key is typed"
		return
	fi
	pid=$(cat "$work/batch.pid")

	in_environment() { tr '\0' '\n' <"/proc/$pid/environ" | grep -qxF -- "$var=$key"; }
	check "the key is in the batch's environment" wait_for in_environment
	check "the key is on no command line" test -z "$(grep -laF -f "$work/pattern" /proc/[0-9]*/cmdline 2>/dev/null)"
	t capture-pane -p -S - -t batch >"$work/screen"
	check "the screen shows the line that was typed" has "$work/screen" "read -rs $var"
	check "  and not the key" lacks "$work/screen" "$key"

	# A terminal attached and then lost, as when the connection drops.
	mkfifo "$work/keyboard"
	exec 7<>"$work/keyboard"
	env -i HOME="$home" PATH=/usr/bin:/bin TERM=xterm \
		script -qfc "tmux -S '$sock' attach -t batch" /dev/null <&7 >/dev/null 2>&1 &
	spid=$!
	attached() { [ -n "$(t list-clients)" ]; }
	detached() { [ -z "$(t list-clients)" ]; }
	check "a terminal attaches" wait_for attached
	kill -KILL "$spid"
	wait "$spid" 2>/dev/null
	exec 7>&-
	check "losing it detaches" wait_for detached
	check "  the session stays" t has-session -t batch
	check "  and the batch keeps running" kill -0 "$pid"

	kill "$pid"
	typed "history -a"
	check "the shell's history is written" wait_for has "$home/.bash_history" "history -a"
	check "  with the line that was typed" has "$home/.bash_history" "read -rs $var && export $var"
	check "  and not the key" lacks "$home/.bash_history" "$key"
	check "no file in the home folder holds the key" test -z "$(grep -rlF -f "$work/pattern" "$home")"

	# The runbook's safety net, for a key pasted at the shell prompt by mistake.
	ended() { ! t has-session -t batch 2>/dev/null; }
	typed "unset HISTFILE"
	typed ": typed-after-unset"
	typed "exit"
	check "after unset HISTFILE the shell ends" wait_for ended
	check "  and saves nothing typed after it" lacks "$home/.bash_history" "typed-after-unset"
}
key_check

# The committed list of pilot tasks still names ten tasks of the suite, so a
# regenerated suite that drops one fails here and not on the rented machine.
pilot_ids() {
	local ids=$here/../../prototype/agentprobe/pilot-ids.txt
	selects() { python3 -I "$here/tasks.py" select --ids "$ids" --out "$work/pilot-tasks.jsonl" >/dev/null; }
	check "the pilot's id file selects ten tasks of the suite" selects
	check "  and writes ten lines" [ "$(wc -l <"$work/pilot-tasks.jsonl" 2>/dev/null)" = 10 ]
}
pilot_ids

if [ "$failures" != 0 ]; then
	echo "agent-study test: $failures failed"
	exit 1
fi
echo "agent-study test: ok"
