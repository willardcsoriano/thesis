#!/usr/bin/env bash
# Tests of the rental scripts against a fake hcloud, ssh, scp, rsync, curl and
# systemctl. Nothing is rented and nothing leaves this machine.
#
#   bash tools/rent/test.sh
#
# The scripts are copied into a throwaway tree, so their out/ folder, and
# everything they write, lands there. HOME is a throwaway folder holding a key
# made for this run. A fake that gets a call it does not know records it and
# fails, and a recorded one fails the run. The fake hcloud keeps its servers in
# a state file and writes every create and delete to a record, so a test reads
# what was left, not only the exit code. Its JSON has the fields the scripts'
# jq filters read; it was not compared with a real response.
set -uo pipefail
src=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
T=$(mktemp -d)
trap 'chmod -R u+rwX "$T"; rm -r "$T"' EXIT

export FAKE=$T/state
fakes=$T/fakes
repo=$T/repo
rent=$repo/tools/rent
# Ahead of UTC by five and a half hours, so a test can tell local time from UTC.
zone=XXX-05:30
mkdir -p "$fakes" "$rent" "$T/home/.ssh" "$repo/tools/break-box" "$repo/tools/verify-box"
cp "$src"/*.sh "$rent/"
printf '#!/usr/bin/env bash\nexit 0\n' > "$repo/tools/break-box/push.sh"
printf 'echo stand-in set-up\n' > "$repo/tools/verify-box/setup.sh"
/usr/bin/ssh-keygen -q -t ed25519 -N "" -C test -f "$T/home/.ssh/synapse-rent"
keyfile=$T/home/.ssh/synapse-rent
fingerprint=$(/usr/bin/ssh-keygen -l -E md5 -f "$keyfile.pub" | awk '{sub("MD5:", "", $2); print $2}')

# Documentation addresses (RFC 5737), built here so no address is in the file.
addr() { printf '%d.%d.%d.%d' 192 0 2 "$1"; }
MY_ADDR=$(addr 7)
BOX_ADDR=$(addr 10)
export MY_ADDR BOX_ADDR

fake() { # name, with the body on stdin
  # shellcheck disable=SC2016 # expanded in the fake, not here
  { printf '#!/usr/bin/env bash\n'
    printf 'unexpected() { echo "%s $*" >> "$FAKE/unexpected"; echo "fake %s: unexpected call: $*" >&2; exit 97; }\n' "$1" "$1"
    cat
  } > "$fakes/$1"
  chmod +x "$fakes/$1"
}

fake hcloud <<'EOF'
S=$FAKE/servers.json
echo "$*" >> "$FAKE/calls"
die() { echo "hcloud: $*" >&2; exit 1; }
save() { cat > "$S.new" && mv "$S.new" "$S"; }
server() { jq -ce --arg id "$1" '.[] | select((.id | tostring) == $id or .name == $id)' "$S"; }
[ "${HCLOUD_CONTEXT:-}" = fake-context ] || unexpected "without the context: $*"
case "${1:-} ${2:-}" in
  "server-type describe") [ "${4:-} ${5:-}" = "-o json" ] || unexpected "$*"; cat "$FAKE/type.json" ;;
  "ssh-key describe")
    [ "$3" = synapse-rent ] || die "SSH Key not found: $3"
    jq -n --arg f "$(cat "$FAKE/fingerprint")" '{name: "synapse-rent", fingerprint: $f}' ;;
  "server list")
    [ "${3:-} ${4:-} ${5:-} ${6:-}" = "-l purpose=synapse-test -o json" ] || unexpected "$*"
    [ ! -e "$FAKE/fail/list" ] || die "connection reset"
    [ ! -e "$FAKE/fail/list-garbage" ] || { echo "<html>bad gateway</html>"; exit 0; }
    jq '[.[] | select(.labels.purpose == "synapse-test")]' "$S" ;;
  "server delete")
    [ $# -eq 3 ] || unexpected "$*"
    [ ! -e "$FAKE/int-during-delete" ] || { kill -INT 0; /usr/bin/sleep 1; }
    if [ -e "$FAKE/fail/delete" ] || [ -e "$FAKE/fail/delete-$3" ]; then
      echo "delete-failed $3" >> "$FAKE/record"; die "server is locked"
    fi
    server "$3" >/dev/null || die "Server not found: $3"
    jq --arg id "$3" 'map(select((.id | tostring) != $id and .name != $id))' "$S" | save
    echo "delete $3" >> "$FAKE/record" ;;
  "server describe")
    [ ! -e "$FAKE/fail/describe" ] || die "dial tcp: lookup api.hetzner.cloud: no such host"
    found=$(server "$3") || die "Server not found: $3"
    if [ "${4:-}" = -o ]; then echo "$found"; else echo "Name: $3"; fi ;;
  "server ip") server "$3" >/dev/null || die "Server not found: $3"; echo "$BOX_ADDR" ;;
  "server create")
    shift 2
    n="" t="" l="" i="" k="" f="" labels='{}'
    while [ $# -gt 0 ]; do
      case $1 in
        --name) n=$2 ;; --type) t=$2 ;; --location) l=$2 ;; --image) i=$2 ;;
        --ssh-key) k=$2 ;; --firewall) f=$2 ;; -o) ;;
        --label) labels=$(jq -cS --arg k "${2%%=*}" --arg v "${2#*=}" '.[$k] = $v' <<<"$labels") ;;
        *) unexpected "server create $*" ;;
      esac
      shift 2
    done
    echo "create name=$n type=$t location=$l image=$i ssh-key=$k firewall=$f labels=$labels" >> "$FAKE/record"
    [ ! -e "$FAKE/fail/create" ] || die "resource_unavailable"
    jq --arg n "$n" --arg c "$(date -u +%Y-%m-%dT%H:%M:%S+00:00)" --argjson l "$labels" \
      --arg t "$t" --arg loc "$l" \
      '. + [{id: 4242, name: $n, created: $c, labels: $l, server_type: {name: $t}, location: {name: $loc},
             image: {name: "debian-13", id: 1}}]' "$S" | save
    # The server exists, and the call still fails.
    [ ! -e "$FAKE/fail/create-late" ] || { [ ! -e "$FAKE/fail/list-after-create" ] || touch "$FAKE/fail/list"; die "context deadline exceeded"; }
    jq -n '{server: {id: 4242}}' ;;
  "server add-label")
    [ "${3:-}" = --overwrite ] && [ $# -eq 5 ] || unexpected "$*"
    echo "add-label $4 $5" >> "$FAKE/record"
    [ ! -e "$FAKE/fail/add-label" ] || die "locked"
    server "$4" >/dev/null || die "Server not found: $4"
    jq --arg id "$4" --arg k "${5%%=*}" --arg v "${5#*=}" \
      'map(if (.id | tostring) == $id then .labels[$k] = $v else . end)' "$S" | save ;;
  "firewall describe") [ -e "$FAKE/firewall-$3" ] || die "Firewall not found: $3" ;;
  "firewall create")
    [ "$3" = --name ] && [ "$5" = --rules-file ] || unexpected "$*"
    cp "$6" "$FAKE/firewall-$4" ;;
  "firewall replace-rules")
    [ "$4" = --rules-file ] && [ -e "$FAKE/firewall-$3" ] || unexpected "$*"
    cp "$5" "$FAKE/firewall-$3" ;;
  *) unexpected "$*" ;;
esac
EOF

fake ssh <<'EOF'
while [ $# -gt 0 ]; do
  case $1 in -n) shift ;; -i|-o) shift 2 ;; -*) unexpected "$*" ;; *) break ;; esac
done
who=${1%@*}
[ "${1#*@}" = "$BOX_ADDR" ] || unexpected "to $1"
shift
cmd=$*
echo "ssh $who: $cmd" >> "$FAKE/remote"
[ ! -e "$FAKE/fail/unreachable" ] || { echo "ssh: connect to host: Connection timed out" >&2; exit 255; }
case $cmd in
  true) ;;
  "bash setup.sh system")
    [ "$who" = root ] || unexpected "$who: $cmd"
    [ ! -e "$FAKE/hang" ] || { touch "$FAKE/hanging"; /usr/bin/sleep 20; }
    [ ! -e "$FAKE/fail/setup-system" ] ;;
  "bash setup.sh user '"*"'")
    [ "$who" = study ] || unexpected "$who: $cmd"
    [ ! -e "$FAKE/fail/setup-user" ] ;;
  "bash setup.sh --copied") [ ! -e "$FAKE/fail/setup-copied" ] && echo "sandbox ok" ;;
  "cd /home/study/thesis/prototype/runs && find "*)
    [ "$who" = study ] || unexpected "$who: $cmd"
    [ ! -e "$FAKE/fail/remote-listing" ] || exit 1
    # A file written on the server after the copy was taken.
    [ ! -e "$FAKE/late-file" ] || echo late > "$FAKE/fs/home/study/thesis/prototype/runs/late.json"
    bash -c "${cmd//\/home\/study/$FAKE/fs/home/study}" ;;
  *) unexpected "$who: $cmd" ;;
esac
EOF

fake scp <<'EOF'
while [ $# -gt 0 ]; do
  case $1 in -q) shift ;; -i|-o) shift 2 ;; -*) unexpected "$*" ;; *) break ;; esac
done
[ $# -eq 2 ] || unexpected "$*"
dest=$2
who=${dest%@*}
rest=${dest#*@}
path=${rest#*:}
[ "${rest%%:*}" = "$BOX_ADDR" ] || unexpected "to $dest"
echo "scp $who: ${1##*/} -> ${path:-home}" >> "$FAKE/remote"
[ ! -e "$FAKE/fail/unreachable" ] || exit 255
home=$FAKE/fs/root
[ "$who" = root ] || home=$FAKE/fs/home/$who
case $path in
  /etc/*) [ ! -e "$FAKE/fail/notice" ] || exit 1; to=$FAKE/fs$path ;;
  /*) unexpected "to $dest" ;;
  *) [ ! -e "$FAKE/fail/scp" ] || exit 1; to=$home/${path:-${1##*/}} ;;
esac
mkdir -p "${to%/*}" && cp -p "$1" "$to"
EOF

fake rsync <<'EOF'
[ $# -eq 5 ] && [ "$1 $2" = "-a -e" ] || unexpected "$*"
[ "$4" = "study@$BOX_ADDR:/home/study/thesis/prototype/runs/" ] || unexpected "$*"
echo "rsync $4" >> "$FAKE/remote"
[ ! -e "$FAKE/fail/unreachable" ] || exit 255
/usr/bin/rsync -a "$FAKE/fs/home/study/thesis/prototype/runs/" "$5" || exit $?
# A copy that reports success and is short, or has one file under another name.
[ ! -e "$FAKE/fail/rsync-short" ] || rm "$5/a.json"
[ ! -e "$FAKE/fail/rsync-renamed" ] || mv "$5/a.json" "$5/b.json"
exit "$(cat "$FAKE/fail/rsync" 2>/dev/null || echo 0)"
EOF

fake curl <<'EOF'
[ "${*: -1}" = https://api.ipify.org ] || unexpected "$*"
echo "$MY_ADDR"
EOF

fake systemctl <<'EOF'
case "$*" in
  "--user show synapse-rent-sweep.service -p Environment --value") echo "PATH=/usr/bin HCLOUD_CONTEXT=fake-context" ;;
  "--user is-active --quiet synapse-rent-sweep.timer") [ ! -e "$FAKE/fail/timer" ] ;;
  "--user cat synapse-rent-sweep.service") printf '[Service]\nExecStart=/usr/bin/env bash %s\n' "$(cat "$FAKE/sweeper")" ;;
  *) unexpected "$*" ;;
esac
EOF

fake loginctl <<'EOF'
[ "$1 $3 $4 $5" = "show-user -p Linger --value" ] || unexpected "$*"
if [ -e "$FAKE/no-linger" ]; then echo no; else echo yes; fi
EOF

fake ssh-add <<'EOF'
echo "The agent has no identities."
exit 1
EOF

# The scripts' waits pass at once.
fake sleep <<'EOF'
exit 0
EOF

# Nothing below may reach a real command.
export PATH="$fakes:/usr/bin:/bin"
for c in hcloud ssh scp rsync curl systemctl loginctl ssh-add sleep; do
  [ "$(command -v "$c")" = "$fakes/$c" ] || { echo "test: $c does not resolve to its fake; aborting" >&2; exit 1; }
done

tests=0
failed=0
current=""
pass() { tests=$((tests + 1)); }
flunk() {
  tests=$((tests + 1)); failed=$((failed + 1))
  echo "FAIL [$current] $1" >&2
  # shellcheck disable=SC2001 # every line of a value, not one substitution
  [ -z "${2:-}" ] || sed 's/^/    | /' <<<"$2" >&2
}

fresh() { # scenario name
  unexpected_calls
  current=$1
  [ ! -d "$FAKE" ] || { chmod -R u+rwX "$FAKE"; rm -r "$FAKE"; }
  [ ! -d "$rent/out" ] || { chmod -R u+rwX "$rent/out"; rm -r "$rent/out"; }
  mkdir -p "$FAKE/fail" "$FAKE/fs"
  : > "$FAKE/record"
  : > "$FAKE/remote"
  : > "$FAKE/calls"
  echo '[]' > "$FAKE/servers.json"
  echo "$fingerprint" > "$FAKE/fingerprint"
  echo "$rent/sweep.sh" > "$FAKE/sweeper"
  jq -n '{cores: 12, prices: [{location: "nbg1", price_hourly: {net: "0.1000000000"}}],
          locations: [{name: "nbg1", available: true}]}' > "$FAKE/type.json"
}
unexpected_calls() {
  [ -s "$FAKE/unexpected" ] || return 0
  flunk "a fake got a call it did not expect" "$(cat "$FAKE/unexpected")"
}

code=0
output=""
# script, arguments. Settings for one run go in EXTRA.
EXTRA=()
run() {
  local script=$1
  shift
  output=$(env -i HOME="$T/home" PATH="$PATH" TZ="$zone" FAKE="$FAKE" MY_ADDR="$MY_ADDR" BOX_ADDR="$BOX_ADDR" \
    LC_ALL=C ${EXTRA[@]+"${EXTRA[@]}"} bash "$rent/$script" "$@" 2>&1 </dev/null)
  code=$?
}
exits() { # status
  if [ "$code" -eq "$1" ]; then pass; else flunk "exit status $code, wanted $1" "$output"; fi
}
says() { # literal text
  if grep -qF -- "$1" <<<"$output"; then pass; else flunk "output lacks: $1" "$output"; fi
}
silent_on() { # literal text
  if grep -qF -- "$1" <<<"$output"; then flunk "output has: $1" "$output"; else pass; fi
}
same() { # what, got, wanted
  if [ "$2" = "$3" ]; then pass; else flunk "$1" "got:
$2
wanted:
$3"; fi
}
deleted() { # the ids, in order, of the servers that were deleted
  same "servers deleted" "$(sed -n 's/^delete //p' "$FAKE/record" | tr '\n' ' ')" "${1:+$1 }"
}
created() { # how many create calls were made
  same "create calls" "$(grep -c '^create ' "$FAKE/record")" "$1"
}
normalize() { # output, without what differs from run to run
  sed -E -e "s#$T#T#g" -e 's/synapse-test-[0-9]{8}-[0-9]{6}-[0-9]+/NAME/g' <<<"$1"
}

# --- rent.sh, pinned: what it says and does, so that moving what it shares with
# hold.sh into common.sh changes neither.
fresh "rent --check"
EXTRA=(HCLOUD_CONTEXT=fake-context)
run rent.sh --check
exits 0
same "rent --check output" "$(normalize "$output")" "rent: cpx52 in nbg1: 12 cores, EUR 0.1000000000 an hour net; job limit 4 h
rent: ssh key: synapse-rent (T/home/.ssh/synapse-rent)
rent: check only: nothing created"
created 0

fresh "rent --check, type not orderable"
jq '.locations[0].available = false' "$FAKE/type.json" > "$FAKE/type.new" && mv "$FAKE/type.new" "$FAKE/type.json"
run rent.sh --check
exits 1
same "rent output" "$(normalize "$output")" "rent: cpx52 is not orderable in nbg1 (available: false)"

rent_run() { # scenario, the fail files to set
  fresh "rent, $1"
  shift
  local f
  for f in "$@"; do touch "$FAKE/fail/$f"; done
  run rent.sh -- true
}
rent_start="rent: cpx52 in nbg1: 12 cores, EUR 0.1000000000 an hour net; job limit 4 h
rent: ssh key: synapse-rent (T/home/.ssh/synapse-rent)
rent: firewall verify-ssh-only admits this machine only
rent: created NAME (id 4242)
rent: setting up (setup.sh --copied)
rent: set-up failed or took over 45 minutes; see setup.log
rent: stopping with status 1"

rent_run "set-up fails" setup-copied
exits 1
same "rent output" "$(normalize "$output")" "$rent_start
rent: deleted NAME after 0 min; billed by the started hour, about EUR 0.10"
deleted 4242
same "firewall rules" "$(cat "$FAKE/firewall-verify-ssh-only")" \
  "[{\"direction\":\"in\",\"protocol\":\"tcp\",\"port\":\"22\",\"source_ips\":[\"$MY_ADDR/32\"]}]"

rent_run "delete fails" setup-copied delete
exits 1
same "rent output" "$(normalize "$output")" "$rent_start
rent: COULD NOT DELETE NAME (id 4242): delete it in the Console or with: hcloud server delete 4242"
deleted ""

rent_run "delete cannot be confirmed" setup-copied describe
exits 1
says "rent: COULD NOT CONFIRM"
says "(id 4242) is deleted (hcloud: dial tcp: lookup api.hetzner.cloud: no such host); sweep.sh deletes it once it is 4 h old, or run: hcloud server delete 4242"
EXTRA=()

unexpected_calls
if [ "$failed" -ne 0 ]; then
  echo "tools/rent: $failed of $tests checks failed" >&2
  exit 1
fi
echo "tools/rent: $tests checks ok"
