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
T=$(mktemp -d) || exit 1
trap 'chmod -R u+rwX "${T:?}"; rm -r "${T:?}"' EXIT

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
mkdir -p "$repo/tools/agent-study"
/usr/bin/ssh-keygen -q -t ed25519 -N "" -C test -f "$T/home/.ssh/recoverability-rent"
keyfile=$T/home/.ssh/recoverability-rent
fp_of() { /usr/bin/ssh-keygen -l -E md5 -f "$1" | awk '{sub("MD5:", "", $2); print $2}'; }
fingerprint=$(fp_of "$keyfile.pub")
# Two more keys, kept outside the home: a scenario that needs one copies it in.
mkdir -p "$T/keys"
for k in dev other; do /usr/bin/ssh-keygen -q -t ed25519 -N "" -C test -f "$T/keys/$k"; done
# The keys Hetzner knows: name and fingerprint, in pairs.
hetzner_keys() {
  local list='[]'
  while [ $# -gt 0 ]; do
    list=$(jq -c --arg n "$1" --arg f "$2" '. + [{name: $n, fingerprint: $f}]' <<<"$list")
    shift 2
  done
  echo "$list" > "$FAKE/keys.json"
}
# Puts keys from $T/keys into the home's .ssh, with the private half or without.
holds() { local k; for k in "$@"; do cp "$T/keys/$k" "$T/keys/$k.pub" "$T/home/.ssh/"; done; }
holds_public_only() { cp "$T/keys/$1.pub" "$T/home/.ssh/"; }
only_default_key() { rm -f "$T/home/.ssh/dev" "$T/home/.ssh/dev.pub" "$T/home/.ssh/other" "$T/home/.ssh/other.pub"; }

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
    [ "${4:-} ${5:-}" = "-o json" ] || unexpected "$*"
    jq -e --arg n "$3" '.[] | select(.name == $n)' "$FAKE/keys.json" || die "SSH Key not found: $3" ;;
  "ssh-key list") [ "${3:-} ${4:-}" = "-o json" ] || unexpected "$*"; cat "$FAKE/keys.json" ;;
  "server list")
    # One exact selector each, of the present and the legacy purposes only.
    case "${3:-} ${4:-} ${5:-} ${6:-}" in
      "-l purpose=recoverability-rent -o json" | "-l purpose=synapse-test -o json" | \
        "-l purpose=recoverability-hold -o json" | "-l purpose=synapse-hold -o json") p=${4#purpose=} ;;
      *) unexpected "$*" ;;
    esac
    { [ ! -e "$FAKE/fail/list" ] && [ ! -e "$FAKE/fail/list-$p" ]; } || die "connection reset"
    { [ ! -e "$FAKE/fail/list-garbage" ] && [ ! -e "$FAKE/fail/list-garbage-$p" ]; } || { echo "<html>bad gateway</html>"; exit 0; }
    jq --arg p "$p" '[.[] | select(.labels.purpose == $p)]' "$S" ;;
  "server delete")
    [ $# -eq 3 ] || unexpected "$*"
    [ ! -e "$FAKE/int-during-delete" ] || { kill -INT 0; /usr/bin/sleep 1; }
    if [ -e "$FAKE/fail/delete" ] || [ -e "$FAKE/fail/delete-$3" ]; then
      echo "delete-failed $3" >> "$FAKE/record"; die "server is locked"
    fi
    server "$3" >/dev/null || die "Server not found: $3"
    # A command that reads its input would eat the list a loop is reading.
    [ ! -e "$FAKE/delete-reads-stdin" ] || cat >/dev/null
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
    [ ! -e "$FAKE/fail/create-no-id" ] || { echo '{}'; exit 0; }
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
known=$HOME/.ssh/known_hosts
strict=ask
while [ $# -gt 0 ]; do
  case $1 in
    -n) shift ;;
    -i) echo "$2" >> "$FAKE/identities"; shift 2 ;;
    -o)
      case $2 in UserKnownHostsFile=*) known=${2#*=} ;; StrictHostKeyChecking=*) strict=${2#*=} ;; esac
      shift 2 ;;
    -*) unexpected "$*" ;;
    *) break ;;
  esac
done
who=${1%@*}
[ "${1#*@}" = "$BOX_ADDR" ] || unexpected "to $1"
shift
cmd=$*
echo "ssh $who: $cmd" >> "$FAKE/remote"
[ ! -e "$FAKE/fail/unreachable" ] || { echo "ssh: connect to host: Connection timed out" >&2; exit 255; }
# The host-key check, as ssh(1) and ssh_config(5) give it: the server's key is
# looked up in the file the option names, or else in the home's own; another
# key for the address stops the connection, and an address the file lacks is
# recorded only under accept-new. Not compared with a real ssh.
hostkey=host-key-1
[ ! -e "$FAKE/hostkey" ] || hostkey=$(cat "$FAKE/hostkey")
have=$(awk -v a="$BOX_ADDR" '$1 == a { print $2 }' "$known" 2>/dev/null)
if [ -z "$have" ]; then
  [ "$strict" = accept-new ] || { echo "Host key verification failed." >&2; exit 255; }
  echo "$BOX_ADDR $hostkey" >> "$known" 2>/dev/null || true
elif [ "$have" != "$hostkey" ]; then
  echo "@    WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED!     @" >&2
  echo "Host key verification failed." >&2
  exit 255
fi
case $cmd in
  true) ;;
  "command -v rsync >/dev/null")
    [ "$who" = study ] || unexpected "$who: $cmd"
    [ ! -e "$FAKE/fail/rsync-check-drops" ] || exit 255
    [ ! -e "$FAKE/fail/no-remote-rsync" ] ;;
  "bash setup.sh system")
    [ "$who" = root ] || unexpected "$who: $cmd"
    [ ! -e "$FAKE/hang" ] || { touch "$FAKE/hanging"; /usr/bin/sleep 20; }
    echo "setup: system ready"
    [ ! -e "$FAKE/fail/setup-system-3" ] || exit 3
    [ ! -e "$FAKE/fail/setup-system" ] ;;
  "bash setup.sh user '"*"'")
    [ "$who" = study ] || unexpected "$who: $cmd"
    [ ! -e "$FAKE/fail/setup-user" ] || { echo "agy did not install" >&2; exit 1; }
    # setup.sh's status when every step succeeded and only a version differs.
    [ ! -e "$FAKE/fail/mismatch" ] || { echo "agy 1.0.0 9.9.9 MISMATCH" >&2; exit 3; }
    echo "setup: ready" ;;
  "bash setup.sh --copied") [ ! -e "$FAKE/fail/setup-copied" ] && echo "sandbox ok" ;;
  "cd /home/study/thesis/prototype/runs && find "*)
    [ "$who" = study ] || unexpected "$who: $cmd"
    [ ! -e "$FAKE/fail/remote-listing" ] || exit 1
    # A file written on the server after the copy was taken.
    [ ! -e "$FAKE/late-file" ] || echo late > "$FAKE/fs/home/study/thesis/prototype/runs/late.json"
    # A file that grew after the copy was taken.
    [ ! -e "$FAKE/late-append" ] || echo more >> "$FAKE/fs/home/study/thesis/prototype/runs/a.json"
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
# The set-up log can no longer be written, from the second step on.
if [ -e "$FAKE/fail/log-in-the-way" ] && [ "$who" = study ]; then
  for f in "$FAKE"/../repo/tools/rent/out/recoverability-hold-*/setup.log; do rm "${f:?}" && mkdir "$f"; done
fi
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
[ ! -e "$FAKE/fail/rsync-no-link" ] || rm "$5/batch one/latest"
exit "$(cat "$FAKE/fail/rsync" 2>/dev/null || echo 0)"
EOF

fake curl <<'EOF'
[ "${*: -1}" = https://api.ipify.org ] || unexpected "$*"
echo "$MY_ADDR"
EOF

fake systemctl <<'EOF'
case "$*" in
  "--user show recoverability-rent-sweep.service -p Environment --value")
    [ -e "$FAKE/no-unit" ] || echo "PATH=/usr/bin HCLOUD_CONTEXT=fake-context" ;;
  # A sweeper installed before the rename: a machine has one only where a test says so.
  "--user show synapse-rent-sweep.service -p Environment --value")
    [ ! -e "$FAKE/legacy-context" ] || echo "PATH=/usr/bin HCLOUD_CONTEXT=$(cat "$FAKE/legacy-context")" ;;
  "--user is-active --quiet recoverability-rent-sweep.timer") [ ! -e "$FAKE/fail/timer" ] ;;
  "--user cat recoverability-rent-sweep.service") printf '[Service]\nExecStart=/usr/bin/env bash %s\n' "$(cat "$FAKE/sweeper")" ;;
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

# The real tools, except where a test sets the case up: a clock stopped at one
# second, for what happens exactly at a deadline, and a listing or a sort that
# fails on this machine.
fake date <<'EOF'
if [ "$*" = +%s ] && [ -e "$FAKE/clock" ]; then cat "$FAKE/clock"; else exec /usr/bin/date "$@"; fi
EOF

fake find <<'EOF'
[ ! -e "$FAKE/fail/local-find" ] || [[ $PWD != */fetch.* ]] || exit 1
exec /usr/bin/find "$@"
EOF

fake sort <<'EOF'
[ ! -e "$FAKE/fail/sort" ] || exit 2
exec /usr/bin/sort "$@"
EOF

# The scripts' waits pass at once.
fake sleep <<'EOF'
exit 0
EOF

# Nothing below may reach a real command.
export PATH="$fakes:/usr/bin:/bin"
for c in hcloud ssh scp rsync curl systemctl loginctl ssh-add sleep date find sort; do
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
  [ ! -d "$FAKE" ] || { chmod -R u+rwX "${FAKE:?}"; rm -r "${FAKE:?}"; }
  [ ! -d "$rent/out" ] || { chmod -R u+rwX "${rent:?}/out"; rm -r "${rent:?}/out"; }
  mkdir -p "$FAKE/fail" "$FAKE/fs"
  : > "$FAKE/record"
  : > "$FAKE/remote"
  : > "$FAKE/calls"
  echo '[]' > "$FAKE/servers.json"
  hetzner_keys recoverability-rent "$fingerprint"
  only_default_key
  echo "$rent/sweep.sh" > "$FAKE/sweeper"
  printf 'echo stand-in for the set-up of the study server\n' > "$repo/tools/agent-study/setup.sh"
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
fails() {
  if [ "$code" -ne 0 ]; then pass; else flunk "exit status 0, wanted a failure" "$output"; fi
}
gone() { # path
  if [ ! -e "$1" ]; then pass; else flunk "$1 is there"; fi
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
  sed -E -e "s#$T#T#g" -e 's/recoverability-rent-[0-9]{8}-[0-9]{6}-[0-9]+/NAME/g' <<<"$1"
}

# --- rent.sh, pinned: what it says and does, so that moving what it shares with
# hold.sh into common.sh changes neither.
fresh "rent --check"
EXTRA=(HCLOUD_CONTEXT=fake-context)
run rent.sh --check
exits 0
same "rent --check output" "$(normalize "$output")" "rent: cpx52 in nbg1: 12 cores, EUR 0.1000000000 an hour net; job limit 4 h
rent: ssh key: recoverability-rent (T/home/.ssh/recoverability-rent)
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
rent: ssh key: recoverability-rent (T/home/.ssh/recoverability-rent)
rent: firewall verify-ssh-only admits this machine only
rent: created NAME (id 4242)
rent: setting up (setup.sh --copied)
rent: set-up failed or took over 45 minutes; see setup.log
rent: stopping with status 1"

rent_run "set-up fails" setup-copied
exits 1
same "rent output" "$(normalize "$output")" "$rent_start
rent: deleted NAME after 0 min; billed by the started hour, about EUR 0.10"
# The sweeper finds a leftover by this label, so it is pinned where it is made.
same "the server rent.sh creates" \
  "$(normalize "$(sed -n -E 's/^create (name=[^ ]*) .*(labels=.*)$/\1 \2/p' "$FAKE/record")")" \
  'name=NAME labels={"purpose":"recoverability-rent"}'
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
EXTRA=(HCLOUD_CONTEXT=fake-context)

# --- sweep.sh: what it deletes, keeps and warns about.
now=$(date +%s)
ts() { date -u -d "@$((now + $1))" +%Y-%m-%dT%H:%M:%S+00:00; }
server() { # id name created-offset-or-literal labels
  local created=$3
  [[ ! $3 =~ ^-?[0-9]+$ ]] || created=$(ts "$3")
  jq --argjson id "$1" --arg n "$2" --arg c "$created" --argjson l "$4" --arg ip "$BOX_ADDR" \
    '. + [{id: $id, name: $n, created: $c, labels: $l, server_type: {name: "cpx52"}, location: {name: "nbg1"},
           public_net: {ipv4: {ip: $ip}}}]' "$FAKE/servers.json" > "$FAKE/servers.new" && mv "$FAKE/servers.new" "$FAKE/servers.json"
}
unheld() { server "$1" "$2" "$3" '{"purpose":"recoverability-rent"}'; }
held() { # id name created-offset deadline-offset
  server "$1" "$2" "$3" "{\"purpose\":\"recoverability-hold\",\"hold\":\"1\",\"hold-until\":\"$((now + $4))\"}"
}
sweep() { EXTRA=(HCLOUD_CONTEXT=fake-context ${SWEEP_ENV[@]+"${SWEEP_ENV[@]}"}); run sweep.sh "$@"; EXTRA=(HCLOUD_CONTEXT=fake-context); }
SWEEP_ENV=()
H=3600
D=86400
warnings=$rent/out/hold-warnings.txt

fresh "a held server before its deadline, far past the ordinary limit"
held 1 recoverability-hold-a $((-3 * D)) $D
sweep
exits 0
deleted ""
says "sweep: keeping recoverability-hold-a (held until $(TZ=$zone date -d "@$((now + D))" '+%Y-%m-%d %H:%M UTC%:z') ($(date -u -d "@$((now + D))" '+%Y-%m-%d %H:%M UTC')))"
says "UTC+05:30"

fresh "a held server at and after its deadline"
held 1 recoverability-hold-a $((-2 * D)) -60
held 2 recoverability-hold-b $((-2 * D)) 0
sweep
exits 0
deleted "1 2"
says "sweep: deleted recoverability-hold-a"

fresh "two held servers with different deadlines"
held 1 recoverability-hold-a $((-D)) -$H
held 2 recoverability-hold-b $((-D)) $D
sweep
exits 0
deleted "1"

fresh "unheld servers go by age, as before, and others are never touched"
unheld 1 recoverability-rent-old $((-4 * H - 30))
unheld 2 recoverability-rent-young $((-4 * H + 120))
server 3 dev $((-90 * D)) '{}'
server 4 other $((-90 * D)) '{"purpose":"something-else"}'
sweep
exits 0
deleted "1"
says "sweep: deleting recoverability-rent-old (id 1, 4 h old)"
says "sweep: keeping recoverability-rent-young (3 h old, limit 4 h)"

fresh "RENT_MAX_HOURS applies to unheld servers only"
unheld 1 recoverability-rent-a $((-5 * H))
held 2 recoverability-hold-b $((-5 * H)) $D
SWEEP_ENV=(RENT_MAX_HOURS=10)
sweep
deleted ""
SWEEP_ENV=(RENT_MAX_HOURS=0)
sweep
deleted "1"
SWEEP_ENV=()

fresh "a held server with no readable deadline is overdue"
server 1 recoverability-hold-a -60 '{"purpose":"recoverability-hold","hold":"1"}'
server 2 recoverability-hold-b -60 '{"purpose":"recoverability-hold","hold":"1","hold-until":""}'
server 3 recoverability-hold-c -60 '{"purpose":"recoverability-hold","hold":"1","hold-until":"tomorrow"}'
server 4 recoverability-hold-d -60 '{"purpose":"recoverability-hold","hold":"1","hold-until":"-5"}'
server 5 recoverability-hold-e -60 "{\"purpose\":\"recoverability-hold\",\"hold\":\"1\",\"hold-until\":\"$((now + D))x\"}"
server 6 recoverability-hold-f -60 "{\"purpose\":\"recoverability-hold\",\"hold\":\"1\",\"hold-until\":\" $((now + D))\"}"
server 7 recoverability-hold-g -60 '{"purpose":"recoverability-hold","hold":"1","hold-until":"999999999999"}'
server 8 recoverability-hold-h -60 '{"purpose":"recoverability-hold","hold":"1","hold-until":"12345678"}'
# A leading zero is a readable number long past, not an octal error.
server 9 recoverability-hold-i -60 '{"purpose":"recoverability-hold","hold":"1","hold-until":"0999999999"}'
server 10 recoverability-hold-j -60 "{\"purpose\":\"recoverability-hold\",\"hold\":\"1\",\"hold-until\":\"$((now + D))\\n\"}"
sweep
exits 0
deleted "1 2 3 4 5 6 7 8 9 10"
says "held, with no readable deadline"

fresh "a deadline with a leading zero is read as a decimal number"
server 1 recoverability-hold-a -60 "{\"purpose\":\"recoverability-hold\",\"hold\":\"1\",\"hold-until\":\"0$((now + D))\"}"
sweep
exits 0
deleted ""

fresh "the hold purpose alone makes a server held"
server 1 recoverability-hold-a -60 '{"purpose":"recoverability-hold"}'
unheld 2 recoverability-rent-b -60
sweep
exits 0
deleted "1"
says "sweep: deleting recoverability-hold-a (id 1, held, with no readable deadline)"

fresh "under the other purpose, the hold label alone, or the deadline alone, makes a server held"
server 1 recoverability-hold-a $((-D)) "{\"purpose\":\"recoverability-rent\",\"hold-until\":\"$((now + D))\"}"
server 2 recoverability-hold-b $((-D)) "{\"purpose\":\"recoverability-rent\",\"hold-until\":\"$((now - 60))\"}"
server 3 recoverability-hold-c -60 '{"purpose":"recoverability-rent","hold":"0"}'
sweep
deleted "2 3"

fresh "the ceiling wins over a label far in the future"
server 1 recoverability-hold-a $((-14 * D - 60)) '{"purpose":"recoverability-hold","hold":"1","hold-until":"99999999999"}'
server 2 recoverability-hold-b $((-14 * D + 600)) '{"purpose":"recoverability-hold","hold":"1","hold-until":"99999999999"}'
held 3 recoverability-hold-c $((-15 * D)) $D
SWEEP_ENV=(HOLD_MAX_DAYS=100 HOLD_WARN_HOURS=0)
sweep
SWEEP_ENV=()
exits 0
deleted "1 3"
# ... and the environment moved neither limit.
says "WARNING: held server recoverability-hold-b"

fresh "a creation time that cannot be read"
held 1 recoverability-hold-a -60 $D
jq '.[0].created = "soon"' "$FAKE/servers.json" > "$FAKE/servers.new" && mv "$FAKE/servers.new" "$FAKE/servers.json"
server 2 recoverability-hold-b "" "{\"purpose\":\"recoverability-hold\",\"hold\":\"1\",\"hold-until\":\"$((now + D))\"}"
server 3 recoverability-hold-c tomorrow "{\"purpose\":\"recoverability-hold\",\"hold\":\"1\",\"hold-until\":\"$((now + D))\"}"
server 4 recoverability-hold-d 2026-13-45T99:00:00+00:00 "{\"purpose\":\"recoverability-hold\",\"hold\":\"1\",\"hold-until\":\"$((now + D))\"}"
unheld 5 recoverability-rent-e bad
unheld 6 recoverability-rent-f $((-5 * H))
sweep
exits 1
# The other purpose's listing is read first.
deleted "6 1 2 3 4"
says "held, with no readable creation time"
says "sweep: deleting recoverability-hold-d (id 4, held, with no readable creation time)"
says "cannot read when recoverability-rent-e (id 5) was created; not deleted"

fresh "--all with a held server"
unheld 1 recoverability-rent-a -60
held 2 recoverability-hold-b -60 $D
held 3 recoverability-hold-c $((-2 * D)) -60
sweep --all
exits 0
deleted "1 3"
says "sweep: keeping recoverability-hold-b, held until"
says "bash tools/rent/hold.sh release recoverability-hold-b"

fresh "a listing that fails deletes nothing"
held 1 recoverability-hold-a $((-2 * D)) -60
unheld 2 recoverability-rent-b $((-9 * H))
mkdir -p "$rent/out" && echo "earlier warning" > "$warnings"
touch "$FAKE/fail/list"
sweep
exits 1
says "sweep: could not list servers"
deleted ""
same "the warnings are left as they were" "$(cat "$warnings")" "earlier warning"
rm "$FAKE/fail/list"
touch "$FAKE/fail/list-garbage"
sweep --all
fails
says "sweep: could not read the server list"
deleted ""

for p in recoverability-rent recoverability-hold; do
  fresh "one listing of the two fails: $p"
  held 1 recoverability-hold-a $((-2 * D)) -60
  unheld 2 recoverability-rent-b $((-9 * H))
  touch "$FAKE/fail/list-$p"
  sweep --all
  exits 1
  says "sweep: could not list servers"
  deleted ""
  rm "${FAKE:?}/fail/list-$p"
  touch "$FAKE/fail/list-garbage-$p"
  sweep --all
  exits 1
  says "sweep: could not read the server list"
  deleted ""
done

# --- the names from before the rename (#680): names.sh keeps them recognised.
# Every server here is past every limit, so what survives was not selected.
selection() {
  server 1 recoverability-rent-a $((-20 * D)) '{"purpose":"recoverability-rent"}'
  server 2 synapse-test-b $((-20 * D)) '{"purpose":"synapse-test"}'
  server 3 recoverability-hold-c $((-20 * D)) '{"purpose":"recoverability-hold"}'
  server 4 synapse-hold-d $((-20 * D)) '{"purpose":"synapse-hold"}'
  server 5 dev $((-20 * D)) '{}'
  server 6 recoverability-rent-unlabelled $((-20 * D)) '{}'
  server 7 synapse-test-unlabelled $((-20 * D)) '{}'
  server 8 other $((-20 * D)) '{"purpose":"ci"}'
  server 9 longer $((-20 * D)) '{"purpose":"recoverability-rent-x"}'
  server 10 shorter $((-20 * D)) '{"purpose":"recoverability"}'
  server 11 owner $((-20 * D)) '{"purpose":"synapse-rent"}'
  server 12 recoverability-hold-nopurpose $((-20 * D)) '{"hold":"1","hold-until":"1"}'
  server 13 elsewhere $((-20 * D)) '{"team":"recoverability-rent"}'
}
for flag in "" --all; do
  fresh "what the sweeper selects: ${flag:-by age}"
  selection
  sweep ${flag:+"$flag"}
  exits 0
  deleted "1 2 3 4"
  same "the listings" "$(grep '^server list' "$FAKE/calls")" "server list -l purpose=recoverability-rent -o json
server list -l purpose=synapse-test -o json
server list -l purpose=recoverability-hold -o json
server list -l purpose=synapse-hold -o json"
done

fresh "a young server under a legacy purpose is treated as one under the present one"
server 1 synapse-test-a -60 '{"purpose":"synapse-test"}'
server 2 synapse-hold-b -60 "{\"purpose\":\"synapse-hold\",\"hold\":\"1\",\"hold-until\":\"$((now + D))\"}"
server 3 synapse-hold-c -60 '{"purpose":"synapse-hold"}'
sweep
exits 0
deleted "3"
says "sweep: keeping synapse-test-a (0 h old, limit 4 h)"
says "sweep: keeping synapse-hold-b (held until"
says "sweep: deleting synapse-hold-c (id 3, held, with no readable deadline)"
sweep --all
deleted "3 1"

for p in synapse-test synapse-hold; do
  fresh "a legacy listing fails: $p"
  server 1 synapse-test-a $((-9 * H)) '{"purpose":"synapse-test"}'
  unheld 2 recoverability-rent-b $((-9 * H))
  touch "$FAKE/fail/list-$p"
  sweep --all
  exits 1
  says "sweep: could not list servers"
  deleted ""
done

fresh "the sweeper of a timer installed before the rename keeps its context"
touch "$FAKE/no-unit"
echo fake-context > "$FAKE/legacy-context"
unheld 1 recoverability-rent-a $((-9 * H))
EXTRA=()
run sweep.sh
exits 0
deleted "1"
EXTRA=(HCLOUD_CONTEXT=other-context)
run sweep.sh
exits 1
says "HCLOUD_CONTEXT=other-context, but the sweeper sweeps fake-context"
EXTRA=(HCLOUD_CONTEXT=fake-context)

fresh "the present unit's context counts before a legacy one"
echo old-context > "$FAKE/legacy-context"
unheld 1 recoverability-rent-a $((-9 * H))
EXTRA=()
run sweep.sh
exits 0
deleted "1"
EXTRA=(HCLOUD_CONTEXT=fake-context)

# The sweeper as it was before holds (tools/rent/sweep.sh at 55a242a4), which
# other checkouts still have and run before every rental. Kept here as text,
# since CI has no history to take it from.
cat > "$rent/sweep-old.sh" <<'OLD'
#!/usr/bin/env bash
# Deletes rented test servers that have outlived their run, so a box is never
# billed for time nobody used: one whose rent.sh died with the laptop asleep,
# offline or killed. It touches only servers carrying the label rent.sh puts on
# every box it creates (purpose=synapse-test), never any other server, such as
# dev.
#
#   bash tools/rent/sweep.sh            # delete labelled servers older than RENT_MAX_HOURS
#   bash tools/rent/sweep.sh --all      # delete every labelled server, whatever its age
#
# rent.sh runs it before creating a box, and install-sweeper.sh runs it every
# 30 minutes from a systemd user timer. A deletion stops the charge; a server
# that is merely stopped is still billed.
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=tools/rent/context.sh
. "$here/context.sh"
HCLOUD_CONTEXT=$(rent_context) || exit 1
export HCLOUD_CONTEXT
max_hours=${RENT_MAX_HOURS:-4}
all=0
[ "${1:-}" = --all ] && all=1
label=purpose=synapse-test

servers=$(hcloud server list -l "$label" -o json) || { echo "sweep: could not list servers" >&2; exit 1; }
now=$(date +%s)
echo "$servers" | jq -r '.[] | "\(.id) \(.name) \(.created)"' | while read -r id name created; do
  age_h=$(( (now - $(date -d "$created" +%s)) / 3600 ))
  if [ $all -eq 1 ] || [ "$age_h" -ge "$max_hours" ]; then
    echo "sweep: deleting $name (id $id, $age_h h old)"
    hcloud server delete "$id" >/dev/null && echo "sweep: deleted $name"
  else
    echo "sweep: keeping $name ($age_h h old, limit $max_hours h)"
  fi
done
OLD

fresh "a sweeper from before holds never sees a held server"
held 1 recoverability-hold-a $((-2 * D)) -60
server 2 synapse-hold-b $((-2 * D)) '{"purpose":"synapse-hold"}'
server 3 synapse-test-c $((-9 * H)) '{"purpose":"synapse-test"}'
run sweep-old.sh
exits 0
deleted "3"
run sweep-old.sh --all
exits 0
deleted "3"
sweep
exits 0
deleted "3 1 2"

fresh "a deletion that fails"
held 1 recoverability-hold-a $((-2 * D)) -60
unheld 2 recoverability-rent-b $((-9 * H))
held 3 recoverability-hold-c $((-D)) $H
touch "$FAKE/fail/delete-1"
sweep
exits 1
deleted "2"
says "sweep: FAILED to delete recoverability-hold-a (id 1); it is still billed"
silent_on "sweep: deleted recoverability-hold-a"
says "sweep: deleted recoverability-rent-b"
says "WARNING: held server recoverability-hold-c"

fresh "the warning, inside the window and out of it"
held 1 recoverability-hold-a $((-D)) $((6 * H - 60))
held 2 recoverability-hold-b $((-D)) $((6 * H + 600))
sweep
exits 0
says "WARNING: held server recoverability-hold-a is deleted at"
says "5 h from now"
silent_on "WARNING: held server recoverability-hold-b"
if grep -q "^WARNING: held server recoverability-hold-a .*hold.sh release recoverability-hold-a" "$warnings" &&
  ! grep -q recoverability-hold-b "$warnings" && grep -q "^As of " "$warnings"; then pass
else flunk "the warnings file" "$(cat "$warnings" 2>&1)"; fi
jq --arg u "$((now + 3 * D))" '.[0].labels["hold-until"] = $u' "$FAKE/servers.json" > "$FAKE/servers.new" && mv "$FAKE/servers.new" "$FAKE/servers.json"
sweep
silent_on "WARNING"
gone "$warnings"
deleted ""

fresh "two servers in the window are both warned about"
held 1 recoverability-hold-a $((-D)) $H
held 2 recoverability-hold-b $((-D)) $((2 * H))
sweep
same "warned in the file" "$(grep -o '^WARNING: held server [^ ]*' "$warnings" | sed 's/.* //' | tr '\n' ' ')" "recoverability-hold-a recoverability-hold-b "

fresh "a warning file that cannot be written"
held 1 recoverability-hold-a $((-D)) $H
held 2 recoverability-hold-b $((-D)) -60
mkdir -p "$rent/out/hold-warnings.txt/in-the-way"
sweep
exits 1
deleted "2"
says "sweep: could not write"

fresh "a deletion command that reads its input does not eat the rest of the list"
held 1 recoverability-hold-a $((-2 * D)) -60
held 2 recoverability-hold-b $((-2 * D)) -60
touch "$FAKE/delete-reads-stdin"
sweep
deleted "1 2"

# With the clock stopped: the second of the deadline, and of the window.
fresh "a held server in the last second before its deadline, and at it"
held 1 recoverability-hold-a $((-D)) 0
echo $((now - 1)) > "$FAKE/clock"
sweep
deleted ""
echo "$now" > "$FAKE/clock"
sweep
deleted "1"

fresh "the warning starts exactly at the window"
held 1 recoverability-hold-a $((-D)) $((6 * H))
echo $((now - 1)) > "$FAKE/clock"
sweep
silent_on "WARNING"
echo "$now" > "$FAKE/clock"
sweep
says "WARNING: held server recoverability-hold-a is deleted at"
says "6 h from now"
deleted ""

# --- hold.sh
C=0123456789abcdef0123456789abcdef01234567
H1=recoverability-hold-20261201-000000-1
H2=recoverability-hold-20261201-000000-2
hold() { run hold.sh "$@"; }
create() { hold create --days 7 --confirm-cost 16.80 "$C"; }
until_of() { jq -r --arg n "$1" '.[] | select(.name == $n) | .labels["hold-until"]' "$FAKE/servers.json"; }
local_time() { printf '%s (%s)' "$(TZ=$zone date -d "@$1" '+%Y-%m-%d %H:%M UTC%:z')" "$(date -u -d "@$1" '+%Y-%m-%d %H:%M UTC')"; }
names_left() { jq -r '[.[].name] | join(" ")' "$FAKE/servers.json"; }
new_name() { sed -n 's/^create name=\([^ ]*\) .*/\1/p' "$FAKE/record"; }
untouched() { same "calls to hcloud" "$(cat "$FAKE/calls")" ""; }
changed_nothing() {
  same "calls that change something" "$(grep -E '^(server (create|delete|add-label)|firewall (create|replace-rules))' "$FAKE/calls")" ""
}

fresh "hold --check"
unheld 1 recoverability-rent-old $((-9 * H))
before=$(date +%s)
hold --check --days 7 "$C"
exits 0
says "hold: cpx32 in nbg1: 12 cores, EUR 0.1000000000 an hour net"
says "about EUR 16.80 net to the deadline (ceiling 14 days from creation)"
says "UTC+05:30"
if grep -qF "deleted at $(local_time $((before + 7 * D)))" <<<"$output" ||
  grep -qF "deleted at $(local_time $(($(date +%s) + 7 * D)))" <<<"$output"; then pass
else flunk "the deadline shown" "$output"; fi
says "check only: nothing created. To create it: bash tools/rent/hold.sh create --days 7 --confirm-cost 16.80 $C"
created 0
# The sweep runs first.
deleted "1"
gone "$FAKE/firewall-study-hold-ssh"

fresh "the ceiling itself is allowed"
hold --check --days 14 "$C"
exits 0
says "about EUR 33.60 net"
hold --check --days 1 "$C"
says "about EUR 2.40 net"

for n in 0 15 100 1.5 -1 "" "7; rm" 08 " 7" "7 " seven; do
  fresh "a bad number of days: '$n'"
  hold --check --days "$n" "$C"
  exits 1
  says "--days must be a whole number from 1 to 14, not '$n'"
  hold create --days "$n" --confirm-cost 16.80 "$C"
  exits 1
  untouched
done

for c in abc123 "${C}0" "${C:1}" "${C:1}g" "${C^^}" HEAD "" "$C'; true '" "${C:0:39};"; do
  fresh "a bad commit: '$c'"
  hold --check --days 7 "$c"
  exits 1
  says "COMMIT must be a full 40-character commit id"
  hold create --days 7 --confirm-cost 16.80 "$c"
  exits 1
  untouched
done

fresh "arguments that are missing or not the command's"
for args in "" "nonsense" "--check $C" "--check --days 7" "--check --days 7 --confirm-cost 16.80 $C" \
  "--check --days 7 $C $C" "create --days 7 --confirm-cost" "create --confirm-cost 16.80 $C" "create --days" \
  "status now" "status --days 7" "admit" "admit $H1 --days 7" "release" "release --force $H1" \
  "release $H1 --confirm-cost 1" "extend --days 1" "extend $H1" "destroy $H1"; do
  # shellcheck disable=SC2086 # each word is an argument
  hold $args
  exits 2
  says "usage: bash tools/rent/hold.sh --check --days N COMMIT"
done
untouched

for amount in 16.8 17 16.800 16.79 16.81 "16,80" " 16.80" "EUR 16.80" 0 ""; do
  fresh "create with a wrong confirmation: '$amount'"
  hold create --days 7 --confirm-cost "$amount" "$C"
  exits 1
  says "nothing created. To create it: bash tools/rent/hold.sh create --days 7 --confirm-cost 16.80 $C"
  created 0
  changed_nothing
done

fresh "create with no confirmation"
hold create --days 7 "$C"
exits 1
says "nothing created. To create it:"
created 0
changed_nothing

fresh "create without the set-up script"
rm "${repo:?}/tools/agent-study/setup.sh"
create
exits 1
says "tools/agent-study/setup.sh is missing from this checkout; nothing created"
untouched

fresh "a type that cannot be ordered, or has no price"
jq '.locations[0].available = false' "$FAKE/type.json" > "$FAKE/type.new" && mv "$FAKE/type.new" "$FAKE/type.json"
create
exits 1
says "is not orderable"
jq '.locations[0].available = true | .prices = []' "$FAKE/type.json" > "$FAKE/type.new" && mv "$FAKE/type.new" "$FAKE/type.json"
create
exits 1
says "no hourly price"
created 0
changed_nothing

# --- the default key's name from before the rename (#680). A scratch HOME holds
# the keys: the default one ($keyfile) stands for the one made under that name.
legacy_key() { grep -o 'ssh-key=[^ ]*' "$FAKE/record"; }
fresh "a key registered under the default name of before"
hetzner_keys synapse-rent "$fingerprint"
run rent.sh --check
exits 0
says "ssh key: synapse-rent ($keyfile)"
create
exits 0
same "the key the server is created with" "$(legacy_key)" "ssh-key=synapse-rent"

fresh "the present default name is looked for first"
holds dev
hetzner_keys synapse-rent "$fingerprint" recoverability-rent "$(fp_of "$T/keys/dev.pub")"
run rent.sh --check
exits 0
says "ssh key: recoverability-rent ($T/home/.ssh/dev)"
create
same "the key the server is created with" "$(legacy_key)" "ssh-key=recoverability-rent"

fresh "the present default name is not held here, the one of before is"
holds other
hetzner_keys recoverability-rent 00:11 synapse-rent "$fingerprint" other "$(fp_of "$T/keys/other.pub")"
run rent.sh --check
exits 0
says "ssh key: synapse-rent ($keyfile)"

fresh "neither default name is held here, and two other keys are"
holds dev other
hetzner_keys recoverability-rent 00:11 synapse-rent 00:22 synapse-rent-dev "$(fp_of "$T/keys/dev.pub")" other "$(fp_of "$T/keys/other.pub")"
run rent.sh --check
exits 1
says "no private key in ~/.ssh matches Hetzner key recoverability-rent, and RENT_SSH_KEY is needed unless exactly one key Hetzner knows is held here"

fresh "a key asked for by name is never swapped for a default of before"
hetzner_keys recoverability-rent 00:11 synapse-rent "$fingerprint"
EXTRA=(HCLOUD_CONTEXT=fake-context RENT_SSH_KEY=recoverability-rent)
run rent.sh --check
exits 1
says "no private key in ~/.ssh matches Hetzner key recoverability-rent; of the keys Hetzner knows, this machine holds: synapse-rent"
EXTRA=(HCLOUD_CONTEXT=fake-context)

# Two keys held, so the search by name decides and the only-key rule cannot.
fresh "the default name of before is found past a present one Hetzner lacks"
holds other
hetzner_keys synapse-rent "$fingerprint" other "$(fp_of "$T/keys/other.pub")"
run rent.sh --check
exits 0
says "ssh key: synapse-rent ($keyfile)"

fresh "a key asked for by a name Hetzner lacks, with a default of before held"
holds other
hetzner_keys synapse-rent "$fingerprint" other "$(fp_of "$T/keys/other.pub")"
EXTRA=(HCLOUD_CONTEXT=fake-context RENT_SSH_KEY=no-such-key)
run rent.sh --check
exits 1
says "no private key in ~/.ssh matches Hetzner key no-such-key, and RENT_SSH_KEY is needed unless exactly one key Hetzner knows is held here"
EXTRA=(HCLOUD_CONTEXT=fake-context)

fresh "no ssh key to reach it with"
hetzner_keys recoverability-rent 00:11
create
exits 1
says "no private key in ~/.ssh matches Hetzner key recoverability-rent"
says "held here: none"
created 0
changed_nothing
# The check fails the same way, so the cost is never typed for a server that
# could not be created.
hold --check --days 7 "$C"
exits 1
says "no private key in ~/.ssh matches Hetzner key recoverability-rent"
silent_on "To create it"
changed_nothing

fresh "this machine's key has another name than the default"
hetzner_keys recoverability-rent 00:11 synapse-rent-dev "$(fp_of "$T/keys/dev.pub")"
holds dev
hold --check --days 7 "$C"
exits 0
says "ssh key: synapse-rent-dev ($T/home/.ssh/dev)"
create
exits 0
same "the key the server is created with" "$(grep -o 'ssh-key=[^ ]*' "$FAKE/record")" "ssh-key=synapse-rent-dev"
same "the key every ssh offers" "$(sort -u "$FAKE/identities")" "$T/home/.ssh/dev"

fresh "Hetzner has no key by the default name"
hetzner_keys synapse-rent-dev "$(fp_of "$T/keys/dev.pub")"
holds dev
hold --check --days 7 "$C"
exits 0
says "ssh key: synapse-rent-dev ($T/home/.ssh/dev)"

fresh "a key asked for by name that is not here"
hetzner_keys recoverability-rent 00:11 synapse-rent-dev "$(fp_of "$T/keys/dev.pub")"
holds dev
EXTRA=(HCLOUD_CONTEXT=fake-context RENT_SSH_KEY=recoverability-rent)
hold --check --days 7 "$C"
exits 1
says "no private key in ~/.ssh matches Hetzner key recoverability-rent; of the keys Hetzner knows, this machine holds: synapse-rent-dev"
create
exits 1
created 0
changed_nothing
EXTRA=(HCLOUD_CONTEXT=fake-context)

fresh "a key asked for by name"
hetzner_keys recoverability-rent "$fingerprint" synapse-rent-dev "$(fp_of "$T/keys/dev.pub")" other "$(fp_of "$T/keys/other.pub")"
holds dev other
EXTRA=(HCLOUD_CONTEXT=fake-context RENT_SSH_KEY=other)
hold --check --days 7 "$C"
exits 0
says "ssh key: other ($T/home/.ssh/other)"
EXTRA=(HCLOUD_CONTEXT=fake-context)
# Without a name, the default wins where this machine holds it.
hold --check --days 7 "$C"
exits 0
says "ssh key: recoverability-rent ($T/home/.ssh/recoverability-rent)"

fresh "two keys here that Hetzner knows, neither the default"
hetzner_keys recoverability-rent 00:11 synapse-rent-dev "$(fp_of "$T/keys/dev.pub")" other "$(fp_of "$T/keys/other.pub")"
holds dev other
create
exits 1
says "RENT_SSH_KEY is needed unless exactly one key Hetzner knows is held here; held here: synapse-rent-dev, other"
created 0
changed_nothing

fresh "a public key without its private half is not a key held here"
hetzner_keys recoverability-rent 00:11 synapse-rent-dev "$(fp_of "$T/keys/dev.pub")" other "$(fp_of "$T/keys/other.pub")"
holds dev
holds_public_only other
hold --check --days 7 "$C"
exits 0
says "ssh key: synapse-rent-dev ($T/home/.ssh/dev)"
hetzner_keys recoverability-rent 00:11 other "$(fp_of "$T/keys/other.pub")"
create
exits 1
says "held here: none"
created 0
changed_nothing

EXTRA=(HCLOUD_CONTEXT=fake-context MY_ADDR=unknown)
fresh "no address to admit"
create
exits 1
says "could not read this machine's public IPv4 address"
created 0
changed_nothing
EXTRA=(HCLOUD_CONTEXT=fake-context)

fresh "no sweeper running"
touch "$FAKE/fail/timer"
create
exits 1
says "the sweeper's timer is not running"
hold --check --days 7 "$C"
exits 1
created 0
changed_nothing

fresh "a sweeper that does not list held servers"
echo "$rent/sweep-old.sh" > "$FAKE/sweeper"
create
exits 1
says "does not list held servers, so nothing would delete a held server; nothing created"
says "HCLOUD_CONTEXT=fake-context bash tools/rent/install-sweeper.sh"
hold --check --days 7 "$C"
exits 1
# A mention in a comment is not a listing. Beside a names.sh, so that the
# comment is the one thing wrong.
# shellcheck disable=SC2016 # the text of a script
line='holds=$(list_purposes "$HOLD_PURPOSE" "${LEGACY_HOLD_PURPOSES[@]}") || exit 1'
printf '#!/usr/bin/env bash\n# %s\n' "$line" > "$rent/sweep-comment.sh"
echo "$rent/sweep-comment.sh" > "$FAKE/sweeper"
create
exits 1
says "does not list held servers"
# A checkout from before the rename lists only the purpose of that time.
mkdir -p "$T/other-checkout"
# shellcheck disable=SC2016 # the text of a script
printf '#!/usr/bin/env bash\nholds=$(hcloud server list -l purpose=synapse-hold -o json) || exit 1\n' > "$T/other-checkout/sweep.sh"
echo "$T/other-checkout/sweep.sh" > "$FAKE/sweeper"
create
exits 1
says "does not list held servers"
# One whose names.sh gives held servers another purpose, and one without it.
printf '#!/usr/bin/env bash\n%s\n' "$line" > "$T/other-checkout/sweep.sh"
echo "HOLD_PURPOSE=recoverability-hold-next" > "$T/other-checkout/names.sh"
create
exits 1
says "does not list held servers"
rm "${T:?}/other-checkout/names.sh"
create
exits 1
says "does not list held servers"
created 0
echo "$T/no-such-sweep.sh" > "$FAKE/sweeper"
create
exits 1
says "does not list held servers"
created 0
changed_nothing

fresh "lingering off"
touch "$FAKE/no-linger"
hold --check --days 7 "$C"
exits 0
says "warning: lingering is off"

fresh "a sweep that fails stops the create"
unheld 1 recoverability-rent-old $((-9 * H))
touch "$FAKE/fail/delete"
create
exits 1
created 0

fresh "create"
before=$(date +%s)
create
after=$(date +%s)
exits 0
created 1
deleted ""
name=$(new_name)
if [[ $name =~ ^recoverability-hold-[0-9]{8}-[0-9]{6}-[0-9]+$ ]]; then pass; else flunk "the name: $name"; fi
until=$(until_of "$name")
if [ "$until" -ge $((before + 7 * D)) ] && [ "$until" -le $((after + 7 * D)) ]; then pass
else flunk "the deadline label: $until"; fi
same "the create call" "$(grep '^create ' "$FAKE/record")" \
  "create name=$name type=cpx32 location=nbg1 image=debian-13 ssh-key=recoverability-rent firewall=study-hold-ssh labels={\"hold\":\"1\",\"hold-until\":\"$until\",\"purpose\":\"recoverability-hold\"}"
same "the labels are never added afterwards" "$(grep -c add-label "$FAKE/record")" 0
same "what reached the server" "$(grep -v ': true$' "$FAKE/remote")" "scp root: setup.sh -> setup.sh
ssh root: bash setup.sh system
scp study: setup.sh -> setup.sh
ssh study: bash setup.sh user '$C'
scp root: study-hold-deadline -> /etc/study-hold-deadline
scp root: study-hold.sh -> /etc/profile.d/study-hold.sh"
same "firewall rules" "$(cat "$FAKE/firewall-study-hold-ssh")" \
  "[{\"direction\":\"in\",\"protocol\":\"tcp\",\"port\":\"22\",\"source_ips\":[\"$MY_ADDR/32\"]}]"
gone "$FAKE/firewall-verify-ssh-only"
says "hold: sign in:  ssh -i $keyfile -o UserKnownHostsFile=$rent/out/$name/known_hosts study@$BOX_ADDR"
says "hold: deadline: $(local_time "$until")"
says "LEFT RUNNING on purpose"
says "bash tools/rent/hold.sh release $name"
same "the deadline on the server" "$(cat "$FAKE/fs/etc/study-hold-deadline")" "$until"
if grep -q "set-up as root" "$rent/out/$name/hold.log"; then pass; else flunk "no log"; fi
# The set-up's own output is on the screen, and kept.
says "setup: system ready"
says "setup: ready"
same "the set-up log" "$(cat "$rent/out/$name/setup.log")" "setup: system ready
setup: ready"

# The login notice, run as the server would, with its paths under the fake one.
mkdir -p "$T/idfake"
# shellcheck disable=SC2016 # meant literally here
printf '#!/bin/sh\necho "$ID_AS"\n' > "$T/idfake/id"
chmod +x "$T/idfake/id"
sed "s#/etc/study-hold-deadline#$FAKE/fs/etc/study-hold-deadline#g" "$FAKE/fs/etc/profile.d/study-hold.sh" > "$T/notice.sh"
# shellcheck disable=SC2016 # meant literally here
notice() { env -i PATH="$T/idfake:/usr/bin:/bin" TZ="$zone" ID_AS="$1" sh -c '. "$0"; echo "end=${end:-unset}"' "$T/notice.sh" 2>&1; }
output=$(notice study)
says "This machine is deleted at $(local_time "$until"), 16"
if grep -qE ' 16[78] h from now\.$' <<<"$output"; then pass; else flunk "the hours left" "$output"; fi
says "Anything not fetched with 'hold.sh release $name' is deleted with it."
says "end=unset"
same "no notice for another user" "$(notice root)" "end=unset"

# Then the sweeper leaves it alone, and status shows it.
sweep
deleted ""
hold status
exits 0
says "hold: $name  $BOX_ADDR"
says "deadline: $(local_time "$until"), 16"
if grep -qE ' 16[78] h left$' <<<"$output"; then pass; else flunk "the hours left" "$output"; fi
silent_on "NO SWEEPER"
# Another checkout's older sweeper leaves it; this one deletes it at its end.
run sweep-old.sh --all
exits 0
deleted ""
echo "$until" > "$FAKE/clock"
sweep
deleted 4242

setup_dies() { # scenario, the fail file, what the output says
  fresh "set-up dies: $1"
  touch "$FAKE/fail/$2"
  create
  exits 1
  says "$3"
  says "stopping with status 1: deleting the server, which is not set up"
  says "hold: deleted recoverability-hold-"
  silent_on "LEFT RUNNING"
  deleted 4242
  same "servers left" "$(names_left)" ""
}
setup_dies "at the root step" setup-system "set-up as root failed"
setup_dies "at the user step" setup-user "set-up as study failed"
# Why it failed is read on the screen: the server it happened on is gone.
says "agy did not install"
# 3 means a version mismatch from the user step only.
setup_dies "at the root step, with status 3" setup-system-3 "set-up as root failed"
setup_dies "the set-up log cannot be written" log-in-the-way "set-up as study failed"
setup_dies "copying the script" scp "could not copy setup.sh"
setup_dies "installing the notice" notice "could not install the login notice"
setup_dies "ssh never answers" unreachable "the server never accepted SSH"

fresh "an address an earlier server had: the tool and the printed line reach the new one"
# The person signed in to the earlier server, so their own known hosts holds
# its key for the address, and the new server has another.
echo "$BOX_ADDR host-key-0" > "$T/home/.ssh/known_hosts"
create
exits 0
name=$(new_name)
same "the key the tool recorded" "$(cat "$rent/out/$name/known_hosts")" "$BOX_ADDR host-key-1"
line=$(sed -n 's/^hold: sign in:  //p' <<<"$output")
same "the printed line" "$line" "ssh -i $keyfile -o UserKnownHostsFile=$rent/out/$name/known_hosts study@$BOX_ADDR"
# The run's log keeps the line, for a person who no longer has the screen.
same "the line in the log" "$(grep -cF -- "sign in:  $line" "$rent/out/$name/hold.log")" 1
typed() { # a command line, as a person types it
  output=$(env -i HOME="$T/home" PATH="$PATH" FAKE="$FAKE" BOX_ADDR="$BOX_ADDR" bash -c "$1" 2>&1 </dev/null)
  code=$?
}
typed "$line true"
exits 0
# The line as it was printed before: ssh checks the person's own file.
typed "ssh -i $keyfile study@$BOX_ADDR true"
exits 255
says "REMOTE HOST IDENTIFICATION HAS CHANGED"
# A server with another key at the address is refused by the tool too.
echo host-key-2 > "$FAKE/hostkey"
typed "$line true"
exits 255
same "the person's own known hosts" "$(cat "$T/home/.ssh/known_hosts")" "$BOX_ADDR host-key-0"
rm "$T/home/.ssh/known_hosts"

fresh "a tool's version differs from its pin: the server is kept"
touch "$FAKE/fail/mismatch"
create
exits 3
name=$(new_name)
until=$(until_of "$name")
deleted ""
same "servers left" "$(names_left)" "$name"
same "the deadline on the server" "$(cat "$FAKE/fs/etc/study-hold-deadline")" "$until"
says "agy 1.0.0 9.9.9 MISMATCH"
says "hold: sign in:  ssh -i $keyfile -o UserKnownHostsFile=$rent/out/$name/known_hosts study@$BOX_ADDR"
says "hold: deadline: $(local_time "$until")"
says "bash tools/rent/hold.sh release $name"
silent_on "deleting the server"
silent_on "is set up and"
same "the last line" "$(tail -n 1 <<<"$output")" \
  "hold: $name is KEPT but NOT READY: a tool's version differs from its pin (the table above, and $rent/out/$name/setup.log)"
# The sweeper takes it at its deadline like any other.
sweep
deleted ""
echo "$until" > "$FAKE/clock"
sweep
deleted 4242

fresh "a version differs and the notice cannot be installed"
touch "$FAKE/fail/mismatch" "$FAKE/fail/notice"
create
exits 1
says "could not install the login notice"
silent_on "KEPT"
deleted 4242

fresh "the create call fails and nothing is made"
touch "$FAKE/fail/create"
create
exits 1
says "no server recoverability-hold-"
deleted ""

fresh "the create call fails after the server is made"
touch "$FAKE/fail/create-late"
create
exits 1
says "hold: deleted recoverability-hold-"
deleted 4242

fresh "the create call fails and the servers cannot be listed"
touch "$FAKE/fail/create-late" "$FAKE/fail/list-after-create"
create
says "COULD NOT LIST servers: recoverability-hold-"
says "may exist, held until"
deleted ""

fresh "the create call answers with no id"
touch "$FAKE/fail/create-no-id"
create
exits 1
says "the server was not created"
says "hold: deleted recoverability-hold-"
deleted 4242
same "servers left" "$(names_left)" ""

fresh "set-up dies and the server cannot be deleted"
touch "$FAKE/fail/setup-system" "$FAKE/fail/delete"
create
exits 1
says "COULD NOT DELETE recoverability-hold-"
silent_on "hold: deleted"
deleted ""

fresh "set-up dies and the deletion cannot be confirmed"
touch "$FAKE/fail/setup-system" "$FAKE/fail/describe"
create
exits 1
says "COULD NOT CONFIRM recoverability-hold-"
silent_on "hold: deleted"

# A signal to the script's whole process group, as a terminal sends it, while
# the set-up is running.
interrupted() { # signal, status, another file to set
  fresh "interrupted during set-up by $1 ${3:-}"
  touch "$FAKE/hang"
  [ -z "${3:-}" ] || touch "$FAKE/$3"
  # A test run started in the background has these ignored, and a shell cannot
  # trap a signal that was ignored when it started.
  set -m
  env --default-signal=INT,TERM,HUP -i HOME="$T/home" PATH="$PATH" TZ="$zone" FAKE="$FAKE" MY_ADDR="$MY_ADDR" BOX_ADDR="$BOX_ADDR" LC_ALL=C \
    HCLOUD_CONTEXT=fake-context bash "$rent/hold.sh" create --days 7 --confirm-cost 16.80 "$C" > "$T/int.out" 2>&1 </dev/null &
  local pid=$!
  set +m
  for _ in $(seq 200); do [ -e "$FAKE/hanging" ] && break; /usr/bin/sleep 0.05; done
  if [ -e "$FAKE/hanging" ]; then pass; else flunk "the set-up never started" "$(cat "$T/int.out")"; fi
  kill -"$1" -- "-$pid"
  code=0
  wait "$pid" || code=$?
  # tee, in the same group, writes the last lines.
  for _ in $(seq 100); do kill -0 -- "-$pid" 2>/dev/null || break; /usr/bin/sleep 0.05; done
  output=$(cat "$T/int.out")
  exits "$2"
  says "deleting the server, which is not set up"
  says "hold: deleted recoverability-hold-"
  deleted 4242
}
interrupted INT 130
interrupted TERM 143
interrupted HUP 129
# A second Ctrl+C while the server is being deleted does not stop the deletion.
interrupted INT 130 int-during-delete

# --- status
fresh "status with nothing held"
unheld 1 recoverability-rent-a -60
hold status
exits 0
says "hold: no held server"
changed_nothing

fresh "status"
unheld 1 recoverability-rent-a -60
held 2 $H1 $((-2 * D - 60)) $((3 * D + 1800))
held 3 $H2 $((-D)) $((6 * H - 60))
server 4 $H1-x -60 '{"purpose":"recoverability-hold","hold":"1","hold-until":"soon"}'
held 5 recoverability-hold-past $((-D)) -60
server 6 recoverability-hold-unborn yesterday "{\"purpose\":\"recoverability-hold\",\"hold\":\"1\",\"hold-until\":\"$((now + D))\"}"
hold status
exits 0
silent_on recoverability-rent-a
says "hold: $H1  $BOX_ADDR"
says "created:  $(local_time $((now - 2 * D - 60)))"
says "deadline: $(local_time $((now + 3 * D + 1800))), 72 h left"
# 49 started hours so far; 121 from creation to the deadline.
says "about EUR 4.90 so far, EUR 12.10 to the deadline (net)"
says "WARNING: held server $H2 is deleted at"
silent_on "WARNING: held server $H1 "
silent_on "WARNING: held server recoverability-hold-past"
says "deadline: unreadable, so it is overdue"
says "passed: the next sweep deletes it"
says "created:  unreadable"
silent_on "NO SWEEPER"
changed_nothing
deleted ""

# No sweeper that would see them: the timer is off, or runs one from before holds.
unguard() { # timer or old
  if [ "$1" = timer ]; then touch "$FAKE/fail/timer"; else echo "$rent/sweep-old.sh" > "$FAKE/sweeper"; fi
}
for broken in timer old; do
  fresh "status with no sweeper guarding: $broken"
  held 2 $H1 $((-D)) $D
  held 3 $H2 $((-D)) $D
  server 4 recoverability-hold-bare -60 '{"purpose":"recoverability-hold"}'
  unguard $broken
  hold status
  exits 0
  same "a line for each held server" "$(grep -c 'NO SWEEPER GUARDS THIS SERVER' <<<"$output")" 3
  says "HCLOUD_CONTEXT=fake-context bash tools/rent/install-sweeper.sh"
  changed_nothing
done

fresh "status with the timer off and an old sweeper: the timer is the one reason given"
held 2 $H1 $((-D)) $D
unguard timer
unguard old
hold status
says "NO SWEEPER GUARDS THIS SERVER: the sweeper's timer is not running, so nothing deletes it"
silent_on "does not list held servers"

fresh "status when the listing fails"
touch "$FAKE/fail/list"
hold status
exits 1
says "could not list servers"
silent_on "no held server"

# --- extend
extend_setup() {
  fresh "extend: $1"
  unheld 1 recoverability-rent-a -60
  held 2 $H1 $((-D)) $((2 * D))
  held 3 $H2 $((-D)) $((2 * D))
}
extend_setup "good"
hold extend $H1 --days 3 --confirm-cost 7.20
exits 0
says "$H1: 3 more days, to $(local_time $((now + 5 * D))); adds about EUR 7.20 net"
says "the notice on the server is updated"
same "new deadline" "$(until_of $H1)" $((now + 5 * D))
same "the other server's" "$(until_of $H2)" $((now + 2 * D))
same "the label call" "$(grep add-label "$FAKE/record")" "add-label 2 hold-until=$((now + 5 * D))"
same "the deadline on the server" "$(cat "$FAKE/fs/etc/study-hold-deadline")" $((now + 5 * D))
deleted ""

extend_setup "no confirmation"
hold extend $H1 --days 3
exits 1
says "adds about EUR 7.20 net"
says "nothing changed. To extend: bash tools/rent/hold.sh extend $H1 --days 3 --confirm-cost 7.20"
changed_nothing
for amount in 7.2 7.19 72.00 ""; do
  hold extend $H1 --days 3 --confirm-cost "$amount"
  exits 1
  changed_nothing
done

extend_setup "the ceiling"
# Created a day ago and due in two: 11 more days reaches 14 exactly.
hold extend $H1 --days 12 --confirm-cost 28.80
exits 1
says "passes the ceiling of 14 days from creation, $(local_time $((now + 13 * D)))"
says "at most 11 whole days more"
changed_nothing
hold extend $H1 --days 11 --confirm-cost 26.40
exits 0
same "new deadline" "$(until_of $H1)" $((now + 13 * D))

extend_setup "at the second of the deadline"
echo $((now + 2 * D)) > "$FAKE/clock"
hold extend $H1 --days 1 --confirm-cost 2.40
exits 1
says "extending does not rescue it"
changed_nothing

extend_setup "not under the hold purpose"
server 4 recoverability-hold-20261201-000000-4 -60 '{"purpose":"recoverability-rent"}'
hold extend recoverability-hold-20261201-000000-4 --days 1 --confirm-cost 2.40
exits 1
says "found 0 rented servers named"
changed_nothing

for broken in timer old; do
  extend_setup "no sweeper guards it: $broken"
  unguard $broken
  hold extend $H1 --days 1 --confirm-cost 2.40
  exits 1
  says "NO SWEEPER GUARDS THIS SERVER"
  says "Nothing changed: HCLOUD_CONTEXT=fake-context bash tools/rent/install-sweeper.sh"
  changed_nothing
done

extend_setup "overdue"
server 4 recoverability-hold-20261201-000000-4 -60 '{"purpose":"recoverability-hold","hold":"1","hold-until":"tomorrow"}'
held 5 recoverability-hold-20261201-000000-5 $((-D)) -60
hold extend recoverability-hold-20261201-000000-4 --days 1 --confirm-cost 2.40
exits 1
says "cannot be read, so it is overdue and the next sweep deletes it; extending does not rescue it"
hold extend recoverability-hold-20261201-000000-5 --days 1 --confirm-cost 2.40
exits 1
says "extending does not rescue it"
changed_nothing

extend_setup "no such server, two of one name, or a name this does not make"
hold extend recoverability-hold-20261201-000000-9 --days 1 --confirm-cost 2.40
exits 1
says "found 0 rented servers named"
held 4 $H1 $((-D)) $((2 * D))
hold extend $H1 --days 1 --confirm-cost 2.40
exits 1
says "found 2 rented servers named"
changed_nothing
: > "$FAKE/calls"
# shellcheck disable=SC2016 # meant literally here
for bad in dev recoverability-rent-a recoverability-rent-20261201-000000-1 synapse-test-20261201-000000-1 \
  "x$H1" xsynapse-hold-20261201-000000-1 synapse-hold-a "$H1;true" "$H1 " '$(true)' 2 ""; do
  hold extend "$bad" --days 1 --confirm-cost 2.40
  exits 1
  says "is not the name of a held server"
  hold release "$bad"
  exits 1
  hold admit "$bad"
  exits 1
done
untouched

extend_setup "the label cannot be moved"
touch "$FAKE/fail/add-label"
hold extend $H1 --days 1 --confirm-cost 2.40
exits 1
says "could not move the deadline label; it stays $(local_time $((now + 2 * D)))"
same "nothing sent to the server" "$(cat "$FAKE/remote")" ""

extend_setup "the notice cannot be updated"
touch "$FAKE/fail/notice"
hold extend $H1 --days 1 --confirm-cost 2.40
exits 1
says "the label moved, but the notice on the server is stale: it still shows $(local_time $((now + 2 * D)))"
same "new deadline" "$(until_of $H1)" $((now + 3 * D))

# --- admit
fresh "admit"
held 1 $H1 $((-D)) $D
echo old-rules > "$FAKE/firewall-study-hold-ssh"
hold admit $H1
exits 0
same "firewall rules" "$(cat "$FAKE/firewall-study-hold-ssh")" \
  "[{\"direction\":\"in\",\"protocol\":\"tcp\",\"port\":\"22\",\"source_ips\":[\"$MY_ADDR/32\"]}]"
deleted ""

# --- release
runs=fs/home/study/thesis/prototype/runs
release_setup() {
  fresh "release: $1"
  held 1 $H2 $((-D)) $D
  held 2 $H1 $((-D)) $D
  mkdir -p "$FAKE/$runs/batch one/logs"
  echo '{"ok":true}' > "$FAKE/$runs/a.json"
  echo "a line" > "$FAKE/$runs/batch one/logs/run 1.log"
  ln -s ../a.json "$FAKE/$runs/batch one/latest"
  got=$rent/out/$H1/runs
}
not_released() { # what the output says
  exits 1
  says "$1"
  says "Nothing was deleted; the sweeper deletes it at $(local_time $((now + D)))."
  deleted ""
  same "no delete was tried" "$(grep -c '^server delete' "$FAKE/calls")" 0
}

release_setup "good"
hold release $H1
exits 0
says "fetched 3 files to $got"
says "hold: deleted $H1"
deleted 2
same "servers left" "$(names_left)" "$H2"
if diff -r --no-dereference "$FAKE/$runs" "$got" >/dev/null 2>&1; then pass; else flunk "the fetched files differ"; fi
same "no staging left" "$(find "$rent/out/$H1" -maxdepth 1 -name 'fetch.*' | wc -l)" 0

release_setup "nothing to fetch"
rm -r "${FAKE:?}/${runs:?}"
mkdir -p "$FAKE/$runs"
hold release $H1
exits 0
says "fetched 0 files"
deleted 2

release_setup "unreachable"
touch "$FAKE/fail/unreachable"
hold release $H1
not_released "cannot reach $H1 over ssh"
says "bash tools/rent/hold.sh admit $H1"
says "To delete it WITHOUT its results: HCLOUD_CONTEXT=fake-context hcloud server delete $H1."
gone "$got"

release_setup "the server has no rsync"
touch "$FAKE/fail/no-remote-rsync"
hold release $H1
not_released "the server has no rsync, which the fetch needs. Install it, then release again:"
says "hold:   ssh -i $keyfile -o UserKnownHostsFile=$rent/out/$H1/known_hosts root@$BOX_ADDR 'apt-get update && apt-get install -y rsync'"
same "no fetch was tried" "$(grep -c '^rsync ' "$FAKE/remote")" 0
same "no staging left" "$(find "$rent/out/$H1" -maxdepth 1 -name 'fetch.*' | wc -l)" 0
gone "$got"

release_setup "the connection drops before the fetch"
touch "$FAKE/fail/rsync-check-drops"
hold release $H1
not_released "lost the connection to $H1; release again."
silent_on "has no rsync"

for status in 23 24 1; do
  release_setup "rsync exits $status"
  echo "$status" > "$FAKE/fail/rsync"
  hold release $H1
  not_released "the fetch failed (rsync exit $status)"
  gone "$got"
done

for short in rsync-short rsync-renamed rsync-no-link; do
  release_setup "the copy differs: $short"
  touch "$FAKE/fail/$short"
  hold release $H1
  not_released "the fetched files differ from the server's"
  gone "$got"
done

release_setup "a file written on the server during the fetch"
touch "$FAKE/late-file"
hold release $H1
not_released "the fetched files differ from the server's"

release_setup "a file that grew on the server during the fetch"
touch "$FAKE/late-append"
hold release $H1
not_released "the fetched files differ from the server's"

release_setup "the server's files cannot be listed"
touch "$FAKE/fail/remote-listing"
hold release $H1
not_released "could not list the files on the server"

release_setup "the fetched files cannot be listed"
touch "$FAKE/fail/local-find"
hold release $H1
not_released "could not list the fetched files"

# Two listings that could not be made must not pass as two equal ones.
release_setup "neither side can be listed"
touch "$FAKE/fail/local-find" "$FAKE/fail/remote-listing"
hold release $H1
not_released "could not list the files on the server"

release_setup "the listings cannot be sorted"
touch "$FAKE/fail/sort"
hold release $H1
not_released "could not sort the file listing"

release_setup "the fetch cannot be put in its place"
mkdir -p "${got%/*}"
ln -s "$T/no-such-place" "$got"
hold release $H1
not_released "could not move the fetch to"

release_setup "no runs folder on the server"
rm -r "${FAKE:?}/${runs:?}"
hold release $H1
not_released "the fetch failed"

release_setup "an earlier fetch with the same files"
mkdir -p "$got"
cp -a "$FAKE/$runs/." "$got/"
hold release $H1
exits 0
deleted 2

release_setup "an earlier fetch with different files"
mkdir -p "$got"
echo keep-me > "$got/a.json"
hold release $H1
not_released "already holds different files"
same "the earlier fetch" "$(cat "$got/a.json")" keep-me

release_setup "the deletion fails after a good fetch"
touch "$FAKE/fail/delete"
hold release $H1
exits 1
says "COULD NOT DELETE $H1: it is NOT deleted and is still billed"
silent_on "hold: deleted"
deleted ""
if [ -f "$got/a.json" ]; then pass; else flunk "the fetched files are not there"; fi
# A rerun finds the same files and finishes the job.
rm "${FAKE:?}/fail/delete"
hold release $H1
exits 0
deleted 2

release_setup "the deletion cannot be confirmed"
touch "$FAKE/fail/describe"
hold release $H1
exits 1
says "COULD NOT CONFIRM $H1 is deleted"
silent_on "hold: deleted $H1"

release_setup "a server with no readable deadline can still be fetched"
server 3 recoverability-hold-20261201-000000-3 -60 '{"purpose":"recoverability-hold"}'
hold release recoverability-hold-20261201-000000-3
exits 0
deleted 3

# A server held before the rename (#680) keeps its label and its name.
L1=synapse-hold-20261201-000000-1
legacy_held() {
  server 1 $L1 $((-D)) "{\"purpose\":\"synapse-hold\",\"hold\":\"1\",\"hold-until\":\"$((now + D))\"}"
}
fresh "status shows a server held under the legacy names"
legacy_held
held 2 $H2 $((-D)) $D
server 3 synapse-test-a -60 '{"purpose":"synapse-test"}'
hold status
exits 0
says "$L1"
says "$H2"
silent_on synapse-test-a
silent_on "NO SWEEPER GUARDS"

fresh "admit from a new address to a server held under the legacy names"
legacy_held
hold admit $L1
exits 0
fresh "extend a server held under the legacy names"
legacy_held
hold extend $L1 --days 1 --confirm-cost 2.40
exits 0
same "its deadline" "$(until_of $L1)" "$((now + 2 * D))"

release_setup "a server held under the legacy names"
echo '[]' > "$FAKE/servers.json"
legacy_held
hold release $L1
exits 0
says "hold: deleted $L1"
deleted 1

# --- install-sweeper.sh, against a systemctl and an hcloud of its own in a
# scratch HOME: no unit of this machine is read or changed. The two log what they
# are called with beside themselves, since the installer calls hcloud with an
# empty environment.
current="the installer"
inst=$T/installer
units=$inst/home/.config/systemd/user
mkdir -p "$inst/fakes"
cat > "$inst/fakes/systemctl" <<'EOF'
#!/usr/bin/env bash
d=${0%/*}/..
echo "$*" >> "$d/systemctl.log"
[ "$1" = --user ] || exit 97
case "$2" in
  daemon-reload | list-timers) ;;
  enable) [ ! -e "$d/fail-enable" ] || exit 1 ;;
  disable) [ ! -e "$d/fail-disable" ] || exit 1 ;;
  stop) ;;
  *) exit 97 ;;
esac
EOF
cat > "$inst/fakes/hcloud" <<'EOF'
#!/usr/bin/env bash
echo "${HCLOUD_CONTEXT:-} $*" >> "${0%/*}/../hcloud.log"
[ "$*" = "server list -o noheader" ] || exit 97
EOF
chmod +x "$inst/fakes/systemctl" "$inst/fakes/hcloud"
install_setup() { # scenario, the unit files already there
  current="the installer: $1"
  shift
  [ ! -d "$inst/home" ] || rm -r "${inst:?}/home"
  rm -f "${inst:?}/systemctl.log" "${inst:?}/hcloud.log" "${inst:?}/fail-enable" "${inst:?}/fail-disable"
  mkdir -p "$units"
  : > "$inst/systemctl.log"
  local f
  for f; do echo "the old $f" > "$units/$f"; done
}
install() { # arguments; the settings in INSTALL_ENV
  output=$(env -i HOME="$inst/home" PATH="$inst/fakes:/usr/bin:/bin" LC_ALL=C \
    ${INSTALL_ENV[@]+"${INSTALL_ENV[@]}"} bash "$rent/install-sweeper.sh" "$@" 2>&1 </dev/null)
  code=$?
}
unit_files() { find "$units" -type f -printf '%f\n' | LC_ALL=C /usr/bin/sort | tr '\n' ' '; }
changes() { grep -E -- '--user (enable|disable|stop) ' "$inst/systemctl.log"; }
new_units="recoverability-rent-sweep.service recoverability-rent-sweep.timer "
old_units="synapse-rent-sweep.service synapse-rent-sweep.timer"
INSTALL_ENV=(HCLOUD_CONTEXT=fake-context)

install_setup "over a sweeper of before" synapse-rent-sweep.service synapse-rent-sweep.timer other.timer synapse-rent-sweeper.timer
install
exits 0
same "the unit files" "$(unit_files)" "other.timer ${new_units}synapse-rent-sweeper.timer "
same "what was enabled and disabled, in order" "$(changes)" "--user enable --now recoverability-rent-sweep.timer
--user disable --now synapse-rent-sweep.timer
--user stop synapse-rent-sweep.service"
same "systemd is told about the removal" "$(grep -c -- '--user daemon-reload' "$inst/systemctl.log")" 2
same "the script the timer runs" "$(grep '^ExecStart=' "$units/recoverability-rent-sweep.service")" "ExecStart=/usr/bin/env bash $rent/sweep.sh"
same "its context" "$(grep -c '^Environment=HCLOUD_CONTEXT=fake-context$' "$units/recoverability-rent-sweep.service")" 1
same "its interval" "$(grep -c '^OnUnitActiveSec=30min$' "$units/recoverability-rent-sweep.timer")" 1
same "the listing it checked with" "$(cat "$inst/hcloud.log")" "fake-context server list -o noheader"

install_setup "where there is none of before"
install
exits 0
same "the unit files" "$(unit_files)" "$new_units"
same "what was enabled" "$(changes)" "--user enable --now recoverability-rent-sweep.timer"

# The timer file gone and its service left: nothing to disable, and it is removed.
install_setup "over a lone service of before" synapse-rent-sweep.service
install
exits 0
same "the unit files" "$(unit_files)" "$new_units"
same "what was enabled and stopped" "$(changes)" "--user enable --now recoverability-rent-sweep.timer
--user stop synapse-rent-sweep.service"

install_setup "the new timer cannot be enabled" synapse-rent-sweep.service synapse-rent-sweep.timer
touch "$inst/fail-enable"
install
fails
same "the old units stay" "$(cat "$units/synapse-rent-sweep.timer" "$units/synapse-rent-sweep.service")" "the old synapse-rent-sweep.timer
the old synapse-rent-sweep.service"
same "the old timer is left running" "$(grep -c 'synapse-rent-sweep' "$inst/systemctl.log")" 0

install_setup "the old timer cannot be disabled" synapse-rent-sweep.service synapse-rent-sweep.timer
touch "$inst/fail-disable"
install
exits 1
says "could not disable synapse-rent-sweep.timer; its files are left in $units"
same "the unit files" "$(unit_files)" "$new_units$old_units "

install_setup "no context given" synapse-rent-sweep.service synapse-rent-sweep.timer
INSTALL_ENV=()
install
exits 1
same "the unit files" "$(unit_files)" "$old_units "
same "nothing enabled or disabled" "$(changes)" ""
INSTALL_ENV=(HCLOUD_CONTEXT=fake-context)

install_setup "--remove" recoverability-rent-sweep.service recoverability-rent-sweep.timer \
  synapse-rent-sweep.service synapse-rent-sweep.timer other.timer
install --remove
exits 0
same "the unit files" "$(unit_files)" "other.timer "
same "what was disabled" "$(changes)" "--user disable --now recoverability-rent-sweep.timer
--user stop recoverability-rent-sweep.service
--user disable --now synapse-rent-sweep.timer
--user stop synapse-rent-sweep.service"

install_setup "--remove with nothing installed"
install --remove
exits 0
same "nothing disabled" "$(changes)" ""

unexpected_calls
if [ "$failed" -ne 0 ]; then
  echo "tools/rent: $failed of $tests checks failed" >&2
  exit 1
fi
echo "tools/rent: $tests checks ok"
