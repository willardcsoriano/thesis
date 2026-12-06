#!/usr/bin/env bash
# Tests synapseos-session's process logic without a display: stub xfce4-session
# and xfce4-terminal programs go first on PATH, the real script runs, and each
# case checks what actually happened to the processes (which windows were
# started with what arguments, what was left running, the exit status).
#
#   bash distro/test-session.sh
#
# What a real login shows (the greeter, the window manager maximizing the
# chat, Alt+Tab) is tools/session-box's job, on a rented box with a display.
set -u
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
session_script=$here/synapseos-session
# What xfce4-session would put in the environment of its session.
test_sm=local/test:@/tmp/.ICE-unix/1,unix/test:/tmp/.ICE-unix/1
fails=0

work=$(mktemp -d)
trap 'kill $(cat "$work"/*/pids 2>/dev/null) 2>/dev/null; rm -rf "$work"' EXIT

# setup CASE writes the stubs for one case into $work/CASE and prints nothing.
# Each stub appends "PID ROLE CWD ARGS" to launches and its PID to pids, then
# behaves as the case's lives file says for that launch: the Nth line is how
# many seconds the Nth chat window stays open ("q" for exiting at once, status
# 1). The session stub runs until the file logout appears, then exits with the
# status written in it.
setup() {
  local d=$work/$1
  mkdir -p "$d/bin" "$d/home"
  cat > "$d/bin/xfce4-session" <<EOF
#!/usr/bin/env bash
echo "\$\$ session \$PWD \$*" >> "$d/launches"; echo \$\$ >> "$d/pids"
while [ ! -e "$d/logout" ]; do sleep 0.1; done
exit "\$(cat "$d/logout")"
EOF
  cat > "$d/bin/xfce4-terminal" <<EOF
#!/usr/bin/env bash
echo "\$\$ terminal \$PWD SM=\${SESSION_MANAGER-unset} \$*" >> "$d/launches"; echo \$\$ >> "$d/pids"
case " \$* " in *" --class=SynapseOS-fallback "*) exec sleep 1000;; esac
n=\$(grep -c ' terminal .*--class=SynapseOS ' "$d/launches")
life=\$(sed -n "\${n}p" "$d/lives")
[ "\$life" = q ] && exit 1
exec sleep "\${life:-1000}"
EOF
  chmod +x "$d/bin/"*
  : > "$d/lives"
}

# start CASE runs the session script for CASE in the background, with HOME and
# PATH pointing at the case's directory, and records its PID.
start() {
  local d=$work/$1
  (cd / && HOME=$d/home PATH=$d/bin:$PATH SESSION_MANAGER=$test_sm exec bash "$session_script") 2> "$d/stderr" &
  echo $! > "$d/script.pid"
}

# chats CASE and fallbacks CASE count the windows of each kind started so far.
count() { local n; n=$(grep -c -- "$2" "$work/$1/launches" 2>/dev/null); echo "${n:-0}"; }
chats() { count "$1" ' terminal .*--class=SynapseOS '; }
fallbacks() { count "$1" ' terminal .*--class=SynapseOS-fallback '; }
# chats_at_least CASE N, chats_exactly CASE N and fallbacks_exactly CASE N
# recount on every call, so wait_for can poll them.
chats_at_least() { [ "$(chats "$1")" -ge "$2" ]; }
chats_exactly() { [ "$(chats "$1")" -eq "$2" ]; }
fallbacks_exactly() { [ "$(fallbacks "$1")" -eq "$2" ]; }
alive() { kill -0 "$1" 2>/dev/null; }
ended() { ! alive "$(cat "$work/$1/script.pid")"; }
nothing_left() { [ -z "$(still_running "$1")" ]; }
# no_script_left succeeds when no process runs the session script, the keeper
# subshell included (its command line is the script's). ps and a fixed-string
# match, not pgrep, whose pattern is a regular expression and the path is not.
# shellcheck disable=SC2009
no_script_left() { ! ps -eo args= | grep -qxF "bash $session_script"; }

# wait_for SECONDS COMMAND... polls COMMAND every 0.1 s until it succeeds.
wait_for() {
  local deadline=$((SECONDS + $1)); shift
  until "$@"; do [ $SECONDS -lt "$deadline" ] || return 1; sleep 0.1; done
}

# still_running CASE prints the case's stub processes that are still alive.
still_running() {
  local p
  while read -r p; do alive "$p" && echo "$p"; done < "$work/$1/pids"
  true
}

# finish CASE waits up to 5 s for the case's script to end, kills it if it has
# not, and returns its exit status (137 when it had to be killed), so a script
# that never ends fails its checks instead of hanging the test.
finish() {
  local pid; pid=$(cat "$work/$1/script.pid")
  wait_for 5 ended "$1" || kill -9 "$pid" 2>/dev/null
  wait "$pid"
}

check() {
  local name=$1; shift
  if "$@"; then echo "ok   $name"; else echo "FAIL $name"; fails=$((fails + 1)); fi
}

# --- The chat opens maximized, borderless, findable by class, in $HOME, as a
# separate process, with the session running as the process waited on.
setup open; echo 1000 > "$work/open/lives"
start open
wait_for 5 chats_at_least open 1
line=$(grep ' terminal ' "$work/open/launches" | head -1)
check "chat starts with its own process, maximized, borderless, class SynapseOS" \
  grep -q -- "--disable-server --maximize --hide-borders --title=SynapseOS --class=SynapseOS -x env SESSION_MANAGER=$test_sm /usr/bin/synapse tui\$" <<< "$line"
check "chat starts in the home folder" grep -q " terminal $work/open/home " <<< "$line"
check "the chat's terminal is kept out of session management" grep -q " SM=unset " <<< "$line"
check "xfce4-session is started" grep -q ' session ' "$work/open/launches"

# --- Logging out (xfce4-session exiting) ends the script with its status and
# leaves nothing behind: the chat is closed, and no copy of the script (the
# keeper is a subshell of it) is still running.
echo 0 > "$work/open/logout"
finish open; status=$?
check "the script ends when the session ends, with its status" test "$status" -eq 0
wait_for 3 nothing_left open
check "no chat or session process is left after logout" nothing_left open
check "no keeper is left after logout" no_script_left

setup status; echo 1000 > "$work/status/lives"; start status
wait_for 5 chats_at_least status 1
echo 3 > "$work/status/logout"
finish status; status=$?
check "a failing session's status is passed on" test "$status" -eq 3

# --- Closing the chat does not end the session; a new chat opens.
setup reopen; printf '%s\n' 11 1000 > "$work/reopen/lives"
start reopen
wait_for 5 chats_at_least reopen 1
first=$(awk '$2 == "terminal" {print $1; exit}' "$work/reopen/launches")
kill "$first"
check "a closed chat is reopened" wait_for 4 chats_exactly reopen 2
check "closing the chat does not end the session" alive "$(cat "$work/reopen/script.pid")"
echo 0 > "$work/reopen/logout"; finish reopen

# --- A chat that fails at once is retried max_quick_exits (5) times, then the
# session shows why and stays on the desktop (D20), without ending.
setup giveup; printf 'q\n%.0s' 1 2 3 4 5 6 7 8 > "$work/giveup/lives"
start giveup
check "a failing chat gets the fallback window" wait_for 15 fallbacks_exactly giveup 1
sleep 2
check "it was started exactly 5 times" test "$(chats giveup)" -eq 5
check "the session is still running after the chat gave up" alive "$(cat "$work/giveup/script.pid")"
check "the reason is logged" grep -q 'not reopening the chat' "$work/giveup/stderr"
echo 0 > "$work/giveup/logout"; finish giveup
check "no fallback window is left after logout" nothing_left giveup

# --- A chat that stayed open for a while resets the count: four failed starts,
# one that lived, then five more failures before giving up (10 starts in all).
setup reset; printf '%s\n' q q q q 11 q q q q q q > "$work/reset/lives"
start reset
check "a chat that lived resets the failed-start count" wait_for 35 fallbacks_exactly reset 1
check "it gave up only after 5 failures in a row (10 starts)" test "$(chats reset)" -eq 10
echo 0 > "$work/reset/logout"; finish reset

# --- The display manager stopping the session (TERM to the script) ends the
# desktop and the chat too, rather than leaving them running.
setup term; echo 1000 > "$work/term/lives"; start term
wait_for 5 chats_at_least term 1
# The stub session ignores nothing, so TERM ends it as it would end xfce4-session.
kill -TERM "$(cat "$work/term/script.pid")"
wait_for 5 ended term
check "TERM ends the script" ended term
wait_for 3 nothing_left term
check "TERM leaves no session or chat running" nothing_left term
check "TERM leaves no keeper running" no_script_left

if [ $fails -gt 0 ]; then echo "$fails failed"; exit 1; fi
echo "all passed"
