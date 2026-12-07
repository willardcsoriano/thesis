#!/usr/bin/env bash
# Prepares a fresh Debian 13 server as a headless verification box: an
# ordinary user (the sandboxes and the identity tests must not run as root),
# every apt dependency in distro/manifest.tsv except the desktop and agent-CLI
# ones, the Go toolchain go.mod requires, and the sandbox check CI runs.
# Run as root, from the development machine:
#   scp tools/verify-box/setup.sh root@<ip>: && ssh root@<ip> bash setup.sh <branch>
# Or, for work not yet pushed, copy the checkout to /root/thesis first and pass
# --copied: the tree is used exactly as copied, uncommitted changes included
# (tools/break-box/push.sh does the copy).
set -euo pipefail
branch=${1:?usage: setup.sh <branch> | --copied}
user=verify
repo=https://github.com/willardcsoriano/thesis.git

# Not needed headless: the desktop session, its probe tools (tools/session-box
# installs them), and the agent CLIs, which only the
# live study runs, on the researcher's machine (docs/testing-environment.md).
skip=" xfce4 xfce4-session xfce4-terminal lightdm lightdm-gtk-greeter xserver-xorg chromium mousepad xclip nodejs npm xdotool wmctrl x11-utils "

export DEBIAN_FRONTEND=noninteractive
apt-get update -qq
apt-get install -y -qq git sudo >/dev/null

id "$user" >/dev/null 2>&1 || useradd -m -s /bin/bash "$user"
echo "$user ALL=(ALL) NOPASSWD:ALL" > /etc/sudoers.d/"$user"
chmod 440 /etc/sudoers.d/"$user"
install -d -m 700 -o "$user" -g "$user" /home/"$user"/.ssh
install -m 600 -o "$user" -g "$user" /root/.ssh/authorized_keys /home/"$user"/.ssh/

home=/home/$user
if [ "$branch" = --copied ]; then
  [ -d /root/thesis ] || { echo "--copied: no tree at /root/thesis" >&2; exit 1; }
  rm -rf "$home/thesis"
  cp -a /root/thesis "$home/thesis"
  chown -R "$user:$user" "$home/thesis"
else
  [ -d "$home/thesis" ] || sudo -u "$user" git clone -q "$repo" "$home/thesis"
  sudo -u "$user" git -C "$home/thesis" fetch -q origin
  sudo -u "$user" git -C "$home/thesis" checkout -q "$branch"
  sudo -u "$user" git -C "$home/thesis" pull -q --ff-only
fi

# The package list comes from the manifest, so a dependency added there
# reaches the box without editing this script.
pkgs=()
while IFS=$'\t' read -r kind name _; do
  [ "$kind" = apt ] || continue
  case "$skip" in *" $name "*) continue ;; esac
  pkgs+=("$name")
done < "$home/thesis/distro/manifest.tsv"
apt-get install -y -qq "${pkgs[@]}" >/dev/null

# Not sudo -i: it joins a multi-line command into one line.
sudo -u "$user" -H bash -c '
  set -euo pipefail
  cd ~/thesis
  bash distro/hoard.sh --toolchain
  mkdir -p ~/.local && tar -C ~/.local -xzf distro/hoard/toolchain/go*.linux-amd64.tar.gz
  ~/.local/go/bin/go version
  bwrap --ro-bind / / --unshare-all --die-with-parent true
  timeout 30 pasta --config-net --quiet -- true
  echo "sandbox ok"
  git rev-parse HEAD
'
