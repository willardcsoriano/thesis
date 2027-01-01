#!/usr/bin/env bash
# Takes a fresh rented Debian 13 server to ready for the agent command study
# (docs/agent-study-runbook.md). It is one file: it needs nothing else from the
# repository until it has cloned it.
#
#   setup.sh system        as root: the Debian packages and the user `study`
#   setup.sh user COMMIT   as `study`: Go, the repository at COMMIT,
#                          agentprobe, and each agent tool at its pin
#   setup.sh check [TOOL]  compare each installed tool with its pin
#
# Safe to run again: each step looks before it acts. It holds no agent tool's
# version or checksum: `agentprobe pins`, built from the clone, does.
#
# Exit status of `user`, which tools/rent/hold.sh decides by:
#   0      every step succeeded and every installed version matched
#   3      every step succeeded and the only problem is a version that differs
#   other  a step failed, or a tool reports no version at all
# `check` gives the same three for the tools it names.
#
# Node comes from nodejs.org, not from apt: Debian 13 ships Node 20 and Pi
# needs 22.19 or later (its package.json "engines"), so the version is a pin
# like the others.
set -euo pipefail
set +x
umask 022

STUDY_USER=study
PACKAGES=(bubblewrap passt strace util-linux ripgrep python3 git curl
	ca-certificates tmux iproute2 xz-utils rsync dbus-daemon)
# Where the repository is cloned from.
REPO_URL=${AGENT_STUDY_REPO_URL:-https://github.com/willardcsoriano/thesis.git}
# Antigravity's releases, one folder for each version.
AGY_RELEASES=https://github.com/google-antigravity/antigravity-cli/releases/download

REPO=$HOME/thesis
STATE=$HOME/.local/agent-study
BIN=$HOME/.local/bin
AGENTPROBE=${AGENTPROBE:-$BIN/agentprobe}
MISMATCH_EXIT=3
mismatch_only= # set just before leaving with MISMATCH_EXIT

say() { printf 'setup: %s\n' "$*"; }
die() {
	printf 'setup: %s\n' "$*" >&2
	exit 1
}

usage() {
	die "usage: setup.sh system | setup.sh user COMMIT | setup.sh check [TOOL...]"
}

# --- system, as root -------------------------------------------------------

# A run on a plan sign-in hands each turn its copy of the token once; a command
# the agent runs must then not read it from the CLI's memory, which needs
# kernel.yama.ptrace_scope of 1 or more. A stricter setting is left as it is.
restrict_ptrace() { # ROOT
	local scope=$1/proc/sys/kernel/yama/ptrace_scope
	local conf=$1/etc/sysctl.d/90-agent-study-ptrace.conf
	local line='kernel.yama.ptrace_scope = 1' now
	if ! now=$(cat "$scope" 2>/dev/null); then
		say "warning: $scope cannot be read; a run on a plan sign-in will refuse this machine"
		return 0
	fi
	case "$now" in
	0 | 1) ;;
	*) return 0 ;;
	esac
	mkdir -p "${conf%/*}"
	[ "$(cat "$conf" 2>/dev/null)" = "$line" ] || printf '%s\n' "$line" >"$conf"
	if [ "$now" = 0 ]; then
		say "setting $line"
		printf '1\n' >"$scope"
	fi
}

system_setup() {
	[ "$(id -u)" = 0 ] || die "'system' must run as root"
	# AGENT_STUDY_ROOT stands in for / in the tests.
	local root=${AGENT_STUDY_ROOT:-}
	local keys=$root/root/.ssh/authorized_keys
	[ -s "$keys" ] ||
		die "$keys is missing or empty; without it nobody could log in as $STUDY_USER"

	local pkg missing=()
	for pkg in "${PACKAGES[@]}"; do
		[ "$(dpkg-query -W -f '${db:Status-Status}' "$pkg" 2>/dev/null || true)" = installed ] ||
			missing+=("$pkg")
	done
	if [ ${#missing[@]} -gt 0 ]; then
		say "installing ${missing[*]}"
		DEBIAN_FRONTEND=noninteractive apt-get update
		DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends "${missing[@]}"
	fi

	if ! id "$STUDY_USER" >/dev/null 2>&1; then
		say "creating the user $STUDY_USER"
		# '*' is no password at all: only the ssh key lets anyone in.
		useradd -m -d "/home/$STUDY_USER" -s /bin/bash -p '*' "$STUDY_USER"
	fi
	case " $(id -nG "$STUDY_USER") " in
	*" sudo "*) die "$STUDY_USER is in the sudo group; the agents run as this user and must not be" ;;
	esac

	restrict_ptrace "$root"

	# Root writes into the user's folder here, so a link planted there by
	# that user must not send the write somewhere else.
	local ssh=$root/home/$STUDY_USER/.ssh
	if [ -L "$ssh" ] || [ -L "$ssh/authorized_keys" ]; then
		die "$ssh or its authorized_keys is a link; remove it and run again"
	fi
	mkdir -p "$ssh"
	cmp -s "$keys" "$ssh/authorized_keys" || cp "$keys" "$ssh/authorized_keys"
	chmod 700 "$ssh"
	chmod 600 "$ssh/authorized_keys"
	chown -h "$STUDY_USER:$STUDY_USER" "$ssh" "$ssh/authorized_keys"
	say "system ready; next, as $STUDY_USER: bash setup.sh user COMMIT"
}

# --- user ------------------------------------------------------------------

fetch() { # URL FILE
	curl --fail --silent --show-error --location --proto '=https' --proto-redir '=https' \
		--retry 3 --output "$2" "$1"
}

verify() { # sha256sum|sha512sum EXPECTED FILE
	local got
	got=$("$1" "$3" | cut -d' ' -f1)
	if [ -z "$2" ] || [ "${got,,}" != "${2,,}" ]; then
		die "the checksum of ${3##*/} does not match the one expected; nothing installed from it"
	fi
}

replace_dir() { # NEW DIR
	if [ -e "$2" ]; then
		mv "$2" "$(mktemp -d "$TMP/old.XXXXXX")/"
	fi
	mkdir -p "$(dirname "$2")"
	mv "$1" "$2"
}

link() { # TARGET LINK
	[ "$(readlink "$2" 2>/dev/null || true)" = "$1" ] || ln -sfn "$1" "$2"
}

clone_repo() {
	if [ ! -e "$REPO" ]; then
		if [ -e "$REPO.partial" ]; then
			chmod -R u+w "$REPO.partial"
			rm -r "$REPO.partial"
		fi
		say "cloning the repository"
		git clone --quiet "$REPO_URL" "$REPO.partial"
		mv "$REPO.partial" "$REPO"
	fi
	[ -d "$REPO/.git" ] || die "$REPO exists and is not a git checkout; move it away and run again"
	local changes
	changes=$(git -C "$REPO" status --porcelain)
	[ -z "$changes" ] ||
		die "$REPO has local changes, so what would be built is not $commit; commit or remove them first"
	if ! git -C "$REPO" cat-file -e "$commit^{commit}" 2>/dev/null; then
		git -C "$REPO" fetch --quiet origin
	fi
	git -C "$REPO" cat-file -e "$commit^{commit}" 2>/dev/null ||
		die "commit $commit is not in the repository; it must be pushed first"
	if [ "$(git -C "$REPO" rev-parse HEAD)" != "$commit" ]; then
		git -C "$REPO" checkout --quiet --detach "$commit"
	fi
}

install_go() {
	local want have='' dir=$HOME/.local/go
	want=$(awk '$1 == "go" { print $2; exit }' "$REPO/prototype/go.mod")
	[[ $want =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || die "prototype/go.mod names no exact go version"
	if [ -x "$dir/bin/go" ]; then
		have=$("$dir/bin/go" env GOVERSION 2>/dev/null || true)
	fi
	if [ "$have" != "go$want" ]; then
		say "installing go $want"
		local file=go$want.linux-amd64.tar.gz sum
		fetch 'https://go.dev/dl/?mode=json&include=all' "$TMP/go.json"
		sum=$(python3 -I -c '
import json, sys
for release in json.load(open(sys.argv[1])):
    for f in release["files"]:
        if f["filename"] == sys.argv[2]:
            print(f["sha256"])
            sys.exit(0)
sys.exit("go.dev lists no " + sys.argv[2])
' "$TMP/go.json" "$file")
		fetch "https://go.dev/dl/$file" "$TMP/$file"
		verify sha256sum "$sum" "$TMP/$file"
		tar -C "$TMP" -xzf "$TMP/$file"
		replace_dir "$TMP/go" "$dir"
	fi
}

build_agentprobe() {
	local stamp=$STATE/agentprobe.commit
	if [ -x "$BIN/agentprobe" ] && [ "$(cat "$stamp" 2>/dev/null || true)" = "$commit" ]; then
		return 0
	fi
	say "building agentprobe"
	(cd "$REPO/prototype" && CGO_ENABLED=0 "$HOME/.local/go/bin/go" build -o "$BIN/agentprobe" ./cmd/agentprobe)
	printf '%s\n' "$commit" >"$stamp"
}

# tool_version prints the version the installed NAME reports, or nothing. The
# tool is run with no network, no credential and nothing it can write to.
tool_version() { # NAME
	local out
	[ -x "$BIN/$1" ] || return 0
	out=$(timeout 60 bwrap --unshare-all --die-with-parent --ro-bind / / --dev /dev --proc /proc \
		--tmpfs /run --clearenv --setenv PATH "$PATH" --setenv HOME /run --setenv TMPDIR /run \
		--setenv DISABLE_AUTOUPDATER 1 --setenv AGY_CLI_DISABLE_AUTO_UPDATE true \
		-- "$BIN/$1" --version 2>&1) || true
	if [[ $out =~ [0-9]+\.[0-9]+\.[0-9]+([-+][0-9A-Za-z.]+)? ]]; then
		printf '%s\n' "${BASH_REMATCH[0]}"
	fi
}

install_node() { # VERSION
	local dir=$HOME/.local/node have=''
	if [ -x "$dir/bin/node" ]; then
		have=$("$dir/bin/node" --version 2>/dev/null || true)
	fi
	if [ "$have" != "v$1" ]; then
		say "installing node $1"
		local file=node-v$1-linux-x64.tar.xz base=https://nodejs.org/dist/v$1 sum
		fetch "$base/SHASUMS256.txt" "$TMP/SHASUMS256.txt"
		sum=$(awk -v f="$file" '$2 == f { print $1 }' "$TMP/SHASUMS256.txt")
		fetch "$base/$file" "$TMP/$file"
		verify sha256sum "$sum" "$TMP/$file"
		tar -C "$TMP" -xJf "$TMP/$file"
		replace_dir "$TMP/node-v$1-linux-x64" "$dir"
	fi
	link "$dir/bin/node" "$BIN/node"
	link "$dir/bin/npm" "$BIN/npm"
}

# The command an npm tool puts in its folder, from that folder.
npm_command() { # NAME PACKAGE
	case "$2" in
	# Claude Code's platform package is the program itself, with no command
	# link of its own.
	@anthropic-ai/claude-code-linux-x64) printf 'node_modules/%s/claude\n' "$2" ;;
	*) printf 'node_modules/.bin/%s\n' "$1" ;;
	esac
}

package_version() { # PACKAGE_JSON
	python3 -I -c 'import json, sys; print(json.load(open(sys.argv[1]))["version"])' "$1" 2>/dev/null || true
}

install_npm() { # NAME PACKAGE VERSION
	local dir=$STATE/tools/$1 bin
	bin=$(npm_command "$1" "$2")
	if [ "$(package_version "$dir/node_modules/$2/package.json")" != "$3" ] || [ ! -x "$dir/$bin" ]; then
		say "installing $1 $3 (npm, install scripts off)"
		mkdir -p "$TMP/$1"
		"$BIN/npm" install --prefix "$TMP/$1" --ignore-scripts --no-audit --no-fund \
			--save-exact "$2@$3"
		[ -x "$TMP/$1/$bin" ] || die "$2@$3 installed no command at $bin"
		replace_dir "$TMP/$1" "$dir"
	fi
	link "$dir/$bin" "$BIN/$1"
}

# Antigravity is a program on its own. It is fetched from its release address,
# which needs only the version, and the archive and the program in it must have
# the sha256 `agentprobe pins` records. The vendor's installer and its manifest
# serve only the newest release, so neither is asked. Anything else installed
# as agy is replaced; a download that fails or differs installs nothing.
install_agy() { # VERSION ARCHIVE_SHA256 PROGRAM_SHA256
	[[ -n $2 && -n $3 ]] || die "'agentprobe pins' records no checksums for agy"
	if [ -x "$BIN/agy" ] && [ "$(sha256sum "$BIN/agy" | cut -d' ' -f1)" = "$3" ]; then
		return 0
	fi
	say "installing agy $1"
	local file=agy_cli_linux_x64.tar.gz
	fetch "$AGY_RELEASES/$1/$file" "$TMP/$file"
	verify sha256sum "$2" "$TMP/$file"
	mkdir -p "$TMP/agy"
	tar -C "$TMP/agy" -xzf "$TMP/$file" antigravity
	verify sha256sum "$3" "$TMP/agy/antigravity"
	chmod 755 "$TMP/agy/antigravity"
	mv -f "$TMP/agy/antigravity" "$BIN/agy"
}

# The lines a login shell, and so tmux, gets.
write_profile() {
	if grep -qF '# >>> agent-study >>>' "$HOME/.profile" 2>/dev/null; then
		return 0
	fi
	cat >>"$HOME/.profile" <<'PROFILE'
# >>> agent-study >>>
export PATH="$HOME/.local/bin:$HOME/.local/go/bin:$PATH"
export GOTOOLCHAIN=local DISABLE_AUTOUPDATER=1 AGY_CLI_DISABLE_AUTO_UPDATE=true
# <<< agent-study <<<
PROFILE
}

# read_pins fills PINS with `agentprobe pins`: name, version, how the tool is
# installed and, for some, the sha256 of its archive and of the program in it,
# checked here because the first two become paths and URLs.
read_pins() {
	local out name version how archive program extra
	[ -x "$AGENTPROBE" ] || die "no agentprobe at $AGENTPROBE; run 'setup.sh user COMMIT' first"
	out=$("$AGENTPROBE" pins)
	[ -n "$out" ] || die "'agentprobe pins' printed nothing"
	PINS=()
	while IFS=$'\t' read -r name version how archive program extra; do
		[[ $name =~ ^[a-z]+$ ]] || die "'agentprobe pins' named a tool this script cannot read"
		[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+([-+][0-9A-Za-z.]+)?$ ]] ||
			die "'agentprobe pins' gives no exact version for $name"
		[[ $how =~ ^(native|npm\ (@[a-z0-9._-]+/)?[a-z0-9][a-z0-9._-]*)$ ]] ||
			die "'agentprobe pins' does not say how $name is installed"
		[[ -z $archive$program$extra || ($archive =~ ^[0-9a-f]{64}$ && $program =~ ^[0-9a-f]{64}$ && -z $extra) ]] ||
			die "'agentprobe pins' gives checksums this script cannot read for $name"
		PINS+=("$name"$'\t'"$version"$'\t'"$how"$'\t'"$archive"$'\t'"$program")
	done <<<"$out"
}

# check_versions prints the table, and returns 0 when every version matches, 1
# when a tool reports none, and MISMATCH_EXIT when one only reports another.
check_versions() { # [TOOL...]
	read_pins
	local pin name version how rest have note bad=0 shown=0
	printf '%-7s %-10s %s\n' tool pinned installed
	for pin in "${PINS[@]}"; do
		IFS=$'\t' read -r name version how rest <<<"$pin"
		if [ $# -gt 0 ] && [[ " $* " != *" $name "* ]]; then
			continue
		fi
		have=$(tool_version "$name")
		if [ "$have" = "$version" ]; then
			note=$have
		else
			note="${have:-missing}  MISMATCH"
			if [ -z "$have" ]; then
				bad=1
			elif [ "$bad" = 0 ]; then
				bad=$MISMATCH_EXIT
			fi
		fi
		printf '%-7s %-10s %s\n' "$name" "$version" "$note"
		shown=$((shown + 1))
	done
	[ "$shown" -gt 0 ] || die "'agentprobe pins' names no such tool: $*"
	return "$bad"
}

FAILED=()
attempt() { # NAME COMMAND...: a failed tool does not stop the others
	local name=$1 rc
	shift
	set +e
	(
		set -e
		"$@"
	)
	rc=$?
	set -e
	[ "$rc" = 0 ] || FAILED+=("$name")
}

# finish removes the temporary folder. MISMATCH_EXIT is this script's own word
# for "only a version differs", so a command that happens to fail with it (curl
# and others use small numbers too) is turned into a plain failure.
finish() {
	local rc=$?
	chmod -R u+w "$TMP"
	rm -r "$TMP"
	if [ "$rc" = "$MISMATCH_EXIT" ] && [ -z "$mismatch_only" ]; then
		rc=1
	fi
	exit "$rc"
}

user_setup() {
	[[ $commit =~ ^[0-9a-f]{40}$ ]] ||
		die "COMMIT must be a full commit id, 40 characters of 0-9 and a-f"
	[ "$(id -u)" != 0 ] || die "'user' must run as an ordinary user ($STUDY_USER), not root"
	[ "$(uname -m)" = x86_64 ] || die "only x86_64 is supported"
	local need
	for need in bwrap git curl python3 flock tar xz; do
		command -v "$need" >/dev/null 2>&1 || die "$need is missing; run 'setup.sh system' as root first"
	done

	mkdir -p "$BIN" "$STATE/tools"
	export PATH="$BIN:$HOME/.local/go/bin:$PATH" GOTOOLCHAIN=local
	export DISABLE_AUTOUPDATER=1 AGY_CLI_DISABLE_AUTO_UPDATE=true
	exec 9>>"$STATE/setup.lock"
	flock -n 9 || die "another setup is running"
	TMP=$(mktemp -d "$STATE/tmp.XXXXXX")
	trap finish EXIT

	clone_repo
	# Where every run is written and what tools/rent/hold.sh release fetches: it
	# is git-ignored, so the clone has none, and without it a machine that ran
	# no batch could not be released.
	mkdir -p "$REPO/prototype/runs"
	install_go
	build_agentprobe
	write_profile

	read_pins
	local pin name version how archive program pass
	# Node first: the npm tools are installed with it.
	for pass in node rest; do
		for pin in "${PINS[@]}"; do
			IFS=$'\t' read -r name version how archive program <<<"$pin"
			case "$pass:$name:$how" in
			node:node:native) attempt node install_node "$version" ;;
			node:*) ;;
			rest:node:native) ;;
			rest:agy:native) attempt agy install_agy "$version" "$archive" "$program" ;;
			rest:*:'npm '*) attempt "$name" install_npm "$name" "${how#npm }" "$version" ;;
			rest:*)
				say "no way here to install $name"
				FAILED+=("$name")
				;;
			esac
		done
	done

	local bad=0
	check_versions || bad=$?
	[ ${#FAILED[@]} -eq 0 ] || die "these did not install: ${FAILED[*]}"
	if [ "$bad" = "$MISMATCH_EXIT" ]; then
		say "everything installed, but a tool is not at its pinned version (MISMATCH above): do not run that tool's batch" >&2
		mismatch_only=1
		exit "$MISMATCH_EXIT"
	fi
	[ "$bad" = 0 ] || die "a tool reports no version (missing above), so it did not install or cannot run"
	say "ready; next: bash $REPO/tools/agent-study/preflight.sh"
}

case "${1:-}" in
system)
	[ $# -eq 1 ] || usage
	system_setup
	;;
user)
	[ $# -eq 2 ] || usage
	commit=$2
	user_setup
	;;
check)
	shift
	export PATH="$BIN:$PATH"
	check_versions "$@"
	;;
*) usage ;;
esac
