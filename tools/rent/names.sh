# shellcheck shell=bash
# Sourced by context.sh (and so by rent.sh, hold.sh and sweep.sh) and by
# install-sweeper.sh: the names the rental tooling gives to what it makes, each
# written here once.
# shellcheck disable=SC2034 # read by the scripts that source this

# The value of a server's `purpose` label, which the sweeper finds it by, and
# the start of its name: rent.sh's one-job rentals, and hold.sh's held ones.
# hold.sh reads the HOLD_PURPOSE line from the sweeper's checkout, so keep it a
# plain assignment.
RENT_PURPOSE=recoverability-rent
HOLD_PURPOSE=recoverability-hold
# The sweeper's systemd user units, .service and .timer.
SWEEP_UNIT=recoverability-rent-sweep
# The key a server is created with when RENT_SSH_KEY is not set, by its name at
# Hetzner.
RENT_KEY_NAME=recoverability-rent

# --- Legacy names, from before these were named for the Recoverability Analysis
# project (renamed 2027-01-01, #680). They are read, and never given to anything
# new. Each stays until the owner says that what it guards cannot exist:
#   purposes  no server with the label is left in any project rented in, and no
#             checkout older than the rename still rents
#   units     every machine that had installed the sweeper has run
#             install-sweeper.sh since
#   key name  no project still registers a machine's key under it
LEGACY_RENT_PURPOSES=(synapse-test)
LEGACY_HOLD_PURPOSES=(synapse-hold)
LEGACY_SWEEP_UNITS=(synapse-rent-sweep)
LEGACY_RENT_KEY_NAMES=(synapse-rent)
