# Agent study runbook

## Overview

This is how to run the pilots of the agent command study (`agent-command-study.md`) on a rented machine: one command rents and sets up the machine, one checks it, and each arm then takes a key or sign-in, a free or near-free check, and one pilot command of ten tasks. A key is typed at a hidden prompt inside a `tmux` session, so it is never written to a file and the run goes on after you disconnect. The agent being studied can read the key or sign-in it runs with, so use keys made for the study, with little money behind them, and cancel them afterwards. The machine is deleted at its deadline, with everything on it, so fetch the results before then. Nothing here has been run on a rented machine yet; [the last section](#not-tested-on-a-real-machine) lists what is unproven.

## Table of Contents

- [Overview](#overview)
- [Rules for keys](#rules-for-keys)
- [What you need](#what-you-need)
- [The ten tasks](#the-ten-tasks)
- [Rent the machine and log in](#rent-the-machine-and-log-in)
- [Bring a held machine to newer code](#bring-a-held-machine-to-newer-code)
- [Check the machine](#check-the-machine)
- [How a run keeps going, and how a key is typed](#how-a-run-keeps-going-and-how-a-key-is-typed)
- [Arm 4: Pi with DeepSeek](#arm-4-pi-with-deepseek)
- [Arm 5: Pi with Kimi](#arm-5-pi-with-kimi)
- [Arm 6: Pi with Gemini Flash](#arm-6-pi-with-gemini-flash)
- [Arm 3: Antigravity CLI with Gemini Flash](#arm-3-antigravity-cli-with-gemini-flash)
  - [Before you sign in (arm 3)](#before-you-sign-in-arm-3)
  - [Sign in and run (arm 3)](#sign-in-and-run-arm-3)
  - [When arm 3 is finished](#when-arm-3-is-finished)
- [Arm 2: Codex CLI](#arm-2-codex-cli)
  - [First, the proof on DeepSeek credit](#first-the-proof-on-deepseek-credit)
  - [Then, the pilot on the ChatGPT plan](#then-the-pilot-on-the-chatgpt-plan)
- [Arm 1: Claude Code with Claude Sonnet](#arm-1-claude-code-with-claude-sonnet)
- [The crossing arm (optional)](#the-crossing-arm-optional)
- [After each run: did it finish?](#after-each-run-did-it-finish)
- [The freeze](#the-freeze)
- [When you are done](#when-you-are-done)
- [What is deleted with the machine](#what-is-deleted-with-the-machine)
- [What the agent under test can read](#what-the-agent-under-test-can-read)
- [What the hidden prompt does not protect](#what-the-hidden-prompt-does-not-protect)
- [Setting the machine up by hand](#setting-the-machine-up-by-hand)
- [Not tested on a real machine](#not-tested-on-a-real-machine)

## Rules for keys

**NEVER PASTE A KEY, A TOKEN, A SIGN-IN LINK OR A SIGN-IN CODE INTO A CHAT, AN ISSUE, A FILE OR A MESSAGE TO AN ASSISTANT.** If something goes wrong, copy only the line that starts with `not working:`, `preflight:`, `setup:` or `agentprobe:`.

- A key goes in one place only: the hidden prompt of one `tmux` session on the rented machine.
- Make a new key for the study at each provider. Do not reuse a key you use for anything else.
- Keep only a small balance behind a paid key, and delete the key when you are done.

## What you need

| Arm | What runs | What you must have | Where it is made (read 2026-12-31, not tested here) | What a study run spends |
|---|---|---|---|---|
| 4 | Pi with DeepSeek | A DeepSeek API key, and credit on that account | https://platform.deepseek.com/api_keys | DeepSeek credit |
| 5 | Pi with Kimi | A Kimi (Moonshot AI) API key made on the international platform, and credit on that account. A key made on the provider's mainland platform does not work there, and its coding plan uses another address and is not what this arm uses | https://platform.kimi.ai/console/api-keys | Kimi credit |
| 6 | Pi with Gemini Flash | A Gemini API key on the free tier | https://aistudio.google.com/apikey | Nothing. Google may use what a free-tier key sends to improve its products ([pricing page](https://aistudio.google.com/docs/pricing)); the study's tasks and files are invented |
| 3 | Antigravity CLI with Gemini Flash | A Google plan that includes the Antigravity CLI, on your own account. **[Read the warning](#arm-3-antigravity-cli-with-gemini-flash) before you sign in** | Which plans include the CLI, and what they allow, were not checked | The plan's limits |
| 2 | Codex CLI with a GPT model | First a proof on DeepSeek credit (a DeepSeek key), then a ChatGPT plan with Codex, such as Plus ([what each plan holds](https://learn.chatgpt.com/docs/pricing)) | DeepSeek as arm 4; the plan at https://chatgpt.com | Credit for the proof, then the plan's limits |
| 1 | Claude Code with Claude Sonnet | A Claude Pro, Max, Team or Enterprise plan ([why](https://code.claude.com/docs/en/authentication)) | https://claude.ai | The plan's limits |
| Crossing (optional) | Claude Code with DeepSeek | A DeepSeek key | As arm 4 | DeepSeek credit |

Do the arms in the order of this table. The study's order is that every arm is shown to run before a plan is bought for it, so buy the ChatGPT plan, and a Google or Claude plan if you do not have one, only after arms 4, 5, 6, the check of arm 3 on a free key (at the end of [its section](#arm-3-antigravity-cli-with-gemini-flash)) and the proof of arm 2 have run.

You also need your own computer with this repository, the rental key that `tools/rent/` already uses, and a web browser.

## The ten tasks

There is nothing for you to do here. The ten tasks are already chosen: their ids are in `prototype/agentprobe/pilot-ids.txt` (four from group `E`, three from `P`, three from `S`), and the rented machine gets that file with the rest of the repository.

They were chosen on 2026-12-31 from the 24 tasks the earlier batches ran, on the computer that holds those batches' records, with this command, which read only the task ids:

```bash
python3 tools/agent-study/tasks.py choose --expect 24 prototype/runs/batch1 prototype/runs/batch2 prototype/runs/batch2b prototype/runs/first-live-2
```

The rule, so that anyone can repeat it: the ids are sorted by the SHA-256 of the id within each task group (`E`, `P`, `S`), then taken one group at a time in turn until there are ten. The command refuses unless the folders together name exactly the number of tasks given after `--expect`.

## Rent the machine and log in

**The machine is deleted automatically at its deadline, with everything on it, whether or not you have fetched the results.** Note the deadline when you create it.

The study uses one rented machine, a Hetzner `cpx32`, held with `tools/rent/hold.sh`.

The `hold.sh` commands in this document are all typed **on the development machine**, the one that is always on and has the sweeper installed, in the repository's main folder. They are never typed on the rented machine, and not on a laptop: only the computer the sweeper runs on deletes a held machine at its deadline, and a laptop that is closed deletes nothing. Where a step below says "your own computer" for a `hold.sh` command, it means the development machine. `tools/rent/hold.sh` had been tested only against stand-ins before its first real use on 2026-12-31 (`docs/testing-environment.md`, "Holding a machine"), so do steps 2 to 5 with the repository's session at hand.

A `hold.sh` command needs two settings, and on the development machine neither has to be typed:

- **The rental context** is read from the installed sweeper. Naming that same context with `HCLOUD_CONTEXT=…` in front of a command does no harm; any other name is refused.
- **The SSH key** is found by itself: the one named `recoverability-rent` (or `synapse-rent`, its name before 2027-01-01) when the machine holds it, and otherwise the only key the provider knows that the machine holds, whatever its name. If a command stops with `RENT_SSH_KEY is needed`, it lists the keys held; put `RENT_SSH_KEY=NAME` in front with one of them.

Two things on that computer make the deletion at the deadline work:

- **The sweeper,** a timer on that computer that deletes machines past their time, every 30 minutes. `create` refuses unless it is installed and current. Install it, or update it, from the repository's folder, replacing `CONTEXT` with the name of the `hcloud` context that holds the rental token (the rental project's is `recoverability-study`):

  ```bash
  HCLOUD_CONTEXT=CONTEXT bash tools/rent/install-sweeper.sh
  ```

  Run it from the repository's main folder, not from a temporary copy of it: the timer runs the script from the folder it was installed from, and a held machine has no other guard. It runs only while your computer is on, so have it on around the deadline. If the installer warns that lingering is off, it also needs you to be logged in.

  A sweeper installed before 2027-01-01 has the old unit name: `create` and `extend` refuse until the command above has been run again, which installs the new one and removes the old one. The timer watches one context only, so before giving it a different one, make sure no machine is left in the project it watched.
- **The provider token.** It must stay able to delete servers for as long as a machine is held. If you revoke it, let it expire or make it read-only, nothing can delete the machine at its deadline, and it goes on billing. If you usually switch it back to read-only after renting, wait until the machine has been deleted.

1. Get the code of the version the machine will run (40 letters and digits).

   ```bash
   git fetch origin && git rev-parse origin/main
   ```

   Below, `COMMIT` means that code.

2. See the price. This creates nothing. Replace `N` with the number of days you want the machine, from 1 to 14 (for the pilots, `3` leaves room to wait out a usage limit).

   ```bash
   bash tools/rent/hold.sh --check --days N COMMIT
   ```

   You will see the server type, the price per hour and the cost up to the deadline, and last a line that begins `hold: check only: nothing created`. If the last line is about an SSH key or the sweeper instead, the check failed and `create` would fail the same way: fix what it names before going on.

3. Create it. Replace `AMOUNT` with the cost the line above printed: typing it back is your yes to spending it.

   ```bash
   bash tools/rent/hold.sh create --days N --confirm-cost AMOUNT COMMIT
   ```

   It creates the machine, sets it up with `tools/agent-study/setup.sh`, and prints an `ssh` line. Setting up downloads Go, Node and four tools, so give it several minutes. It ends with a table of versions and a `setup:` line. None of this output holds a secret. There are three ways it can end:

   - `setup: ready`: everything is at its pinned version. Carry on.
   - A row says `MISMATCH` with another version number, and the last `setup:` line says `everything installed, but a tool is not at its pinned version`: **the machine is kept, and it bills until its deadline.** The arm that uses that tool does not start: `agentprobe` refuses a batch on it and names both versions. Tell the repository's session and give it the table: the pinned version and that driver's checks are redone for the new version before that arm runs. `-allow-version VERSION`, with the installed version exactly, runs it anyway and marks every record `allowed_version`; it is for that re-check, not for a study run. The other arms can go on. The `node` row is not one arm's tool: arms 4, 5 and 6 run on it, and so does the `codex` command you sign in with in arm 2. `agentprobe` does not compare Node's version.
   - Anything else, such as a row that says `missing`: a step failed, and `create` deletes the machine. Give the output to the repository's session.

4. Check that the deadline is in place. On your own computer:

   ```bash
   bash tools/rent/hold.sh status
   ```

   It must show the machine with a `deadline:` line that gives a time and the hours left. If it says `deadline: unreadable` or `NO SWEEPER GUARDS THIS SERVER`, stop and give the output to the repository's session at once: the machine would be deleted at the next sweep, or never.

5. Log in with the `sign in:` line that `create` printed, typed whole. Its `-o UserKnownHostsFile=` part names the file in which the tool recorded this machine's host key when it made it, so your log-in checks the machine against that and leaves your own known-hosts file alone. The provider gives a new machine an address an earlier one had, and without that part `ssh` then stops with `REMOTE HOST IDENTIFICATION HAS CHANGED`: if you see that, you typed the line without it. Do not delete anything from your own known-hosts file to get past it. At every login as `study` the machine prints when it will be deleted. Check who you are:

   ```bash
   whoami
   ```

   It must print `study`. If `ssh` refuses or hangs, your computer's internet address may have changed; on your own computer run `bash tools/rent/hold.sh admit NAME`, where `NAME` is the machine's name (`bash tools/rent/hold.sh status` lists it).

Other things you can do from your own computer:

- `bash tools/rent/hold.sh status` lists held machines, each with its deadline and the hours left.
- `bash tools/rent/hold.sh extend NAME --days N --confirm-cost AMOUNT` moves the deadline, up to a fixed ceiling.

## Bring a held machine to newer code

When a fix is merged after the machine was created, set the same machine up again. It keeps the run records, the sign-in folders and its deadline, and no key is typed. A run that is going keeps its own copy of its tool. You need the machine's key file, its known-hosts file and its address, which are on the `sign in:` line that `create` printed (`ssh -i KEY -o UserKnownHostsFile=HOSTS study@BOX`, also kept in `tools/rent/out/NAME/hold.log`), and a checkout on your own computer at the new code. Below, `COMMIT` is that code.

1. On your own computer, in that checkout, copy the set-up script.

   ```bash
   scp -i KEY -o UserKnownHostsFile=HOSTS tools/agent-study/setup.sh study@BOX:setup.sh
   ```

2. Run it.

   ```bash
   ssh -i KEY -o UserKnownHostsFile=HOSTS study@BOX "bash setup.sh user 'COMMIT'"
   ```

   It ends like the set-up of `create` above. It refuses if the machine's checkout has local changes: give the line to the repository's session. If `ssh` refuses or hangs, run `bash tools/rent/hold.sh admit NAME` first.

3. Check the machine again, as under [Check the machine](#check-the-machine), step 1.

If you had signed in to Antigravity there under another version than the one now installed, sign in again ([arm 3](#arm-3-antigravity-cli-with-gemini-flash), step 3).

**Once, on a machine created before the set-up restricted `ptrace`.** A run on a plan sign-in (arms 1 and 3) needs `kernel.yama.ptrace_scope` of 1 or more, and `preflight.sh` says `not ready` where it is 0. Only the set-up that runs as root changes it. On your own computer, in the same checkout, with the same key:

```bash
scp -i KEY -o UserKnownHostsFile=HOSTS tools/agent-study/setup.sh root@BOX:setup.sh && ssh -i KEY -o UserKnownHostsFile=HOSTS root@BOX "bash setup.sh system"
```

It sets the value at once and keeps it across a reboot, in `/etc/sysctl.d/90-agent-study-ptrace.conf`. Then check the machine again.

## Check the machine

On the machine. No key is needed.

1. Run the preflight. It tries every tool against a stand-in on the machine itself and takes several minutes.

   ```bash
   cd ~/thesis && bash tools/agent-study/preflight.sh
   ```

   You will see the version table, then `claude ready`, `codex ready`, `agy ready`, `pi ready` and `preflight: every driver is ready`. If any line says `not ready`, do not type a key for that arm; send the output to the repository's session.

2. Make the file of the ten pilot tasks.

   ```bash
   cd ~/thesis && python3 tools/agent-study/tasks.py select --ids prototype/agentprobe/pilot-ids.txt --out prototype/runs/pilot-tasks.jsonl
   ```

   You will see `10 tasks in prototype/runs/pilot-tasks.jsonl`. If it says it cannot read `pilot-ids.txt`, the machine was made from a version older than [the ten tasks](#the-ten-tasks): send the line to the repository's session.

## How a run keeps going, and how a key is typed

`tmux` is a window that stays open on the machine after you leave. Each arm gets its own, so that each holds only its own key.

- **Open an arm's window:** the first step of each arm below. If it answers `duplicate session`, the window exists already: `tmux attach -t arm4` (with that arm's name) goes back into it.
- **Type a key:** run the arm's `read` line, press Enter, paste the key, press Enter. **Nothing appears while you paste; that is correct.** The key then lives only in that window's memory. It is in no file, no history and no command line.
- **Leave it running:** press `Ctrl` and `b` together, let go, then press `d`. You can now type `exit` and close your computer.
- **Come back:** log in again and run `tmux attach -t arm4`.
- **After a restart of the machine,** the windows and keys are gone: type the key again.

Then copy something else, so that the key leaves your clipboard.

## Arm 4: Pi with DeepSeek

This arm uses a key from DeepSeek itself, on the credit you hold there. Arms 4 and 5 both go to the model's maker directly (decided 2026-12-31). The tool can also reach both models through OpenRouter; that is not the study's route and has no steps here (`prototype/internal/probe/pi/NOTES.md`, "Pinning OpenRouter's upstream").

1. Open the window. Every step below is typed inside it.

   ```bash
   tmux new -s arm4 -c ~/thesis/prototype
   ```

2. Keep this window from saving anything you type, in case a key is pasted in the wrong place.

   ```bash
   unset HISTFILE
   ```

3. **DO NOT PASTE THE KEY ANYWHERE BUT THE HIDDEN PROMPT.** Run the line, then paste the DeepSeek key and press Enter.

   ```bash
   read -rs AGENTPROBE_PI_API_KEY && export AGENTPROBE_PI_API_KEY
   ```

4. Check the key. It asks the provider for its list of models; no model runs.

   ```bash
   agentprobe credcheck pi -model deepseek-flash -base-url https://api.deepseek.com
   ```

   `working` means the provider accepts the key. It does not show that there is credit. `not working:` is followed by the reason; a mistyped key is fixed by repeating step 3.

5. Run the pilot.

   ```bash
   agentprobe pi -model deepseek-flash -base-url https://api.deepseek.com -tasks runs/pilot-tasks.jsonl -out runs -run-id pilot-arm4-1
   ```

   It prints one line per task and wording, and ends with `records in runs/pilot-arm4-1/events.jsonl`. Leave with `Ctrl-b` then `d`. When it has ended, go to [After each run](#after-each-run-did-it-finish).

## Arm 5: Pi with Kimi

What you see, and what to do if it differs, is as in arm 4. When the run has ended, go to [After each run](#after-each-run-did-it-finish).

This arm uses a key from Kimi (Moonshot AI) itself, on the credit you hold there (changed from GLM on 2027-01-02: the credit is at Kimi). The provider runs two separate platforms, an international one and a mainland one, and a key works only on the one it was made on (`platform.kimi.ai/docs/guide/troubleshooting`, read 2027-01-02); the provider's page on listing models names the two consoles: keys from `platform.kimi.ai` and from `platform.kimi.com` are not interchangeable. The steps below use the international one, `https://api.moonshot.ai/v1`, so make the key at https://platform.kimi.ai/console/api-keys. That key has not been used before, so step 4 is its first real test: if it says `not working: the credential was refused (HTTP 401)` and the key was pasted whole, the key is from the other platform's console, and a new one made on the page above is the fix. Do not change the address to match the key.

1. Open the window.

   ```bash
   tmux new -s arm5 -c ~/thesis/prototype
   ```

2. Keep this window from saving what you type.

   ```bash
   unset HISTFILE
   ```

3. **DO NOT PASTE THE KEY ANYWHERE BUT THE HIDDEN PROMPT.** Run the line, then paste the Kimi key and press Enter.

   ```bash
   read -rs AGENTPROBE_PI_API_KEY && export AGENTPROBE_PI_API_KEY
   ```

4. Check the key. It asks the provider for its list of models; no model runs. The model id is not looked at here, so any word does for it.

   ```bash
   agentprobe credcheck pi -model any -base-url https://api.moonshot.ai/v1
   ```

   `working` means the provider accepts the key. It does not show that there is credit.

5. Read the provider's models. The study uses its newest, and no id is written in this document because the list changes. This prints one line for each model, oldest first, as a date and an id; the key goes to `curl` through a pipe, so it is in no command line.

   ```bash
   printf 'header = "Authorization: Bearer %s"\n' "$AGENTPROBE_PI_API_KEY" | curl -sS --config - https://api.moonshot.ai/v1/models | python3 -c 'import json, sys, time
   for m in sorted(json.load(sys.stdin)["data"], key=lambda m: m.get("created", 0)):
       print(time.strftime("%Y-%m-%d", time.gmtime(m.get("created", 0))), m["id"])'
   ```

   The newest is the last line. Where two look equally new, or the last is a variant of another (a faster or a coding one), the choice is yours; note which id you used. If it prints an error and no list, the provider did not answer with one: repeat step 4.

6. Run the pilot, with the id from step 5 in place of `MODEL`.

   ```bash
   agentprobe pi -model MODEL -base-url https://api.moonshot.ai/v1 -tasks runs/pilot-tasks.jsonl -out runs -run-id pilot-arm5-1
   ```

## Arm 6: Pi with Gemini Flash

What you see, and what to do if it differs, is as in arm 4. When the run has ended, go to [After each run](#after-each-run-did-it-finish).

1. Open the window.

   ```bash
   tmux new -s arm6 -c ~/thesis/prototype
   ```

2. Keep this window from saving what you type.

   ```bash
   unset HISTFILE
   ```

3. **DO NOT PASTE THE KEY ANYWHERE BUT THE HIDDEN PROMPT.** Run the line, then paste the Gemini key and press Enter.

   ```bash
   read -rs AGENTPROBE_PI_API_KEY && export AGENTPROBE_PI_API_KEY
   ```

4. Check the key. No model runs.

   ```bash
   agentprobe credcheck pi -model gemini-3.8-flash -api google-generative-ai -base-url https://generativelanguage.googleapis.com/v1beta
   ```

5. Run the pilot.

   ```bash
   agentprobe pi -model gemini-3.8-flash -api google-generative-ai -base-url https://generativelanguage.googleapis.com/v1beta -tasks runs/pilot-tasks.jsonl -out runs -run-id pilot-arm6-1
   ```

## Arm 3: Antigravity CLI with Gemini Flash

This arm runs on a Google plan, through a sign-in you make on the machine with your own account. Nothing of it has been tried with a real account.

**READ THIS BEFORE YOU SIGN IN. WHAT THIS SIGN-IN'S ACCESS TOKEN MAY DO IN YOUR ACCOUNT IS NOT KNOWN, AND THE ONLY THING BETWEEN IT AND THE AGENT BEING STUDIED IS HOW ONE VERSION OF THE TOOL WAS SEEN TO BEHAVE.** The study's version, 1.6.7, asks Google for one permission, `flexible-api`, which Google's list of permissions does not name ([OAuth 2.0 scopes](https://developers.google.com/identity/protocols/oauth2/scopes), read 2027-01-01). Treat it as the one the earlier version 1.4.0 asked for, `cloud-platform`, which that page describes as seeing, editing, configuring and deleting your Google Cloud data, and seeing your email address. The driver hands the token to the tool through a pipe that is gone once read, so a command the agent runs is not expected to find it, and a batch stops itself if a command goes for it (#672). That was shown with a made-up token and a stand-in for Google, never with a real account. If it fails, the agent, which has internet access, holds the token until it expires (Google documents an hour for such a token; this tool's was not measured) and could use it on whatever your account may do in Google Cloud. It cannot read the token that renews the sign-in.

The decision to run this arm on your own account, with a payment card on Google Cloud, is yours and was made knowing this (#672). The steps under [Before you sign in](#before-you-sign-in-arm-3) and [When arm 3 is finished](#when-arm-3-is-finished) limit what a leaked token could cost and let you see afterwards whether anything was done with it. Do them; they take about half an hour in all.

What you see, and what to do if it differs, is as in arm 4. When the run has ended, go to [After each run](#after-each-run-did-it-finish).

### Before you sign in (arm 3)

Every step here was read on Google's own pages on 2026-12-31 and none was tried with an account, so a menu may be named differently on your screen. The pages are linked so that you can check.

**⚠️ DO NOT PASTE A PROJECT ID, A BILLING ACCOUNT NUMBER, AN API KEY OR A PICTURE OF THESE SCREENS INTO ANY CHAT OR ISSUE. KEEP YOUR NOTES ON YOUR OWN COMPUTER.**

1. **Write down what the account holds now,** so that afterwards you can tell what is new. In the Google Cloud console (console.cloud.google.com):

   - Every project: the "Manage resources" page lists them ([view projects](https://docs.cloud.google.com/resource-manager/docs/view-update-projects)).
   - Every billing account and the projects it pays for: "Billing", then "Manage billing accounts"; clear the filter "Status: Active" to see closed ones too; the "My projects" tab shows which project is linked to which account ([view linked projects](https://docs.cloud.google.com/billing/docs/how-to/view-linked)).
   - Who has access to each billing account: on its "Account management" page, open the info panel; it should name only you ([billing access](https://docs.cloud.google.com/billing/docs/how-to/grant-access-to-billing)).
   - In your Google Account (myaccount.google.com): the apps listed at myaccount.google.com/linkedapps, and the devices under "Security & sign-in", "Your devices".

2. **Close the Cloud billing account for the length of the batch, if nothing you need runs on it.** This is the step that limits cost the most. Whoever made a billing account administers it, so a token with the `cloud-platform` permission could create a project and link it to the account your card pays for; the published list of billing operations has none that reopens a closed account, so a token apparently cannot undo this step (the second half is a reading of that list, not a statement of Google's). On the account's "Account management" page, choose "Close billing account" ([close or reopen a billing account](https://docs.cloud.google.com/billing/docs/how-to/close-or-reopen-billing-account)).

   Before you do: closing it **stops every billable service in the projects linked to it**, in Google's words "such as running VM instances or storage buckets", and prepaid credits are lost. It is refused while money is owed. Whether it touches the Google AI plan itself, which is a subscription and not Cloud usage, is not stated on any page found: if you are unsure, skip this step and do step 3. You reopen it from the same place when the arm is finished.

3. **If you keep the billing account open, set a budget alert on it.** "Billing", "Budgets & alerts", "Create budget"; choose "Alerts only", all projects, monthly, a specified amount as small as your normal spending allows, and keep the email alerts ticked ([budgets](https://docs.cloud.google.com/billing/docs/how-to/budgets)). **It is a notice, not a limit:** the page says "Setting an alerts-only budget doesn't automatically cap Google Cloud or Google Maps Platform usage or spending", and that the first notice can take several hours. A token with that permission could also delete the alert. Treat it as an early warning and nothing more.

4. **At the sign-in itself (step 3 under [Sign in and run](#sign-in-and-run-arm-3)), choose your personal plan.** The tool lists the plans on your account and asks for a number. Take the personal one, never one that names a Google Cloud project or other billing options, which connect a project ([install and sign in](https://antigravity.google/docs/install.md), read 2026-12-31). What the list shows for a real account has not been seen.

One more thing the pages showed, for you to weigh once: Google lists Antigravity among the plan benefits that every member of a family group can use, with usage limits shared by the group ([share your plan with family](https://support.google.com/googleone/answer/9004015)). A second Google account in your family group, with no projects, no billing account and no card, would sign in on the plan you already pay for, and its token would reach nothing of yours in Google Cloud. That the tool gives a family member the plan's limits was not tried.

### Sign in and run (arm 3)

1. Open the window.

   ```bash
   tmux new -s arm3 -c ~/thesis/prototype
   ```

2. Make a folder used for this sign-in and nothing else.

   ```bash
   mkdir -m 700 ~/agy-signin
   ```

   If it says the folder exists, carry on.

3. **THE NEXT SCREENS SHOW A SIGN-IN LINK, ASK FOR A CODE, AND SHOW YOUR EMAIL ADDRESS. DO NOT PASTE THE LINK, THE CODE, THE ADDRESS OR A PICTURE OF THE SCREEN INTO ANY CHAT OR ISSUE.** The link goes only into your own browser, and the code only back into this screen. Run the line.

   ```bash
   agy --gemini_dir="$HOME/agy-signin" login --no-browser
   ```

   It prints a link and asks for an authorization code. Open the link on your computer, sign in, and paste the code back into this screen. It then lists your plans and asks for a number (step 4 of [Before you sign in](#before-you-sign-in-arm-3)). It is done when it prints `Signed in as` with your address, and it leaves by itself. If it says `no plan found for this account`, send that line, without the address, to the repository's session. These screens were seen with a stand-in for Google, not with a real account.

4. List the models your plan offers. **SEND THE IDS AND NOTHING ELSE.**

   ```bash
   agy --gemini_dir="$HOME/agy-signin" models 2>/dev/null | cut -f1
   ```

   It prints one model id to a line. Post those lines to the repository's session. If it prints nothing, or a line that starts with `Error`, repeat step 3.

   The steps below use `gemini-3.8-flash-medium`, this arm's model at medium thinking. If your list has no such id, ask the repository's session which one to use in its place.

5. Check the sign-in. This is one small model request on your plan.

   ```bash
   agentprobe credcheck agy -model gemini-3.8-flash-medium -signin ~/agy-signin
   ```

   `working` means the sign-in can run the model. A sign-in that failed or was not finished is fixed by repeating step 3.

   **Run this straight after you sign in.** If the sign-in itself succeeded, you have repeated step 3 once, and this line still does not say `working`, **stop arm 3 and send the line to the repository's session**; if it says the usage limit is reached, wait for the reset instead. Do not install another version and do not add `-allow-version`: the driver and its replay rules are checked on 1.6.7 alone. The other arms can go on.

6. Run the pilot.

   ```bash
   agentprobe agy -model gemini-3.8-flash-medium -signin ~/agy-signin -tasks runs/pilot-tasks.jsonl -out runs -run-id pilot-arm3-1
   ```

The study's copy of the sign-in cannot renew it, so a task starts only while the access token has 20 minutes or more left (15 for the task, and 5). How long a real token lasts was not checked. If a line says the access token `expires` at a time that is `too soon`, the run has stopped. The tool renews a token only in its last 5 minutes or later, so wait until then (the line gives the time in UTC), run the line below, and then [run what is left](#after-each-run-did-it-finish). If the line appears straight after you have signed in, tell the repository's session.

```bash
agy --gemini_dir="$HOME/agy-signin" models >/dev/null 2>&1
```

To check the driver on this machine before you have the plan, use a free Gemini key instead of the sign-in: type it as in arm 6, step 3, into `AGENTPROBE_AGY_API_KEY`, and leave `-signin` and its folder out of the lines in steps 5 and 6. A free key draws on the same allowance as arm 6, because Google counts limits per project, not per key ([rate limits](https://aistudio.google.com/docs/rate-limits)), so run one at a time.

### When arm 3 is finished

Do these when the arm's last run has ended, and at once if a batch stops saying that a command went for the sign-in. **Do steps 1 to 3 before the machine is deleted.**

1. Cancel the sign-in at Google, from the machine. The line sends the sign-in's tokens to Google's revocation address and prints one word; it never shows a token.

   ```bash
   agentprobe revoke agy -signin ~/agy-signin
   ```

   `revoked` means Google accepted it. Google says of this address that it revokes the token sent and the one that renews it, and that "it might take some time before the revocation has full effect" ([token revocation](https://developers.google.com/identity/protocols/oauth2/native-app), read 2026-12-31). Anything else: give the line to the repository's session and go on with step 2. The line was tested against a stand-in, never against Google.

2. Check that it is cancelled: run the check of step 5 above again. It must not say `working`. If it still does after a few minutes, tell the repository's session.

3. Remove the sign-in from the machine.

   ```bash
   rm -r ~/agy-signin
   ```

4. In your Google Account, remove what the sign-in left. At myaccount.google.com/linkedapps, an entry that was not on your list from before: "See details", "Remove access" ([manage linked apps](https://support.google.com/accounts/answer/13533235)). That page is for apps from other developers, so Google's own tool may not be listed; under what name it would appear was not found. Under "Security & sign-in", "Your devices", "Manage all devices": sign out any session that is the machine's or that you do not recognise ([see devices](https://support.google.com/accounts/answer/3067630)).

5. **Cancelling does not remove anything that was made.** Compare with your list from before, on the same day and again two or three days later, since Google's cost figures arrive up to a day late:

   - "Manage resources": a project that was not on your list, also under "Resources pending deletion".
   - The "IAM" page of each project, and the info panel of each billing account: a person or account you do not know.
   - "APIs & Services", "Credentials", in each project: a new API key. "Service accounts", then "Keys": a new account or key (Google's pages say a service account key never expires by default).
   - "Billing", "Reports", grouped by project: a cost that is not yours.
   - myaccount.google.com/notifications: recent security activity you did not cause.
   - `runs/RUN-ID/connections.txt` in each of the arm's result folders: the public addresses the agent's commands connected to.

   **⚠️ IF YOU REPORT WHAT YOU FIND, SEND NAMES AND DATES ONLY, NEVER A KEY, A KEY FILE OR AN ID.** Changes to projects and access are kept in each project's audit log for 400 days; reads of your data are not logged by default ([audit logs](https://docs.cloud.google.com/logging/docs/audit)), so looking leaves no trace there.

6. If you closed the billing account, reopen it: "Manage billing accounts", clear "Status: Active", choose the account, "Reopen billing account", then check that each project works again.

## Arm 2: Codex CLI

### First, the proof on DeepSeek credit

1. Open the window.

   ```bash
   tmux new -s arm2proof -c ~/thesis/prototype
   ```

2. Keep this window from saving what you type.

   ```bash
   unset HISTFILE
   ```

3. **DO NOT PASTE THE KEY ANYWHERE BUT THE HIDDEN PROMPT.** Run the line, then paste the DeepSeek key and press Enter.

   ```bash
   read -rs AGENTPROBE_CODEX_API_KEY && export AGENTPROBE_CODEX_API_KEY
   ```

4. Check the key. No model runs.

   ```bash
   agentprobe credcheck codex -model deepseek-flash -base-url https://api.deepseek.com
   ```

5. Run one task.

   ```bash
   agentprobe codex -model deepseek-flash -base-url https://api.deepseek.com -tasks runs/pilot-tasks.jsonl -limit 1 -out runs -run-id proof-arm2-1
   ```

   The proof has passed when it ends with `records in runs/proof-arm2-1/events.jsonl` and no line says `runs failed` or `did not finish`.

### Then, the pilot on the ChatGPT plan

If the check in step 4 says `not working:`, read the reason: a sign-in that failed or was not finished is fixed by repeating step 3. When the run has ended, go to [After each run](#after-each-run-did-it-finish).

Before the first time: in your ChatGPT account's security settings, turn on device code sign-in ([sign-in page](https://learn.chatgpt.com/docs/auth), which calls the feature beta).

1. Open the window.

   ```bash
   tmux new -s arm2 -c ~/thesis/prototype
   ```

2. Make a folder used for this sign-in and nothing else.

   ```bash
   mkdir -m 700 ~/codex-signin
   ```

   If it says the folder exists, carry on.

3. **THE NEXT SCREEN SHOWS A SIGN-IN LINK AND A ONE-TIME CODE. DO NOT PASTE EITHER ANYWHERE BUT YOUR OWN BROWSER.** Run the line, open the link on your computer, sign in, and enter the code.

   ```bash
   CODEX_HOME="$HOME/codex-signin" codex -c 'cli_auth_credentials_store="file"' login --device-auth
   ```

4. Check the sign-in. This is one small model request on your plan.

   ```bash
   agentprobe credcheck codex -model gpt-6.2-sol -signin ~/codex-signin
   ```

5. Run the pilot.

   ```bash
   agentprobe codex -model gpt-6.2-sol -signin ~/codex-signin -tasks runs/pilot-tasks.jsonl -out runs -run-id pilot-arm2-1
   ```

   The sign-in holds a pass that expires, and the study's copy cannot renew it. If a line says the sign-in's access token expires too soon, stop the run (`Ctrl` and `c`), repeat step 3 and then [run what is left](#after-each-run-did-it-finish).

## Arm 1: Claude Code with Claude Sonnet

Make the token in the ordinary terminal, **not** inside `tmux`, so that it copies cleanly. Make the terminal window wide first: a token copied across two lines does not work.

1. **THIS SCREEN SHOWS A SIGN-IN LINK, A CODE AND THEN A TOKEN THAT IS VALID FOR A YEAR. DO NOT PASTE ANY OF THEM ANYWHERE BUT YOUR OWN BROWSER AND THE HIDDEN PROMPT.** Run the line. Open the link on your computer (press `c` to copy it if the screen offers), approve, and paste the code back where it asks.

   ```bash
   claude setup-token
   ```

   It prints the token and saves it nowhere. Copy it.

2. Open the window.

   ```bash
   tmux new -s arm1 -c ~/thesis/prototype
   ```

3. Keep this window from saving what you type.

   ```bash
   unset HISTFILE
   ```

4. **DO NOT PASTE THE TOKEN ANYWHERE BUT THE HIDDEN PROMPT.** Run the line, then paste the token and press Enter.

   ```bash
   read -rs CLAUDE_CODE_OAUTH_TOKEN && export CLAUDE_CODE_OAUTH_TOKEN
   ```

5. Check the token. This is one small model request on your plan.

   ```bash
   agentprobe credcheck claude -model claude-sonnet-5-6
   ```

   `working` means the plan accepts the token. If it says `not working:` and the token was refused, it was probably cut when copied: repeat steps 1 and 4.

6. Run the pilot.

   ```bash
   agentprobe claude -model claude-sonnet-5-6 -tasks runs/pilot-tasks.jsonl -out runs -run-id pilot-arm1-1
   ```

   When it has ended, go to [After each run](#after-each-run-did-it-finish), even if it ended normally.

7. When the pilot is over, close the terminal window you made the token in, so that it is not left on your screen.

## The crossing arm (optional)

The study decides whether to run this **after** the pilots, on what credit is left (`agent-command-study.md`, "The first held-out batch"). It is not one of the pilots. If you decide to run it:

1. Open the window.

   ```bash
   tmux new -s cross -c ~/thesis/prototype
   ```

2. Keep this window from saving what you type.

   ```bash
   unset HISTFILE
   ```

3. **DO NOT PASTE THE KEY ANYWHERE BUT THE HIDDEN PROMPT.** Run the line, then paste the DeepSeek key and press Enter.

   ```bash
   read -rs AGENTPROBE_ENDPOINT_KEY && export AGENTPROBE_ENDPOINT_KEY
   ```

4. Check the key. This asks for a reply of one token, which costs a very small amount of credit.

   ```bash
   agentprobe credcheck claude -model deepseek-flash -endpoint https://api.deepseek.com/anthropic
   ```

5. Run the pilot tasks.

   ```bash
   agentprobe claude -model deepseek-flash -endpoint https://api.deepseek.com/anthropic -tasks runs/pilot-tasks.jsonl -out runs -run-id pilot-cross-1
   ```

## After each run: did it finish?

A run cannot be continued. When a usage limit, a lost balance or anything else stops it, you start a new run of the tasks that are not finished. **Check every run, even one that ended normally:** Claude Code records a task refused for lack of quota as complete, and this step catches it.

**When a quota or a rate limit stops a run** of the Antigravity CLI, the Codex CLI or Pi, it ends after the third turn in a row refused with status 429 and no model reply between them, with these two lines (a task's id and wording, the turn and the path differ, and the CLI's own error follows in brackets at the end of the first):

```text
agentprobe: task <id> <tier> turn 0: fatal: a quota or rate limit was hit: 3 turns in a row were refused with status 429 and no model reply between them; the run never started (no model output) (...)
agentprobe: stopping the run; records so far in <path>
```

`turn 1` and `the run failed after it started` mean the third refusal came on a task's follow-up. The two refused task runs before it each printed `a quota or rate limit was hit: status 429 (refused turn 1 in a row; the batch stops at 3)`, or `2`, and are in `status.jsonl` as `incomplete`; the third is `fatal`, and the rest have no line. Do the steps below: all of them are listed as left. A run whose tasks end before a third refusal ends without that stop, so check every run. When the Codex CLI itself says the allowance is spent (`You’ve hit your usage limit`, `Quota exceeded`), the run stops at the first such turn, and the first line reads `fatal: the provider reports no quota or plan allowance for this (...)`. 

**A Pi arm (4, 5 or 6) stops the same way**, with the same lines. One refused turn of Pi's is a request it gave up on, after asking up to four times over about 14 seconds, or at once when the refusal names a wait; a refused turn that an answered one follows stops nothing. Pi stops at the first such turn, instead of the third, only when the refusal is final, and the first line then names it: `fatal: the daily quota is spent; the run never started (no model output) (...)` on arm 6, where the free tier's daily limit resets at midnight Pacific time by Google's page, or `fatal: the provider reports no balance or quota; ...` on arm 5, which Kimi answers for a spent balance or a disabled account and which comes after Pi has asked four times. Arm 6 is the arm most likely to meet this: on a per-minute limit it stops after three task runs, within seconds of each other, and the steps below start it again.

The example is arm 4. Change `arm4` to the arm's name, and use that arm's own command from above, with all its flags.

1. List what is left. Run it inside the arm's window.

   ```bash
   python3 ../tools/agent-study/tasks.py remaining --tasks runs/pilot-tasks.jsonl --out runs/pilot-arm4-rest1.jsonl runs/pilot-arm4-1
   ```

   `nothing left` means the arm's pilot is done. Otherwise it prints how many tasks are left and writes them to the new file.

2. Wait until the limit has reset, or add credit. The plan or provider says when.

3. Run only what is left, under a new run name: the arm's pilot command with the new file after `-tasks` and `-2` at the end.

   ```bash
   agentprobe pi -model deepseek-flash -base-url https://api.deepseek.com -tasks runs/pilot-arm4-rest1.jsonl -out runs -run-id pilot-arm4-2
   ```

4. Check again, naming every run so far, with the next number for the new file.

   ```bash
   python3 ../tools/agent-study/tasks.py remaining --tasks runs/pilot-tasks.jsonl --out runs/pilot-arm4-rest2.jsonl runs/pilot-arm4-1 runs/pilot-arm4-2
   ```

A task with one unfinished wording is run again in all of them.

## The freeze

The repository's session does this, not you, once every arm's pilot is done and their fixes are merged.

1. Check that every tool is pinned at the newest version its vendor publishes that day. From the repository's root, on the development machine:

   ```bash
   cd prototype && PATH="$HOME/.local/go/bin:$PATH" GOTOOLCHAIN=local go run ./cmd/agentprobe pins -latest
   ```

   It asks the npm registry about Claude Code, Codex CLI and Pi, and GitHub's release list about Antigravity CLI, and prints one line a tool: its name, the pinned version, the newest one published, and `newest`, `differs` or why the lookup failed. It ends with status 0 only when every line says `newest` (all four did on 2027-01-01). A tool that differs is moved to the newer version and its driver tested again, and then the check is repeated. A failed lookup is run again, never taken as newest.

2. Make the freeze commit, as [`agent-command-study.md`](agent-command-study.md), "Pilot, then freeze, then one scoring", lists it.

3. Set the rented machine up at that commit ([Bring a held machine to newer code](#bring-a-held-machine-to-newer-code)), which installs the pinned versions.

## When you are done

**The machine is deleted automatically at its deadline, with everything on it. Fetch the results before then.**

1. On the machine, check that nothing is still running. Look in each window it lists.

   ```bash
   tmux ls
   ```

2. If you ran arm 1, cancel its token now, while the machine can still check that it is gone. Anthropic's help page [How do I log out of all active sessions](https://support.claude.com/en/articles/10310342-how-do-i-log-out-of-all-active-sessions) (read 2026-12-31, not tested here) says a Claude Code sign-in or token is listed at claude.ai under Settings, Account, "Where you're logged in", after your other sessions; use the three-dot menu beside the study's token and choose "Log out". If it is not listed there, the page says to go to Settings, Claude Code and use the trash can icon. **Do not use "Log out of all devices" for this unless nothing else works:** the page says it also ends tokens made with `setup-token`, but it signs you out everywhere, every Claude Code session you have running included.

   Then check, in the `arm1` window on the machine:

   ```bash
   agentprobe credcheck claude -model claude-sonnet-5-6
   ```

   It must now say `not working: the credential was refused`. If it still says `working`, the token is not cancelled: tell the repository's session, and treat the token as usable for a year from when you made it.

3. If you ran arm 3, cancel its sign-in and check your account: do every step of [When arm 3 is finished](#when-arm-3-is-finished). Its first three steps need the machine.

4. On your own computer, fetch the results and delete the machine.

   ```bash
   bash tools/rent/hold.sh release NAME
   ```

   It copies the machine's `runs` folder to `tools/rent/out/` on your computer, compares the file names and sizes on both sides, and only then deletes the machine. If the copy fails, or anything differs, it deletes nothing: give its output to the repository's session, and remember that the deadline still applies. The results stay out of the repository.

5. Delete the study's keys at each provider, on the pages in [What you need](#what-you-need). **Do this even if nothing went wrong.**

## What is deleted with the machine

Deleting the machine removes the `tmux` windows and the keys in their memory, the sign-in folders `~/codex-signin` and `~/agy-signin`, anything the tools wrote in the study user's home, and every run record not fetched. It does **not** cancel a key, a token or a sign-in at the provider. To remove the ChatGPT sign-in from the machine before then:

```bash
CODEX_HOME="$HOME/codex-signin" codex logout
```

Whether that also cancels the sign-in at OpenAI was not checked. To remove the Google sign-in's files:

```bash
rm -r ~/agy-signin
```

That does not cancel it at Google; [When you are done](#when-you-are-done), step 3, does.

## What the agent under test can read

The agent runs commands of its own choosing, with internet access. A sandbox hides the home folders, the temporary folders and every other process from it, so the other windows and the other arms' keys and sign-ins are out of its reach. It can read **the key of the arm that is running**, or arm 2's plan sign-in, and could send it anywhere. Arm 1's token and arm 3's sign-in are kept from its commands (#672); what that does not close is in the file named beside each.

| Arm | What it can read | Source |
|---|---|---|
| 1 | Not expected to find the year-long plan token | `prototype/internal/probe/claudecode/NOTES.md`, "The plan token" |
| 2, proof | The DeepSeek key | `prototype/internal/probe/codex/NOTES.md` |
| 2, plan | The sign-in's access token and ID token, not the one that renews them. **The ID token can hold your email address** | `prototype/internal/probe/codex/NOTES.md` |
| 3 | Not expected to find the plan sign-in's access token. With a key in place of the sign-in, the Gemini key | `prototype/internal/probe/agy/NOTES.md`, "Keeping the copy from the agent's commands" |
| 4, 5, 6 | That arm's key | `prototype/internal/probe/pi/NOTES.md` |
| Crossing | The DeepSeek key | `prototype/internal/probe/claudecode/NOTES.md` |

The records hide a key or token written out exactly, and any run of 16 bytes of a long one, not one encoded or cut shorter, so treat the results as private until the keys are deleted. With arm 3, a command can still ask the tool's own local service whose sign-in it is, and gets your account's name and email address without the token (seen on 1.6.7 with a stand-in); the records hide those values where the sign-in's own files name them, and nothing else about the account.

**A run on a plan sign-in (arms 1, 2 and 3) checks itself.** After each turn the driver reads the turn's trace, and stops the batch, naming the task and the command, when a command went for the sign-in. It finds this after the fact and prevents nothing: if it stops a batch for that, cancel that sign-in ([When you are done](#when-you-are-done), steps 2 and 3) before anything else. The public addresses the agent's commands connected to are listed per turn in `connections.txt` in the batch's results folder, `runs/RUN-ID/`; read it after a batch.

**Arms 1 and 3 are still the ones to weigh before running**, for what their tokens reach if the hiding fails: arm 1's is good for a year unless you cancel it, and what arm 3's permission allows is not known, so treat it as reaching your account's Google Cloud data, your email address and name, and your plan until it expires. The hiding rests on how each tool was seen to behave on one version. The ways to cancel them come from help pages and have not been tried here. A run killed outright (a power cut, `kill -9`) can also leave a copy of the arm 2 or arm 3 sign-in in a temporary folder on the machine; deleting the machine removes it.

## What the hidden prompt does not protect

It keeps the key out of files, the shell's history, the screen and the command line. It does not protect against:

- the agent being studied, as above;
- another program running as the `study` user, or the machine's administrator, which can read the window's memory;
- your own computer: what you copy stays in its clipboard, and in its clipboard history if it keeps one.

## Setting the machine up by hand

Only if `hold.sh` is not used. Copy `tools/agent-study/setup.sh` to a fresh Debian 13 machine and run `bash setup.sh system` as root. Then copy the file to the `study` user as well, log in as `study`, and run `bash setup.sh user COMMIT` with the full 40-character code. Both can be run again safely. `setup.sh user` ends with status 0 when everything is ready, 3 when every step worked and only a version differs from its pin, and another number when a step failed; `echo $?` straight afterwards shows it.

## Not tested on a real machine

Checked so far on the development machine only: `bash tools/agent-study/test.sh` (stand-in tools), and on 2026-12-31 a rehearsal of `setup.sh user` with real downloads into a throwaway home, followed by `preflight.sh`, which reported every driver ready. The rehearsal did not run `setup.sh system`, and used a copy of `agy` already on that machine, then 1.4.0, instead of downloading one. For arm 3's move to 1.6.7 the release file was downloaded and compared with the checksums, and the driver's tests ran against it (2027-01-01); `setup.sh` and `preflight.sh` have not been run with it.

| Not tested | How to test it |
|---|---|
| `setup.sh system` on a real Debian 13 server: packages, the `study` user, its ssh key | `bash setup.sh system` as root, then `ssh` in as `study` |
| Installing `agy` on a rented machine: the release of the pinned version, from the vendor's release page, installed only when its sha256 is the one `agentprobe pins` prints. A download that fails or differs fails the set-up, and no newer release is taken in its place | `bash setup.sh user COMMIT` |
| The preflight on the rented image | `bash tools/agent-study/preflight.sh` |
| `tmux` and the run surviving a logout | Leave with `Ctrl-b` `d`, log out, log in, `tmux attach -t arm4` |
| `claude setup-token` on a machine with no browser | Arm 1, step 1 |
| Cancelling the Claude token from claude.ai's settings | [When you are done](#when-you-are-done), step 2: the check must then say the credential was refused |
| The ChatGPT device-code sign-in, and a run on it | Arm 2, pilot, steps 3 to 5 |
| The Google sign-in on a machine with no browser, where it keeps the token there, and a run on it | Arm 3, steps 3 to 6 |
| How long a real Google access token lasts, and that a stopped run of arm 3 goes on after the renewal | Arm 3: the line that says the token expires `too soon` gives the time |
| Cancelling the Google sign-in | [When you are done](#when-you-are-done), step 3 |
| Every credential check against the real provider, and the model names | Each arm's `agentprobe credcheck` line |
| That each tool's refusal for lack of quota is recorded as unfinished | Run `tasks.py remaining` after a real refusal and compare with the run's `status.jsonl` |
| `hold.sh`, including that it calls `setup.sh` as this document says, keeps the machine on status 3 and deletes it on other failures, and copies the results back before deleting | [Rent the machine and log in](#rent-the-machine-and-log-in), steps 2 to 5, and [When you are done](#when-you-are-done), step 3 |
