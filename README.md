# miniwaves (`mw`)

A tiny local work board for humans and coding assistants: plain JSON files, one Go binary, no server or account.
Assistants claim the next ready item, finish it with proof, or block it with a reason.

## Install

Fresh install (macOS, Linux; on Windows use `install.ps1`):

```sh
curl -fsSL https://raw.githubusercontent.com/stormovermars/miniwaves/main/install.sh | sh   # macOS, Linux
irm https://raw.githubusercontent.com/stormovermars/miniwaves/main/install.ps1 | iex        # Windows
```

This installs mw and wr (wave rider) together: the `mw` binary, the latest `wr` binary next to it, and, when Claude Code (`claude`) is on PATH, the Claude Code plugins `mw` (skill, `/mw-next`, `/mw-board`) and `mw-jobs` (jobs and news as Markdown files in the Claude file pane, optional artifact). The plugin step is best effort: if it fails, the binary is still installed.

Upgrade: `mw update` (checks GitHub releases, verifies the checksum, replaces the binary and updates the plugins; `--check` only reports; exit 0 when current or updated; `--notes [FROM..TO]` prints the release notes of a range).

- **Upgrading from 0.3.2 or 0.3.3:** after `mw update`, run `mw update --plugins` once (or re-run the install one-liner). The old binary updates its old plugin list, so only the new one installs `mw-jobs` and removes `tidewatch` and `mw-watch`. From 0.3.1 or older the same step applies.
- `mw update` updates mw and wr together (each to its latest release; a failed wr download is a one-line note, the exit status is mw's own; `mw update` exits 0 when current). The uninstallers remove both. See USAGE.md, "Install and update".
- `mw update --plugins` alone (re)installs or updates just the plugins `mw` and `mw-jobs`, then removes the retired `tidewatch` and `mw-watch` (only after the install succeeded).
- `MW_NO_PLUGINS=1` skips the plugin step in `install.sh`, `install.ps1` and `mw update`.
- `MW_NO_WR=1` skips installing and updating wr in `install.sh`, `install.ps1` and `mw update` (prints `wr: skipped (MW_NO_WR=1)`).
- `MW_INSTALL_FILE=<path>` makes `install.sh` / `install.ps1` install a local `mw` binary (or a `.tar.gz` / `.zip` holding it) instead of downloading a release; checksum verification is skipped (CI smoke tests).
- No Claude Code, or the binary only: `go install github.com/stormovermars/miniwaves/cmd/mw@latest` (the binary is named `mw`). By hand: `claude plugin marketplace add stormovermars/miniwaves && claude plugin install mw@miniwaves mw-jobs@miniwaves`.

Open the jobs view: run `/mw-jobs` (or `/mw-news`; `/mw-publish` for a claude.ai artifact; fanfare: `/mw-fanfare`). It renders `jobs.md` with `mw board --md` and the Claude desktop app shows it in its file pane. No panes. Fanfare is switched on with defaults at install (change it with `mw configure`); sounds only play on your region's working days, 08:00-18:00 (`mw fanfare set hours=always` for any time). `mw-watch` (formerly `tidewatch`) is retired; mw-jobs replaces it.

## Use

```sh
mw init "My apps"                        # once per workspace
mw add task "Build index" -S ready       # a human adds work
mw next -j                               # assistant: take the full brief of the next ready item
mw start TSK-001 -a builder              # claim it (or: mw next --claim -j)
mw done TSK-001 "tests pass" --evidence out.png     # or: mw block TSK-001 "question"
mw board -A                              # everyone: progress across tenants
mw archive -t app TSK-004 --reason "dropped"   # park an item from any state; mw restore -t app TSK-004 brings it back
```

Static page: `mw board --html` (see USAGE.md). Storage is per tenant (`.miniwaves.json` index + `.miniwaves/<slug>.json`). Git belongs to the coding agent: commit `.miniwaves.json` and `.miniwaves/` with your code changes and resolve board conflicts in git like any file. `mw init` keeps the lock files out of git.

Runs on macOS and Linux, and natively on Windows 10/11 (amd64, arm64; PowerShell, cmd or Git Bash), all three tested in CI. Windows differences: [USAGE.md#windows](USAGE.md#windows).

## Optional features

All off until you turn them on. Details in [USAGE.md](USAGE.md).

| Feature | On | Off |
|---|---|---|
| Coordinated job (groups tenants) | `mw jobs enable ID -t SLUG,SLUG` | `mw jobs disable ID` |
| Job description | `mw jobs set ID description="One line"` | `mw jobs set ID description=` |
| News bulletin | `mw news --job ID` (`--format md\|html\|text\|json`) | don't run it |
| News releases | `mw news --job ID --release [--force]` (numbered N.json/N.md/N.html in `news_releases`, compared with the last release; empty ones refused) | don't cut one |
| News model | `mw news --job ID --format json [--tenant SLUG]` (version 1: now, happened, next, metrics, backlog, sprint, tenants) | don't run it |
| Reports for humans (BLUF, RAG, PPP) | `mw news --style bluf\|rag\|ppp [-A] [--since DATE]` (`--format md\|text\|html\|json`; see "Reports for humans" in USAGE.md) | don't run it |
| Tracker tickets (optional) | `mw jobs set ID tracker=jira tracker_url=URL`, `mw add ... --ticket KEY` | unset the key |
| Job metrics | `mw jobs set ID metrics=PATH` (a `metrics.json` your tooling writes) | unset the key |
| Coordinator kit (plan, news desk, build lock) | `mw init --kit coordinated --job ID` | delete the files it wrote |
| Fanfare, per board | `mw fanfare set enabled=true` | `mw fanfare set enabled=false` |
| Fanfare, just for you | `mw user set fanfare.enabled=true` | `mw user set fanfare.enabled=false` |
| Fleet of computers (nodes) sharing one board | `mw node set NAME`, `mw node beat`, `mw fleet [--changed]`, `mw edit ID node=NAME`, `mw merge-file` as a git merge driver (USAGE.md, "Fleets") | don't set a node name |
| Find boards | `mw boards [DIR] [--depth N] [--up] [-j]` | read-only, nothing to turn off |
| Uncapped news lists | `mw news --job ID --full -o FILE` (or `-o -`, `--format json\|text`) | leave `--full` off |
| Personal settings (fanfare, chat bar, discovery) | `mw configure` (or `mw configure KEY=VALUE...`) | `mw user set KEY=` resets a key |
| Fanfare set | `mw fanfare use NAME` | `mw fanfare use all` |
| Fanfare events (`needs-you`, `done`, `finale`, `failed`, `released`, `online`), optionally from another set | `mw fanfare play EVENT`, `mw fanfare use NAME --event E,...`, `mw user set fanfare.hours="Mon-Fri 09:00-17:00"` (sounds only play on working days, `workdays 08:00-18:00` by default; `always` for any time) | `mw user set fanfare.use.EVENT=` |
| Design questions in rounds, answered with one command (Claude Code skill `mw:grill`; `mw ask ID Q --option A --option B` for a closed question, `mw answer ID --accept`, `mw log -A --action decide --grep TEXT`) | installed with the `mw` plugin | none |
| mw-jobs md files: jobs, news (Claude Code): `/mw-jobs`, `/mw-news`, `/mw-publish`, `/mw-fanfare` | installed with the `mw` plugin (`mw update --plugins`); no setup, it finds your boards | `claude plugin uninstall mw-jobs` |

The `mw:grill` skill builds on Matt Pocock's idea of grilling (a design tree asked in rounds, a recommended answer per question); the wording and the board integration are ours.

To share mw-jobs with your team, install it, then ask Claude Code: "publish the mw-jobs plugin to my organization". It shows every file and asks before sending; an admin may review it first. Colleagues then install it from the organization library.

## Links

[USAGE.md](USAGE.md) (commands, prompts, gates, waves) · [TECHNICAL.md](TECHNICAL.md) · [MIGRATION.md](MIGRATION.md) · runner: [wr](https://github.com/stormovermars/wr)

MIT
