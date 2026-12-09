# News desk: human-facing documents for @@TITLE@@

Owner: the news desk session. Reader: the human who owns the job. Rev 1, @@DATE@@.

## Pages (one page or artifact, tabs)

| Page | Content | Source | Made by |
|---|---|---|---|
| Status | Headline; needs-you at the top; milestone bars; numbers | `mw news --job @@JOB@@ --format json` (the model), `mw review` | mw data, desk page |
| Plan | Goal, scope, milestones and what each means, task table (id, title, owner, state) | PLAN.md + mw | script + short intro |
| Changelog | Dated entries, newest first: merges, closed milestones, rejections, new tasks, failures | `mw log -A --since`, git logs of the repos in PLAN.md | script |
| Decisions | D-NNN: date, decision, decided by, why, alternatives dropped, link. Append-only | `mw decide` events, PLAN.md | desk, by hand |
| Product guide | What each product is, formats, known limits; a glossary of every jargon word | PLAN.md | desk, by hand |
| How-to | Task recipes that are verified; a "doesn't work yet" list | results | desk |

## Rules
- Sources live in `docs/human/*.md` (committed); the page is built from them. The desk commits only `docs/human/` and its own helper scripts, nothing else.
- Facts come from the board (`mw news`, `mw review`, `mw log`). `mw news` writes only when the facts changed.
- **The tick writes the draft only, and never releases.** Run `mw news --job @@JOB@@` (it refreshes the draft bulletin in `news.out`); never run `mw news --release`. A release is cut only when the human asks (the Release button in the news pane, or chat), and then by the human's request, not by the desk's own schedule.
- **A page the job already has stays yours.** If the job publishes its own page (`news_url` is its link), keep building and publishing that page from the model or the board as before; never replace it with mw's `--format html`. The gopher-style bulletin (`--format html|md|text`) is for jobs that have no page of their own.
- Update triggers:
  - **On event:** the dispatcher sends the desk a one-line message (merge, task done or rejected, milestone closed, new tasks, needs-you item). The desk updates at once and records any decision with a named decider.
  - **Periodic:** a tick as a safety net; it does nothing when `mw news` reports no change.
  - **On request:** the human asks ("what changed?"); regenerate and answer.
- Hand-written text: short and plain; no jargon without a glossary entry. Never claim something works unless the results say so.
- Decisions: record one only with a named decider and a source (message, item id, commit).
- Report every few hours and on milestone close or a new needs-you item: 5 to 8 lines plus the link.

## Alerts
- Fire only when a milestone (wave) closes or a new needs-you item appears, once per event. Keep the event ids in the desk's scratch notes and skip ids already listed.
- Channels are the human's choice: sound is mw's own fanfare, the rest is the chat report, plus a push or email only if the human set one up. No alert for routine progress.

## Machine load (this desk and its helpers)
1. Never cap the number of workers; control the heavy steps instead.
2. Run heavy steps (builds, tests, simulators) under one machine-wide lock, for example `buildlock -- CMD` (here: `./buildlock.sh CMD`, Windows `./buildlock.ps1 CMD`). CI runner jobs take the same lock through job hooks.
3. Check the load before taking the lock, never while holding it, and wait until it is below the limit (the kit lock does this with `MW_LOAD_MAX=N ./buildlock.sh CMD`). Read the load locale-safe: `LC_ALL=C sysctl -n vm.loadavg` (macOS) or `/proc/loadavg` (Linux). `uptime` can print "16,95", which a naive parse reads as 1695 and then holds the lock for half an hour.
4. Boot a simulator or emulator only inside a test run and shut it down afterwards; an idle one runs dozens of daemons.
5. Poll no faster than once per 60 s per check; prefer waiting on the lock or on the process itself.
6. Keep worktrees and build output outside indexed folders (for example a scratch folder holding a `.metadata_never_index` file).
7. Workers report only results, verdicts, failures and questions; never "still waiting".
