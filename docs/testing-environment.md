## Overview

This document describes the disposable cloud VM used for the kind of testing the researcher's own 8GB MacBook Air cannot absorb safely: letting SynapseOS run generated shell commands against a real filesystem and a real desktop session, deliberately trying to break it, rather than only exercising it inside the sandboxed oracle (`prototype/internal/oracle`) that ground-truths the corpus. It also happens to be the first environment with a real TTY and a real GUI, which unblocks the manual tests in `prototype/manual-tests/` that have never been run (#200). The box is provisioned and torn down often, snapshotted before a destructive round and rebuilt back to that snapshot after, rather than trusted to keep working indefinitely. The actual provisioning script lives outside this repo — in a separate, general-purpose ops repo, not duplicated here — per this project's own "one fact, one home" rule; this document is what stays reproducible without needing access to that repo. A second, headless box for the slow verification runs is set up and driven entirely from this repo (`tools/verify-box/`): eight shared cores run the gated suite, the composition draws and the round-7 rerun in minutes, for cents.

## Table of Contents

- [Overview](#overview)
- [Why a separate machine](#why-a-separate-machine)
- [What's installed](#whats-installed)
- [How it's reached](#how-its-reached)
- [Resetting between destructive rounds](#resetting-between-destructive-rounds)
- [Fast verification box](#fast-verification-box)
- [Holding a machine](#holding-a-machine)
- [Login session box](#login-session-box)
- [What this unblocks](#what-this-unblocks)

## Why a separate machine

Three reasons, not one:

1. **Risk isolation.** Destructive testing means commands that are *supposed* to be tried against real data loss, including cases designed to find gaps in the recoverability algorithm. That shouldn't share a disk with the actual development environment, git history, or anything else that matters if a test goes further than intended.
2. **RAM.** The development machine is an 8GB 2015 MacBook Air — already tight for Ollama plus a browser plus everything else, before adding a second desktop session on top.
3. **A real TTY and a real GUI.** `prototype/manual-tests/m5-tui-mode.md` and `m6-session-context.md` need an actual terminal a human can type into; the TUI (`docs/interface-modes.md`) needs an actual display. Neither is exercised by the automated test suite or the sandboxed oracle, and until this VM existed, neither had ever actually been run.

## What's installed

Provisioned by `scripts/gui-test.sh` in the `debian-server-baselines` repo (external — see "one fact, one home" in `docs/README.md`; this list is kept current here so the setup stays reproducible without that repo):

- XFCE desktop, Firefox ESR, Chromium
  - `tools/desktop-load/start.sh` (and `stop.sh`, `status.sh`) opens the fixed browser pages and editor the model timings run under; see `docs/experiments.md`, Everyday desktop load. It also needs `mousepad`, which this list does not name; `bash distro/check.sh` says whether it is missing.
- Go, resolved against the current stable release of the same line this project pins in `prototype/go.mod` (its `go` line) — kept in sync by re-reading that file, not duplicated as a version number here
- Ollama with `qwen2.5-coder:3b` pulled — the same model `prototype/setup.md` specifies for local inference
- `bubblewrap` and `build-essential` — the sandbox the effect-analysis resolvers run under (`prototype/internal/effects`), and what anything else under test needs to compile

Nothing on the VM clones this repo or holds a credential for it; that's done by hand, with the researcher's own git credentials, after logging in.

## How it's reached

The VM exposes nothing but SSH (22) to the internet — the same baseline UFW policy every box in `debian-server-baselines` uses. The GUI is VNC, bound to `127.0.0.1:5901` only, reached by tunneling:

```sh
ssh -N -L 5901:localhost:5901 <user>@<server-ip>
```

then pointing a VNC client at `localhost:5901`.

## Resetting between destructive rounds

Hetzner Cloud snapshot/rebuild, not a restore-from-backup dance:

```sh
# before a destructive round
hcloud server create-image <server> --type snapshot --description "pre-test $(date +%F)"

# after, to reset back to it
hcloud server rebuild --image <snapshot-id> <server>
```

Full procedure, including the Cloud Firewall that mirrors UFW, is in `debian-server-baselines/docs/HETZNER-CLOUD.md`.

## Fast verification box

A second, headless, short-lived VM for the slow verification runs: the gated test suite, `make composecheck` on several seeds, and the round-7 recovery check. They start thousands of short sandboxes, are CPU-bound, and are already sharded across every core (`pilot/parallel_rc.py` uses `os.cpu_count()`). The development machine shares its cores with everything else running on it: the laptop had 2 (4 threads, a 2015 Core i5-5350U), and the dev VM that replaced it on 2026-10-31 has 8, shared with other projects' sessions.

**What it is for.** Runs that need no credentials: the corpus, composition, and test verification. It never holds the Claude token, the Gemini login, a Hetzner API token, or any API key. Live agent-study runs stay on the researcher's machine.

**Size.** On 2026-10-20 a shared 8-vCPU, 16 GB server (Hetzner `cpx42`) ran the whole set below in about 2 minutes: the gated suite in 28 s, each 4,000-line composition draw in about 21 s, the round-7 recovery check in 7 s. Peak memory in use was about 1 GB, so 8 GB is ample. Cores set the speed; RAM past that does not. Shared vCPUs did not hold it back. Use Debian 13, to match the development machine, and an amd64 type: `setup.sh` installs the amd64 Go toolchain. Type names, stock and prices change, so check `hcloud server-type list` at creation time. Pay by the hour, and delete the server when the runs are done.

**Access.** The server has no baseline beyond this: it lives for hours, logs in only with an SSH key, and sits behind a Cloud Firewall that accepts SSH from the researcher's current public IP alone, attached at creation so it is never reachable more widely. A hardening baseline is deliberately not applied: its kernel and AppArmor settings would make the box differ from the development machine, and a verdict that differs between them should mean a bug, not a configuration. A home IP can change mid-session; when SSH times out, point the rule at the new address.

```sh
ip=$(curl -s -4 https://api.ipify.org)
printf '[{"direction":"in","protocol":"tcp","port":"22","source_ips":["%s/32"]}]' "$ip" > /tmp/fw.json
hcloud firewall create --name verify-ssh-only --rules-file /tmp/fw.json      # once; later: firewall replace-rules verify-ssh-only --rules-file /tmp/fw.json
hcloud server create --name verify --type cpx42 --location nbg1 --image debian-13 --ssh-key <your key name> --firewall verify-ssh-only
```

**Set-up.** `tools/verify-box/setup.sh` runs as root on the fresh server. It creates the ordinary user `verify` (the sandboxes, and the identity tests that look for the operator's name, must not run as root), installs every apt row of `distro/manifest.tsv` except the desktop and agent-CLI packages, unpacks the checksum-verified Go toolchain, and runs CI's sandbox check:

```sh
scp tools/verify-box/setup.sh root@<server-ip>: && ssh root@<server-ip> bash setup.sh <branch to verify>
```

It ends by printing `sandbox ok` and the commit it checked out. If the sandbox check fails, stop there: every verification below depends on bubblewrap and pasta working. The repository is public, so cloning needs no credentials.

If `~/.ssh/config` shares connections (`ControlMaster`) with a `ControlPath` that names only the host (`%h`), `ssh verify@<server-ip>` silently reuses an open `root@` connection and runs as root. Name the user and port in the path (`~/.ssh/cm-%r@%h:%p`), or pass `-S none`.

**Choosing seeds.** Write the fresh seeds down before running them. The seed that exposed a defect is development data for that defect's fix: it can show the fix applies, but not that the analysis is sound. Use seeds that played no part in finding it. `python3 -c 'import secrets; print(*[secrets.randbelow(9_000_000)+1_000_000 for _ in range(3)])'` draws three.

**Runs.** `tools/verify-box/run.sh` runs, one after another: `SYNAPSE_REQUIRE_SANDBOX=1 make ci` (no silent skips), `make composecheck` on the Makefile's recorded seed and on each fresh seed, `RC_NO_CURATED=1 python3 pilot/parallel_rc.py pilot/corpus7.jsonl pilot/out/recovery7-rerun.txt`, and `go run ./cmd/listpilot pilot/corpus7.jsonl > pilot/out/classifier_out7-rerun.jsonl`. It logs the commit, the machine, each step's exit status and time, and the peak memory to `~/verify.log`, and each step's output to `~/<step>.out`. Start it detached, so a dropped connection does not stop it:

```sh
scp tools/verify-box/run.sh verify@<server-ip>:
ssh verify@<server-ip> 'setsid nohup bash run.sh <seed> <seed> <seed> >/dev/null 2>&1 < /dev/null &'
ssh verify@<server-ip> cat verify.log       # until it says "all done"
```

If the run is cut off (a reboot, a killed process), start it again the same way: it resumes. A step that passed on the same commit is recorded in `~/verify.done` and skipped, and one that failed or was interrupted runs again. A new commit, or `bash run.sh --fresh <seeds>`, starts from the first step, and a second copy started while one runs refuses to start. An exit status other than 0 is read in its `.out` file before anything else is compared.

**Bringing results back.** The outputs land in the git-ignored `pilot/out/` on the server. Copy them, and the logs, to the development machine (`rsync -a verify@<server-ip>:thesis/prototype/pilot/out/ <somewhere>/` and `rsync -a 'verify@<server-ip>:*.out' 'verify@<server-ip>:verify.log' <somewhere>/`). Commit them under new, dated names beside the frozen files, each with a header naming the analyzer commit, and never over them: the committed round-7 result files are the paper's numbers. Compare the decision file with `pilot/classifier_out7.jsonl`, and report every changed decision. A verdict that differs between the laptop and the VM on the same commit is a bug to chase, not noise.

**Teardown.** Delete the server once the outputs are copied (`hcloud server delete verify`). Nothing on it is needed again: the next run starts from a fresh server. The firewall is free and can stay for the next one.

**Renting automatically.** `tools/rent/rent.sh` does all of the above for one job and deletes the server however it ends: done, failed, Ctrl+C or killed. A stopped server is still billed, so deleting is the only way the charge stops.

```sh
bash tools/rent/rent.sh --check                                    # type, price, key; creates nothing
bash tools/rent/rent.sh -- bash tools/layer-box/run.sh qwen2.5-coder:1.5b qwen2.5-coder:3b
```

It checks that the type can be ordered and prints its hourly price, uses the Hetzner key named by `RENT_SSH_KEY`, stopping if this machine does not hold it; without that setting, `recoverability-rent` (a key made only for these boxes and kept without a passphrase, since every box it opens is deleted within hours) where this machine holds it, else `synapse-rent`, its name before 2027-01-01, where it holds that, and otherwise the one key Hetzner knows whose private half is in `~/.ssh`, matched by fingerprint, stopping unless exactly one is (a machine other than the one the default key was made on has its own key under another name), points `verify-ssh-only` at this machine's address, and creates the server labelled `purpose=recoverability-rent`. It copies this checkout with `tools/break-box/push.sh` (cut at 20 minutes), runs `setup.sh --copied` (cut at 45), and refuses to go on unless the box's tree has this checkout's fingerprint. The job runs detached on the box, stopped after `RENT_MAX_HOURS` (default 4). While it runs, the results so far are copied back every 5 minutes, and again before the server is deleted, whatever ended the script; if this machine's public address changes, the firewall is pointed at the new one; the log says why the script stopped (its status, or the signal), and says a server is deleted only when Hetzner answers that it is not found: on 2026-10-27 the laptop's DNS failed, the check failed with it, and the log reported a deletion that had not happened (the sweeper deleted the server 2.5 hours later). This followed a loss on 2026-10-26. The call that started the job backgrounded `cd thesis && setsid …` as a whole, so a subshell kept the SSH session open and the call waited out the job; when the laptop's network dropped 73 minutes into a three-model run, that call failed, the script ended, and the server was deleted with most of the run's results on it. Now only `setsid` is backgrounded and the call returns at once (the old form held a pipe for a 5-second job's full 5 seconds, the new one for none). The copy and set-up limits followed on 2026-10-27, when two copies of the checkout over a failing laptop network crawled for 2.7 hours with both servers billed. A copy taken while the job is still writing can find files gone (rsync status 24); the log says so and the next copy brings the rest. Results come back to the git-ignored `tools/rent/out/<time>/`, and a result that counts is kept in the repository with `python3 tools/rent/keep.py SRC prototype/pilot/live/<date>-<name>` (`experiments.md`, "Measuring the aids"), with `box.txt` recording what ran where: the server type and image, CPU, kernel, Go, the Ollama pin and the versions of the sandbox packages. `RENT_TYPE`, `RENT_LOCATION` and `RENT_FETCH` change the defaults (cpx52, nbg1, `layer-box`). The first run, on 2026-10-25, took 8 minutes for two models on both layers and was billed one started hour.

A run that cannot delete its server, because the laptop slept or the script was killed, leaves a labelled server behind. `tools/rent/sweep.sh` deletes labelled servers older than `RENT_MAX_HOURS`, a held one at its deadline instead ([Holding a machine](#holding-a-machine)), and never touches any other server. `rent.sh` and `hold.sh create` run it before renting; `tools/rent/install-sweeper.sh` installs a systemd user timer that runs it every 30 minutes, and `--remove` takes it out. The timer is pinned to one `hcloud` context, and the installer refuses when there is none or it cannot list servers: on a machine shared with other projects, a session switching the active context would otherwise leave the rental project unswept. The installer takes the context only from `HCLOUD_CONTEXT`, never the active one, so a re-run cannot quietly move it to another project, and checks it in the unit's own environment; a listing proves the token can read, not delete, so it should be a Read & Write token. `rent.sh` and `sweep.sh` then rent and sweep in the context the timer is pinned to (`tools/rent/context.sh`), refusing when `HCLOUD_CONTEXT` names another, since a server rented there would never be swept, and refusing when there is neither. The rental project's context is `recoverability-study`, and the installer warns when lingering is off, since the timer then runs only while someone is logged in. A machine that holds none of the default names and more than one key the provider knows names its own: `RENT_SSH_KEY=NAME bash tools/rent/rent.sh …`. The names of what the tooling makes (the purpose labels, which also start the server names, the sweeper's units and the default key) are in `tools/rent/names.sh`. They were renamed from `synapse-…` on 2027-01-01: the sweeper, `hold.sh` and the key lookup still read the old ones, and the installer removes the old units; `names.sh` says when each old name may be dropped. A sweeper run from a checkout older than the rename does not list the new purposes, so the checkout the timer runs must be current. The timer watches one context, so before it is moved to another, no server may be left in the project it watched. The context's token is kept Read only between rounds and switched to Read & Write in the Console for one: a read-only token lists servers but cannot create or delete them, so `rent.sh` and the sweeper both fail until it is switched.

**Pinned so runs compare.** Ollama is pinned in `distro/ollama-pin` (version and the release archive's SHA-256): `distro/hoard.sh --ollama` fetches that release and refuses an archive that does not match, and `tools/model-box/ollama.sh` refuses to run if the server it started reports another version. Until 2026-10-25 the newest release was fetched, and two runs a day apart ran 0.34.1 and 0.40.11. `tools/layer-box/run.sh` records each model's digest, since a tag can be moved to other weights upstream.

## Holding a machine

A one-job rental ends with its job. Sign-ins and a batch that takes days need a machine that stays: `tools/rent/hold.sh` rents one until a deadline, and the sweeper deletes it then. As of 2026-12-31 only its `--check` has run against the provider, once, and it stopped on the key's name (fixed since: see the key rule above); `create` and every later step are tested only against fakes (`bash tools/rent/test.sh`, passed 2027-01-01).

```sh
bash tools/rent/hold.sh --check --days 7 COMMIT                         # type, price, deadline, cost; creates nothing
bash tools/rent/hold.sh create --days 7 --confirm-cost AMOUNT COMMIT    # AMOUNT is the cost --check printed
bash tools/rent/hold.sh status                                          # held servers, hours left, cost
bash tools/rent/hold.sh extend NAME --days 2 --confirm-cost AMOUNT      # without the flag, prints AMOUNT
bash tools/rent/hold.sh admit NAME                                      # after this machine's address changes
bash tools/rent/hold.sh release NAME                                    # fetch the results, then delete
```

**How it differs from `rent.sh`.** `COMMIT` is a full 40-character commit id. `create` takes the cost as its confirmation, so it needs no terminal. It admits this machine through a firewall of its own, `study-hold-ssh`, and labels the server `purpose=recoverability-hold`, `hold=1` and `hold-until=<Unix seconds>` in the create call itself. The purpose is not `rent.sh`'s `purpose=recoverability-rent`, so that a `sweep.sh` from before holds, in another checkout, never lists a held server and cannot delete it at the ordinary limit. It then runs `tools/agent-study/setup.sh` on the server, `system` as root and `user COMMIT` as `study`, showing the output and keeping it in `tools/rent/out/NAME/setup.log`, and refuses to start while that file is missing from the checkout. A failure or interrupt before the set-up has finished deletes the server; after it the server is left running, and billed, until it is released or its deadline comes. One exception keeps it: `setup.sh user` exits 3 when every step succeeded and only the version table shows a mismatch, and `create` then keeps the server with its notice, says it is not ready, and exits 3. One of the tools cannot be installed at a named version, so deleting for that would have every `create` delete its own server from the day the vendor releases another, and the table is needed to decide what to do. A session that runs `release`, or deletes a held server by hand, has the owner's approval first; the sweeper's timed deletion needs none.

**The deadline.** No server is held more than 14 days from its creation (`HOLD_MAX_DAYS`, `tools/rent/limits.sh`, a constant that no setting raises). The sweeper takes a server with `purpose=recoverability-hold` (or the old `synapse-hold`), or with a `hold` or `hold-until` label, as held and deletes it at the earlier of `hold-until` and that ceiling, never before, `--all` included. A held server whose deadline or creation time cannot be read is overdue and is deleted. Deleting it also deletes whatever was not fetched.

**What has to stay true for the whole hold.**

- The sweeper's timer is installed and running, from a checkout whose `sweep.sh` lists the hold purpose. It is a held server's only dependable guard, so `create` and `extend` refuse otherwise, and `status` prints `NO SWEEPER GUARDS THIS SERVER` with the `install-sweeper.sh` command; that checkout being switched to an older branch is one way to get there. It runs every 30 minutes, so a deletion can come that much after the deadline, and with lingering off it runs only while someone is logged in.
- The rental context's token stays Read & Write until the server is deleted. With a read-only one the sweeper reports the failed deletion in its journal, and the server is still billed.
**The warning.** In the last 6 hours (`HOLD_WARN_HOURS`) the sweeper prints a `WARNING` line, which the timer sends to the journal, and writes it to `tools/rent/out/hold-warnings.txt` in the checkout it runs from. `status` prints the same, and a login as `study` shows the deadline and the hours left. None of these reaches anyone who does not look, and none reaches a phone.

**Release.** It copies `/home/study/thesis/prototype/runs` to `tools/rent/out/NAME/runs` with rsync, then lists both sides by type, size and path, and deletes the server only when rsync succeeded and the listings are equal. Any failure leaves the server, and no flag skips the fetch. A server without rsync cannot be fetched from: `release` says so and prints the command that installs it there. Run it after the batch has finished: what is written after the listing is lost. If the server cannot be reached, `admit` it again; to give up its results, delete it with the `hcloud` command that `release` prints.

**Cost.** The amount shown is the type's hourly net price times the hours held. VAT and any separate charge for the server's address are not in it.

**Not tested on a real server:** everything above. A first hold exercises the commands in `hold.sh`'s header, which is to be amended after it.

## Login session box

`tools/session-box/` tests the SynapseOS login session (`distro/install-session.sh`, issue #180) through a real login, on a rented box, with no one at the screen:

```sh
HCLOUD_CONTEXT=recoverability-study RENT_TYPE=cpx52 RENT_FETCH=session-box bash tools/rent/rent.sh -- bash tools/session-box/run.sh
```

`run.sh` first runs `setup.sh` with sudo. It installs every `runtime:` apt row of `distro/manifest.tsv` and the rows naming `tools/session-box` (the desktop that `verify-box/setup.sh` leaves out, mousepad, and the probe tools xdotool, wmctrl and xprop). It unpacks the pinned Ollama the way `tools/model-box/ollama.sh` does, pulls `qwen2.5-coder:3b`, and serves it as a system `ollama.service`. It then builds synapse, installs the session, turns on the chat's study log through `~/.xsessionrc`, and sets lightdm to log `verify` in to `synapseos` automatically (`/etc/lightdm/lightdm.conf.d/50-session-box.conf`). Hetzner's virtual VGA gives Xorg a real console. Autologin skips the greeter, so check a reads what the greeter would offer from lightdm's own configuration (`lightdm --show-config`) and the session files in its session directories, not from the screen. Whether the greeter itself lists SynapseOS is for a person to confirm on the web console (below), with autologin off. Each check reads the session's real state: the window list, each window's `WM_CLASS`, PID and `_NET_WM_STATE`, `_NET_ACTIVE_WINDOW`, the process tree, files on disk, and the study log. The display and X authority come from the session's `xfce4-session` process.

| Check | What it shows |
|---|---|
| a | lightdm's session directories hold `synapseos.desktop` beside `xfce.desktop`, its combined configuration logs in to `synapseos`, and the logind session holds `synapseos-session` and `xfce4-session`, with `XDG_CURRENT_DESKTOP` exactly `XFCE` and `DESKTOP_SESSION=synapseos` |
| b | exactly one window of class `SynapseOS`, maximized or fullscreen, and active |
| c | a request typed into the chat creates a file in `~`, and `undo`, approved with one `y` once its plan has had time to show, removes it. The study log records the undo only after the answer and nothing records the prompt, so the `y` is timed, not triggered |
| d, d2 | "open mousepad" and "open thunar" each bring a window and the chat's task ends; both windows outlive the 120-second step timeout and three closes of the chat. The open action is issue #182's, so this fails until it lands |
| e | Alt+Tab, tapped and held, makes the chat and both apps active in turn |
| f | closing the chat with `wmctrl -c`, with Ctrl+C at its idle prompt, and with `kill -9` of `synapse tui` each brings exactly one new chat within 5 s. A window is known by its XID and `_NET_WM_PID` together, since X can give the new chat the old one's XID |
| h | with Ollama stopped, then with the model removed, a request typed into the chat ends as a model failure in the study log (`propose_error`), the chat stays up, and `synapse run` exits 6 naming the cause; both are restored |
| g | with `/usr/bin/synapse` covered by a bind-mounted stub that exits 1, the keeper starts it 5 times and stops, a `SynapseOS-fallback` window opens, and xfdesktop, xfce4-panel, xfwm4 and the session stay up; the stub is unmounted |
| i | a logout leaves no process started in the old logind session (by `XDG_SESSION_ID`), and the next login brings exactly one chat back. It runs twice: once with `--fast`, and once saving the session (xfconf `/general/SaveOnExit` in the `xfce4-session` channel), where the saved session under `~/.cache/sessions/` must exist and not name the chat, and 15 s after the re-login there must still be one chat. If lightdm shows the greeter instead of logging in again, it is restarted, and the result says so |
| j | after a reboot, a and b again |

Results land in `~/session-box/results.tsv`, one row per check: name, PASS or FAIL, seconds, detail. They come back to `tools/rent/out/<time>/session-box/` with `run.log`, `setup.log` and `telemetry.jsonl`. A failed check does not stop the later ones. The run exits 1 if any check failed or never ran.

**The reboot under rent.sh.** `rent.sh` runs the job as `bash -c 'timeout …h JOB > ~/job.out 2>&1; echo $? > ~/job.exit'` and polls `~/job.exit` every 30 s, taking any content as the end of the job. A reboot ends that `bash`, and if it ever wrote `job.exit` on the way down, `rent.sh` would fetch the results and delete the server mid-test. So check j first installs `session-box-after-reboot.service`, a one-shot unit that runs only while `~/session-box/reboot.pending` exists. Then it ends the wrapper with `kill -9`, identified as its grandparent whose command line names `job.exit`, and reboots. After the boot, `run.sh --after-reboot` records the reboot by the changed boot ID and removes the unit and the marker. It reruns a and b, appends its output to `~/job.out`, and writes `~/job.exit` itself. `rent.sh`'s failed polls while the box is down only count as missed answers. If the box does not come back, `rent.sh` stops at `RENT_MAX_HOURS` with the results copied before the reboot.

**Watching the screen.** The Hetzner Cloud Console's server page has a Console button that opens the VM's own screen in the browser. `hcloud server request-console <server>` prints a WebSocket VNC URL and password for another client. The server's name is in `rent.log` ("created recoverability-rent-…"). Watching changes nothing, but typing into the console would disturb the checks.

## What this unblocks

- #200 — `m5-tui-mode.md` and `m6-session-context.md` can finally be run by a human, on a real TTY/GUI.
- Live adversarial testing of the safety gate and recoverability algorithm against a real desktop session, beyond what the sandboxed oracle's fixed corpus covers — the kind of open-ended, try-to-break-it testing that found the pronoun-scope bug (#205) in the first place.
