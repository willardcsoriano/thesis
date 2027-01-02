# shellcheck shell=bash
# Sourced by rent.sh and hold.sh: what both need to create, reach and delete a
# rented server. The caller defines say() and sources context.sh first.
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

# Prints the private key in ~/.ssh whose public half has a fingerprint, or
# nothing.
key_file_for() { # md5 fingerprint
  local f fp found=""
  for f in ~/.ssh/*.pub; do
    [ -f "${f%.pub}" ] || continue
    fp=$(ssh-keygen -l -E md5 -f "$f" 2>/dev/null | awk '{sub("MD5:", "", $2); print $2}')
    [ "$fp" != "$1" ] || found=${f%.pub}
  done
  printf '%s' "$found"
}

# Prints the Hetzner names of the keys this machine holds the private half of,
# one a line.
held_keys() {
  local f fps
  fps=$(for f in ~/.ssh/*.pub; do
    [ -f "${f%.pub}" ] || continue
    ssh-keygen -l -E md5 -f "$f" 2>/dev/null | awk '{sub("MD5:", "", $2); print $2}'
  done)
  hcloud ssh-key list -o json | jq -r --arg fps "$fps" '($fps | split("\n")) as $f | .[] | select(.fingerprint as $x | $f | index($x)) | .name'
}

# Sets key (its Hetzner name) and key_file (the private key), or says why not
# and returns 1.
#
# The key the box is created with: RENT_SSH_KEY, by its Hetzner name. Without
# it, RENT_KEY_NAME (a key made only for these boxes, without a passphrase, so a
# run never waits on one) when this machine holds it, else a legacy name of it
# that this machine holds (names.sh), and otherwise the key Hetzner knows that
# this machine holds, matched by fingerprint: exactly one, or stop, since
# guessing would create a box nobody can reach. A machine other than the one the
# default key was made on has its own key under another name (2026-12-31: the
# first hold stopped on that), so the default name alone is never a reason to
# stop. A key named in RENT_SSH_KEY that Hetzner has and this machine does not
# is: it was asked for by name.
find_ssh_key() {
  local held fp key_sha candidate named=${RENT_SSH_KEY:-}
  local candidates=("$RENT_KEY_NAME" "${LEGACY_RENT_KEY_NAMES[@]}")
  [ -z "$named" ] || candidates=("$named")
  key=${candidates[0]}
  key_file=""
  for candidate in "${candidates[@]}"; do
    fp=$(hcloud ssh-key describe "$candidate" -o json 2>/dev/null | jq -er .fingerprint) || continue
    # The private key itself, passed to every ssh: a fresh box is reached by its
    # bare address, which no ~/.ssh/config Host block names, so without -i ssh
    # offers only the default key names and whatever the agent holds. The run of
    # 2026-10-27 failed with "Permission denied (publickey)" because the agent
    # was empty after a fresh login.
    key_file=$(key_file_for "$fp")
    if [ -n "$key_file" ]; then
      key=$candidate
      break
    fi
    if [ -n "$named" ]; then
      held=$(held_keys | paste -sd, - | sed 's/,/, /g')
      say "no private key in ~/.ssh matches Hetzner key $key; of the keys Hetzner knows, this machine holds: ${held:-none}"
      return 1
    fi
  done
  if [ -z "$key_file" ]; then
    held=$(held_keys)
    if [ "$(printf '%s\n' "$held" | grep -c .)" -ne 1 ]; then
      held=$(printf '%s\n' "$held" | paste -sd, - | sed 's/,/, /g')
      say "no private key in ~/.ssh matches Hetzner key $key, and RENT_SSH_KEY is needed unless exactly one key Hetzner knows is held here; held here: ${held:-none}"
      return 1
    fi
    key=$held
    key_file=$(key_file_for "$(hcloud ssh-key describe "$key" -o json | jq -r .fingerprint)")
    [ -n "$key_file" ] || { say "no private key in ~/.ssh matches Hetzner key $key"; return 1; }
  fi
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
# The options of an ssh or scp line a person types to reach a server these
# scripts created: the key, and the file that holds the host key recorded at
# creation. Without the file ssh checks the person's own known hosts, and the
# provider gives a new server an address an earlier one had, so the line would
# stop on a changed host key (#685).
ssh_line_opts() { # key_file known_hosts
  printf -- '-i %q -o UserKnownHostsFile=%q' "$1" "$2"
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
