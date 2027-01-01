#!/usr/bin/env bash
# Deletes rented test servers that have outlived their run, so a box is never
# billed for time nobody used: one whose rent.sh died with the laptop asleep,
# offline or killed, and a held one (hold.sh) whose deadline has come. It
# touches only servers carrying a purpose label rented boxes are, or once were,
# created with (names.sh: rent.sh's, hold.sh's and the legacy ones), never any
# other server, such as dev. A held server has its own purpose so that a
# sweep.sh from before holds, in another checkout, never lists it.
#
#   bash tools/rent/sweep.sh            # delete what is due
#   bash tools/rent/sweep.sh --all      # also every unheld one, whatever its age
#
# Due, for a server that is not held: older than RENT_MAX_HOURS (default 4).
# For a held one: at or past the earlier of its hold-until label and its
# creation plus HOLD_MAX_DAYS (limits.sh), never before, --all included. A held
# server whose deadline or creation time cannot be read is overdue: the guard
# fails towards deleting.
#
# A held server within HOLD_WARN_HOURS of its end gets a WARNING line, printed
# here (the journal, when the timer runs it) and written to
# out/hold-warnings.txt beside this script, which is removed when no server is
# in the window. None of this reaches anyone who does not look.
#
# rent.sh and hold.sh run it before creating a box, and install-sweeper.sh runs
# it every 30 minutes from a systemd user timer, so a deletion can come up to 30
# minutes after it is due. A deletion stops the charge; a server that is merely
# stopped is still billed. It exits non-zero when it could not list, delete or
# record something.
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=tools/rent/context.sh
. "$here/context.sh"
# shellcheck source=tools/rent/limits.sh
. "$here/limits.sh"
HCLOUD_CONTEXT=$(rent_context) || exit 1
export HCLOUD_CONTEXT
max_hours=${RENT_MAX_HOURS:-4}
all=0
[ "${1:-}" = --all ] && all=1

# Every listing before anything is deleted. hold.sh reads the line that fills
# holds to check that the sweeper the timer runs lists the servers it creates.
rents=$(list_purposes "$RENT_PURPOSE" "${LEGACY_RENT_PURPOSES[@]}") || { echo "sweep: could not list servers" >&2; exit 1; }
holds=$(list_purposes "$HOLD_PURPOSE" "${LEGACY_HOLD_PURPOSES[@]}") || { echo "sweep: could not list servers" >&2; exit 1; }
rows=$(hold_rows <<<"$rents" && hold_rows <<<"$holds") || { echo "sweep: could not read the server list" >&2; exit 1; }
now=$(date +%s)
failed=0
warnings=""

# A deletion that fails is said to have failed, and the sweep goes on.
delete() { # id name why
  echo "sweep: deleting $2 (id $1, $3)"
  if hcloud server delete "$1" >/dev/null </dev/null; then
    echo "sweep: deleted $2"
  else
    echo "sweep: FAILED to delete $2 (id $1); it is still billed" >&2
    failed=1
  fi
}

while IFS=$'\x1f' read -r id name created held until _; do
  [ -n "$id" ] || continue
  if [ "$held" = held ]; then
    unread=0
    end=$(hold_end "$created" "$until") || unread=$?
    if [ "$unread" -eq 1 ]; then
      delete "$id" "$name" "held, with no readable deadline"
    elif [ "$unread" -ne 0 ]; then
      delete "$id" "$name" "held, with no readable creation time"
    elif [ "$now" -ge "$end" ]; then
      delete "$id" "$name" "held until $(hold_when "$end")"
    else
      if [ $all -eq 1 ]; then
        echo "sweep: keeping $name, held until $(hold_when "$end"): --all leaves a held server; fetch its results and delete it with: bash tools/rent/hold.sh release $name"
      else
        echo "sweep: keeping $name (held until $(hold_when "$end"))"
      fi
      if [ $((end - now)) -le $((HOLD_WARN_HOURS * 3600)) ]; then
        warning=$(hold_warning "$name" "$end" "$now")
        echo "$warning"
        warnings+=$warning$'\n'
      fi
    fi
    continue
  fi
  age_h=""
  if born=$(date -d "$created" +%s); then age_h=$(( (now - born) / 3600 )); fi
  if [ $all -eq 1 ] || { [ -n "$age_h" ] && [ "$age_h" -ge "$max_hours" ]; }; then
    delete "$id" "$name" "${age_h:-?} h old"
  elif [ -z "$age_h" ]; then
    echo "sweep: cannot read when $name (id $id) was created; not deleted" >&2
    failed=1
  else
    echo "sweep: keeping $name ($age_h h old, limit $max_hours h)"
  fi
done <<<"$rows"

# Written whole or not at all, and after every deletion, which it must not stop.
warned=$here/out/hold-warnings.txt
if [ -z "$warnings" ]; then
  rm -f "$warned"
elif ! { mkdir -p "$here/out" &&
  printf 'As of %s:\n%s' "$(hold_when "$now")" "$warnings" > "$warned.$$" &&
  mv -T "$warned.$$" "$warned"; }; then
  rm -f "$warned.$$"
  echo "sweep: could not write $warned" >&2
  failed=1
fi
exit "$failed"
