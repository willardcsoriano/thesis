# shellcheck shell=bash
# Sourced by rent.sh, hold.sh and sweep.sh: the hcloud context rented servers live in.
# The sweeper's timer is pinned to one (install-sweeper.sh), and a server rented
# in any other project is never swept, so both scripts take that one: from
# HCLOUD_CONTEXT, else from the installed timer, and refuse when the two differ
# or neither names one. They never fall back to the active context, which
# another project's session on the same machine may have switched. A timer
# installed under a legacy unit name still counts, until the installer is rerun:
# it runs the sweep.sh of the checkout it points at.
# shellcheck source=tools/rent/names.sh
. "$(dirname "${BASH_SOURCE[0]}")/names.sh"
rent_context() {
  local unit pinned="" given=${HCLOUD_CONTEXT:-}
  for unit in "$SWEEP_UNIT" "${LEGACY_SWEEP_UNITS[@]}"; do
    pinned=$(systemctl --user show "$unit.service" -p Environment --value 2>/dev/null |
      tr ' ' '\n' | sed -n 's/^HCLOUD_CONTEXT=//p')
    [ -z "$pinned" ] || break
  done
  if [ -n "$given" ] && [ -n "$pinned" ] && [ "$given" != "$pinned" ]; then
    echo "HCLOUD_CONTEXT=$given, but the sweeper sweeps $pinned: a server rented there would never be swept" >&2
    return 1
  fi
  if [ -z "${given:-$pinned}" ]; then
    echo "no hcloud context: set HCLOUD_CONTEXT to the rental project's, or install the sweeper (install-sweeper.sh)" >&2
    return 1
  fi
  echo "${given:-$pinned}"
}
