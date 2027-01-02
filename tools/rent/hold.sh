#!/usr/bin/env bash
# Rents a server that stays up until a deadline, for sign-ins and batches that
# take days, unlike rent.sh, which deletes its server when the one job ends.
# The sweeper (sweep.sh, on its timer) deletes a held server at the deadline
# and never before.
#
# A held server's purpose label is HOLD_PURPOSE, not rent.sh's (names.sh), so
# that a sweep.sh from before holds never deletes it. The installed timer is
# then its only dependable guard: `create` and `extend` refuse, and `status`
# says so, unless the script it runs lists that purpose. A server held under a
# legacy purpose or name is still shown, extended, admitted and released.
#
#   bash tools/rent/hold.sh --check --days N COMMIT
#   bash tools/rent/hold.sh create --days N --confirm-cost AMOUNT COMMIT
#   bash tools/rent/hold.sh status
#   bash tools/rent/hold.sh extend NAME --days N --confirm-cost AMOUNT
#   bash tools/rent/hold.sh admit NAME
#   bash tools/rent/hold.sh release NAME
#
# Untested on a real server as of 2026-12-31: only against fakes
# (bash tools/rent/test.sh). A first real hold would exercise, in order:
# `--check`; `create`, which makes the firewall and the labelled server, runs
# the set-up and installs the login notice; a sign-in as study, which shows the
# notice; `status`; `extend`; `admit` from another address; and `release`,
# which fetches with rsync, compares the two listings and deletes. Amend this
# header after that use.
#
#   --check   What `create` would rent, its cost to the deadline and the
#             ceiling. Creates nothing; runs the sweeper first.
#   create    Rents the server only when AMOUNT is the cost --check prints.
#             Runs tools/agent-study/setup.sh on it (`system` as root, then
#             `user COMMIT` as study), showing its output. Any failure before
#             the set-up has finished deletes the server; after it, the server
#             is left running. One exception: `user` exits 3 when every step
#             succeeded and only a tool's version differs from its pin. The
#             server is then kept with its notice, and create exits 3.
#   extend    Moves the deadline N days later, within the ceiling.
#   admit     Points the hold firewall at this machine's current address.
#   release   Fetches /home/study/thesis/prototype/runs to
#             tools/rent/out/NAME/runs, and only when the copy matches deletes
#             the server. There is no way to skip the fetch. Run it after the
#             batch has finished: what is written after the two listings are
#             compared is lost.
#
# The warning before a deadline reaches: whoever reads the sweeper's output (the
# journal, when the timer runs it); whoever runs `status` here, or reads
# out/hold-warnings.txt, which the sweeper keeps in the checkout it runs from;
# and whoever logs in to the server as study. None of these reaches anyone who
# does not look, and none reaches a phone.
#
# Settings, by environment: RENT_TYPE (default cpx32, the size chosen for the
# agent study on 2026-12-31; rent.sh has its own default), RENT_LOCATION (nbg1),
# RENT_SSH_KEY and HCLOUD_CONTEXT, as for rent.sh. The ceiling and the warning
# window are constants in limits.sh.

set -euo pipefail

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
repo=$(cd "$here/../.." && pwd)
type=${RENT_TYPE:-cpx32}
location=${RENT_LOCATION:-nbg1}
# Its own firewall: rent.sh rewrites verify-ssh-only on every run.
firewall=study-hold-ssh
setup=$repo/tools/agent-study/setup.sh

# shellcheck source=tools/rent/context.sh
. "$here/context.sh"
# shellcheck source=tools/rent/common.sh
. "$here/common.sh"
# shellcheck source=tools/rent/limits.sh
. "$here/limits.sh"

say() { echo "hold: $*"; }
die() { say "$*"; exit 1; }
# Whether create makes, or once made, a name of this shape.
held_name() { # name
  local prefix
  for prefix in "$HOLD_PURPOSE" "${LEGACY_HOLD_PURPOSES[@]}"; do
    if [[ $1 =~ ^$prefix-[0-9]{8}-[0-9]{6}-[0-9]+$ ]]; then return 0; fi
  done
  return 1
}
usage() {
  cat >&2 <<EOF
usage: bash tools/rent/hold.sh --check --days N COMMIT
       bash tools/rent/hold.sh create --days N --confirm-cost AMOUNT COMMIT
       bash tools/rent/hold.sh status
       bash tools/rent/hold.sh extend NAME --days N --confirm-cost AMOUNT
       bash tools/rent/hold.sh admit NAME
       bash tools/rent/hold.sh release NAME
N is a whole number of days from 1 to $HOLD_MAX_DAYS. COMMIT is a full 40-character commit id.
AMOUNT is the cost in EUR that --check, or extend without it, prints.
EOF
  exit 2
}

# --- The arguments, all checked before anything is asked of Hetzner.
cmd=${1:-}
[ $# -eq 0 ] || shift
days=""
have_days=0
amount=""
have_amount=0
arg=""
have_arg=0
while [ $# -gt 0 ]; do
  case $1 in
    --days) [ $# -ge 2 ] || usage; days=$2; have_days=1; shift 2 ;;
    --confirm-cost) [ $# -ge 2 ] || usage; amount=$2; have_amount=1; shift 2 ;;
    -*) usage ;;
    *) [ $have_arg -eq 0 ] || usage; arg=$1; have_arg=1; shift ;;
  esac
done
# Which of days, amount and the argument each command takes.
case $cmd in
  --check) [ "$have_days$have_amount$have_arg" = 101 ] || usage ;;
  create | extend) [ "$have_days$have_arg" = 11 ] || usage ;;
  status) [ "$have_days$have_amount$have_arg" = 000 ] || usage ;;
  admit | release) [ "$have_days$have_amount$have_arg" = 001 ] || usage ;;
  *) usage ;;
esac
if [ $have_days -eq 1 ]; then
  { [[ $days =~ ^[1-9][0-9]?$ ]] && [ "$days" -le "$HOLD_MAX_DAYS" ]; } ||
    die "--days must be a whole number from 1 to $HOLD_MAX_DAYS, not '$days'"
fi
commit=""
name=""
case $cmd in
  --check | create)
    commit=$arg
    [[ $commit =~ ^[0-9a-f]{40}$ ]] || die "COMMIT must be a full 40-character commit id, not '$commit'" ;;
  extend | admit | release)
    name=$arg
    held_name "$name" || die "'$name' is not the name of a held server; see: bash tools/rent/hold.sh status" ;;
esac
[ "$cmd" != create ] || [ -f "$setup" ] ||
  die "${setup#"$repo"/} is missing from this checkout; nothing created"

for t in hcloud jq rsync ssh scp ssh-keygen curl systemctl; do
  command -v "$t" >/dev/null || die "$t is needed"
done
HCLOUD_CONTEXT=$(rent_context) || exit 1
export HCLOUD_CONTEXT

# --- Shared steps.

# Price times hours, to the cent.
cost() { LC_ALL=C awk -v p="$1" -v h="$2" 'BEGIN { printf "%.2f", p * h }'; }

priced() { # type location
  lookup_type "$1" "$2"
  [[ $price =~ ^[0-9]+(\.[0-9]+)?$ ]] || die "no hourly price for $1 in $2"
}

listing() { # sets rows, one line a held server
  local servers
  servers=$(list_purposes "$HOLD_PURPOSE" "${LEGACY_HOLD_PURPOSES[@]}") || die "could not list servers"
  rows=$(hold_rows <<<"$servers") || die "could not read the server list"
}

# Sets server_id, created, until_label, stype and sloc for the one held server
# of a name, or stops.
find_server() { # name
  local rows id n created_ until_ type_ loc_ found=0
  listing
  while IFS=$'\x1f' read -r id n created_ _ until_ type_ loc_; do
    [ "$n" = "$1" ] || continue
    found=$((found + 1))
    server_id=$id created=$created_ until_label=$until_ stype=$type_ sloc=$loc_
  done <<<"$rows"
  [ "$found" -eq 1 ] || die "found $found rented servers named $1, need exactly one; see: bash tools/rent/hold.sh status"
}

# What every command that reaches a server needs: the key, the address and the
# folder that keeps its known_hosts.
reach() { # name
  find_ssh_key
  out=$here/out/$1
  mkdir -p "$out"
  ssh_setup "$key_file" "$out/known_hosts"
  box=$(hcloud server ip "$server_id")
}

admit_here() {
  local ip
  ip=$(public_ip) || ip=""
  [[ $ip =~ ^[0-9]{1,3}(\.[0-9]{1,3}){3}$ ]] || die "could not read this machine's public IPv4 address"
  admit "$ip"
  say "firewall $firewall admits this machine only"
}

# Why nothing would delete a held server at its deadline; prints nothing when
# the installed timer would. The script it runs is read, since it is whatever
# that checkout holds now: it must list the held servers (sweep.sh), and by the
# purpose create labels them with (the names.sh beside it). A checkout without
# that never sees the server.
unguarded() {
  local script
  if ! systemctl --user is-active --quiet "$SWEEP_UNIT.timer"; then
    echo "the sweeper's timer is not running"
    return
  fi
  script=$(systemctl --user cat "$SWEEP_UNIT.service" | sed -n 's/^ExecStart=\/usr\/bin\/env bash //p' | tail -n 1) || script=""
  # shellcheck disable=SC2016 # the script's own text is what is looked for
  { grep -Eq '^holds=\$\(list_purposes "\$HOLD_PURPOSE"[ )]' "$script" &&
    grep -qxF "HOLD_PURPOSE=$HOLD_PURPOSE" "${script%/*}/names.sh"; } 2>/dev/null ||
    echo "the sweeper the timer runs (${script:-not found}) does not list held servers"
}
# What puts it right.
reinstall="HCLOUD_CONTEXT=$HCLOUD_CONTEXT bash tools/rent/install-sweeper.sh"

check_sweeper() {
  local why
  why=$(unguarded)
  [ -z "$why" ] || die "$why, so nothing would delete a held server; nothing created. Run: $reinstall"
  [ "$(loginctl show-user "$(id -un)" -p Linger --value 2>/dev/null)" = yes ] ||
    say "warning: lingering is off, so the sweeper runs only while you are logged in (loginctl enable-linger)"
}

# The deadline on the server, and a notice printed at every login as study.
write_notice() { # name deadline
  printf '%s\n' "$2" > "$out/study-hold-deadline" || return 1
  cat > "$out/study-hold.sh" <<EOF || return 1
# Written by tools/rent/hold.sh.
if [ "\$(id -un)" = study ] && [ -r /etc/study-hold-deadline ]; then
  (
    end=\$(cat /etc/study-hold-deadline)
    echo "This machine is deleted at \$(date -d "@\$end" '+%Y-%m-%d %H:%M UTC%:z') (\$(date -u -d "@\$end" '+%Y-%m-%d %H:%M UTC')), \$(((end - \$(date +%s)) / 3600)) h from now."
    echo "Anything not fetched with 'hold.sh release $1' is deleted with it."
  )
fi
EOF
  chmod 644 "$out/study-hold-deadline" "$out/study-hold.sh" || return 1
  timeout --foreground 120 scp -q "${ssh_opts[@]}" "$out/study-hold-deadline" "root@$box:/etc/study-hold-deadline" &&
    timeout --foreground 120 scp -q "${ssh_opts[@]}" "$out/study-hold.sh" "root@$box:/etc/profile.d/study-hold.sh"
}

# --- status: reads only.
if [ "$cmd" = status ]; then
  listing
  now=$(date +%s)
  why=$(unguarded)
  shown=0
  while IFS=$'\x1f' read -r id n created _ until_label stype sloc; do
    [ -n "$id" ] || continue
    shown=$((shown + 1))
    address=$(hcloud server ip "$id" </dev/null) || address="unknown"
    say "$n  $address"
    [ -z "$why" ] ||
      say "  NO SWEEPER GUARDS THIS SERVER: $why, so nothing deletes it at its deadline and it stays billed. Run: $reinstall"
    unread=0
    end=$(hold_end "$created" "$until_label") || unread=$?
    if born=$(date -d "$created" +%s 2>/dev/null) && [ "$unread" -ne 2 ]; then
      say "  created:  $(hold_when "$born")"
    else
      born=""
      say "  created:  unreadable"
    fi
    if [ "$unread" -ne 0 ]; then
      say "  deadline: unreadable, so it is overdue: the next sweep deletes it, with what is not fetched"
      continue
    fi
    if [ "$now" -ge "$end" ]; then
      say "  deadline: $(hold_when "$end"), passed: the next sweep deletes it"
    else
      say "  deadline: $(hold_when "$end"), $(((end - now) / 3600)) h left"
    fi
    price=""
    lookup_type "$stype" "$sloc" </dev/null 2>/dev/null || true
    if [[ $price =~ ^[0-9]+(\.[0-9]+)?$ ]]; then
      # Billed by the started hour.
      say "  cost:     about EUR $(cost "$price" $(((now - born) / 3600 + 1))) so far, EUR $(cost "$price" $(((end - born + 3599) / 3600))) to the deadline (net)"
    else
      say "  cost:     no price for $stype in $sloc"
    fi
    if [ "$now" -lt "$end" ] && [ $((end - now)) -le $((HOLD_WARN_HOURS * 3600)) ]; then
      hold_warning "$n" "$end" "$now"
    fi
  done <<<"$rows"
  [ "$shown" -gt 0 ] || say "no held server"
  exit 0
fi

# --- admit
if [ "$cmd" = admit ]; then
  find_server "$name"
  out=$here/out/$name
  mkdir -p "$out"
  admit_here
  exit 0
fi

# --- extend: the label first, which the sweeper acts on, then the notice.
if [ "$cmd" = extend ]; then
  find_server "$name"
  why=$(unguarded)
  [ -z "$why" ] || die "NO SWEEPER GUARDS THIS SERVER: $why. Nothing changed: $reinstall"
  end=$(hold_end "$created" "$until_label") ||
    die "the deadline of $name cannot be read, so it is overdue and the next sweep deletes it; extending does not rescue it"
  now=$(date +%s)
  [ "$now" -lt "$end" ] || die "the deadline of $name passed at $(hold_when "$end"); the next sweep deletes it, and extending does not rescue it"
  ceiling=$(($(date -d "$created" +%s) + HOLD_MAX_DAYS * 86400))
  new=$((end + days * 86400))
  [ "$new" -le "$ceiling" ] ||
    die "$days more days passes the ceiling of $HOLD_MAX_DAYS days from creation, $(hold_when "$ceiling"); at most $(((ceiling - end) / 86400)) whole days more"
  priced "$stype" "$sloc"
  added=$(cost "$price" $((24 * days)))
  say "$name: $days more days, to $(hold_when "$new"); adds about EUR $added net"
  if [ $have_amount -eq 0 ] || [ "$amount" != "$added" ]; then
    die "nothing changed. To extend: bash tools/rent/hold.sh extend $name --days $days --confirm-cost $added"
  fi
  # Everything that could stop the notice is done before the label moves.
  reach "$name"
  hcloud server add-label --overwrite "$server_id" "hold-until=$new" >/dev/null ||
    die "could not move the deadline label; it stays $(hold_when "$end")"
  say "the deadline is now $(hold_when "$new")"
  write_notice "$name" "$new" ||
    die "the label moved, but the notice on the server is stale: it still shows $(hold_when "$end"). If this machine's address changed: bash tools/rent/hold.sh admit $name"
  say "the notice on the server is updated"
  exit 0
fi

# --- release: fetch, compare, and only then delete.
if [ "$cmd" = release ]; then
  find_server "$name"
  reach "$name"
  exec > >(trap '' INT TERM HUP; exec tee -a "$out/hold.log") 2>&1
  end=$(hold_end "$created" "$until_label") && deadline="the sweeper deletes it at $(hold_when "$end")" ||
    deadline="it has no readable deadline, so the next sweep deletes it"
  kept() { die "$* Nothing was deleted; $deadline."; }
  on study true ||
    kept "cannot reach $name over ssh. If this machine's address changed: bash tools/rent/hold.sh admit $name. To delete it WITHOUT its results: HCLOUD_CONTEXT=$HCLOUD_CONTEXT hcloud server delete $name."

  # Asked first: without it the fetch fails with a message that names nothing to do.
  r=0
  on study 'command -v rsync >/dev/null' || r=$?
  case $r in
    0) ;;
    255) kept "lost the connection to $name; release again." ;;
    *)
      say "the server has no rsync, which the fetch needs. Install it, then release again:"
      say "  ssh $(ssh_line_opts "$key_file" "$out/known_hosts") root@$box 'apt-get update && apt-get install -y rsync'"
      kept "rsync is missing on $name."
      ;;
  esac

  remote=/home/study/thesis/prototype/runs
  dest=$out/runs
  staging=$(mktemp -d "$out/fetch.XXXXXX")
  rsh=ssh
  for o in "${ssh_opts[@]}"; do rsh+=" '${o//\'/\'\'}'"; done
  say "fetching $remote to ${dest#"$repo"/}"
  r=0
  timeout --foreground 3600 rsync -a -e "$rsh" "study@$box:$remote/" "$staging" || r=$?
  [ "$r" -eq 0 ] || kept "the fetch failed (rsync exit $r); what arrived is in $staging."

  # The listing is taken after the copy, so a file still being written shows.
  list='find . ! -type d -printf "%y %s %P\0"'
  timeout --foreground 600 ssh -n "${ssh_opts[@]}" "study@$box" "cd $remote && $list" > "$out/remote.list" ||
    kept "could not list the files on the server."
  (cd "$staging" && eval "$list") > "$out/local.list" || kept "could not list the fetched files."
  for f in "$out/remote.list" "$out/local.list"; do
    LC_ALL=C sort -z -o "$f" "$f" || kept "could not sort the file listing $f."
  done
  cmp -s "$out/remote.list" "$out/local.list" ||
    kept "the fetched files differ from the server's (is the batch still writing?); compare $out/remote.list and $out/local.list."
  files=$(tr -cd '\0' < "$out/local.list" | wc -c)

  if [ -e "$dest" ]; then
    diff -r --no-dereference "$dest" "$staging" >/dev/null 2>&1 ||
      kept "$dest already holds different files; move it aside, then release again. This fetch is in $staging."
    rm -r "${staging:?}"
  else
    mv -T "$staging" "$dest" || kept "could not move the fetch to $dest; it is in $staging."
  fi
  say "fetched $files files to $dest"

  deleted=0
  delete_confirmed "$server_id" || deleted=$?
  case $deleted in
    0) say "deleted $name" ;;
    1) die "COULD NOT DELETE $name: it is NOT deleted and is still billed. Delete it in the Console or with: HCLOUD_CONTEXT=$HCLOUD_CONTEXT hcloud server delete $name" ;;
    *) die "COULD NOT CONFIRM $name is deleted (${gone:-no answer}); $deadline, or run: HCLOUD_CONTEXT=$HCLOUD_CONTEXT hcloud server delete $name" ;;
  esac
  exit 0
fi

# --- --check and create.
priced "$type" "$location"
[ "$available" = true ] || die "$type is not orderable in $location (available: ${available:-unknown})"
total=$(cost "$price" $((24 * days)))
say "$type in $location: $cores cores, EUR $price an hour net"
say "$days days: deleted at $(hold_when $(($(date +%s) + days * 86400))); about EUR $total net to the deadline (ceiling $HOLD_MAX_DAYS days from creation)"
again="bash tools/rent/hold.sh create --days $days --confirm-cost $total $commit"
if [ "$cmd" = create ] && { [ $have_amount -eq 0 ] || [ "$amount" != "$total" ]; }; then
  die "nothing created. To create it: $again"
fi
find_ssh_key
check_sweeper
# Anything that is due goes first.
bash "$here/sweep.sh"
if [ "$cmd" = --check ]; then
  say "check only: nothing created. To create it: $again"
  exit 0
fi

name=$HOLD_PURPOSE-$(date -u +%Y%m%d-%H%M%S)-$$
out=$here/out/$name
mkdir -p "$out"
exec > >(trap '' INT TERM HUP; exec tee -a "$out/hold.log") 2>&1
admit_here

# From the create call until the set-up has finished, any end of this script
# deletes the server.
armed=0
server_id=""
cleanup() {
  local code=$? rows deleted=0
  set +e
  trap '' INT TERM HUP PIPE  # a second Ctrl+C must not stop the deletion
  [ "$armed" = 1 ] || return
  say "stopping with status $code: deleting the server, which is not set up"
  if [ -z "$server_id" ]; then
    # The create call gave no id, and the server may exist all the same.
    if ! rows=$(hcloud server list -l "purpose=$HOLD_PURPOSE" -o json) ||
      ! server_id=$(jq -r --arg n "$name" '.[] | select(.name == $n) | .id' <<<"$rows"); then
      say "COULD NOT LIST servers: $name may exist, held until $(hold_when "$until_new"). Look in the Console, or run: HCLOUD_CONTEXT=$HCLOUD_CONTEXT hcloud server delete $name"
      return
    fi
    if [ -z "$server_id" ]; then
      say "no server $name exists. Should one appear, it is held until $(hold_when "$until_new")"
      return
    fi
  fi
  delete_confirmed "$server_id" || deleted=$?
  case $deleted in
    0) say "deleted $name" ;;
    1) say "COULD NOT DELETE $name (id $server_id): it is held until $(hold_when "$until_new"). Delete it in the Console or with: HCLOUD_CONTEXT=$HCLOUD_CONTEXT hcloud server delete $server_id" ;;
    *) say "COULD NOT CONFIRM $name (id $server_id) is deleted (${gone:-no answer}); it is held until $(hold_when "$until_new"), or run: HCLOUD_CONTEXT=$HCLOUD_CONTEXT hcloud server delete $server_id" ;;
  esac
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP
trap 'exit 141' PIPE

until_new=$(($(date +%s) + days * 86400))
armed=1
# The hold labels go on in the create call: there is never a server marked held
# without its deadline.
server_id=$(hcloud server create --name "$name" --type "$type" --location "$location" \
  --image debian-13 --ssh-key "$key" --firewall "$firewall" \
  --label "purpose=$HOLD_PURPOSE" --label hold=1 --label "hold-until=$until_new" -o json | jq -r .server.id)
if [ -z "$server_id" ] || [ "$server_id" = null ]; then server_id=""; die "the server was not created"; fi
box=$(hcloud server ip "$server_id")
say "created $name (id $server_id)"

ssh_setup "$key_file" "$out/known_hosts"
for _ in $(seq 60); do on root true 2>/dev/null && break; sleep 5; done
on root true || die "the server never accepted SSH"

mismatch=0
# --foreground keeps ssh in this process group, so Ctrl+C reaches it.
step() { # user, remote command
  say "set-up as $1: $2"
  timeout --foreground 300 scp -q "${ssh_opts[@]}" "$setup" "$1@$box:setup.sh" || die "could not copy setup.sh"
  # Shown as well as kept: the set-up ends with its table of versions, and why
  # it failed is wanted when the server it failed on is gone.
  local codes=(0 0)
  timeout --foreground 2700 ssh -n "${ssh_opts[@]}" "$1@$box" "$2" 2>&1 | tee -a "$out/setup.log" || codes=("${PIPESTATUS[@]}")
  # 3 from the user step: every step succeeded and a version differs. Every
  # tool is installed at a named version, so this says one reports another. It
  # stops that tool's arm only, so the server is kept for the others and for a
  # look at it.
  if [ "$1" = study ] && [ "${codes[0]}" -eq 3 ]; then mismatch=1; return 0; fi
  [ "${codes[*]}" = "0 0" ] ||
    die "set-up as $1 failed or took over 45 minutes; its output is above and in $out/setup.log"
}
step root "bash setup.sh system"
step study "bash setup.sh user '$commit'"
write_notice "$name" "$until_new" || die "could not install the login notice"
armed=0

if [ "$mismatch" = 0 ]; then
  say "$name is set up and LEFT RUNNING on purpose; it is billed until it is deleted."
else
  say "$name is LEFT RUNNING and billed until it is deleted, but it is not ready."
fi
say "sign in:  ssh $(ssh_line_opts "$key_file" "$out/known_hosts") study@$box"
say "deadline: $(hold_when "$until_new"), when it is deleted with everything on it"
say "fetch the results and delete it: bash tools/rent/hold.sh release $name"
[ "$mismatch" = 0 ] || {
  say "$name is KEPT but NOT READY: a tool's version differs from its pin (the table above, and $out/setup.log)"
  exit 3
}
