## Overview

Recoverability Analysis Q&A is an internal web page the thesis team uses during the defense to answer panelists' questions on the spot, with answers drawn only from the thesis's own documents, each claim numbered and linked to the file and section it came from. The thesis is "Recoverability Analysis of Language-Model-Generated Shell Commands"; SynapseOS is the platform it is demonstrated on. It is hosted on Vercel as a plain static page plus one Node function: it searches a keyword index of the allowlisted repository files and sends the best-matching sections to Claude Sonnet 5.5 as citable search results. The bot reads only what `sources.txt` lists, and the build refuses to publish anything shaped like an email address or API key. Access is gated by a shared team passphrase, a per-visitor rate limit, and your Anthropic spend cap, and search engines are told not to index it. This directory is self-contained: it has its own Node toolchain and its own CI job, and neither touches the Go prototype.

## Table of Contents

- [Overview](#overview)
- [Layout](#layout)
- [How an answer is made](#how-an-answer-is-made)
- [When an answer fails](#when-an-answer-fails)
- [Running it](#running-it)
  - [Why Vercel, and why it builds here](#why-vercel-and-why-it-builds-here)
  - [First deployment](#first-deployment)
  - [Automatic deploys](#automatic-deploys)
- [Keeping it current](#keeping-it-current)
- [Privacy and cost](#privacy-and-cost)
- [Name](#name)
- [Design direction](#design-direction)

## Layout

```
qa-bot/
├── sources.txt            allowlist of repository files the bot may read
├── ingest/                build step: sources -> section chunks -> src/generated/corpus.json
├── src/                   the API: request checks, BM25 search, prompt, streaming answers
├── api/                   the Vercel function that serves src/ at /api/*
├── dev/                   local server: the page and the same API on one port; `npm run brand`
├── public/                the page: HTML, CSS, vanilla JS, icons, link-preview image
├── test/                  unit tests plus the retrieval eval over the real corpus
├── eval/                  professor-style questions; run.ts is the paid answer eval
└── vercel.json            build command, function limits, security headers
```

## How an answer is made

1. `npm run index` reads the files `sources.txt` names, one path per line, and splits them into sections at their headings. It reads only files git tracks and never searches the working folder, so a git-ignored or not yet added file cannot enter a build; a line that names no tracked file, or a pattern, stops the build. The paper's HTML is split at its `h2`/`h3` ids. The build records the commit, and the function ships with the result.
2. A question is searched with BM25 over those sections. The previous question counts at half weight, so a follow-up like "why?" keeps its topic. Up to eight sections, capped at about 24,000 characters, are sent along with the orientation section, the overview of `docs/notes/groupmate-faq.md`, which is kept in step with the paper.
3. The sections go to `claude-sonnet-5-5` as `search_result` blocks with citations on, using adaptive thinking at `low` effort. Server-side refusal fallback (`fallbacks: "default"`) is enabled.
4. Claude answers in two parts, separated by a `[[practice]]` marker that the server turns into a section break. The first part, labelled **Short answer** on the page, is at most two sentences at the highest level, with no file, tool, or decision names, and is always shown. The second, labelled **Details**, gives the concrete mechanism and is folded until the reader opens it. The marker keeps the word `practice` from the parts' first names, In principle and In practice; the server and the page both parse it, so it changes only with both ends and their tests. Off-topic or uncovered questions get a single short reply.
5. The answer streams back to the page. Each citation becomes a numbered entry under **Sources** that links to the file on GitHub at the exact commit the corpus was built from.

If nothing in the corpus matches, the bot answers with a fixed message and makes no API call.

**Brief and Detailed modes.** A switch by the question box picks the answer style, remembered per browser. The page labels the two **Brief** and **Detailed**; the code, the request and the prompts call them `quick` and `study`. **Brief** (the default) is for the live defense: two plain sentences, then a folded two-to-four-sentence Details part, at low effort with up to 2,000 output tokens. **Detailed** is for teammates learning the work, often the algorithm, and is free form: no two-part split and no fixed sections. It opens with a plain sentence or two, then goes as deep as the question asks, usually 80–250 words, on the principle that less is more. It uses a numbered list, a small table, a heading, or a text diagram in a code block only when that explains better than prose, or when the reader asks for a visual. It runs at medium effort, with up to 6,000 output tokens and more retrieved context (12 sections, about 40,000 characters). Both prompts share the voice and accuracy rules in `src/prompt.ts`, so the modes can't drift apart on what they're allowed to claim. Both ask for plain, direct academic prose with no figures of speech.

**Copy Q&A.** Each finished answer has a Copy Q&A button that puts the question, the answer and its sources on the clipboard in two forms at once. Plain text, for chat apps, has source numbers as `[1]` and the source links listed at the end. HTML, for Docs or Word, has a bold question and real links. Both end with a line naming the tool, the mode and the thesis commit the answer came from. Copying is client-side only (`public/share.js`), so nothing is stored or sent anywhere. Shareable links are deliberately not offered, because they would require storing questions server-side.

## When an answer fails

A failed call to the provider is sorted into a class (`src/failure.ts`) from the provider's HTTP status and error type and the SDK's error class, never from the wording of a message. The class decides what the visitor is told, and the log line of that answer carries it as `failure`, with the provider's `status`, its error `type` and its `requestId`, which finds the request in the Claude Console. For a refused key or permission the line also has `says`, the first 80 characters of the provider's own message, because that is where the reason is (a revoked key and a malformed one are both `authentication_error`). The line never holds the key, a header, or the question.

| Class | When | The visitor is told | What to do |
|---|---|---|---|
| `key_refused` | 401 | Out of service, retrying will not help, tell the author | Read `says`; replace `ANTHROPIC_API_KEY` on the host and redeploy |
| `no_permission` | 403 | The same | Read `says`; the key's workspace may not use the model or the feature |
| `no_credit` | 402, or a 429 whose code is the monthly spend cap | The same | Add credit, or raise or wait out the spend limit |
| `model_unavailable` | 404 | The same | The model id in `src/prompt.ts` is retired or not open to the key |
| `rate_limited` | another 429 | Busy, try again in a minute | Nothing, unless it lasts: then the workspace's rate limit is too low |
| `overloaded` | 529 | Temporarily unavailable, try again shortly | Nothing |
| `provider_error` | another 5xx | The same | Nothing, unless it lasts |
| `timed_out` | no answer in time, 408 or 504 | The same | Nothing, unless it lasts |
| `network` | no connection to the provider | The same | Nothing, unless it lasts |
| `request_rejected` | another 4xx | The question could not be answered as sent; try a shorter one | The request the bot builds is wrong, or too large: look the `requestId` up |
| `unknown` | anything else, a fault in the bot's own code included | Something went wrong; try again, then tell the author | Read `name` and the function's log |

The answer is a stream whose HTTP status is sent before the provider is asked, so a failure arrives in the stream as an `error` event: its `text` is the message above and its `kind` is `down`, `retry`, `rejected` or `unknown`. No message names the provider or repeats its words.

`GET /api/health` asks the provider for one entry of its list of models, with the key the answers use. That request costs nothing, and a key the provider refuses is refused there too. It answers 200 `{"ok":true}`, or 503 with the class and the provider's status. It sits behind the access code and the rate limit exactly as `/api/ask` does, and without the code it answers what `/api/ask` answers, so it tells a stranger nothing about the bot's state.

## Running it

Everything runs from this directory with Node 24.

| Command | What it does |
|---|---|
| `npm ci` | Install dependencies |
| `npm run index` | Rebuild the corpus from `sources.txt` |
| `npm run ci` | Index, typecheck, run tests plus the retrieval eval, and check that the Vercel entry loads as plain Node ESM. No API calls |
| `npm run dev` | Local server at http://localhost:8787. Needs `.env.local` (below) |
| `npm run eval -- --yes` | Paid answer eval, about $0.02–0.03 per question; answers go to `eval/results/` |
| `npm run deploy` | `npm run ci`, then `npm run deploy:vercel`, then `npm run check:deployed` |
| `npm run deploy:vercel` | Build here and publish the result to Vercel, with the pinned CLI |
| `npm run check:deployed` | Ask the deployed bot whether it is this commit and whether the provider accepts its key (Automatic deploys) |

For local development, create `.env.local`, which is git-ignored, holding `ANTHROPIC_API_KEY=...` and `ACCESS_CODE=...`. Never commit it.

### Why Vercel, and why it builds here

The first version ran on Cloudflare Workers. It moved to Vercel because Anthropic's firewall intermittently blocks requests from Cloudflare's shared egress IPs. That failure took down 30–50% of askwillard's requests before it moved to Vercel for the same reason.

The corpus is built from files outside `qa-bot/`, and a Vercel build can't read outside its project's root directory. So `npm run deploy` builds here, with the whole repository present, and uploads the finished output (`vercel build`, then `vercel deploy --prebuilt`). Leave the project's Root Directory setting (Settings, Build and Deployment) empty: the CLI already runs from this folder, and [the setting applies to CLI deploys too](https://vercel.com/docs/builds/configure-a-build). Don't connect the Vercel project to the Git repository: a Git-triggered build would run without the thesis files.

The Vercel CLI is not a dependency. `npm run deploy` fetches the version pinned in its script through `npm exec`. The CLI pins its own dependencies exactly, and in 68.5.0 several of those pins (`tar`, `undici`, `minimatch` and others) have published advisories that no newer CLI release fixed (checked 2026-12-03 by adding `vercel@68.5.0` as a devDependency and running `npm audit`). Keeping it out of `package-lock.json` keeps that code out of `npm ci` and the checks every PR runs. It still runs where a deploy runs (the `deploy` job, or your machine), against this project only. To upgrade it, change the version in the `deploy` script, and move it back into `devDependencies` once `npm audit` is clean with it.
### First deployment

1. Log in and link this directory to a new Vercel project: `npx vercel@68.5.0 login`, then `npx vercel@68.5.0 link` from `qa-bot/`. The link lives in `.vercel/`, which is git-ignored.
2. Add the secrets to the project. Each command prompts for the value, so it never lands in shell history: `npx vercel@68.5.0 env add ANTHROPIC_API_KEY production`, then `npx vercel@68.5.0 env add ACCESS_CODE production`. Use a dedicated Anthropic API key in its own workspace, not askwillard's, so each app can be capped and revoked on its own.
3. `npm run deploy`. Vercel prints the production URL.
4. In the Claude Console, set a monthly spend limit on that workspace. This is the hard cap on what a leaked access code can cost you.

### Automatic deploys

After the first deployment, the `deploy` job in `.github/workflows/qa-bot.yml` publishes the bot whenever a push to `main` changes anything it reads, once the bot's checks pass. It runs `npm run deploy:vercel`, the Vercel half of a manual deploy, so the token reaches only that step and not the tests. Runs on `main` go one at a time, in commit order. Each run is recorded in the repository's `production` environment (the Deployments page), against its commit.

The `production` environment accepts deploys from `main` only and holds:

| Name | Kind | Value |
|---|---|---|
| `VERCEL_TOKEN` | secret | a Vercel access token scoped to the bot's team, with an expiry |
| `VERCEL_ORG_ID` | variable | `orgId` from `qa-bot/.vercel/project.json` |
| `VERCEL_PROJECT_ID` | variable | `projectId` from the same file |
| `ACCESS_CODE` | secret | the team passphrase, only where the host stores it as sensitive (below) |

**The check after a deploy.** The deploy command succeeds with a key the provider refuses, and with a build the host has not given the bot's address to. So the job then runs `npm run check:deployed` (`dev/check-deployed.ts`). It waits up to a minute for the address in the page's canonical link to serve the commit that was deployed, then asks that deployment's `/api/health` (When an answer fails). The job fails, naming the class, when the provider does not accept the key's request, and it asks again for up to a minute before failing on a fault that passes. It asks the deployed function and not the provider because the key is stored on the host as a value nothing can read back: a check from CI would need a second copy of the key, and would test the copy. The check prints neither the key nor the passphrase.

The check needs the passphrase. It takes `ACCESS_CODE` from the job's environment, and otherwise from `.vercel/.env.production.local`, which the deploy step's `vercel pull` writes. If the host stores `ACCESS_CODE` as sensitive, the pull gets a placeholder in place of the value and the check fails with `not run: no access code`: store the passphrase for the job with `gh secret set ACCESS_CODE --env production`, which prompts for it. When the passphrase changes, change it in both places.

When the check says the address serves another commit, the new deployment did not get the address. After a rollback the host gives the address to no new deployment until one is promoted ([Instant Rollback](https://vercel.com/docs/instant-rollback)): run `npx vercel@68.5.0 promote` with the new deployment's URL, which the deploy step printed, then run the job again. A failed check leaves the new deployment in place; it does not roll back.

When the token expires, the `deploy` job fails at `vercel pull`. Create a new token in the Vercel dashboard (Account Settings, Tokens) and store it with `gh secret set VERCEL_TOKEN --env production`, which prompts for the value. Then retry from the Actions tab (qa-bot, Run workflow, on `main`). A manual `npm run deploy` still works as a fallback.

To change the team passphrase, update `ACCESS_CODE` in the Vercel project settings (or `vercel env rm` then `add`) and redeploy. Existing visitors are asked for the new one on their next question.

## Keeping it current

The bot answers from the commit it was last deployed at, and the page footer names that commit. A merge that changes a file it reads redeploys it (Automatic deploys). To make a new file readable, commit it, add its path to `sources.txt` on purpose, and add its path to the `paths` lists in `qa-bot.yml` so changes to it redeploy the bot. A new file under `docs/` is not read until it is named. The build fails if a file contains an email address, an API key, or a private key.

When the bot misses a question it should answer, add the question to `eval/questions.json` along with the file that answers it. `npm run ci` then checks retrieval for that question on every change.

## Privacy and cost

- **Visitor data.** No accounts. Questions are sent to the Anthropic API to be answered and are not stored by this tool. Anthropic retains API data under its commercial terms, so the page footer tells visitors their questions go to an external AI service; it does not name the provider. The visitor's IP is used only as the rate-limit key, held in memory for at most a minute. The one log line per answer holds counts and cited section ids, never question text. The Anthropic SDK can trace each call (OpenTelemetry) whenever something in the process registers a tracer; the bot builds its client with that switched off (`src/client.ts`), so no span is made and no trace header goes out whatever the host registers, and `test/client.test.ts` fails if that changes.
- **The page.** No analytics or third-party requests. It downloads no font: text is set in faces the visitor's system already has, and loading a hosted font such as Google Fonts would send every visitor's IP to its host, which is a GDPR problem. A strict Content-Security-Policy is set in `vercel.json`, and it allows no font source at all.
- **What is published.** Only the files `sources.txt` names. Kept out on purpose: superseded material (the Thesis 1 proposal with its slides and outline, and `prototype/build-order.md` and `prototype/README.md`, whose status tables are out of date), the root `README.md`, the GPL-3.0 NL2Bash data, other authors' papers under `research-methods/*/references`, the rest of `docs/notes`, `docs/retrospective.md`, the git-ignored `docs/session.md`, and anything with study-participant data. `test/sources.test.ts` fails when one of these comes back. Keep participant data out of `sources.txt` for good: it falls under the study's ethics approval and data-protection law.
- **Cost.** A typical question sends about 8–10k input tokens and gets a few hundred output tokens: roughly $0.02–0.03 on Sonnet 5.5. The rate limit is 8 questions per minute per visitor. It is counted per function instance, so it's a brake rather than a guarantee, and the Anthropic spend limit is the hard cap.

## Name

The tool's name and the thesis's title are written once, in `src/brand.ts`. The server reads them from there: the system prompt's description of itself, and the messages a visitor sees. The static page and the manifest must carry them as plain text, since a link preview reads the page's tags without running any script, so `npm run brand` writes them in, and `test/brand.test.ts` fails when either file is out of step. To rename the tool, change `NAME` in `src/brand.ts`, then run `npm run brand -- --images`, which also redraws the link-preview image (it carries the name and the title; the icons carry a question mark and no name). Redrawing needs Python with Pillow and the DejaVu Sans fonts.

"Recoverability Analysis Q&A" is the name since 2026-12-30, chosen to say which thesis the page is about; it may still change.

The tool was first named SynapseBot, after the platform. The folder, the workflow, the package and the browser storage keys (`qa-bot.*`) were renamed on 2027-01-01 (#681). `test/old-name.test.ts` fails if anything a visitor can receive says the old name.

The address is `https://recoverability-analysis-qa-bot.vercel.app/`, which the project's owner added on the host (#681); this is the link to give out. The page's canonical and preview-image links in `public/index.html` name it, and `test/address.test.ts` fails when the four tags do not agree. A name on the host [cannot be reserved ahead](https://vercel.com/docs/domains/working-with-domains), so the tags were moved only after the address answered. The two earlier addresses, `synapsebot-thesis.vercel.app` and `synapsebot-two.vercel.app`, are names the host gave the same project; whether they stay is set on the host, not in this repository.

## Design direction

The owner's direction since 2026-12-30: **a plain, conventional page, the way a university tool or a reference page reads**, for academic readers. It replaces the earlier book-like page (a serif reading face, typewriter labels, justified text), which the owner set aside as too literary for what the tool is. In practice:

- One typeface for all text, the sans-serif face the visitor's own system uses for its interface (`system-ui` and its fallbacks). It is drawn for screens and small sizes, every device already has one, and nothing is downloaded, so there is no flash of a fallback face and no request to a font host. A monospace face is used only for code and file paths.
- Left-aligned text at an ordinary size, lining numerals, no justification or hyphenation, no capitals-and-letterspacing labels.
- Ordinary headings and form controls: a bordered question box, a filled Ask button, two joined buttons for the mode.
- A white page with dark text and one blue for links and the main button; a dark theme that follows the system setting until the visitor picks one with the toggle, remembered in that browser only.
- Labels say what they are: **Short answer** and **Details** for an answer's two parts, **Sources** for the numbered list under it, **Brief** and **Detailed** for the mode switch.
- Straight to the point: the page is an internal tool for team members, so there is no introduction or starter-question list: the name, the thesis's title, one line saying what the page does, the question box focused on load, and a two-line footer. No chat bubbles, avatars, or cards. Search engines are asked not to index it (`robots` meta and `X-Robots-Tag`).

Keep future UI changes within this direction.
