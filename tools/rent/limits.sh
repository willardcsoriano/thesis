# shellcheck shell=bash
# Sourced by sweep.sh and hold.sh, after context.sh: how long a held server may
# live, and the one listing and reading of labels that both act on.
#
# A held server carries the labels purpose=$HOLD_PURPOSE (names.sh), hold=1 and
# hold-until=<Unix seconds>, given to it when it is created (hold.sh). Its
# purpose is not rent.sh's, so that a sweep.sh from before holds, in another
# checkout, never lists it and cannot delete it at the ordinary limit.

# Constants, never read from the environment: a variable that could raise the
# ceiling would be a way round the cost guard.
# shellcheck disable=SC2034 # read by the scripts that source this
HOLD_MAX_DAYS=14   # no server is held longer than this from its creation
# shellcheck disable=SC2034
HOLD_WARN_HOURS=6  # the sweeper warns this long before a held server's end

# The servers of each purpose named, as one JSON list after another. Fails when
# any one listing does.
list_purposes() { # purpose...
  local purpose
  for purpose; do
    hcloud server list -l "purpose=$purpose" -o json || return 1
  done
}

# The servers of `hcloud server list -o json` on stdin, one a line, the fields
# separated by the unit separator (an empty field stays a field):
# id, name, created, held or unheld, hold-until, server type, location.
# Held means its purpose is hold.sh's, present or legacy, or it has a hold label
# or a hold-until label, whatever their values.
hold_rows() {
  jq -r '$ARGS.positional as $held | .[] | (.labels // {}) as $l
    | [.id, .name, .created,
       (if ($held | any(. == $l.purpose)) or ($l | has("hold") or has("hold-until")) then "held" else "unheld" end),
       $l["hold-until"], .server_type.name, (.location.name // .datacenter.location.name)]
    | map(. // "" | tostring | gsub("[\u0000-\u001f]"; " "))
    | join("\u001f")' --args "$HOLD_PURPOSE" "${LEGACY_HOLD_PURPOSES[@]}"
}

# Prints when a held server is due for deletion, in Unix seconds: the earlier of
# its hold-until and its creation plus HOLD_MAX_DAYS, so that a label edited by
# hand cannot outlast the ceiling. Returns 1 when hold-until is not readable and
# 2 when the creation time is not; either way the server is overdue.
hold_end() { # created hold-until
  local born cap until
  [[ $2 =~ ^[0-9]{9,11}$ ]] || return 1
  # date -d reads far more than a timestamp ("" is today's midnight).
  [[ $1 =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2} ]] || return 2
  born=$(date -d "$1" +%s 2>/dev/null) || return 2
  until=$((10#$2))  # a leading zero is not octal
  cap=$((born + HOLD_MAX_DAYS * 86400))
  echo $((until < cap ? until : cap))
}

# A time for the operator: this machine's local time, and UTC.
hold_when() { # unix seconds
  printf '%s (%s)' "$(date -d "@$1" '+%Y-%m-%d %H:%M UTC%:z')" "$(date -u -d "@$1" '+%Y-%m-%d %H:%M UTC')"
}

# The warning for a held server near its end.
hold_warning() { # name end now
  echo "WARNING: held server $1 is deleted at $(hold_when "$2"), $((($2 - $3) / 3600)) h from now, with everything on it that is not fetched first: bash tools/rent/hold.sh release $1"
}
