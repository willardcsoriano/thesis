#!/usr/bin/env bash
# Turns a box set up by tools/verify-box/setup.sh into one that logs in to the
# SynapseOS session by itself, for tools/session-box/run.sh to test. Run with
# sudo by the box's ordinary user (run.sh does), from the checkout:
#
#   sudo bash tools/session-box/setup.sh
#
# It installs what verify-box leaves out: the desktop rows of distro/manifest.tsv
# (every runtime apt row) and the rows naming tools/session-box (the probe tools
# and the app it opens). It unpacks the pinned Ollama the way
# tools/model-box/ollama.sh does, pulls the model synapse runs on, and serves it
# as a system service, so it is there at login and after a reboot, as on the
# image (distro/install-models.sh). It builds synapse, installs the session
# (distro/install-session.sh), turns on the study log for the session's chat
# (~/.xsessionrc, read by Debian's /etc/X11/Xsession), and sets lightdm to log
# the user in to "synapseos" automatically. It ends by restarting lightdm, so a
# fresh session starts. Safe to rerun.
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
repo=$(cd "$here/../.." && pwd)
[ "$(id -u)" -eq 0 ] || { echo "run this with sudo: sudo bash $0" >&2; exit 1; }
user=${SUDO_USER:?run this with sudo from the box user, not as root itself}
[ "$user" != root ] || { echo "run this with sudo from the box user, not as root" >&2; exit 1; }
# This reconfigures the display manager to log in by itself and is meant only
# for a rented box: the user verify-box/setup.sh creates exists nowhere else.
[ "$user" = verify ] || { echo "session-box runs only on a rented box, as the verify user tools/verify-box/setup.sh creates (docs/testing-environment.md)" >&2; exit 1; }
home=$(getent passwd "$user" | cut -d: -f6)
model=qwen2.5-coder:3b
manifest=$repo/distro/manifest.tsv

# --- Packages, from the manifest, so a row added there reaches the box.
pkgs=()
while IFS=$'\t' read -r kind name _ _ purpose; do
  [ "$kind" = apt ] || continue
  case $purpose in runtime:* | *tools/session-box*) pkgs+=("$name") ;; esac
done < "$manifest"
[ ${#pkgs[@]} -gt 0 ] || { echo "no packages read from $manifest" >&2; exit 1; }
export DEBIAN_FRONTEND=noninteractive
apt-get update -qq
apt-get install -y -qq "${pkgs[@]}" >/dev/null
for p in xdotool wmctrl xprop lightdm xfce4-session xfce4-terminal mousepad thunar; do
  command -v "$p" >/dev/null || { echo "$p is not installed after apt-get install" >&2; exit 1; }
done

# --- Ollama: unpacked and the model pulled as the user, as the model jobs do;
# then served by systemd as that user, with the models the pull put in its home.
url=http://127.0.0.1:11434
sudo -u "$user" -H env repo="$repo" url="$url" model="$model" bash -c '
  set -euo pipefail
  export PATH="$HOME/.local/ollama/bin:$PATH"
  out=$HOME/session-box
  mkdir -p "$out"
  # shellcheck source=tools/model-box/ollama.sh
  . "$repo/tools/model-box/ollama.sh"
  curl -sf "$url/api/pull" -d "{\"model\":\"$model\",\"stream\":false}" >/dev/null || { echo "could not pull $model" >&2; exit 1; }
'
ollama_bin=$home/.local/ollama/bin/ollama
[ -x "$ollama_bin" ] || { echo "no Ollama at $ollama_bin" >&2; exit 1; }
cat > /etc/systemd/system/ollama.service <<EOF
# Written by tools/session-box/setup.sh: the pinned Ollama (distro/ollama-pin),
# serving $user's models, so the session's chat has a model at login.
[Unit]
Description=Ollama, for the SynapseOS session test
After=network-online.target
Wants=network-online.target

[Service]
User=$user
Environment=OLLAMA_HOST=${url#http://}
ExecStart=$ollama_bin serve
Restart=on-failure

[Install]
WantedBy=multi-user.target
EOF
systemctl daemon-reload
systemctl enable ollama.service >/dev/null 2>&1
systemctl restart ollama.service
for _ in $(seq 60); do curl -sf "$url/api/version" >/dev/null && break; sleep 1; done
read -r pinned _ < "$repo/distro/ollama-pin"
serving=$(curl -sf "$url/api/version" | jq -r .version)
[ "$serving" = "$pinned" ] || { echo "ollama.service serves ${serving:-nothing}, distro/ollama-pin wants $pinned" >&2; exit 1; }
curl -sf "$url/api/tags" | jq -e --arg m "$model" 'any(.models[]; .name == $m)' >/dev/null ||
  { echo "ollama.service does not list $model" >&2; exit 1; }
echo "ollama $serving serving $model"

# --- synapse, built from this checkout, and the session installed.
sudo -u "$user" -H env repo="$repo" bash -c '
  set -euo pipefail
  PATH="$HOME/.local/go/bin:$PATH" GOTOOLCHAIN=local make -C "$repo/prototype" build
'
bash "$repo/distro/install-session.sh"

# --- The study log, so run.sh can see what the chat did with each request
# (task_start, command_issued, task_end, undo_invoked). Debian's Xsession
# sources ~/.xsessionrc (/etc/X11/Xsession.d/40x11-common_xsessionrc).
sudo -u "$user" install -d "$home/session-box"
sudo -u "$user" tee "$home/.xsessionrc" >/dev/null <<EOF
# Written by tools/session-box/setup.sh: the chat's study log, read by run.sh.
export SYNAPSE_SESSION_LOG=$home/session-box/telemetry.jsonl
export SYNAPSE_PARTICIPANT=session-box
EOF

# --- lightdm: the display manager, logging the user in to SynapseOS at once.
install -d /etc/lightdm/lightdm.conf.d
cat > /etc/lightdm/lightdm.conf.d/50-session-box.conf <<EOF
# Written by tools/session-box/setup.sh: log $user in to the SynapseOS session.
[Seat:*]
autologin-user=$user
autologin-session=synapseos
autologin-user-timeout=0
EOF
# The package selects itself as the display manager when it is the only one;
# checked rather than assumed, since a box with another would start that one.
dm=$(cat /etc/X11/default-display-manager 2>/dev/null || true)
[ "$dm" = /usr/sbin/lightdm ] || { echo "the default display manager is ${dm:-unset}, not lightdm" >&2; exit 1; }
[ "$(readlink -f /etc/systemd/system/display-manager.service)" = "$(readlink -f /usr/lib/systemd/system/lightdm.service)" ] ||
  ln -sf /usr/lib/systemd/system/lightdm.service /etc/systemd/system/display-manager.service
# A cloud image boots to multi-user.target; the display manager comes up only
# with graphical.target, which the reboot check needs.
systemctl set-default graphical.target >/dev/null 2>&1
systemctl daemon-reload
systemctl restart display-manager.service
echo "lightdm restarted; $user is logged in to synapseos automatically"
