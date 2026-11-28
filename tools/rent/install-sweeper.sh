#!/usr/bin/env bash
# Installs a systemd user timer that runs sweep.sh every 30 minutes, so a test
# server whose rent.sh never came back to delete it is deleted anyway. User
# level: no root, nothing outside ~/.config/systemd/user. Run again to update;
# --remove takes it out.
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
units=~/.config/systemd/user
if [ "${1:-}" = --remove ]; then
  systemctl --user disable --now synapse-rent-sweep.timer 2>/dev/null || true
  rm -f "$units/synapse-rent-sweep.service" "$units/synapse-rent-sweep.timer"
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
cat > "$units/synapse-rent-sweep.service" <<EOF
[Unit]
Description=Delete rented SynapseOS test servers past their lifetime

[Service]
Type=oneshot
Environment=PATH=$(dirname "$hcloud_bin"):/usr/local/bin:/usr/bin:/bin
Environment=HCLOUD_CONTEXT=$context
ExecStart=/usr/bin/env bash $here/sweep.sh
EOF
cat > "$units/synapse-rent-sweep.timer" <<EOF
[Unit]
Description=Sweep rented SynapseOS test servers every 30 minutes

[Timer]
OnBootSec=5min
OnUnitActiveSec=30min
Persistent=true

[Install]
WantedBy=timers.target
EOF
systemctl --user daemon-reload
systemctl --user enable --now synapse-rent-sweep.timer
systemctl --user list-timers synapse-rent-sweep.timer --no-pager
echo "sweeping hcloud context $context"
