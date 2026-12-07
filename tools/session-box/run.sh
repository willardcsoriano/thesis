#!/usr/bin/env bash
# shellcheck disable=SC2317,SC2329 # the checks and predicates are called through check and wait_for
# The automated login test of the SynapseOS GUI session (issue #180), on a
# rented Debian 13 box: it sets the box up to log in to the session by itself
# (setup.sh), then checks what a person at the screen would see, from the real
# state of the X session: the window list, each window's class, state and PID,
# the active window, the process tree, the files on disk, and the chat's study
# log. Nothing asks synapse or the session for its own opinion.
#
#   HCLOUD_CONTEXT=synapse-rent RENT_SSH_KEY=synapse-rent-dev RENT_TYPE=cpx52 RENT_FETCH=session-box \
#     bash tools/rent/rent.sh -- bash tools/session-box/run.sh
#
# On the box it runs as the ordinary user, who has passwordless sudo, in
# ~/thesis. It never runs on the development machine: it restarts the display
# manager, logs the session out and reboots.
#
# Output in ~/session-box: results.tsv (check, PASS or FAIL, seconds, detail),
# run.log, telemetry.jsonl (the chat's study log) and setup.log. A failed check
# does not stop the later ones; the exit status is 1 if any check failed or
# never ran.
#
# The reboot check (j) reboots the box under rent.sh's job wrapper. Before it
# does, it ends that wrapper (the bash -c that would write ~/job.exit), so the
# reboot cannot leave a job.exit behind that rent.sh would take for the end,
# and installs a one-shot unit that runs `run.sh --after-reboot` at boot: that
# checks the session came back, then writes ~/job.exit itself.
set -uo pipefail
export LC_ALL=C
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
repo=$(git -C "$here" rev-parse --show-toplevel) || exit 1
out=$HOME/session-box
results=$out/results.tsv
tel=$out/telemetry.jsonl
model=qwen2.5-coder:3b
url=http://127.0.0.1:11434
synapse=/usr/bin/synapse
unit=session-box-after-reboot.service
marker=$out/reboot.pending
export PATH="$HOME/.local/go/bin:$HOME/.local/ollama/bin:$PATH" GOTOOLCHAIN=local

# It restarts the display manager, logs the session out and reboots, so it
# refuses to run anywhere but a rented box: the user verify-box/setup.sh
# creates exists nowhere else.
[ "$(id -un)" = verify ] || { echo "session-box runs only on a rented box, as the verify user tools/verify-box/setup.sh creates (docs/testing-environment.md)" >&2; exit 1; }

mode=full
case ${1:-} in
  "") ;;
  --after-reboot) mode=after-reboot ;;
  *) echo "usage: run.sh [--after-reboot]" >&2; exit 2 ;;
esac

mkdir -p "$out"
exec 9> "$out/lock"
flock -n 9 || { echo "session-box is already running" >&2; exit 1; }
exec > >(tee -a "$out/run.log" 9>&-) 2>&1

# Every check, in the order it runs; one never written counts as failed.
expected=(setup a-greeter-and-login b-chat-window c-request-and-undo d-open-two-apps e-alt-tab
  f-close-wmctrl f-close-quit-key f-close-kill9 d2-apps-outlive-the-chat h-ollama-stopped h-model-missing
  g-d20-fallback i-logout i-relogin-chat i-logout-saved i-relogin-saved-chat j-reboot j-session-after-reboot j-chat-after-reboot)

say() { printf '%s %s\n' "$(date -u +%T)" "$*"; }
now_ms() { local t=${EPOCHREALTIME//[.,]/}; echo $((t / 1000)); }

row() { # name PASS|FAIL seconds detail
  local d=${4//$'\t'/ }
  d=${d//$'\n'/; }
  printf '%s\t%s\t%s\t%s\n' "$1" "$2" "$3" "$d" >> "$results"
  say "$2 $1 (${3} s): $d"
}

# check NAME FUNCTION ARGS...: the function sets $detail and returns 0 to pass.
detail=""
check() {
  local name=$1 t0=$SECONDS
  shift
  detail=""
  say "== $name"
  if "$@"; then row "$name" PASS $((SECONDS - t0)) "$detail"; else row "$name" FAIL $((SECONDS - t0)) "$detail"; fi
}

# wait_for SECONDS COMMAND...: until the command succeeds, polling every 0.5 s.
wait_for() {
  local end=$(($(now_ms) + $1 * 1000))
  shift
  until "$@"; do
    [ "$(now_ms)" -lt "$end" ] || return 1
    sleep 0.5
  done
}

# --- Processes, read from /proc. Only this user's are ever looked at or signalled.
own_pids() { local d; for d in /proc/[0-9]*; do [ -O "$d" ] && echo "${d#/proc/}"; done; }
proc_cmd() { local -a a; mapfile -d '' a 2>/dev/null < "/proc/$1/cmdline" || return 1; [ ${#a[@]} -gt 0 ] || return 1; printf '%s' "${a[*]}"; }
proc_comm() { local c; c=$(cat "/proc/$1/comm" 2>/dev/null) || return 1; printf '%s' "$c"; }
proc_field() { # PID INDEX: a field of /proc/PID/stat after the command name (0 state, 1 ppid, 19 start time)
  local s f
  s=$(cat "/proc/$1/stat" 2>/dev/null) || return 1
  read -ra f <<< "${s##*) }"
  echo "${f[$2]}"
}
proc_ppid() { proc_field "$1" 1; }
proc_env() { # PID VAR
  local -a e
  local kv
  mapfile -d '' e 2>/dev/null < "/proc/$1/environ" || return 1
  for kv in "${e[@]}"; do [[ $kv == "$2="* ]] && { printf '%s\n' "${kv#*=}"; return 0; }; done
  return 1
}
proc_age() { # seconds since PID started
  local start up
  start=$(proc_field "$1" 19) || return 1
  read -r up _ < /proc/uptime
  awk -v u="$up" -v s="$start" -v hz="$(getconf CLK_TCK)" 'BEGIN {printf "%d", u - s / hz}'
}
alive() { [ -e "/proc/$1" ] && [ "$(proc_field "$1" 0)" != Z ]; }
dead() { ! alive "$1"; }
newest() { # COMM: this user's newest process of that name
  local p best="" bt=-1 t
  for p in $(own_pids); do
    [ "$(proc_comm "$p")" = "$1" ] || continue
    t=$(proc_field "$p" 19) || continue
    [ "$t" -gt "$bt" ] && { best=$p; bt=$t; }
  done
  [ -n "$best" ] && echo "$best"
}
descendants() { # PID
  local p q
  local -A kids=()
  for p in $(own_pids); do q=$(proc_ppid "$p") && kids[$q]+=" $p"; done
  local queue=("$1")
  while [ ${#queue[@]} -gt 0 ]; do
    p=${queue[0]}
    queue=("${queue[@]:1}")
    for q in ${kids[$p]:-}; do echo "$q"; queue+=("$q"); done
  done
}
ancestry() { # PID: "comm<comm<..." up to PID 1
  local p=$1 s=""
  while [ -n "$p" ] && [ "$p" -gt 1 ]; do
    s+="$(proc_comm "$p" || echo '?')($p) < "
    p=$(proc_ppid "$p") || break
  done
  echo "${s}init"
}
in_session() { # SESSION-ID: this user's processes started in that logind session
  local p
  for p in $(own_pids); do [ "$(proc_env "$p" XDG_SESSION_ID)" = "$1" ] && echo "$p"; done
}

# --- The live session. Its display, X authority and bus are read from its
# xfce4-session process, never assumed.
sess_pid=""
sess_id=""
session_env() {
  sess_pid=$(newest xfce4-session) || return 1
  local v
  for v in DISPLAY XAUTHORITY DBUS_SESSION_BUS_ADDRESS XDG_RUNTIME_DIR; do
    export "$v=$(proc_env "$sess_pid" "$v")"
  done
  sess_id=$(proc_env "$sess_pid" XDG_SESSION_ID)
  [ -n "$DISPLAY" ] && xprop -root _NET_CLIENT_LIST > /dev/null 2>&1
}
session_other_than() { session_env && [ "$sess_pid" != "$1" ]; }

# --- Windows, read with xprop: the managed windows, their WM_CLASS class part,
# PID and state, and the active window.
hexid() { printf '0x%x\n' "$(($1))"; }
clients() { local w; for w in $(xprop -root _NET_CLIENT_LIST 2>/dev/null | grep -o '0x[0-9a-fA-F]*'); do hexid "$w"; done; }
wclass() { xprop -id "$1" WM_CLASS 2>/dev/null | sed -n 's/^WM_CLASS([A-Z_]*) = "[^"]*", "\(.*\)"$/\1/p'; }
wpid() { xprop -id "$1" _NET_WM_PID 2>/dev/null | sed -n 's/.* = \([0-9][0-9]*\)$/\1/p'; }
wstate() { xprop -id "$1" _NET_WM_STATE 2>/dev/null | sed -n 's/^_NET_WM_STATE(ATOM) = //p'; }
wtype() { xprop -id "$1" _NET_WM_WINDOW_TYPE 2>/dev/null | sed -n 's/^_NET_WM_WINDOW_TYPE(ATOM) = //p'; }
active() { local w; w=$(xprop -root _NET_ACTIVE_WINDOW 2>/dev/null | grep -o '0x[0-9a-fA-F]*' | head -1); [ -n "$w" ] && hexid "$w"; }
windows_of() { # CLASS, exactly, ignoring case
  local w c
  for w in $(clients); do
    c=$(wclass "$w")
    [ "${c,,}" = "${1,,}" ] && echo "$w"
  done
}
has_window() { windows_of "$1" | grep -q .; }
window_listed() { clients | grep -qx "$1"; }
# X can give a new window the XID a closed one had, so a window is known by its
# XID and the PID that owns it (_NET_WM_PID): "0x1a00004:1234".
wkey() { echo "$1:$(wpid "$1")"; }
key_xid() { echo "${1%%:*}"; }
key_listed() { local w=${1%%:*}; window_listed "$w" && [ "$(wpid "$w")" = "${1#*:}" ]; }
key_gone() { ! key_listed "$1"; }
describe_windows() {
  local w s=""
  for w in $(clients); do s+="$w $(wclass "$w") pid $(wpid "$w"); "; done
  echo "${s:-none}"
}
class_of_active() { local a; a=$(active) && [ "$a" != 0x0 ] && wclass "$a"; }

# --- The chat: the one window of class SynapseOS, and the synapse tui in it.
chat_windows() { windows_of SynapseOS; }
chat_one() { local -a w; mapfile -t w < <(chat_windows); [ ${#w[@]} -eq 1 ] && echo "${w[0]}"; }
has_chat() { chat_windows | grep -q .; }
# A window being destroyed can still be listed after its _NET_WM_PID is gone;
# its key would look new, so windows without a PID are skipped.
chat_keys() { local w p; for w in $(chat_windows); do p=$(wpid "$w"); [ -n "$p" ] && echo "$w:$p"; done; true; }
new_chat_other_than() { chat_keys | grep -qvxF "$1"; } # KEY
tui_pid_of() { # WINDOW: the synapse tui process under the window's terminal
  local tp p
  tp=$(wpid "$1")
  [ -n "$tp" ] || return 1
  for p in $(descendants "$tp"); do
    [[ $(proc_cmd "$p") =~ (^|/)synapse\ tui($|\ ) ]] && { echo "$p"; return 0; }
  done
  return 1
}
activate() { timeout 10 xdotool windowactivate --sync "$1" > /dev/null 2>&1; }
# chat_say TEXT: typed into the chat as a person would, then Enter. Escape first
# declines any confirmation a failed earlier check left waiting, and End,
# Ctrl+U clears a half-typed line (bubbles' textinput binds ctrl+u).
chat_say() {
  local w
  w=$(chat_one) || return 1
  activate "$w" || return 1
  xdotool key --clearmodifiers Escape End ctrl+u
  xdotool type --delay 40 "$1"
  xdotool key Return
}
# Waits until the chat has lived 12 s: the keeper gives up after 5 exits each
# under 10 s after starting, and the closes here must not count toward that.
settle_chat() {
  local w p age
  w=$(chat_one) || return 1
  p=$(wpid "$w")
  [ -n "$p" ] || return 1
  age=$(proc_age "$p") || return 1
  [ "$age" -ge 12 ] || sleep $((12 - age))
}

# --- The chat's study log (SYNAPSE_SESSION_LOG, set by setup.sh).
tel_lines() { if [ -f "$tel" ]; then wc -l < "$tel"; else echo 0; fi; }
tel_since() { [ -f "$tel" ] && tail -n +"$(($1 + 1))" "$tel"; }
tel_field() { # SINCE TYPE FIELD: that field of each event of that type since line SINCE
  tel_since "$1" | jq -r --arg t "$2" --arg f "$3" 'select(.event_type == $t) | .[$f] // empty' 2>/dev/null
}
task_ended() { tel_field "$1" task_end outcome | grep -q .; }
undo_recorded() { tel_field "$1" undo_invoked outcome | grep -q .; }
tel_summary() { # SINCE
  local s
  s=$(tel_since "$1" | jq -r '[.event_type, (.command // .outcome // "")] | join(" ")' 2>/dev/null | paste -sd '|')
  echo "study log: ${s:-no events}"
}

# --- Ollama, the system service setup.sh installs.
ollama_up() { curl -sf "$url/api/version" > /dev/null; }
model_listed() { curl -sf "$url/api/tags" | jq -e --arg m "$model" 'any(.models[]; .name == $m)' > /dev/null; }
restore_ollama() {
  sudo systemctl start ollama.service
  wait_for 60 ollama_up || return 1
  model_listed || curl -sf "$url/api/pull" -d "{\"model\":\"$model\",\"stream\":false}" > /dev/null
  model_listed
}

stub_mounted=0
cleanup() {
  if [ "$stub_mounted" = 1 ] && sudo umount "$synapse"; then stub_mounted=0; fi
  ollama_up || restore_ollama > /dev/null 2>&1
}
trap cleanup EXIT

# ============================== the checks ==============================

# a. The greeter offers SynapseOS, and the automatic login landed in it.
check_a() {
  local problems=() f cfg dirs d found="" exe ancestors
  cfg=$(sudo lightdm --show-config 2>&1)
  dirs=$(printf '%s\n' "$cfg" | grep -E '(^|[[:space:]])sessions-directory=' | head -1 | sed 's/.*sessions-directory=//')
  # lightdm's built-in default (its binary and lightdm.conf name it) when no file sets one.
  dirs=${dirs:-/usr/share/lightdm/sessions:/usr/share/xsessions:/usr/share/wayland-sessions}
  for d in ${dirs//:/ }; do [ -f "$d/synapseos.desktop" ] && found=$d/synapseos.desktop && break; done
  if [ -z "$found" ]; then
    problems+=("no synapseos.desktop in lightdm's session directories ($dirs)")
  else
    f=$found
    exe=$(sed -n 's/^Exec=\([^ ]*\).*/\1/p' "$f" | head -1)
    [ -x "$exe" ] || problems+=("$f runs ${exe:-nothing}, which is not executable")
    grep -Eqi '^(Hidden|NoDisplay)=true' "$f" && problems+=("$f is hidden from the greeter")
    grep -q '^Name=SynapseOS$' "$f" || problems+=("$f is not named SynapseOS")
  fi
  local xfce=""
  for d in ${dirs//:/ }; do [ -f "$d/xfce.desktop" ] && xfce=$d/xfce.desktop; done
  [ -n "$xfce" ] || problems+=("no Xfce Session beside it (xfce.desktop)")
  printf '%s\n' "$cfg" | grep -Eq '(^|[[:space:]])autologin-session=synapseos$' ||
    problems+=("lightdm's combined configuration does not log in to synapseos")

  if ! wait_for 180 session_env; then
    problems+=("no xfce4-session with a display answered within 180 s")
    detail="${problems[*]}"
    return 1
  fi
  local p cmd has_session=0
  for p in $(in_session "$sess_id"); do
    cmd=$(proc_cmd "$p")
    [[ $cmd == *synapseos-session* ]] && has_session=1
  done
  [ "$has_session" = 1 ] || problems+=("logind session $sess_id holds no synapseos-session process")
  ancestors=$(ancestry "$sess_pid")
  local xdg desk
  xdg=$(proc_env "$sess_pid" XDG_CURRENT_DESKTOP)
  desk=$(proc_env "$sess_pid" DESKTOP_SESSION)
  # Exactly XFCE: xdg-open (xdg-utils 1.2.1) matches the whole value, so
  # XFCE:SynapseOS would not be taken for XFCE.
  [ "$xdg" = XFCE ] || problems+=("XDG_CURRENT_DESKTOP is '${xdg}', not exactly XFCE")
  [ "$desk" = synapseos ] || problems+=("DESKTOP_SESSION is '${desk}', not synapseos")
  detail="session file $found; logind session $sess_id on $DISPLAY; xfce4-session tree: $ancestors; XDG_CURRENT_DESKTOP=$xdg DESKTOP_SESSION=$desk"
  [ ${#problems[@]} -eq 0 ] || { detail="${problems[*]}; $detail"; return 1; }
}

# b. Exactly one chat window, maximized (not fullscreen), and active.
check_chat_window() { # TIMEOUT
  if ! wait_for "$1" session_env; then detail="no session answered within $1 s"; return 1; fi
  if ! wait_for "$1" has_chat; then detail="no SynapseOS window within $1 s; windows: $(describe_windows)"; return 1; fi
  sleep 3 # the session's own windows (panel, desktop) finish mapping
  local -a ws
  mapfile -t ws < <(chat_windows)
  if [ ${#ws[@]} -ne 1 ]; then detail="${#ws[@]} SynapseOS windows: $(describe_windows)"; return 1; fi
  local w=${ws[0]} st act ok=1
  st=$(wstate "$w")
  act=$(active)
  # Maximized, as the session asks; fullscreen would put the chat in a layer
  # above the apps it opens.
  if ! [[ $st == *_NET_WM_STATE_MAXIMIZED_VERT* && $st == *_NET_WM_STATE_MAXIMIZED_HORZ* ]] || [[ $st == *_NET_WM_STATE_FULLSCREEN* ]]; then ok=0; fi
  [ "$act" = "$w" ] || ok=0
  detail="chat $w (tui pid $(tui_pid_of "$w" || echo none)); _NET_WM_STATE: ${st:-none}; active: $act ($(wclass "$act" 2>/dev/null))"
  [ "$ok" = 1 ]
}

# c. A request typed into the chat runs, and undo takes it back.
check_c() {
  local name f n end outcome cmd pending_since="" approved=""
  name=synapse-login-test-$RANDOM$RANDOM.txt
  f=$HOME/$name
  rm -f "$f"
  n=$(tel_lines)
  chat_say "create an empty file named $name in this folder" || { detail="no single chat window to type into: $(describe_windows)"; return 1; }
  end=$((SECONDS + 240))
  while [ "$SECONDS" -lt "$end" ] && ! task_ended "$n"; do
    # A command proposed with no result after 20 s is waiting for a yes. Making
    # a new file can be undone, so it should not ask; if it does, only a
    # command that names this file and does nothing else is approved.
    if [ -z "$approved" ] && cmd=$(tel_field "$n" command_issued command | tail -1) && [ -n "$cmd" ] &&
      ! tel_field "$n" command_result command | grep -qxF "$cmd"; then
      pending_since=${pending_since:-$SECONDS}
      if [ $((SECONDS - pending_since)) -ge 20 ]; then
        if [[ $cmd == *"$name"* && ! $cmd =~ (rm|mv|sudo|\;|\&|\||\`|\$\() ]]; then
          activate "$(chat_one)" && xdotool key y && approved="asked before creating, approved: $cmd"
        else
          activate "$(chat_one)" && xdotool key Escape
          detail="waited for a yes on a command that is not just this file's creation, declined: $cmd; $(tel_summary "$n")"
          return 1
        fi
      fi
    else
      pending_since=""
    fi
    sleep 2
  done
  outcome=$(tel_field "$n" task_end outcome | head -1)
  if [ ! -e "$f" ]; then detail="no ~/$name after the request (outcome ${outcome:-none within 240 s}); $(tel_summary "$n")"; return 1; fi
  local made
  made="created ~/$name (outcome $outcome)${approved:+; $approved}"

  n=$(tel_lines)
  chat_say "undo" || { detail="$made; no single chat window for the undo"; return 1; }
  # Undo shows its plan and asks "apply this undo?". The study log records the
  # undo only after the answer, and nothing records the prompt itself, so y is
  # pressed once, after the plan has had time to appear: it is read from the
  # journal on disk, with no model call. A y that arrives too early is ignored
  # by the busy TUI, and then no undo is recorded and the check fails.
  sleep 5
  activate "$(chat_one)" && xdotool key y
  wait_for 30 undo_recorded "$n"
  outcome=$(tel_field "$n" undo_invoked outcome | head -1)
  if [ -e "$f" ]; then detail="$made; still there after one y (undo ${outcome:-not recorded within 30 s}); $(tel_summary "$n")"; return 1; fi
  detail="$made; undo $outcome, gone"
  [ "$outcome" = applied ] || { detail+=" (the log says $outcome)"; return 1; }
}

# d. Two apps opened by asking; the chat answers again after each. The open
# action is #182's; without it this fails and says what the chat did instead.
declare -A d_launched=()
d_wins=()
check_d() {
  local req text cls n w before ok=1 s=""
  for req in "open mousepad:Mousepad" "open thunar:Thunar"; do
    text=${req%%:*}
    cls=${req#*:}
    before=$(windows_of "$cls")
    n=$(tel_lines)
    chat_say "$text" || { detail="${s}no single chat window to type into"; return 1; }
    local t0=$SECONDS appeared=""
    new_window() { windows_of "$cls" | grep -vxF "${before:-none}" | head -1 | grep .; }
    if wait_for 90 new_window; then
      w=$(wkey "$(new_window)")
      appeared="$cls window $w after $((SECONDS - t0)) s"
      d_wins+=("$w")
      d_launched[$w]=$SECONDS
    else
      ok=0
      appeared="no new $cls window within 90 s"
    fi
    # The chat is free again only when the task has ended; a launch the loop
    # waits on would hold it for the whole step timeout.
    if wait_for 30 task_ended "$n"; then
      appeared+=", task ended $(tel_field "$n" task_end outcome | head -1)"
    else
      ok=0
      appeared+=", the task had not ended 30 s later (the chat is blocked)"
    fi
    s+="'$text': $appeared; $(tel_summary "$n"). "
  done
  detail=$s
  [ "$ok" = 1 ]
}

# e. Alt+Tab moves between the chat and two other apps.
e_started=()
check_e() {
  local -a apps=()
  local w c note="" chat
  for w in "${d_wins[@]}"; do key_listed "$w" && apps+=("$(key_xid "$w")"); done
  if [ ${#apps[@]} -lt 2 ]; then
    # d opened fewer than two by asking. Alt+Tab is the window manager's, so
    # the harness opens them itself to test it.
    apps=()
    for c in mousepad thunar; do
      local cls=${c^}
      local before
      before=$(windows_of "$cls")
      setsid -f "$c" > /dev/null 2>&1 < /dev/null
      new_window() { windows_of "$cls" | grep -vxF "${before:-none}" | head -1 | grep .; }
      wait_for 30 new_window && { w=$(new_window); apps+=("$w"); e_started+=("$(wkey "$w")"); }
    done
    note="the harness opened the apps (d opened fewer than two); "
    [ ${#apps[@]} -eq 2 ] || { detail="${note}could not open two apps: $(describe_windows)"; return 1; }
  fi
  chat=$(chat_one) || { detail="not exactly one chat window: $(describe_windows)"; return 1; }
  activate "$chat"
  sleep 1
  # The windows Alt+Tab cycles through: normal ones, not the desktop or panel.
  local n=0
  for w in $(clients); do [[ $(wtype "$w") == *_NET_WM_WINDOW_TYPE_NORMAL* || -z $(wtype "$w") ]] && n=$((n + 1)); done
  # One tap goes to the most recent other window, and a second comes back.
  xdotool key alt+Tab
  sleep 1
  local a1 a2
  a1=$(active)
  xdotool key alt+Tab
  sleep 1
  a2=$(active)
  # Holding Alt and pressing Tab n-1 times reaches the least recent window, so
  # n such presses visit every window in the cycle.
  local i j seq=() visited=" "
  for ((i = 0; i < n; i++)); do
    xdotool keydown alt
    for ((j = 1; j < n; j++)); do xdotool key Tab; sleep 0.3; done
    xdotool keyup alt
    sleep 1
    w=$(active)
    seq+=("$(wclass "$w")")
    visited+="$w "
  done
  local ok=1 missing=""
  [ "$a1" != "$chat" ] && [ "$a2" = "$chat" ] || ok=0
  for w in "$chat" "${apps[@]}"; do [[ $visited == *" $w "* ]] || { ok=0; missing+=" $w($(wclass "$w"))"; }; done
  detail="${note}$n windows in the cycle; tap: $(wclass "$a1"), tap: $(wclass "$a2"); held Alt: ${seq[*]}${missing:+; never active:$missing}"
  activate "$chat"
  [ "$ok" = 1 ]
}

# f. Closing the chat any way brings exactly one new one within 5 s.
check_f() { # wmctrl | quit | kill9
  local old key p t0 ms
  settle_chat || { detail="not exactly one chat window to close: $(describe_windows)"; return 1; }
  old=$(chat_one)
  key=$(wkey "$old")
  p=$(tui_pid_of "$old") || { detail="no synapse tui under chat $key"; return 1; }
  t0=$(now_ms)
  case $1 in
    wmctrl) wmctrl -i -c "$old" ;;
    quit) activate "$old" && xdotool key --clearmodifiers Escape ctrl+c ;; # Ctrl+C at an idle prompt quits the TUI
    kill9) kill -9 "$p" ;;
  esac
  if ! wait_for 5 new_chat_other_than "$key"; then
    detail="no new chat window within 5 s of closing $key ($1); old window $(key_listed "$key" && echo 'still there' || echo gone), tui $p $(alive "$p" && echo 'still running' || echo ended); $(describe_windows)"
    return 1
  fi
  ms=$(($(now_ms) - t0))
  sleep 2 # a second restart, if the keeper made one, would show by now
  local -a ws
  mapfile -t ws < <(chat_keys)
  detail="$1: new chat ${ws[*]} after $ms ms; old $key $(key_listed "$key" && echo 'still listed' || echo gone)"
  [ ${#ws[@]} -eq 1 ] && key_gone "$key"
}

# d2. The apps d opened by asking outlive the step timeout and the chat's exits.
check_d2() {
  [ ${#d_wins[@]} -gt 0 ] || { detail="d opened no app by asking"; return 1; }
  local w first=${d_launched[${d_wins[0]}]} ok=1 s=""
  # stepExecutionTimeout (prototype/cmd/synapse/loop.go) is 120 s.
  [ $((SECONDS - first)) -ge 125 ] || sleep $((125 - (SECONDS - first)))
  for w in "${d_wins[@]}"; do
    if key_listed "$w"; then s+="$w $(wclass "$(key_xid "$w")") still open after $((SECONDS - d_launched[$w])) s; "; else s+="$w gone; "; ok=0; fi
  done
  detail="${s}the chat was closed 3 times meanwhile (f)"
  [ "$ok" = 1 ]
}

close_apps() {
  local w
  for w in "${d_wins[@]}" "${e_started[@]}"; do key_listed "$w" && wmctrl -i -c "$(key_xid "$w")"; done
  sleep 2
}

# h. With Ollama stopped, then with the model missing, the chat window stays
# (no restart loop, no black screen), and the CLI exits 6 (docs/cli.md: the
# model backend could not be reached or did not answer) naming the cause.
check_h() { # stopped | missing
  local rc
  check_h_inner "$1"
  rc=$?
  # Restored however the check ended, so the later checks have a model.
  restore_ollama || { rc=1; detail+="; Ollama or $model NOT restored"; }
  return "$rc"
}
check_h_inner() {
  local w key p n code err why outcome rc_out=$out/cli-$1
  if [ "$1" = stopped ]; then
    sudo systemctl stop ollama.service
    wait_for 15 bash -c "! curl -sf $url/api/version > /dev/null" || { detail="Ollama still answers after stopping it"; return 1; }
    why="not reachable"
  else
    ollama_up || restore_ollama || { detail="Ollama did not come back for the missing-model case"; return 1; }
    ollama rm "$model" > /dev/null 2>&1
    model_listed && { detail="$model is still listed after ollama rm"; return 1; }
    why="not found"
  fi
  # A chat started now starts without the model: close the current one and
  # let the keeper bring one up.
  settle_chat || { detail="not exactly one chat window: $(describe_windows)"; return 1; }
  key=$(wkey "$(chat_one)")
  wmctrl -i -c "$(key_xid "$key")"
  wait_for 10 new_chat_other_than "$key" || { detail="no chat came back after closing it with Ollama $1: $(describe_windows)"; return 1; }
  sleep 1
  w=$(chat_one) || { detail="not exactly one chat window with Ollama $1: $(describe_windows)"; return 1; }
  key=$(wkey "$w")
  p=$(tui_pid_of "$w") || { detail="no synapse tui under chat $key with Ollama $1"; return 1; }
  n=$(tel_lines)
  chat_say "list the files here" || { detail="could not type into chat $key with Ollama $1: $(describe_windows)"; return 1; }
  local ok=1 s=""
  # The failure must show in the chat: the task ends, and the study log
  # records it as a model failure (propose_error, exit 6 in docs/cli.md), not
  # as a finished task.
  if wait_for 60 task_ended "$n"; then
    outcome=$(tel_field "$n" task_end outcome | head -1)
    case $outcome in
      propose_error | model_unavailable) s="the request ended $outcome in the chat" ;;
      *) ok=0; s="the request ended '$outcome', not a model failure" ;;
    esac
  else
    ok=0
    s="no task_end in the study log within 60 s of the request"
  fi
  sleep 15
  local -a ws
  mapfile -t ws < <(chat_keys)
  if [ ${#ws[@]} -eq 1 ] && [ "${ws[0]}" = "$key" ] && alive "$p"; then
    s+="; chat $key (tui $p) stayed up"
  else
    ok=0
    s+="; the chat did not stay: before $key (tui $p), now ${ws[*]:-none}; $(tel_summary "$n")"
  fi
  mkdir -p "$rc_out"
  (cd "$rc_out" && timeout 120 "$synapse" run "list the files here" < /dev/null > stdout 2> stderr)
  code=$?
  err=$(tr '\n' ' ' < "$rc_out/stderr" | cut -c1-300)
  if [ "$code" -eq 6 ] && grep -qi "$why" "$rc_out/stderr"; then
    s+="; synapse run exited 6: $err"
  else
    ok=0
    s+="; synapse run exited $code (want 6, with '$why'): $err"
  fi
  detail=$s
  [ "$ok" = 1 ]
}

# g. D20's fallback: a chat that fails at once 5 times is given up on, a
# SynapseOS-fallback window opens, and the XFCE desktop and the session stay.
check_g() {
  local stub=/run/session-box/synapse-stub starts=/run/session-box/stub-starts w s1 problems=()
  session_env || { detail="no session"; return 1; }
  s1=$sess_pid
  settle_chat || { detail="not exactly one chat window: $(describe_windows)"; return 1; }
  # The stub covers /usr/bin/synapse by a bind mount, so the installed file is
  # never edited; cleanup unmounts it, and a reboot would too.
  sudo install -d -o "$(id -u)" /run/session-box
  : > "$starts"
  printf '#!/bin/sh\ndate +%%s.%%N >> %s\nexit 1\n' "$starts" | sudo tee "$stub" > /dev/null
  sudo chmod 755 "$stub"
  if ! sudo mount --bind "$stub" "$synapse"; then detail="could not bind the stub over $synapse"; return 1; fi
  stub_mounted=1
  local tp
  w=$(chat_one)
  if ! tp=$(tui_pid_of "$w"); then
    detail="no synapse tui under chat $w to end: $(describe_windows)"
    sudo umount "$synapse" && stub_mounted=0
    return 1
  fi
  kill -9 "$tp"
  fallback_up() { has_window SynapseOS-fallback; }
  wait_for 90 fallback_up || problems+=("no SynapseOS-fallback window within 90 s")
  local n1 n2
  n1=$(wc -l < "$starts")
  sleep 15 # a keeper that had not given up would start the stub again by now
  n2=$(wc -l < "$starts")
  [ "$n1" -eq 5 ] || problems+=("the stub started $n1 times before the fallback, not 5")
  [ "$n2" -eq "$n1" ] || problems+=("the keeper kept restarting after the fallback ($n1, then $n2 starts)")
  local c
  for c in xfdesktop xfce4-panel xfwm4; do newest "$c" > /dev/null || problems+=("$c is not running"); done
  alive "$s1" || problems+=("xfce4-session $s1 ended: the session is over")
  if sudo umount "$synapse"; then stub_mounted=0; else problems+=("could not unmount the stub"); fi
  "$synapse" version > /dev/null 2>&1 || problems+=("$synapse does not run after unmounting the stub")
  detail="stub started $n1 times, then $n2; fallback windows: $(windows_of SynapseOS-fallback | paste -sd ' '); chat windows: $(chat_windows | paste -sd ' '); session $s1 $(alive "$s1" && echo alive)"
  [ ${#problems[@]} -eq 0 ] || { detail="${problems[*]}; $detail"; return 1; }
}

# i. Logging out leaves nothing of the session behind (#180): no process of
# its logind session survives but the session helpers in session_helpers,
# which D-Bus and XFCE leave on their own. Only the old session's processes
# are looked at, so a quick automatic re-login's new chat
# is not counted. "fast" logs out without saving; "save" first turns on
# xfce4-session's SaveOnExit, so the session is saved on the way out.
old_sess_pid=""
save_stamp=$out/logout-save.stamp
# Processes D-Bus and XFCE start for a session that may outlive it by design,
# by /proc/PID/comm, which the kernel cuts at 15 characters.
session_helpers="dbus-daemon dconf-service at-spi-bus-laun at-spi2-registr xfconfd gvfsd gvfsd-fuse gvfsd-metadata gvfsd-trash gvfsd-recent gvfs-udisks2-vo gvfs-mtp-volume gvfs-gphoto2-vo gvfs-afc-volume gvfs-goa-volume"
check_i() { # fast | save
  session_env || { detail="no session to log out of"; return 1; }
  old_sess_pid=$sess_pid
  local old_id=$sess_id p cmd named=() others=() helpers=() note=""
  [ -n "$old_id" ] || { detail="xfce4-session $sess_pid has no XDG_SESSION_ID, so its processes cannot be told apart"; return 1; }
  if [ "$1" = save ]; then
    # The property xfce4-session 4.20 reads (its binary names /general/SaveOnExit,
    # in the xfce4-session channel); -n creates it, since the shipped defaults
    # do not set it.
    xfconf-query -c xfce4-session -p /general/SaveOnExit -n -t bool -s true ||
      { detail="could not set /general/SaveOnExit"; return 1; }
    note="SaveOnExit $(xfconf-query -c xfce4-session -p /general/SaveOnExit); "
    touch "$save_stamp"
    xfce4-session-logout --logout
  else
    xfce4-session-logout --logout --fast
  fi
  wait_for 60 dead "$old_sess_pid" || { detail="${note}xfce4-session $old_sess_pid still running 60 s after logout"; return 1; }
  sleep 5
  for p in $(own_pids); do
    [ "$(proc_env "$p" XDG_SESSION_ID)" = "$old_id" ] || continue
    cmd=$(proc_cmd "$p") || continue
    if [[ $cmd =~ synapseos-session|--class=SynapseOS|(^|/)synapse\ tui ]]; then
      named+=("$p:$cmd")
    elif [[ " $session_helpers " == *" $(proc_comm "$p") "* ]]; then
      helpers+=("$p:$(proc_comm "$p")")
    else
      others+=("$p:$(proc_comm "$p")")
    fi
  done
  # Anything else left fails the check, an app the chat opened included; a
  # helper not yet in session_helpers fails it too, and is added once its
  # survival is shown to be D-Bus's or XFCE's doing, not SynapseOS's.
  detail="${note}logind session $old_id ended; SynapseOS processes left: ${named[*]:-none}; other processes left: ${others[*]:-none}; session helpers left (allowed): ${helpers[*]:-none}"
  [ ${#named[@]} -eq 0 ] && [ ${#others[@]} -eq 0 ]
}

# i, then: the next login brings the chat back. lightdm may show the greeter
# after a logout rather than log in again; then restarting it does.
check_i_relogin() { # fast | save
  local how="lightdm logged in again by itself"
  if ! wait_for 30 session_other_than "${old_sess_pid:-0}"; then
    sudo systemctl restart display-manager.service
    how="lightdm showed no new session within 30 s; restarted it"
  fi
  check_chat_window 180
  local rc=$?
  detail="$how; $detail"
  [ "$1" = save ] || return "$rc"
  # A saved session restores its clients after the session's own start, so a
  # chat terminal restored from the save would show up later than the
  # keeper's: count again once it has had time to.
  sleep 15
  local -a ws
  mapfile -t ws < <(chat_keys)
  [ ${#ws[@]} -eq 1 ] || { rc=1; detail+="; ${#ws[@]} chat windows 15 s later: ${ws[*]}"; }
  # The save itself, or the check proves nothing: xfce4-session writes it
  # under ~/.cache/sessions/xfce4-session-<host>:<display>.
  local saved
  saved=$(find "$HOME/.cache/sessions" -maxdepth 1 -name 'xfce4-session-*' -newer "$save_stamp" 2>/dev/null | head -1)
  if [ -z "$saved" ]; then
    rc=1
    detail+="; no session was saved at the logout (nothing new in ~/.cache/sessions)"
  elif grep -q SynapseOS "$saved"; then
    rc=1
    detail+="; the saved session $saved names the SynapseOS chat"
  else
    detail+="; saved $saved, without the chat"
  fi
  return "$rc"
}

wrapper_ended=0
# j. Reboot. See the header: the job wrapper is ended first, so only
# --after-reboot writes ~/job.exit.
check_j() {
  local p1 p2 note
  printf '%s\n%s\n' "$(cat /proc/sys/kernel/random/boot_id)" "$(date +%s)" > "$marker"
  sudo tee "/etc/systemd/system/$unit" > /dev/null <<EOF
# Written by tools/session-box/run.sh for its reboot check; removed by the run it starts.
[Unit]
Description=SynapseOS session test, after the reboot
ConditionPathExists=$marker

[Service]
Type=exec
User=$(id -un)
WorkingDirectory=$repo
ExecStart=/bin/bash $here/run.sh --after-reboot
StandardOutput=append:$HOME/job.out
StandardError=append:$HOME/job.out
RuntimeMaxSec=1800

[Install]
WantedBy=multi-user.target
EOF
  if ! { sudo systemctl daemon-reload && sudo systemctl enable "$unit" > /dev/null 2>&1; }; then
    detail="could not install $unit"; rm -f "$marker"; return 1
  fi
  # rent.sh runs: bash -c 'timeout …h run.sh > ~/job.out 2>&1; echo $? > ~/job.exit'.
  # Ended here, that bash can write no job.exit when the reboot ends the job.
  p1=$PPID
  p2=$(proc_ppid "$p1")
  if [ "$(proc_comm "$p1")" = timeout ] && [[ $(proc_cmd "$p2") == *job.exit* ]]; then
    kill -9 "$p2"
    wait_for 5 dead "$p2" || { detail="rent.sh's job wrapper $p2 survived kill -9; not rebooting"; sudo systemctl disable "$unit" > /dev/null 2>&1; rm -f "$marker"; return 1; }
    note="ended rent.sh's job wrapper $p2"
    wrapper_ended=1
  else
    note="not under rent.sh's job wrapper; nothing to end"
  fi
  say "$note; rebooting"
  sync
  sudo systemctl reboot
  sleep 300
  detail="the box did not reboot within 5 minutes ($note)"
  sudo systemctl disable "$unit" > /dev/null 2>&1
  rm -f "$marker"
  return 1
}

# Results: any FAIL, or any check that never wrote a row, fails the run.
finish() {
  local name code=0
  for name in "${expected[@]}"; do
    cut -f1 "$results" | grep -qxF "$name" || row "$name" FAIL 0 "never ran"
  done
  grep -q $'\tFAIL\t' "$results" && code=1
  say "results ($([ "$code" = 0 ] && echo all passed || echo FAILED)):"
  column -t -s $'\t' "$results"
  if [ "$mode" = after-reboot ] || [ "$wrapper_ended" = 1 ]; then
    # In place of rent.sh's wrapper, which check j ended before the reboot
    # (or before a reboot that never came).
    echo "$code" > "$HOME/job.exit.tmp" && mv "$HOME/job.exit.tmp" "$HOME/job.exit"
  fi
  exit "$code"
}

# ============================== the run ==============================

if [ "$mode" = after-reboot ]; then
  say "after the reboot: $(git -C "$repo" rev-parse HEAD)"
  read -r old_boot < "$marker" 2>/dev/null || old_boot=""
  t_reboot=$(sed -n 2p "$marker" 2>/dev/null)
  rm -f "$marker"
  sudo systemctl disable "$unit" > /dev/null 2>&1
  sudo rm -f "/etc/systemd/system/$unit"
  sudo systemctl daemon-reload
  boot=$(cat /proc/sys/kernel/random/boot_id)
  secs=$(($(date +%s) - ${t_reboot:-$(date +%s)}))
  if [ -n "$old_boot" ] && [ "$boot" != "$old_boot" ]; then
    row j-reboot PASS "$secs" "booted again (boot id $old_boot, now $boot)"
  else
    row j-reboot FAIL "$secs" "no new boot recorded (boot id before: ${old_boot:-unknown}, now $boot)"
  fi
  check j-session-after-reboot check_a
  check j-chat-after-reboot check_chat_window 180
  finish
fi

say "session-box on $(git -C "$repo" rev-parse HEAD), $(nproc) cpus"
rm -f "$tel" "$marker"
printf 'check\tresult\tseconds\tdetail\n' > "$results"
t0=$SECONDS
# The log is written as this user, on purpose.
# shellcheck disable=SC2024
if sudo bash "$here/setup.sh" > "$out/setup.log" 2>&1; then
  row setup PASS $((SECONDS - t0)) "$(tail -1 "$out/setup.log")"
else
  row setup FAIL $((SECONDS - t0)) "see setup.log: $(tail -3 "$out/setup.log")"
  finish
fi

check a-greeter-and-login check_a
check b-chat-window check_chat_window 180
check c-request-and-undo check_c
check d-open-two-apps check_d
check e-alt-tab check_e
check f-close-wmctrl check_f wmctrl
check f-close-quit-key check_f quit
check f-close-kill9 check_f kill9
check d2-apps-outlive-the-chat check_d2
close_apps
check h-ollama-stopped check_h stopped
check h-model-missing check_h missing
check g-d20-fallback check_g
check i-logout check_i fast
check i-relogin-chat check_i_relogin fast
check i-logout-saved check_i save
check i-relogin-saved-chat check_i_relogin save
check j-reboot check_j
# Reached only when the box did not reboot.
finish
