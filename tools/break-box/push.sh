#!/usr/bin/env bash
# Copies this checkout to a box as /root/thesis, uncommitted and untracked work
# included and git-ignored files left out (the hoard, venvs, GPL data), so a
# rented machine tests exactly what is on the development machine without a
# push (docs/cli-breaking.md).
#   bash tools/break-box/push.sh <server-ip>          # to root:/root/thesis, for setup.sh --copied
#   bash tools/break-box/push.sh <server-ip> verify   # straight into ~verify/thesis, to resync after setup
# BOX_SSH replaces the ssh command rsync uses (tools/rent/rent.sh passes its own
# known-hosts file and options).
set -euo pipefail
ip=${1:?usage: push.sh <server-ip> [user]}
user=${2:-root}
dest="root@$ip:/root/thesis/"
[ "$user" = root ] || dest="$user@$ip:thesis/"
# PUSH_DEST replaces the destination, such as a local folder for a test.
dest=${PUSH_DEST:-$dest}
repo=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)
cd "$repo"
ssh_cmd=${BOX_SSH:-ssh -o StrictHostKeyChecking=accept-new}
gitdir=$(git rev-parse --absolute-git-dir)
common=$(cd "$(git rev-parse --git-common-dir)" && pwd)
if [ "$gitdir" = "$common" ]; then
  { git ls-files -z -co --exclude-standard; find .git -type f -print0; } |
    rsync -a --from0 --files-from=- -e "$ssh_cmd" ./ "$dest"
else
  # A linked worktree: its .git is a one-line file naming a folder on this
  # machine, which the box does not have (2026-12-03: every rental from a
  # worktree failed set-up with "not a git repository"). The box gets a
  # whole repository instead: the shared one, without the other worktrees'
  # records, with this worktree's HEAD and index in place of the main one's.
  git ls-files -z -co --exclude-standard |
    rsync -a --from0 --files-from=- -e "$ssh_cmd" ./ "$dest"
  # Other sessions write to the shared repository (snapshots, fetches), so a
  # file can vanish mid-copy (rsync status 24); what the box needs is there.
  rsync -a --exclude /worktrees/ --exclude /HEAD --exclude /index -e "$ssh_cmd" "$common/" "$dest.git/" || [ $? -eq 24 ]
  rsync -a -e "$ssh_cmd" "$gitdir/HEAD" "$gitdir/index" "$dest.git/"
fi
echo "copied $(git rev-parse --short HEAD) plus working-tree changes to $dest"
