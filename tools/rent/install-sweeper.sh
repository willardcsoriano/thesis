#!/usr/bin/env bash
# Installs a systemd user timer that runs sweep.sh every 30 minutes, so a test
# server whose rent.sh never came back to delete it is deleted anyway. User
# level: no root, nothing outside ~/.config/systemd/user. Run again to update;
# --remove takes it out. Either way, a sweeper installed under a legacy unit name
# (names.sh) is taken out too, so that two never run.
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=tools/rent/names.sh
. "$here/names.sh"
units=~/.config/systemd/user

# Stops, disables and deletes a sweeper's units, where this machine has them. A
# timer that cannot be disabled keeps its files: deleting them would hide a
# timer that may still run.
remove_units() { # unit name
  if [ -e "$units/$1.timer" ]; then
    systemctl --user disable --now "$1.timer" ||
      { echo "could not disable $1.timer; its files are left in $units" >&2; exit 1; }
  elif [ ! -e "$units/$1.service" ]; then
    return 0
  fi
  # A sweep under way may finish or not: the next one takes what it left.
  systemctl --user stop "$1.service" || true
  rm -f "$units/$1.service" "$units/$1.timer"
  echo "removed $1"
}

if [ "${1:-}" = --remove ]; then
  for unit in "$SWEEP_UNIT" "${LEGACY_SWEEP_UNITS[@]}"; do
    remove_units "$unit"
  done
  systemctl --user daemon-reload
  echo "sweeper removed"
  exit 0
fi
hcloud_bin=$(command -v hcloud) || { echo "hcloud is not on PATH" >&2; exit 1; }
# The timer is pinned to the hcloud context named in HCLOUD_CONTEXT, never the
# active one, which another project's session on a shared machine may switch,
# so a re-run cannot quietly move the sweeper to another project. rent.sh and
# sweep.sh then take the same one (context.sh).
context=${HCLOUD_CONTEXT:-}
[ -n "$context" ] || { echo "set HCLOUD_CONTEXT to the rental project's hcloud context" >&2; exit 1; }
case $context in *[!A-Za-z0-9._-]*) echo "unexpected hcloud context name: $context" >&2; exit 1;; esac
# Checked in the environment the unit will have, not this shell's, which may
# carry an HCLOUD_TOKEN or HCLOUD_CONFIG that overrides the context. A listing
# proves the token can read, not that it can delete: a read-only token passes
# here and every deletion in sweep.sh then fails.
env -i HOME="$HOME" PATH="$(dirname "$hcloud_bin"):/usr/bin:/bin" HCLOUD_CONTEXT="$context" \
  "$hcloud_bin" server list -o noheader >/dev/null ||
  { echo "hcloud context $context cannot list servers" >&2; exit 1; }
if [ "$(loginctl show-user "$(id -un)" -p Linger --value 2>/dev/null)" != yes ]; then
  echo "warning: lingering is off, so the timer runs only while you are logged in (loginctl enable-linger)" >&2
fi
mkdir -p "$units"
cat > "$units/$SWEEP_UNIT.service" <<EOF
[Unit]
Description=Delete rented Recoverability Analysis servers past their lifetime

[Service]
Type=oneshot
Environment=PATH=$(dirname "$hcloud_bin"):/usr/local/bin:/usr/bin:/bin
Environment=HCLOUD_CONTEXT=$context
ExecStart=/usr/bin/env bash $here/sweep.sh
EOF
cat > "$units/$SWEEP_UNIT.timer" <<EOF
[Unit]
Description=Sweep rented Recoverability Analysis servers every 30 minutes

[Timer]
OnBootSec=5min
OnUnitActiveSec=30min
Persistent=true

[Install]
WantedBy=timers.target
EOF
systemctl --user daemon-reload
systemctl --user enable --now "$SWEEP_UNIT.timer"
# Only now that the new timer runs: a failure above leaves the old one guarding.
for unit in "${LEGACY_SWEEP_UNITS[@]}"; do
  remove_units "$unit"
done
systemctl --user daemon-reload
systemctl --user list-timers "$SWEEP_UNIT.timer" --no-pager
echo "sweeping hcloud context $context"
