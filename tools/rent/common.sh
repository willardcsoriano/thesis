# shellcheck shell=bash
# Sourced by rent.sh and hold.sh: what both need to create, reach and delete a
# rented server. The caller defines say() first.
# What these functions set and read is shared with the caller:
# shellcheck disable=SC2034,SC2154
:

# Sets price (EUR an hour net), available and cores for a server type in a
# location.
lookup_type() { # type location
  price=$(hcloud server-type describe "$1" -o json | jq -r --arg l "$2" '.prices[] | select(.location == $l) | .price_hourly.net')
  available=$(hcloud server-type describe "$1" -o json | jq -r --arg l "$2" '.locations[] | select(.name == $l) | .available')
  cores=$(hcloud server-type describe "$1" -o json | jq -r .cores)
}

# Sets key (its Hetzner name) and key_file (the private key), or says why not
# and returns 1.
#
# The key the box is created with: RENT_SSH_KEY, by its Hetzner name, when that
# key exists there (the default, synapse-rent, is a key made only for these
# boxes, without a passphrase, so a run never waits on one). Otherwise the key
# Hetzner knows that this machine holds, matched by fingerprint: exactly one,
# or stop, since guessing would create a box nobody can reach.
find_ssh_key() {
  local local_fps hetzner_fp f fp key_sha
  key=${RENT_SSH_KEY:-synapse-rent}
  if ! hcloud ssh-key describe "$key" >/dev/null 2>&1; then
    local_fps=$(for f in ~/.ssh/*.pub; do ssh-keygen -l -E md5 -f "$f" 2>/dev/null | awk '{sub("MD5:", "", $2); print $2}'; done)
    key=$(hcloud ssh-key list -o json | jq -r --arg fps "$local_fps" '($fps | split("\n")) as $f | .[] | select(.fingerprint as $x | $f | index($x)) | .name')
    [ "$(printf '%s\n' "$key" | grep -c .)" -eq 1 ] || { say "need RENT_SSH_KEY, or exactly one Hetzner SSH key matching a key in ~/.ssh, found: ${key:-none}"; return 1; }
  fi
  # The private key itself, passed to every ssh: a fresh box is reached by its
  # bare address, which no ~/.ssh/config Host block names, so without -i ssh
  # offers only the default key names and whatever the agent holds. The run of
  # 2026-10-27 failed with "Permission denied (publickey)" because the agent
  # was empty after a fresh login.
  hetzner_fp=$(hcloud ssh-key describe "$key" -o json | jq -r .fingerprint)
  key_file=""
  for f in ~/.ssh/*.pub; do
    fp=$(ssh-keygen -l -E md5 -f "$f" 2>/dev/null | awk '{sub("MD5:", "", $2); print $2}')
    [ "$fp" = "$hetzner_fp" ] && [ -f "${f%.pub}" ] && key_file=${f%.pub}
  done
  [ -n "$key_file" ] || { say "no private key in ~/.ssh matches Hetzner key $key"; return 1; }
  # A passphrase-protected key works only through the agent, since every ssh here
  # runs in batch mode. Checked before anything is rented: a box nobody can
  # reach costs a billed hour and teaches nothing.
  if ! ssh-keygen -y -P "" -f "$key_file" >/dev/null 2>&1; then
    key_sha=$(ssh-keygen -l -f "$key_file.pub" | awk '{print $2}')
    if ! ssh-add -l 2>/dev/null | grep -qF "$key_sha"; then
      say "$key_file has a passphrase and the ssh agent does not hold it; unlock it once, then rerun: ssh-add $key_file"
      return 1
    fi
  fi
  say "ssh key: $key ($key_file)"
}

# This machine's public IPv4 address, as the outside sees it; the caller checks
# that it is one.
public_ip() { curl -s -4 --max-time 10 https://api.ipify.org; }

# Points the firewall named by $firewall at one address, SSH only, creating it
# if need be. The rules pass through a file in $out.
admit() { # address
  printf '[{"direction":"in","protocol":"tcp","port":"22","source_ips":["%s/32"]}]' "$1" > "$out/fw.json"
  if hcloud firewall describe "$firewall" >/dev/null 2>&1; then
    hcloud firewall replace-rules "$firewall" --rules-file "$out/fw.json" >/dev/null
  else
    hcloud firewall create --name "$firewall" --rules-file "$out/fw.json" >/dev/null
  fi
  rm -f "$out/fw.json"
}

# Sets ssh_opts for a server known by its bare address.
ssh_setup() { # key_file known_hosts
  ssh_opts=(-i "$1" -o IdentitiesOnly=yes -o UserKnownHostsFile="$2" -o StrictHostKeyChecking=accept-new -o ControlPath=none -o BatchMode=yes -o ConnectTimeout=10 -o ServerAliveInterval=30)
}
# Runs a command on $box as a user.
on() { local who=$1; shift; ssh -n "${ssh_opts[@]}" "$who@$box" "$@"; }

# Deletes a server and asks Hetzner whether it is gone. Returns 0 when Hetzner
# says it is not found, 1 when it is still there, and 2 when Hetzner cannot be
# asked, with its answer in $gone.
#
# Deleted only when Hetzner says so: on 2026-10-27 the laptop's DNS was
# down, both calls failed, the failed check read as "gone", and the log
# said deleted while the server ran two more hours until sweep.sh took it.
delete_confirmed() { # id
  for _ in 1 2 3; do
    hcloud server delete "$1" >/dev/null 2>&1 && break
    sleep 5
  done
  gone=$(hcloud server describe "$1" 2>&1 >/dev/null || true)
  if hcloud server describe "$1" >/dev/null 2>&1; then
    return 1
  fi
  [[ $gone == *"not found"* ]] || return 2
}
