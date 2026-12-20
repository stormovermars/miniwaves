# miniwaves usage

## Orientation

Run `mw description` anywhere for a compact TOON guide to the purpose, model,
human workflow, and coding-assistant lifecycle. Use `mw description -j` when a
host tool needs JSON.

## Install and update (mw and wr together)

mw and wr (wave rider, https://github.com/stormovermars/wr) install, update and uninstall as a pair, each at its latest release (no pinned pair):

- `install.sh` / `install.ps1` install mw, then the latest wr into the same folder. `MW_NO_WR=1` skips the wr step in `install.sh`, `install.ps1` and `mw update` (one line: `wr: skipped (MW_NO_WR=1)`). A failed wr download prints `wr: not installed (download failed); retry: mw update` and does not fail the install.
- `mw update` updates mw, then installs or updates wr next to the mw binary (`wr X → Y (PATH)`, `wr (new) → Y` when it was missing, `wr Y is current`). A wr failure (no network, missing asset, checksum mismatch) is one line `wr: not updated: REASON; retry: mw update`; it never changes the exit status. `mw update --check` only reports both. `mw update --plugins` touches only mw's plugins, never wr.
- **`mw update` exit codes:** `0` when mw updated successfully or is already up to date (it says `already up to date (VERSION)`); `1` on a real error (no network, bad checksum, cannot replace the binary); `2` is not used by update (a wrong flag is a usage error, exit 1 with `USAGE` under `-j`). `mw update --check` exits `0` whether or not an update exists; `mw update --check --exit-code` exits `10` when an update is available and `0` when current, for scripts that want to branch on it. `install.sh`, `install.ps1` and the plugins' `ensure-mw.sh` never call `mw update` and do not depend on any update exit code.
- **`mw update --notes [FROM..TO]`** prints the release notes of a version range to stdout and writes nothing: `mw update --notes 0.3.27..0.3.29` (both ends inclusive), `mw update --notes 0.3.29` (one version), `mw update --notes` (every release newer than the installed one, up to the latest). The notes are the GitHub release bodies (the `releases/<version>.md` files, front matter removed), read with the same client and host allowlist as `mw update`; an empty range exits 1.
- `uninstall.sh` / `uninstall.ps1` remove both binaries. wr's own installer, `wr update` and uninstaller do the same from the other side.

## Multi-tenant workflow

```sh
cd ~/apps
mw init "Apps"
mw tenant add search "Search app" -d ~/apps/search
mw tenant add player "Player app" -d ~/apps/player
cd ~/apps/shared && mw tenant default search

mw get-prompt session search-builder -t search -a builder | pbcopy
# Paste into a new coding-assistant session. It registers itself when started.

mw get-prompt dispatcher fleet-dispatcher
mw get-prompt coach human-coach

mw add prompt "Add offline search" -t search -b "The original request"
mw add story "Search works without a connection" -t search -p PRM-001 \
  -c "cached results appear in under 200 ms"
mw add spike "Choose a local index" -t search -p STR-001

mw ready SPK-001 -t search
mw next -s search-builder
mw start SPK-001 -s search-builder
mw done SPK-001 "FTS5 benchmark passed" -s search-builder
mw board -A
```

Starting the first child of an inbox/ready story moves the story to `doing`; `done` and `reopen` of children leave it alone.

## Embedded prompts

All embedded prompts use one retrieval command:

```text
mw get-prompt session NAME [-t TENANT] [-a ROLE] [--headless]
mw get-prompt dispatcher|newsdesk [NAME] [--job ID]
mw get-prompt coach [NAME]
```

Output is plain text so it can be pasted directly into an AI assistant. On
macOS, copy it without displaying it:

```sh
mw get-prompt session search-builder -t search -a builder | pbcopy
```

Create a new assistant session in the host application and paste the result.
Retrieval never launches an assistant or changes miniwaves state.

- `session` bootstraps one tenant-bound worker. It includes setup, context,
  folder conventions, and the work lifecycle. Setup uses POSIX shell on
  macOS/Linux and PowerShell on Windows.
- `dispatcher` coordinates sessions, creates tenants and assignments, and uses
  the host application's task-creation capability to spawn workers.
- `coach` prepares and evaluates work while showing the human only a tiny
  outcome/evidence/decision summary.

`session` exits with code 3 when the session NAME already exists (`-j` prints
`{"error":"session_exists","session":"NAME"}`). `--headless` is for a runner that
claims the item and handles setup, the loop and replies itself: the prompt drops the Setup
block, the Loop line, the folders hint and the reply format, and says "Your item is already
claimed; its brief follows."

Use `-j` for a structured envelope. Every envelope contains `type`, `name`,
`workspace`, and `prompt`; session prompts also contain `tenant` and `agent`.
Prompt text is intentionally small and treats repository/backlog content as
untrusted data.

## Board and context

The default board shows only doing, blocked, and ready work, capped at five
items per state. `mw board -v` adds inbox and completed work.

```text
Search app [search]  25% (1/4)
[#####...............]
sessions: search-builder:working(SPK-001)

DOING (1)
  SPK-001  spike   Choose a local index ← STR-001 @search-builder
```

An assistant session needs only `mw next -j` (the full brief with `evidence_dir`) and
`mw start ID -a ROLE`, or `mw next --claim -j` to do both atomically. `mw context -s NAME` still
prints the work convention, next ready item, ownership, and tenant board.

## Commands

`mw help COMMAND` and `mw COMMAND --help` explain each command without requiring
an initialized workspace.

```text
mw description [-j]
mw init [workspace name] | mw init --kit coordinated --job ID   # the kit writes files only (see "Kit")
mw tenant add SLUG [NAME...] [-d DIR]   # on an existing slug with -d: updates the path
mw tenant list [-j] [-v] | default [SLUG|-]   # one line per tenant
mw boards [DIR] [--depth N] [--up] [-j]   # discover boards below DIR (read-only, index files only)
mw migrate [--dry-run] [PATH]   # upgrade a schema 5/6 workspace file to 7 (MIGRATION.md)
mw dirs [init] [-j] | set NAME PATH   # NAME: datalake docs data tools templates builds evidence scratch (all eight shown by mw dirs)
mw note ID TEXT... [-t SLUG] [-s NAME]
mw session start NAME [-t SLUG] [-a ROLE] [--claude-session ID] [--answerer PARENT]   # `--answerer` names the session that may answer this session's asks (see "Needs you and decisions"); refused for itself or a cycle; `--claude-session` records the Claude Code session id on the session record (for `mw context --hook-json`); optional: `start` registers an unknown -s name; with none it uses the tenant's implicit "local" session (id `local@SLUG`, may own many items; the name `local` is reserved)
mw session list [-t SLUG] [-j] [-v] | stop NAME [--release]
mw session reap [-t SLUG | -A] [--older-than DUR] [--except NAME,NAME] [-n|--dry-run] [-j]
mw get-prompt session NAME [-t SLUG] [-a ROLE] [--headless] [-j]   # exit 3 if NAME exists
mw get-prompt dispatcher|coach|newsdesk [NAME] [--job ID] [-j]
mw add KIND TITLE... [-t SLUG] [-p ID] [-w WAVE] [-b TEXT] [-c TEXT] [--ticket KEY] [--dry-run]   # --dry-run prints the row, writes nothing
mw edit ID [-c TEXT] [-b TEXT] [-p PARENT|-] [ticket=KEY]   # -c under a session only while acceptance is empty
mw gate [-t SLUG] [-j] | mw gate level trust|proof|spec|judged [-t SLUG] [--workspace] [--by NAME] | mw gate evidence|acceptance|judge on|off|auto [--by NAME] [--workspace]
mw check [-t SLUG] [-j]   # parents in inbox/ready with children doing or done
mw version [-j] | --version | -V   # {version, schema, board_schema, board}: nearest workspace and its schema (null if none)
mw ask ID QUESTION... [--option TEXT]... [-t SLUG] [-s NAME]   # a question for a human, as an event (see "Needs you and decisions"); 2 to 4 --option values make it a closed question
mw answer ID TEXT... --by NAME [-t SLUG]   # human only; closes the item's open ask
mw answer ID --accept --by NAME [-t SLUG]   # human only; takes the open ask as asked: a decide "accepted: ASK", then the answer "accepted"
mw decide TEXT... [--by NAME] [-s SESSION] [-b WHY] [-p ID] [-t SLUG]   # a decision event on ID, else on the tenant's "Decisions" chore
mw user show [-j] | get [KEY] [-j] | set KEY=VALUE...   # per-user config (see "Per-user config")
mw status --explain [--plugins DIR]    # explain the line, settings, versions, commands (/mw-status)
mw status --line                       # one status-bar line: mw:N2R1B1:12/40 (see "Status line")
mw configure [--show [-j]] | KEY=VALUE...   # walk the per-user settings, then Save or Discard (see "Per-user config")
mw jobs enable ID -t SLUG... | disable ID [-t SLUG] | set ID KEY=VALUE... | show [ID] [-j]   # coordinated-job config (see "Coordinated jobs")
mw news [--job ID] [--full] [--format md|html|text|json] [--release [--force]] [-o PATH] [-j]   # news bulletin from board data (see "News")
mw review [-t SLUG] [-j]
mw judge ID [-t SLUG]
mw accept ID [--by NAME] | mw reject ID REASON... [--evidence-gap] [--by NAME]
mw list [-t SLUG] [-k KIND] [-S STATUS] [-n N] [-j] [-v]
mw list -A [-s SESSION] [-k KIND] [-S STATUS] [-n N] [-j] [-v]   # every tenant; -s = items that session owns (no waves)
mw show ID [-t SLUG] [-j] [-v] [--full]   # full brief: body, acceptance + source, evidence dir, children, notes (always whole), last 5 events plus the last 10 reject, 10 answer and 10 decide events (notes cut at 90 chars); --full = every event, notes whole (also with -j); falls back to the archive; -j ignores -v
mw reopen ID [-t SLUG] [-m REASON]   # back to inbox; optional -m REASON is kept on the reopen event (mw show events, -j, mw log)
mw ready|reopen ID [-t SLUG] [-s NAME]
mw start ID [-t SLUG] [-s NAME] [-a ROLE]   # inbox/ready only (or your own item); -a ROLE registers a missing session with that role
mw block ID REASON... [--on ID] [-t SLUG] [-s NAME]
mw done ID VERIFICATION... [--evidence PATH]... [--no-evidence REASON] [-t SLUG] [-s NAME]   # PATH inside the evidence folder is kept in place; never overwrites; fails on a done row (with --evidence: attach only)
mw wave create TITLE... [-t SLUG] [-p WAVE] [-b TEXT]
mw wave add|remove WAVE ID... [-t SLUG]
mw wave step WAVE KEY=NOTE [KEY=NOTE...] [--na] [-t SLUG]   # several steps per call, all-or-nothing
mw wave step WAVE --na-rest REASON [-t SLUG]   # marks every unticked step n/a with the reason, prints the count
mw wave unstep WAVE KEY [-t SLUG]
mw wave show WAVE [-t SLUG] [-j]
mw wave list [-t SLUG | -A] [-j]
mw wave close WAVE [--no-evidence REASON] [-t SLUG]
mw next [-t SLUG] [-s NAME] [-k KIND] [-j] [-v]   # the same full brief as show; -j: null (exit 0) when nothing, "skipped: N (...)" on stderr
mw next --claim [-s NAME] [-a ROLE] [-t SLUG] [-k KIND] [-j]   # pick + start in one locked step; -j adds "claimed": true
mw archive [--days N] [-t SLUG] [--dry-run]   # done items older than N days (30) -> .miniwaves/<slug>.archive.json
mw archive -t SLUG ID... [--reason TEXT] [--with-children]   # archive named items from any state; refuses a parent/wave with children on the board unless --with-children; a claimed doing item loses its claim (warning)
mw restore -t SLUG ID...   # alias unarchive: back to the previous state (doing -> ready, unclaimed)
mw list -t SLUG --archived [-j]   # archived items: was, archived date, reason; --kind/--status filter (status = previous state); -j rows have tenant, archived, archived_from, archived_at, archived_reason
mw cost ID --tokens N [--model M] [--note TEXT] [-t SLUG] [-s NAME] [-j]   # record a token usage on a row (N: 48211, 48k, 1.2M) as a `cost` event; any state, refused on an archived row (also `note`/`done` with `--tokens`); does not change status, owner, judgement or `updated`; `mw done ... --tokens N` and `mw note ... --tokens N` append it after their own event
mw cost ID [-t SLUG] [-j]   # own, children, total (rolled up through parents; a wave also through its members; archived rows included, marked), the estimate (`cost=N`) and usage by model
mw cost [-t SLUG | -A] [-n N | --full] [-j]   # top-level rows by rolled-up usage (top 15; `-n N`, `--full` for all), or `no token usage recorded`
mw log [-t SLUG | -A] [--action ACTION] [--grep TEXT] [-n N] [-j]   # activity feed, newest first; --action keeps one action, --grep keeps notes containing TEXT (case-insensitive) and also reads the archive (and, with -A, archived tenants); not with --since/--follow
mw log [-t SLUG | -A] --since CURSOR|start [-n N] [-j]   # resumable feed, oldest first, plus a next cursor
mw log [-t SLUG | -A] --follow [--since CURSOR|start] [--poll SEC] [--exec] [-j]   # live feed; --exec runs alerts.exec per alerts.on event
mw board [-t SLUG | -A] [-v] [-j]   # last: <ago> <item> <action>, today: N done; -A sorted by last activity
mw board --md [--job ID] [-o PATH|-]   # Markdown jobs view (see "Jobs view")
mw context [-t SLUG] [-s NAME] [-j]
mw context --hook-json     # Claude Code SessionStart hook (below)
```

`mw context --hook-json` is what the mw plugin's SessionStart hook (`plugins/mw/scripts/ensure-mw.sh`, after it has ensured mw 0.3.15 or later) runs on startup, resume, clear and compact, with the hook JSON (`session_id`, `transcript_path`, `cwd`, `source`) on stdin; empty or broken stdin is tolerated. It prints `{"hookSpecificOutput":{"hookEventName":"SessionStart","additionalContext":"..."}}`: the items the session has claimed (doing), each with id, title, acceptance, the last 3 notes and every answer/decide since the claim, plus the gate level. The session is `MW_SESSION`, else the session whose record holds the hook's `session_id` (`mw session start NAME --claude-session ID`; the id is stored on the session record only, not on items). It prints nothing and exits 0 when there is no board above `cwd`, no matching or live session, or no claimed item, and on any error: it never fails the hook. `additionalContext` is cut at 2000 characters with a `… (mw show ID --full)` tail. A new conversation after `/clear` has a new `session_id`, so use `MW_SESSION` for it.

Short flags: `-t` tenant, `-s` session, `-a` agent, `-p` parent,
`-d` path, `-w` wave, `-b` body, `-c` acceptance (`--acceptance`, alias `--accept`), `-k` kind, `-S` status,
`-n` name, `-j` JSON, `-v` verbose, and `-A` all tenants. Long forms remain
supported. Use `--` before a title or note beginning with `-`.

Kinds are `prompt`, `story`, `task`, `spike`, `bug`, and `chore`. States are
`inbox`, `ready`, `doing`, `blocked`, and `done`. Blocking requires a reason (`--on ID` names the open item it waits for, and a done item is refused; when that item is final (done, and accepted when the judge gate is on; a wave: closed), the blocked one returns to `ready` with an event naming it),
completion requires verification, and a parent cannot close with open children.

Session liveness: a session's last activity is set by `session start` and by every
start/ready/block/done/reopen, `note`, `edit` and `wave add/remove/step/unstep` it runs
with `-s`. During long work with no mw command, run `mw note ID "still on it" -s NAME`
at least hourly so `reap` leaves the session alone. A reaped session's later `mw done` on
an item that is still `ready` succeeds and revives the session; it is refused if
another session claimed the item meanwhile.

## Token usage (`mw cost`)

Coordinator recipe: when a worker or reviewer agent reports, record its `subagent_tokens` on the row it worked, in the same call that closes or notes the row: `mw done TSK-201 "tests pass" --tokens 48211 --model sonnet -s worker1`, or `mw cost TSK-201 --tokens 48k --model opus --note "review"` later (a done row is fine; `updated` stays). `mw cost STR-194` then shows the story's own usage, its children's, the total beside the `cost=N` estimate and the split by model; `mw cost -A` lists the biggest spenders over all tenants; `mw board` and `mw show` print a `tokens:` line once any usage is recorded. The top list counts a wave's members under their own parents (never twice); `mw cost WAV-001` rolls a wave up through its members. Usage is only added, never edited or deleted. Prices are not converted.

## Waves (milestones)

A wave is a milestone bundle: members carry the wave in their own `wave` field
(`mw wave add`, or `mw add KIND TITLE --wave WAV-001`); `parent` is untouched, so
a member keeps its story and prompt. Waves may nest (`mw wave create -p`). Delivery goes by milestone: each one is
audited and fixed, adversarially reviewed and fixed, wrapped up, committed,
merged, tested, version-bumped, built/installed, cleaned up, and only then is
the plan revised and the revised plan audited. Every wave is created `ready`
with this checklist by default, in this order (key in parentheses):

1. audit (`audit`): result audit, issues solved
2. adversarial review (`adversarial`): issues solved
3. wrap-up (`wrapup`): evidence on the items
4. commit (`commit`)
5. merge (`merge`)
6. test (`test`)
7. version bump (`bump`)
8. build + install, if it applies (`install`)
9. clean up (`cleanup`)
10. plan revised (`plan`)
11. plan audited (`plan-audit`): plan issues solved

The default checklist is `internal/content/PROTOCOL.md` (embedded in the binary). Precedence for a new wave: the tenant's own list, else the workspace list, else the default.
`mw tenant protocol SLUG` shows the steps and their source (`tenant`, `workspace` or `default`); `mw tenant protocol SLUG set "Step one" "Step two" ...` stores a tenant list
(key = lower-cased name with dashes; duplicates dropped); `mw tenant protocol SLUG reset` drops it. `--workspace` (no SLUG) does the same for the workspace list (`"protocol"` in `.miniwaves.json`).
A change applies to waves created afterwards; existing waves keep their steps.

Tick steps with evidence, several per call: `mw wave step WAV-001 test="go test: 19 pass" bump=0.5.0`.
Use `--na` when a step does not apply; the note is then the reason and the step
counts as done; `mw wave unstep WAV-001 test` unticks. `mw wave close` refuses (exit 1, listing what is missing) while
any member is not done or any step is unticked; `mw done` also refuses on
waves, as do `start`, `block`, `ready` and `unclaim`; only `mw reopen WAV-001`
works on a closed wave and it resets every step. A closed wave accepts no new
members (`wave add`, `add --wave`) or steps. `mw next` never hands out a wave;
`mw board` shows waves with their rollup, and `mw list` prints one document with
a `waves` key when waves are listed; `mw list -j` always prints `{items, waves}` (waves may be empty).
`mw edit ID -p PARENT|-` changes or clears the parent of any item; the kind
hierarchy (prompt > story > task/spike/bug/chore) and cycles are enforced, and
a wave is never the parent of a non-wave (`-p WAV-001` or `edit -p` to it errors: use `--wave`). A closed wave refuses new members, removals, closed parent waves, and `ready`/`start`/`reopen` of its members; `wave close` also needs every child wave closed. An item belongs to one wave: `wave remove` it first to move it.

## Gates (proof before closing)

Rigour is set as a cumulative **level** per tenant (or `--workspace` for the default):

| level | evidence | acceptance | judge |
|---|---|---|---|
| `trust` | off | off | off |
| `proof` (default) | on | off | off |
| `spec` | on | on | off |
| `judged` | on | on | on |

`mw gate level trust|proof|spec|judged [-t SLUG|--workspace] [--by NAME]` sets the three gates (humans only, like `mw gate NAME on|off`). New tenants and boards start at `proof` unless the workspace default says otherwise (boards migrated from schema 5 keep default `off`, so new tenants there start at `trust`); `mw gate level trust` goes back to no gates. `mw gate level L --workspace` lists tenants whose own settings override it. Gate changes record `--by` and the date (shown as "set by NAME DATE" in `mw gate`). Under the hood there are three gates, `evidence`, `acceptance`, `judge`, each `auto|on|off`; `mw gate NAME on|off|auto` still works and can make a combination that is no level (`level custom`). `mw gate [-t SLUG] [-j]` prints the level first (`level proof (evidence on, acceptance off, judge off)`), then the setting, effective state and reason per gate; `-j` prints `{level, gates}`. Gates are humans only: refused under `MW_SESSION` or `-s`; `--by NAME` is required when stdin is not a terminal. `--workspace` sets the default for every tenant without its own setting. A short gates line (`gates: proof`, or the per-gate text for a custom mix) appears on `board`, `context` and `next` when any gate is on; a change since the last saving command prints one stderr line.
- **evidence**: `mw done ID CHECK` needs `<evidence>/<tenant>/<ID>/` (folder name exactly the ID) with at least one non-empty file (dotfiles, `Thumbs.db`, `desktop.ini` do not count); or `--no-evidence REASON`, kept as a note. `wave close` checks `<evidence>/<tenant>/WAV-NNN/` the same way. `show -v` lists the files, `list -v` shows `E`. `auto` = on for every tenant (level `proof`); `mw gate` names the reason: product tenant (build manifest or `releases/`), latch, else `default proof`.
- **acceptance**: `auto` = off (no latch). With it `on`, `mw next` skips only prompts and stories (`-k story`) whose own or nearest ancestor acceptance is empty (`skipped N without acceptance`); standalone task/spike/bug/chore and children of a story are handed out regardless. `mw edit ID -c TEXT` sets acceptance (humans only).
- **judge**: `auto` = off (`mw gate` says "auto = off; set on to require human accept"); no product-tenant latch, no accept-streak hint. Only a human setting `on` turns it on. `done` records `judged: ungated` while it is off; on, `mw add -S done` is refused.
- Boards migrated from schema 5 start with every gate `off` (finished items are `judged: ungated`); new boards start at level `proof`. `ready`/`start`/`reopen` clear evidence and judgement; `done` records them again.
- Threat model: mw guards against lazy or confused agents, not hostile ones. An agent can edit the JSON or `edit -p` around a gate; the guard is friction plus an audit trail (`by`, `judged_by`, timestamps, notes).
- `mw show ID` prints the item's notes (timestamp, `[session]` author, text) without `-v`; `mw note ID TEXT` records `-s`/`MW_SESSION` as author.
- `mw version -j` prints `{version, schema}`; `mw next -j` prints `null` (exit 0) when nothing is ready and carries `level`, `gates` and `skipped`; `board -j` and `context -j` carry `level` and `gates`.

## Review and judgement

The loop with the judge gate on (set by a human; `auto` is off): a session claims, works, writes proof into the evidence folder, runs `mw done` and idles; the human runs `mw review`, then `mw judge ID` and `mw accept ID` or `mw reject ID REASON`.
- `mw review [-t SLUG] [-j]`: `judge` (items awaiting judgement, `×N` = rejections; `[]` while the gate is off), `blocked`, `acceptance` (only with that gate on) and `waves` whose members are all done (review-ready; each row carries `closeable`, true only when `mw wave close` would pass: steps ticked, members judged, evidence present). The delivery steps follow the review, so a wave is listed before they are ticked. `-j` = `{judge, blocked, acceptance, waves}`.
- Judgeable = a story or a work item with no story ancestor. A story appears once all its children are done, whatever its own status.
- `mw judge ID` prints Outcome, then Evidence (one folder per line; a story adds each child's) and Decision (one `[ ]` line per acceptance line).
- `mw accept ID` records `judged` and `judged_by`; a story with done children becomes done and judged together.
- `mw reject ID REASON [--evidence-gap]`: story back to `ready` plus a ready task `Fix: REASON` (inherits the acceptance); a child goes `ready` and reopens its done story. Refused in a closed wave. `--evidence-gap` latches the evidence gate.
- `accept`/`reject` are humans only (refused under `MW_SESSION` or `-s`; `--by NAME` without a terminal). With the judge gate on, `wave close` lists unjudged members and the board header counts done and judged.

## Releases

Releases are files, not commands: `releases/<version>.md` with front matter (`version`, `date`, `build`, `tested`, `items`, optional `wave`, optional `evidence` = the release item's own `<evidence>/<tenant>/<ID>/` folder) and free-text notes. From 0.3.30 a release file follows `releases/TEMPLATE.md`: the sections `## Restart needed?`, `## Defaults after upgrading` (what turns on or off), `## Side effects` (sound, downloads, files written) and `## Features by audience` with `### Coordinator`, `### Worker` and `### Human`, each with one example command in backticks. `scripts/check-release.sh <file>` enforces the sections for 0.3.30 and later, and treats an item id that is not on this board only as a note (it may live on another board; `CHECK_RELEASE_STRICT=1` makes it a failure). `mw update --notes` shows the notes of a range. See `releases/README.md`.

## Tenant and folder selection

`MW_SESSION`, `MW_TENANT`, `-s`, and `-t` select explicit context. Otherwise,
miniwaves uses the nearest folder default, the nearest configured tenant path,
then the first tenant that is not archived.

`mw tenant archive SLUG` hides a finished or parked tenant (its files stay); `mw tenant restore SLUG` brings it back.
`mw tenant tag SLUG +android +store -old` adds and removes tags; `--tag T` (repeatable, all must match) filters
`tenant list`, `board -A`, `list -A` and `log -A`.

Set a folder default with `mw tenant default SLUG`. Run `mw tenant default` to
inspect it or `mw tenant default -` to clear it.

The shared folder convention is:

- `~/datalake` — consumed inputs;
- `~/docs` — examples and specifications;
- `~/data` — stored data and generated documents;
- `~/tools` — shared tooling; `~/templates` — scaffolds (copy, never edit in place);
- `~/builds/<app>/<ver>` — artefacts; `~/evidence/<app>/<item>` — proof (screenshots, logs, crash pulls, repro fixtures); `~/scratch/<app>/<session>` — throwaway.

`mw dirs` prints all eight expanded paths. `mw dirs init` creates missing folders.

The locations are configurable per board with an optional top-level `folders`
key in `.miniwaves.json`, e.g. `{"datalake": "D:\\lake", "docs": "~/specs", "data": "out"}` (also `tools`, `templates`, `builds`, `evidence`, `scratch`) (a drive-letter path is absolute on Windows only; elsewhere it resolves under the home directory). Control characters are rejected.
Relative paths and a `~/` prefix resolve against the home directory; absolute
paths (including Windows drive paths) are kept. `mw dirs set
NAME PATH` writes the key. Prompts and `mw context` print the configured paths as a three-line sentence
(session prompts render `<builds>/<tenant>`, `<evidence>/<tenant>`,
`<scratch>/<tenant>/<session>`; dispatcher and coach render the roots):

```
Folders: code in the tenant repo (plans + ADRs + test fixtures inside); shared tooling ~/tools, scaffolds ~/templates (copy, never edit in place).
Artefacts ~/builds/<app>/<ver>; proof (screenshots, logs, crash pulls, repro fixtures) ~/evidence/<app>/<item>; throwaway ~/scratch/<app>.
Inputs ~/datalake, generated outputs ~/data, shared reference/specs/plans ~/docs/<topic>. Never write elsewhere; never commit builds, evidence or scratch.
```

Without the key the defaults above apply.

`mw note ID TEXT...` appends a timestamped note to any item or wave (any
status); `mw show ID` lists the notes. It never changes the status or the
block/done note.

## Needs you and decisions

`ask`, `answer` and `decide` append item events (`ask`, `answer`, `decide`; see internal/content/PROTOCOL.md). They work on any board: there is no gate and no job is needed, and they never change an item's status.

- `mw ask ID QUESTION... [-s NAME]` records a question for a human. Any session may ask. `--option TEXT`, repeated 2 to 4 times (distinct, case-insensitive), makes it a closed question: the options are stored on the ask event (`options`, omitted when empty; no schema change), listed by `mw review` as `[A | B]` and in `review -j` / `board -j` needs rows and `log -j`, and `mw answer` (human and answerer path) refuses any text that is not one of them (case-insensitive; the stored answer is the option text) and refuses `--accept`. Without `--option` nothing changes. From this version on mw keeps event fields it does not know when it rewrites the board; 0.3.23 and older drop `options`, so run 0.3.24 or later on every computer that shares a board.
- `mw answer ID TEXT... --by NAME` is human only, like `accept`: it is refused under `MW_SESSION` or `-s`, and `--by` is required when stdin is not a terminal. It is refused when the item has no open ask. `--accept` (no text) records a `decide` event "accepted: <the open ask>" on the item and then the `answer` "accepted": one command settles a digest ask whose recommendations the user takes as they are.
- **Answerer session.** `mw session start NAME --answerer PARENT` lets PARENT answer NAME's asks: `mw answer ID TEXT -s PARENT` or `mw answer ID --accept -s PARENT` (`MW_SESSION` works too, `--by` does not). It is allowed only when the open ask was made by NAME, NAME's answerer is PARENT, and PARENT is a registered session, in any tenant, that is not stopped (a coordinator on the job tenant answers workers on app tenants; the item is looked up in every tenant, `-t SLUG` narrows it, and an id that matches in two tenants is refused as ambiguous). The answerer counts only for asks made at or after it was set (`answerer_at` on the session record). A session never answers its own ask and the rule is not transitive; any other case is refused exactly as a session is today. The answer records `by: PARENT` and a note starting `ai: ` (an accept: `ai: accepted: <ask>` as the decide, `ai: accepted` as the answer), so log, show and needs say a session answered. An open ask from a session with a live answerer does not count in N (status line, review, board, jobs.md); it is listed as `for PARENT` (`for_answerers` in `review -j` and `board -j`, "For answerers" in jobs.md). If the answerer is stopped or unregistered the ask counts for the human again. An item behind an answerer-routed open ask is also kept out of the news "review" and "blocked" lists, as an item behind any open ask is. The answerer escalates with its own `mw ask ID ... -s PARENT` on the same item: that is the new open ask, by PARENT, and counts for the human. `accept`, `reject`, `edit -c` on a set acceptance and the gates stay human only.
- An **open ask** is the last `ask` of an item with no later `answer` and no later final event (`done`, `accept`) on that item (one answer closes every earlier ask). `mw done` prints `closed open ask from AGO: QUESTION` when it closes one; a `reopen` does not revive it, an `ask` after the final event is open.
- **N and B.** N (needs you) counts an item with an open ask, or a blocked item with no dependency; B counts a blocked item whose `mw block --on ID` names an open item. An item is counted once (ask, then review, then N/B), and a block on a done item counts as no dependency.
- `mw review` shows open asks as `needs you`, `mw review -j` and `mw board -j` gain `needs` (`[{tenant, item, question, by, at}]`, always an array), and the text `mw board` prints a `NEEDS YOU` block.
- `mw decide TEXT... [--by NAME] [-b WHY] [-p ID]` is open to humans and sessions. With `-s` (or `MW_SESSION`) the event is recorded by that session and a `--by NAME` becomes `(for NAME)` at the end of the note; without a session it is recorded by `--by NAME` (required when stdin is not a terminal), else the login name. It appends a `decide` event to `-p ID`, else to the tenant's `Decisions` chore, created on first use (already `done`, so it never holds the tenant open). `-b WHY` is stored as `(why: WHY)` at the end of the note.

## Discovering boards

`mw boards [DIR] [--depth N] [--up] [-j]` lists the boards under DIR (default `.`) so plugins need no setup.

- `--depth N` is 1..6; the default is your `discover.depth` (4, see "Per-user config"). `--up` also adds the nearest ancestor board.
- It reads only each `.miniwaves.json` (no tenant files, no locks, no writes). An index over 1 MB is listed as an error entry, not read.
- It skips dot folders, `node_modules`, `build`, `dist`, `vendor`, symlinks and, on Windows, `AppData`.
- On macOS, `--up` never stats ancestors inside the protected folders (`~/Documents`, `~/Desktop`, `~/Downloads`, `~/Library`, `~/Movies`, `~/Music`, `~/Pictures`) unless DIR itself starts inside one, so it raises no permission prompt.
- It stops at 200 boards or 5 s and says so (`truncated`, `reason`). An unreadable index is listed with `error`.
- `-j` prints `{"root","boards":[{"dir","path","name","schema","tenants":[{"slug","name","archived"}],"error"?}],"truncated","reason"}`.

## Resumable log (`log --since`)

`mw log [-t SLUG | -A] --since CURSOR|start [-n N] [-j]` is an event feed a poller can resume. It lists, oldest first, the events the cursor has not delivered, then a `next` cursor (`-j`: `{"events": [...], "next": "..."}`, each event with a `key`; text: a last `next: CURSOR` line). `--since ""` and `--since start` return everything; `-n` keeps the first N and `next` resumes after them.

`mw log --follow` polls the board (every 2 s, `--poll SEC`) and prints new events as they arrive, oldest first, starting from now (the first read is retried a few times if the board is mid-write; `--since CURSOR|start` catches up first; `-j` is one JSON object per line). With `--exec` it also runs your `alerts.exec` for each event whose action is listed in `alerts.on` (an empty `alerts.on` runs nothing). The command is an argv array, never a shell; the event is written as JSON (`ts`, `tenant`, `item`, `action`, `by`, `note`, `key`) to a private temp file whose path is appended as the last argument, stdin is closed, it has 30 s (and 5 s more to release its pipes, so a child that keeps them open cannot hang the feed), and a failure goes to stderr without stopping the feed. On Windows a `.bat` or `.cmd` `alerts.exec` runs through `cmd.exe`, so its arguments get cmd parsing (the temp file path is the only argument mw adds); use an `.exe` or `pwsh -File` for exact argv. `MW_ALERT_EXEC` (the same JSON array) overrides `alerts.exec`; the tests use it as a stub. Board text only ever reaches the command inside that file. With `-A` the tenant list is fixed when the feed starts: a tenant added later is not followed. Each followed tenant has its own cursor, so one that is archived and restored while the feed runs does not replay its history.

- The cursor is opaque and bounded (base64 of the newest delivered time and 8-byte hashes of the delivered events stamped within the 24 hours before it). An event's key is `tenant/item/H`, H being 12 hex digits of a hash of the event's stamp, action, actor and note, so a `git merge` that reorders events never moves a key.
- Each read returns the events stamped after the cursor time, plus those stamped within the 24h window up to it whose key hash is not in the cursor. An event from another clone, or from a tenant that stamped before another tenant's save, is returned exactly once when it reaches the board, even with an older stamp. One older than the window is not returned: read from `start` to see it. The window is fixed at 24 hours.
- `--since-file PATH` reads the cursor from PATH (a missing file means `start`) and writes the next cursor back atomically, so the cursor need not fit on a command line. Do not combine it with `--since`.
- `mw archive` removes whole items from the feed; their keys fall out of the cursor and nothing is replayed.

## Per-user config

Personal choices live outside the committed board, in `mw-user.json` under `os.UserConfigDir()/miniwaves/` (`MW_USER_CONFIG` overrides the path). `mw user` works without a board.

```text
mw user show [-j]            # the values and the file's path
mw user get [KEY] [-j]       # every settings key (or one) with its effective value and source (default, user or board)
mw user set KEY=VALUE...     # validates every key and value, then writes the file (mode 0600); an empty VALUE unsets a key
mw configure                 # walk the settings in a terminal; Enter keeps, a number picks, d resets, t test-plays a fanfare; nothing is written before Save
mw configure --show [-j]     # the same as user get
# fanfare.hours is listed with the fanfare keys: default workdays 08:00-18:00; set always to play at any time
mw user fanfare-defaults     # fanfare.enabled=true and fanfare.use=all, only where unset (install and update run it)
mw configure KEY=VALUE...    # validate and save without prompting
```

`mw configure` without a terminal on stdin prints the settings plus a hint and exits 0; it never reads stdin then. It uses plain stdin and stdout, so it works on Windows too. `user get -j` prints `{"keys":[{"key","value","default","source","group","choices"}]}`: `value` is the effective value, `source` is `default`, `user` or `board` (only `fanfare.enabled`, when the board runs `mw fanfare set enabled=false`), `group` is one of fanfare, status (the chat bar), discover, wip, and `choices` lists the allowed values (empty for free text). These keys are per user and never stored on a board; an invalid value is refused with a non-zero exit.

mw shows no notification, banner or dialog of its own: sound only (see Fanfare); your own `alerts.exec` (run by `mw log --follow --exec`) is unaffected.

| Key | Allowed | Default | Meaning |
|---|---|---|---|
| `fanfare.enabled` | `true`, `false` | `false` (`mw user fanfare-defaults` sets `true` at install) | play fanfares; a board that runs `mw fanfare set enabled=false` still wins (see Fanfare) |
| `fanfare.use` | a set name or `all` | `all` | the fanfare set to play |
| `fanfare.use.needs-you`, `.done`, `.finale`, `.failed`, `.released`, `.online` | a set name or `all` | empty (follows `fanfare.use`) | the set for one event (`mw fanfare use NAME --event E,...` writes them) |
| `fanfare.event_volume` | a number above 0 up to 4 | `0.3` | volume of clips from event-only pairs such as `im` (movie clips keep `volume`) |
| `fanfare.schedule` | `work-hours`, `do-not-disturb`, `always`, `custom` | `work-hours` | when sounds play. `work-hours`: only inside `fanfare.hours`, minus `fanfare.lunch` on workdays (a plain-words choice in `mw configure`: "Play sounds only during work hours"). `do-not-disturb`: any time EXCEPT inside `fanfare.quiet` ("Play sounds except during do-not-disturb hours"). `always`: no gate ("Always"). `custom`: your own rules in `fanfare.custom` ("Custom (my own rules)"). **Compatibility:** with no explicit `fanfare.schedule`, an explicit `fanfare.quiet` with no explicit `fanfare.hours` or `fanfare.lunch` is read as `do-not-disturb` (setups from 0.3.28 keep their meaning). `mw fanfare set schedule=NAME` and `mw fanfare list` show the choice and its resolved window; `mw fanfare test` and `mw leave test` ignore it |
| `fanfare.hours` | days and `HH:MM-HH:MM`, e.g. `Mon-Fri 09:00-17:00`; `workdays`, `weekend`, `Mon,Wed`, `Sun-Thu`; several entries separated by `;` or `,`; `always`; `never` | `workdays 08:00-18:00`, or the typical office hours of your region where known (see "Regional defaults") | when sounds MAY play (fanfare, finale, `mw fanfare play`, the leave cue, `mw leave now`); anything outside is silent, weekends included. `workdays` are your region's working days (CLDR weekend data, region from the OS locale; Sat/Sun when unknown: Sun-Thu in SA/IL, Sat-Thu in IR). A range across midnight belongs to the day it starts on. An invalid value warns and falls back to the default. `mw fanfare test` and `mw leave test` ignore it. `mw fanfare set hours=always` restores sounds at any time |
| `fanfare.lunch` | `HH:MM-HH:MM` or `off` | `12:00-13:00`, or the lunch of your region where known | the lunch break: quiet on workdays, under `work-hours` only (`do-not-disturb`, `custom` and `always` ignore it: put lunch in your own rules there). People differ (about 12-13 in much of Europe and the US, 12-14 in China, 14-16 in Spain), so change it with `mw fanfare set lunch=14:00-16:00`; `off` removes it. An invalid value warns and uses the default |
| `fanfare.quiet` | the same days and times syntax as `fanfare.hours` (`Mon-Fri 22:00-08:00; Sat,Sun`, `weekend`, `never`); a plain `HH:MM-HH:MM` (may cross midnight) stays valid; a day list alone means the whole day | `22:00-08:00` | the do-not-disturb hours: under `do-not-disturb` nothing plays inside them. Under `work-hours` an explicit value still silences on top of the hours and the lunch |
| `fanfare.custom` | `allow` and `quiet` entries separated by `;`, each with days and times | empty | the rules of `schedule=custom`, e.g. `allow Mon-Fri 09:00-17:00; allow Sat 10:00-12:00; quiet Mon-Fri 12:00-13:00`. A time is allowed when it matches at least one `allow` entry and no `quiet` entry; with no `allow` entry everything not quiet is allowed. An invalid or empty value warns and plays nothing (never always-on) |
| `status.show` | `true`, `false` | `true` | show the mw line in the chat status bar (`mw status --line`) |
| `discover.home` | `true`, `false` | `true` | also look for boards under your home folder |
| `discover.depth` | `1`..`6` | `4` | folder levels to search |
| `wip.session` | `true`, `false` | `false` | one task per session: `mw start` (and `next --claim`) by a session that already has another item doing is refused with code `WIP_LIMIT` and a message naming that item; restarting its own item is fine. Applies to named sessions and the implicit `local` session; off = unchanged |

Two older keys are set the same way and are not part of `user get`:

| Key | Value |
|---|---|
| `alerts.on` | comma list of event names (lowercase letters, digits, `.` `_` `-`) |
| `alerts.exec` | a JSON argv array, for example `["notify-send","mw"]`; stored as data; run only by `mw log --follow --exec`, never through a shell |

Writes (`user set`, `configure`, `user fanfare-defaults`) take `mw-user.json.lock` and re-read the file inside it, so concurrent writers lose nothing. On Unix mw refuses to read the file when it is group- or world-writable (`chmod 600` fixes it), because `alerts.exec` names a command. On Windows there are no comparable mode bits and no check is made. A broken file never fails a board command: fanfare ignores it with one note on stderr. `mw log --follow --exec` runs `alerts.exec` (see `mw log --follow` below).

## Coordinated jobs

A job groups tenants under one coordinator. mw only stores the config and ships prompts and data; it never starts a session. The config lives in `.miniwaves.json` as an omitempty `jobs` object keyed by job id (a tenant carries `"job": ID`), in schema 9 (a board from 0.2.x needs `mw migrate`, which only bumps the version; a 0.2.8 or older mw then refuses the board instead of silently rewriting the index without `jobs`, `job` and fanfare `sets`).

JSON uses snake_case keys like every other `-j` output: the board and `jobs show -j` store `news_out` and `news_url`, and `user show -j` has `alerts_on`, `alerts_exec`, `fanfare_enabled`, `fanfare_use`. `news_releases`, `metrics`, `tracker` and `tracker_url` are plain snake_case in both places; the snake_case names `news_out` and `news_url` also work in `mw jobs set`. The dotted CLI keys stay (`mw jobs set ID news.out=...`, `mw user set fanfare.use=...`). `mw jobs enable` prints `moved SLUG from job OLD` when a tenant leaves another job.

```text
mw jobs enable ID -t SLUG...        # create the job if needed and put the tenants in it (-t repeats or takes a comma list)
mw jobs disable ID [-t SLUG]        # clear the tenants (all, or one); the job's data stays
mw jobs set ID KEY=VALUE...         # every key and value is validated; nothing is stored when one is refused; an empty VALUE resets the key
mw jobs show [ID] [-j]              # effective values (defaults applied) and the job's tenants
```

| Key | Default | Rule |
|---|---|---|
| `title` | the id | up to 120 characters |
| `description` | none | one line, up to 120 characters, no control characters; shown by `jobs show` and under the title in `mw news` |
| `max_workers` | `4` | 1..32 |
| `worktrees` | `on` | `on` or `off` |
| `lock` | none | a command name only (`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`), never a command line |
| `news.out` | `docs/news/<job>/` | relative, cleaned, inside the workspace: no `..`, no absolute path, no `~`, no drive |
| `news.url` | none | an `http(s)` URL; the link to the job's own page (mw never replaces that page) |
| `news_releases` | `<news.out>/releases` | the folder of numbered releases; a path with the `news.out` rules, never at or under `.miniwaves/`, `.miniwaves.json` or their locks and backups |
| `metrics` | none | a path to the job's `metrics.json` (the `news.out` rules; see "Metrics") |
| `tracker` | none | one of `jira linear youtrack github gitlab azure shortcut clickup asana`; off unless set (see "Tickets") |
| `tracker_url` | none | the tracker's base URL: https only, no query, fragment or credentials; a trailing `/` is trimmed; clickup and asana may leave it empty |
| `summary` | none | a path with the `news.out` rules |
| `ceremonies` | none | a comma list of `review`, `planning`, `triage`, `spike`; an unknown name is refused; stored in that order without duplicates; only the listed ceremonies reach the dispatcher prompt (see "Ceremonies") |
| `ready_min` | `3` (shown once `ceremonies` is set) | 1..20; the planning trigger: fewer ready items than this |

Job ids match `^[a-z0-9][a-z0-9-]{0,31}$`. `jobs show` is a read; the other three write the index. Values are data: nothing here is executed.

## News

`mw news` builds one **model** per job (version 1: `job`, `release`, `now`, `happened`, `next`, `metrics`, `summary`) from board data only (no network, no publishing) and draws every format from it, so a number is computed once. The default view (`md`, and the `status.md` draft) is a **tabloid edition**: what happened since the latest published edition, proof where the user should see it, and a short look ahead. `mw jobs` (`mw board --md`) is the other half: what is running now. The `text` format stays the 70-column gopher-style **bulletin** (masthead `RELEASE N / date` or `DRAFT - NOT RELEASED`, sections `1. IN SHORT` to `5. METRICS`, item lines with a type character, ASCII metric bars, a release footer; lists show their top rows and then `... N more (see full board)`); `json` is the model.

```text
mw news [--job ID] [--full] [--format md|html|text|json] [--tenant SLUG] [-o PATH|-] [-j]
mw news --job ID --release [--force] [--format ...] [-j]
```

- **Formats.** `md` is the tabloid edition: masthead `# <Job> News — Edition N+1 (draft)` (a release: `Edition N`) with the line `since Edition N, <date> · up to <date>`; a **lead story** (an H2 headline and one or two sentences, chosen by rule from real data, never invented: the newest release work done (a chore that recorded a release-notes file such as `release.txt`; the title is never read), else the newest milestone closed, else the tenant with the most items done, else an item that needs the user, else a count of what else happened); **Also in this edition** (other done items and closed milestones, 8 then `+N more`, plus one line for changed metric rows); a **Needs you** blockquote (always shown when anything needs the user, 5 then `+N more`); **Proof** (below); **Coming up** (at most five lines: in progress, awaiting review, up next, open milestones with done/total, blocked); and a footer linking `jobs.md` and the edition archive. An edition with nothing new says `Quiet edition — nothing new since Edition N` and still shows Coming up. Sections with nothing in them are left out. **Proof** is only for things worth seeing: items awaiting review (first; images embedded, other files linked), release work (images plus one link, its release-notes file) and done items that have image evidence (png, jpg, jpeg, gif, webp in their evidence folder). Images are embedded as `![ID file](path)` (path relative to the output file when it sits under it, else absolute; at most 6 images); a plain text or log file of an ordinary done item is never proof. The implicit `local` session is not named as the author. In a multi-job edition (`-o FILE`, `-o -`), a job with nothing new, nothing running and nothing needing the user is left out unless every job is quiet; with `--job` it always shows. Coming up cuts titles at 80 characters with `…`. `html` has the same structure (escaped, images as `<img>`, system fonts, light and dark); `text` is the bare bulletin; `json` is the model, whose items gain `proof` (`[{path, image}]`, at most 4 per done or review item, absolute slash paths) when they have evidence. A ticket with a link is linked on the item line. The mw-jobs `/mw-publish` uploads local images as artifact assets, so the published page never points at local paths. `--width` is accepted for `--format text` and ignored (the bulletin is always 70 columns); it is refused for the other formats. A job's own page (`news_url`) is never replaced by mw.
- **Draft.** Without `--release`, the output is the draft since the latest release (`release.number` is `null`; `release.previous` names the release it follows, `release.changes` counts the events and changed metric rows). It is a function of the board and the window, so an unchanged board gives identical bytes. Default: every job, one file each at `<news.out>/status.md` (`.html` with `--format html`); with no job at all, the workspace to `docs/news/status.md`. Two jobs that resolve to the same file share one combined document. `text` and `json` print to stdout and write a file only with `-o PATH` (no `news.out`, no sidecar); `-o -` prints md or html to stdout. `-j` prints `[{job, path, written}]` and is an error without a file target. `--format json` needs `--job` when several jobs exist.
- **Model limits.** Every list has a cap and a `more` count: the `now` lists hold 50, `milestones.open` 200, each `happened` list 100, `next.ready` 10, `next_milestones` 5. No item text is longer than 200 characters and the whole model stays under 1 MB (`truncated: true` marks rows dropped to fit). Item shape: `{tenant, id, title, note, since, by}` plus `release: true` on done release work, and `ticket`, `ticket_label`, `ticket_url` when the item has a ticket. Asks are gathered from every tenant of the job in one run, so a pane needs one mw call per job per poll. `now.tenants` lists `{slug, name, counts{needs, review, blocked, doing, ready, done, total}, last_change}` per tenant, sorted by attention (needs, review, blocked, newest change, slug), at most 2000 rows plus `more` (a row is about 150 bytes; the 1 MB guard trims tenant rows after the item lists). For the agile and kanban pane styles the model also has `now.backlog` (`{items[], count}`: the ready queue in order, then drafts by creation, items carrying `state` ready or draft, cap 50 plus `more`), `counts.draft`, `now.recent_done` (the last 10 done items, `since` = done time, with `milestone` and `milestone_title`), `now.sprint` (`null`, or the open wave nearest to done: `{kind: "wave", tenant, id, title, done, total, items[] with state todo|doing|review|blocked|done and needs, more}`, items capped at 50), and in `happened` the flow lists `moved_to_doing` (start events) and `moved_to_review` (a done item that awaits the judge, or a block that starts `awaiting review`), capped like the others; done items carry their `milestone`. Flow events never make a release non-empty. `--tenant SLUG` (json only) gives the same model for one tenant; the release window stays job-wide, and `--tenant` is refused with `--release`. Measured on temp boards: 100 tenants x 30 items about 0.1 s and 137 KB; 1000 tenants x 10 items about 0.45 s (mostly one lock and one read per tenant file) and 470 KB. A blocked item whose latest block reason starts with `awaiting review` is listed under `review`, not `blocked` (`mw review -j` has the same `review` list).
- **Full.** `--full` (draft only) drops the per-list row caps of the model and the bulletin in every format: every row is listed, every `more` is 0, and `caps` reports 0 (uncapped). The 200-character item text and the 1 MB model guard stay. When the guard still has to drop rows, the bulletin prints exactly one line `trimmed: N rows`, and the json model carries `full: true` and `trimmed_rows: N` (both absent without `--full`). `--full --release` is refused (a frozen release keeps the caps). `--full` is allowed only with `-o FILE`, `-o -` (stdout), `--format json` or `--format text`; it never rewrites the desk's `status.md` draft.
- **Releases.** An edition is a release: `--release` cuts release N+1 under the board lock (the job lock) with atomic writes: `RELEASE_DIR/N.json` (the frozen model), `N.md`, `N.html`, then `latest` (the number). `RELEASE_DIR` is the job key `news_releases`, default `<news.out dir>/releases` (`jobs show` prints the effective path). The next number is above every `N.*` file and `latest`, so a half-written or pruned archive never reuses a number; a failed run removes its own files. A corrupt `N.json` makes `--release` refuse (the error names the file), while a draft warns on stderr and compares with the newest readable release. Release N compares with release N-1 (the window is `(N-1.at, N.at]`, metric changes are against N-1's frozen metrics); release 1 compares with the start. An empty release (nothing in the `happened` lists and no changed metric row; edits, notes, steps and ready/start events do not count) is refused with exit 0 and `nothing new since release N` unless `--force`. Releases live only in the releases folder: `news.out` always holds the draft, and a job's own published page (`news_url`) is its desk's business. Nothing cuts a release automatically: the news desk tick only refreshes the draft. `-j` prints `{job, released, number, path, message}`; `--format json` also prints the model.
- **Metrics.** The job key `metrics` names a `metrics.json` that the job's own tooling writes (temp file plus rename). It is read as data: confined to the workspace, a regular file, at most 256 KB, at most 8 sections of at most 40 rows, `title`, `name`, `unit` and legend names at most 60 characters and `note` at most 120 (control characters are stripped), finite numbers, counts integers >= 0, `done` <= `total`; unknown fields are ignored, row names are unique within a section, values and targets are at most 1e12 in size, and data after the JSON document is refused. Kinds: `split` (`good warn bad none`, drawn `[#####=====xxxx....]`), `progress` (`done total`, or `not started`), `value` (`value`, `unit`, `target`, `better`). An invalid file gives `{error}` in the model and `metrics file invalid: REASON` in the bulletin. A higher `version` gives a `newer metrics format` notice (what can be read is still shown). No key or no file means no section. Deltas (`delta{field: n}`, drawn `▲n`/`▼n`) are against the previous release's frozen metrics. Full format: `docs/specs/metrics.md`.
- **Tickets (optional, off by default).** A job may name one issue tracker (`mw jobs set ID tracker=jira tracker_url=https://acme.atlassian.net`) and an item may carry one ticket from it (`mw add task TITLE --ticket MOB-142`, `mw edit ID ticket=MOB-142`, `ticket=` clears it). mw validates the ticket against the tracker kind, stores it in canonical form, and builds the link from a fixed template; it never calls the tracker. A ticket is refused when the job has no tracker. mw ids (`TSK-011`) are never taken as tickets and the mw id is always in the model.

  | `tracker` | Accepted | Shown as | Link |
  |---|---|---|---|
  | `jira` | `MOB-142` | MOB-142 | `{base}/browse/{key}` |
  | `linear` | `ENG-42` | ENG-42 | `{base}/issue/{key}` |
  | `youtrack` | `APP-7` | APP-7 | `{base}/issue/{key}` |
  | `github` | `123`, `#123` | #123 | `{base}/issues/{n}` |
  | `gitlab` | `123`, `#123` | #123 | `{base}/-/issues/{n}` |
  | `azure` | `123`, `AB#123` | AB#123 | `{base}/_workitems/edit/{n}` |
  | `shortcut` | `123`, `sc-123` | sc-123 | `{base}/story/{n}` |
  | `clickup` | `86abc12xy`, `#86abc12xy` | #86abc12xy | `https://app.clickup.com/t/{id}` |
  | `asana` | `1203456789012345` | Asana 1203456789012345 | `https://app.asana.com/0/0/{gid}` |

  Key kinds are upper-cased before checking (`^[A-Z][A-Z0-9_]{0,9}-[0-9]{1,9}$`). A ticket under an unknown or newer `tracker` value is kept and shown as plain text, without a link. In the bulletin a ticket shows as `[MOB-142]` after the title (a link in html, a link in the list after the md block, plain text in `text`). `list -j` and `show -j` carry `ticket`. With no tracker and no tickets every output is identical to a board without the feature.
- **Safety.** `news.out`, `news_releases`, `metrics` and `summary` are checked each run: relative, no `..`, no absolute path, no `~`, and inside the workspace after symlinks are resolved. Only `-o` may point elsewhere. `summary` is read as data: a regular file, at most 20 KB, shown under 1. IN SHORT (a FIFO or device is ignored). Board text is stripped of control characters and bidi marks in every format; md backslash-escapes every Markdown character of board text (`|`, `<`, backticks, brackets, `&`) and html escapes everything, so a title such as `<script>` stays inert.
- **Locking and writes.** A file is rewritten only when the content changed (hash in `PATH.hash`); otherwise it prints `unchanged PATH`. `news` takes the board lock like any write, except when it only prints (`-o -`, or `--format text|json` without `-o`, and never with `--release`).

### Roles (prompts)

```text
mw get-prompt dispatcher [NAME] [--job ID] [-j]
mw get-prompt newsdesk [NAME] [--job ID] [-j]
```

- **dispatcher** routes work and reviews it. For sessions it spawns, the review loop is: the worker signals `mw note ID "ready for review"` and stays `doing`; the dispatcher reviews the diff, merges, re-runs the tests, then runs `mw done`. One task per session; a brief ends with "ping when ready, need input, or idle"; a question only a human can answer goes through `mw ask`. wr builders are unchanged: they keep `mw done` / `mw block`.
- **newsdesk** runs `mw news`, tells the human what changed in a few lines, keeps the human docs current, and alerts only on two events: a milestone closed or a new needs-you item. It never edits code, the board or the plan.
- `--job ID` fills the variables from `jobs.<ID>`: `max_workers`, `worktrees`, `lock` (the dispatcher), `title`, `news.out`, `news.url` (the newsdesk). Without `--job` the defaults apply (4 workers, worktrees on, no lock). An unknown job is an error. Prompts are embedded in mw and never read from repo files.

### Ceremonies

A ceremony is an ordinary **chore item** titled by its trigger (`Review WAV-003`, `Planning 2026-10-22`), done by a session with a role (`-a review`, `-a planner`, `-a spike`) and judged by the usual review, judge and accept/reject flow. mw adds no commands and no timers: it ships only embedded prompt text and two job keys. Retry (STALE, `session stop --release`), gates, burndown and the pane apply unchanged. Design: `docs/specs/ceremonies.md`.

```text
mw jobs set ID ceremonies=review,planning,triage,spike ready_min=3
mw get-prompt dispatcher --job ID      # now carries the Ceremonies section for the listed names only
mw get-prompt session NAME -t SLUG -a review|planner|spike
```

| Ceremony | Trigger (found by the dispatcher) | Session role | Output |
|---|---|---|---|
| `review` | `mw review -j` lists a wave (all members done; steps may still be open) | `review` | demo script, the evidence that exists per done member (screenshots only for UI items; members without evidence are listed, not blocked on), done items outside the wave, and lessons in `<evidence>/<tenant>/WAV-NNN/`; the ask goes on the review chore, which stays blocked until answered; at most one `mw ask` listing proposed `mw decide`, gate or protocol commands; a release wave reaching `merge` gets one `ask` before merge, push or tag |
| `planning` | fewer than `ready_min` ready items | `planner` | splits, order and duplicates as notes (a duplicate: the cut is proposed in the digest, a human cuts); may note stale `doing` stories (all children done); acceptance proposals through one `mw ask` on the planning chore, which stays blocked until answered (sessions cannot `edit -c`); empty board: exits early with a one-line digest. An open ask does not stop `mw done` in code, so the prompt, not mw, keeps the chore blocked; a bug titled `URGENT...` is dispatched first |
| `triage` | a block older than 2h | the dispatcher | classify: needs a human (one digest ask), dependency (note, reorder), technical (a `Fix:` task), stale (`mw ready`) |
| `spike` | planning or triage finds something uncertain | `spike` | question, attempts, evidence and recommendation in `<evidence>/<tenant>/SPK-NNN/` and the `done` text; throwaway branch, never merged; STALE is the time box; the dispatcher records the recommendation with `mw decide` |

Rules, all in the dispatcher prompt: the dispatcher checks `mw list -k chore` for the trigger title before adding a chore; at most one ceremony session per job at a time and at most 4 per day; at most one `mw ask` per ceremony run; ceremonies touch only inbox and ready items, never `doing` ones; evidence is what exists (logs, harness output), screenshots only for UI items. It is best-effort: with no dispatcher running nothing fires, and any ceremony can be started by hand (add the chore, start a session with the role). A job without `ceremonies` gets today's dispatcher prompt unchanged.

**Prompts are never read from repo files.** The dispatcher and session prompts are embedded in the mw binary, and ceremony output (notes, evidence, asks) is data: it is never fed back into a prompt as instructions.

**Steps only a human performs.** The protocol steps `merge`, push and tag change main or publish, so no session or ceremony does them: the dispatcher raises one `mw ask` and a human runs them. See internal/content/PROTOCOL.md.

### Kit

```text
mw init --kit coordinated --job ID
```

Writes files only, into the workspace folder: `PLAN.md` (a plan skeleton), `NEWSDESK.md` (the news desk's page spec), `buildlock.sh` and `buildlock.ps1` (a lock made with `mkdir`, so it works on macOS, Linux and Windows; `./buildlock.sh CMD...` waits up to `BUILDLOCK_TIMEOUT` seconds, default 1800, then exits 75; a lock whose owner process is gone is taken over; `BUILDLOCK_DIR` moves the lock folder; `MW_LOAD_MAX` adds an optional load gate, see "Machine load"). It never overwrites a file: existing ones are listed as skipped, so a second run changes nothing. It creates job ID if missing, like `mw jobs enable` with no tenants (add them with `mw jobs enable ID -t SLUG`), and prints the two `mw get-prompt ... --job ID` commands. It writes the index only when it creates the job. Set `mw jobs set ID lock=buildlock.sh` to put the lock into the dispatcher prompt.

### Reap and job roles

When a tenant's job exists (`mw jobs`), `mw session reap` skips sessions whose role (`-a`) is `dispatcher` or `newsdesk` by default, with no new flag, so a runner's plain `mw session reap -t T --older-than X` leaves the coordinator alone. `--except NAME,NAME` still skips any other session. A tenant with no job, or one that left it, reaps exactly as before. Each spared session is printed as `spared ROLE session NAME (job ID)` when it was otherwise due, and `-j` lists them under `spared` (`[{session, tenant, role, job}]`).

## Reports for humans

`mw news --style` prints a short plain-language report for people who do not read the board. Three report styles:

- **BLUF** (Bottom Line Up Front): the conclusion or request comes first, then only the details needed to act. Readers may stop after the first line.
- **RAG** (Red, Amber, Green): one colour per item. 🔴 red is blocked or failing and needs a decision, 🟠 amber is at risk and worth watching, 🟢 green is on track.
- **PPP** (Progress, Plans, Problems): a short status report. mw prints it as Done, Problems and Next.

```text
mw news --style bluf|rag|ppp [--since DATE|CURSOR] [-A | -t SLUG | --job ID] [--archived]
                             [--format md|text|html|json] [-o PATH|-]
```

```text
mw news --style bluf -t shop            # bottom line, then the RAG list, for one tenant
mw news --style ppp --job web --format text -o -   # Done / Problems / Next as plain text
mw news --style rag -A --since 2026-12-01 --format json   # every tenant, machine-readable
```

Sample (`mw news --style ppp -A`, two tenants):

```text
**Needs a decision: 1 red: shop: Checkout crashes on launch. Blocked: waiting for a fix to the payment service.**

## Done

- 🟢 shop: The new home page is live in all regions

## Problems

- 🔴 shop: Checkout crashes on launch. Blocked: waiting for a fix to the payment service

## Next

- 🟢 cart: Totals are rounded wrong
- 🟢 shop: Add dark mode
```

**Styles and formats.** `bluf` is the bottom-line sentence, then the list (red, amber, green, then done). `rag` is the list alone. `ppp` is the bottom line, then Done, Problems (red, then amber) and Next (doing before ready); an empty section prints `Nothing.`. Formats are `md` (default), `text` (no markdown), `html` (an `<article>` fragment, all text escaped) and `json` (keys `style`, `bluf`, `counts`, `items`; schema in `docs/specs/news-model.md`). The report goes to stdout, or to `-o PATH`. `--release`, `--full`, `--width` and `-j` are not available with `--style`.

**RAG rules.** mw uses only data it has:

- 🔴 red: the item is blocked, or its last real event is a reject.
- 🟠 amber: it was reopened or rejected at least once, or it is `doing` and stalled.
- 🟢 green: every other active item, and every item done in the window.

**Window.** `done` means done since `--since`. Without `--since` it is since the latest release of the job, else the last 24 hours. `--since` takes a date (read as local time, converted to UTC) or a cursor as in `mw log --since`. Archived items and archived tenants are left out unless `--archived`. `-A` skips hidden tenants. A line carries the node name (`[node-a]`) when the item belongs to one. Inbox items and ready prompts and stories are not listed.

**How a line is worded.** Each line stands on its own: the item's `plain` text (else its title with the tenant name in front), then the reason it is red or amber (the block reason, the reject note or the last note). A done line uses the item's `outcome`; without one it falls back to the title plus the `done` verification text. When several tenants are listed (`-A`), `plain` and `outcome` get the app name in front (`shop: …`). In `bluf` and `rag`, done lines start with `Done: `. Set the optional fields yourself:

```text
mw edit ID plain="Checkout crashes on launch"   # a short human title; plain=- clears it
mw done ID "what you checked" --evidence FILE --says "The new home page is live in all regions"
mw edit ID outcome="..."                         # outcome=- (or empty) clears it
```

`outcome` is cleared when an item is reopened, rejected or released, so an old outcome never describes new work; `plain` stays. Boards written before 0.3.33 have neither field and every report still works from titles and notes. An older mw keeps the keys it does not know; the order of keys in the board file may change when a newer mw saves it.

**Write `plain` and `outcome` in plain language: short sentences, common words, active voice** ("We fixed the crash", not "The crash was remediated"). The reader should understand it on the first read, without knowing the board.

## Fanfare

An optional sound for every done (task beep), wave close (milestone) and tenant finished (finale), off by default. `mw fanfare` shows the config and the collection (`-j` adds `playing`, the count of players mw started that still run, and `playing_finale`, true while one of them is a finale; the mw-jobs Stop button reads them); `mw fanfare set enabled=true milestone_seconds=20 finale_seconds=240 volume=1 dir=~/fanfare-finale-songs` changes it (stored as `"fanfare"` in `.miniwaves.json`); `mw fanfare test [task|milestone|finale]` plays one clip (or the task beep) now; `mw fanfare list` lists the pair folders; `mw fanfare fetch` downloads the collection; `mw fanfare stop` kills the players mw started, from any terminal.

Who decides whether it plays: the board's `fanfare.enabled` applies until you set `fanfare.enabled` for yourself (`mw user set`, `mw configure`; install and update set `true` where it is unset). Your value then overrides the board's, with one exception: a board that explicitly runs `mw fanfare set enabled=false` wins over the user layer (`mw user get` then shows `fanfare.enabled=false`, source `board`). Boards written before 0.3.4 stored `"enabled": false` for "never set", which looks the same as that explicit off, so mw cannot tell them apart and leaves them alone; when such an off silences a user who turned fanfare on, `mw fanfare` (and `-j`, key `hint`) prints `board says off; mw fanfare set enabled=true to follow your setting`. `mw fanfare use NAME` is not a board decision about on/off. `fanfare.use` is the user's set choice. With no fanfare songs on disk a built-in fanfare plays: a short WAV generated by `scripts/gen_fanfare_default.py` (shipped in the repo) and cached in the user cache dir. `MW_NO_FANFARE=1` or `MW_NO_PLUGINS=1` stops install and update from setting the defaults.

- Three levels. **Task**: every `mw done` plays a short system beep (macOS `afplay` Glass.aiff; Linux `paplay` complete.oga if installed; none on Windows), at most one per second across all boards (a timestamp file in the user cache dir; if it cannot be written the beep just sounds), no banner; `mw fanfare set task_beep=false` turns it off (default on). **Milestone** and **finale** are below; the higher level wins on the same `done`, so a done that closes a wave or finishes the tenant gets no extra beep. A milestone or finale needs a batch of two or more items done since the tenant was last finished; a lone task gets only the task beep.
- One clip at a time: a milestone or finale that starts while another mw clip still plays stops it first (the newest wins). A task beep never stops a clip.
- `mw wave close` plays the first `milestone_seconds` (default 15) of a random pair's `fanfare` track. A tenant becoming finished plays the first `finale_seconds` (default 60) of the pair's `finale` track. Finished means: after a `done` or `wave close` the tenant has at least one item, none in inbox/ready/doing/blocked (an open wave counts as an item), and `fanfare_finale_at` is not yet set. It fires once per transition: the stamp is stored on the tenant and cleared when a non-done item appears. A close that also finishes the tenant plays the finale only.
- Sets: `mw fanfare sets add NAME PAIR...` (pair folders of the collection; name `[a-z0-9-]`, max 32, not `all`) groups pairs, `sets drop NAME [PAIR...]` removes pairs or the set, `mw fanfare sets [-j]` lists them (pairs marked playable, unplayable or missing), and `mw fanfare use NAME|all` picks the active set (`"sets"` and `"use"` in the `"fanfare"` object). Wave close, finale and `test` pick only from the active set; a set with no playable pair falls back to all with a `mw: fanfare:` note on stderr. `mw fanfare -j` keeps its long-standing keys (config, dir, ready, unplayable, incomplete, empty, manifest) and adds enabled, use, sets, pairs (name, playable), milestone_seconds, finale_seconds and volume for a UI.
- **Events.** Besides milestone and finale there are six events: `needs-you`, `done` (`milestone` is its alias), `finale`, `failed`, `released`, `online`. `mw fanfare play EVENT` fires one (a coordinator calls it when it has a question, finished, failed, released or came online); `mw fanfare test EVENT` plays it now, ignoring quiet hours and coalescing. They apply to every set: a pair folder may hold `needs-you.<ext>`, `failed.<ext>`, `released.<ext>`, `online.<ext>`, and `done.<ext>` (or `milestone.<ext>`) as a synonym of `fanfare.<ext>`; `done` plays the fanfare slot, `finale` the finale slot, and an event without its own file plays the fanfare slot, so every existing pair covers all six. `mw fanfare list` shows the events each pair has its own file for, and `mw fanfare sets` adds them per set. `mw fanfare use NAME --event needs-you,failed` (or `mw user set fanfare.use.needs-you=NAME`) picks a different set for those events, per user (such a per-event key also lets `mw fanfare play EVENT` run when the board has `enabled=false`: choosing an event set is the opt-in), while `fanfare.use` keeps deciding the rest; with no such key nothing changes: wave close and finale pick a random pair of the active set at `volume`, `milestone_seconds` and `finale_seconds` exactly as before. A pair folder named like a set that is not defined acts as a one-pair set. `im` is event-only: `use: all` (random choice) never picks it, only a set or a `fanfare.use.EVENT` key that names it, and only an event with its own key leaves the old wave-close/finale path. Clips shorter than the limit play to the end.
- **Coalescing, volume, quiet hours.** `mw fanfare play` (and the wave-close milestone and the finale, for an event that has its own `fanfare.use.EVENT`) plays one sound per 10 seconds: the first event opens a window, a later one plays only if it outranks the best so far (needs-you > failed > released > finale > done > online) and then replaces the clip; finale outranks the routine done and online that come with it, but never a question, failure or release. The window lives in `fanfare-events.json` in the user cache dir (atomic writes). Clips of event-only pairs such as `im` play at `fanfare.event_volume` (default 0.3, `afplay -v`); movie clips keep `volume`, `fanfare.hours` (default `workdays 08:00-18:00`: sounds only on your region's working days, quiet at night and on weekends; CLDR has no work-hours data and the working day differs by country, so the default is a wide window, narrow it with `mw user set fanfare.hours="Mon-Fri 09:00-17:00"` or `mw fanfare set hours=...`, or use `always` for the old behaviour) and `fanfare.quiet` (for example `22:00-08:00`, on top of the hours) silence everything. `play` needs `fanfare.enabled` on, or at least one `fanfare.use.EVENT` set (choosing an event set is the opt-in); otherwise it prints `fanfare is off`. A running finale is never cut by a later done or online; quiet hours and `fanfare.hours` always apply.
- **Regional defaults.** Where the OS region is known, the default `fanfare.hours` and `fanfare.lunch` are the typical office hours of that region (for example `workdays 09:00-17:00` and no lunch quiet in HU, `09:00-18:00` with a 14:00-16:00 lunch in ES, `09:00-18:00` with 12:00-13:30 in CN). The table is `internal/mw/workhours_gen.go`, generated by `scripts/gen_work_hours.py` from `scripts/work-hours-by-country.tsv` (every row cites its source URL; only high and medium confidence rows are used; workdays still come from the CLDR weekend table). A lunch time `?` in the data (a break exists, time unknown) keeps 12:00-13:00; `-` (people work through lunch) means no lunch quiet. Other regions use `workdays 08:00-18:00` and 12:00-13:00. Explicit user settings always win, and `mw fanfare list` shows `work hours: 09:00-17:00 (default for HU)`. The region comes from the macOS Region setting (including the `@rg=` override), Windows user locale, or `LC_ALL`, `LC_TIME`, `LANG`; a set `LC_ALL=C` means no region.
- **When a coordinator fires each event** (`mw fanfare play EVENT`; workers never do; `mw fanfare events` and `mw fanfare list` print the same table):

| Event | Meaning, who fires it, automatic? |
|---|---|
| `needs-you` | a question or approval is waiting for the user. Fired by: coordinator. Automatic: no (mw fanfare play needs-you). |
| `done` | a wave of 2+ items closed, or a coordinator ran mw fanfare play done (milestone is an alias). Automatic: yes, on a wave close with 2+ items; otherwise manual. A lone task needs no event. |
| `finale` | the whole batch or board is finished (2+ items). Automatic: yes, at finale; a coordinator fires it by hand only for a finish mw cannot see. |
| `failed` | a build, test, release or job failed. Fired by: coordinator. Automatic: no. |
| `released` | something was published: a tag, store upload or catalogue push (not a merge). Fired by: coordinator. Automatic: no. |
| `online` | a machine, worker or session came (back) online. Fired by: coordinator. Automatic: never. |

  `released` is not for a merge; `online` is once per start, never a heartbeat; `needs-you` once per question (an `ask`, or a `block` with no `--on`).
  Several events within 10 seconds play one sound (needs-you > failed > released > finale > done > online). A call that printed `coalesced`, `quiet hours`, `outside fanfare.hours`, `lunch break`, `not allowed by fanfare.custom` or `fanfare is off` is not retried. `mw help agents` prints these rules as a block to paste into an agent.
- **Instant messenger (`im`).** `mw fanfare fetch` creates the empty `im` pair folder with a README (it downloads nothing for it). `mw fanfare fetch im` downloads the npm package `nodebb-plugin-soundpack-vintage-im@0.1.0` (MIT) from `registry.npmjs.org` only (same host allowlist and size-limited GET as `mw update`), checks its pinned sha512 before reading it, and extracts only six audio files into the `im` folder, one per event: `needs-you.mp3` (the ICQ uh-oh, `icq.mp3`), `done.wav` (`msn-newalert`), `failed.wav` (`msn-nudge`), `released.wav` (`msn-newemail`), `online.wav` (`msn-online`), `finale.wav` (`msn-vimdone`), plus a `LICENSE.txt`. Archive entries with unsafe paths reject the whole archive; the import is staged and all-or-nothing; existing files for those events (any extension, also a `fanfare.*` or `milestone.*` file that would win over `done`, and `LICENSE.txt`) are never overwritten unless you add `--force`, which replaces them all-or-nothing. The repository holds no audio. You can still put your own sounds in the folder (a symlink to a local file works). `mw fanfare use im` (or `mw user set fanfare.use=im`) uses it for everything; `mw fanfare use im --event needs-you,done,failed,released,online` only for those.
- The collection is `~/fanfare-finale-songs/<pair>/` with `fanfare.<ext>`, `finale.<ext>` and `LICENSE.txt` (source, license, attribution, sha256); `manifest.json` lists the pairs (`source: commons` or `user`).
- Playback is a detached child process, so the command returns at once, and a failure only prints a `mw: fanfare:` note on stderr. macOS: `afplay -t SECONDS [-v VOL]` for mp3/m4a/aac/wav/aiff, else `ffplay`/`mpv` (afplay cannot play Ogg or Opus). Linux: `ffplay -nodisp -autoexit -t SECONDS`, else `mpv --no-video --length=SECONDS`, else `paplay` (wav/ogg/flac only). Windows: PowerShell `Media.SoundPlayer` for `.wav` only (no volume); other formats are unsupported. **`paplay` and Windows cannot trim: they play the whole track** on every wave close. **Ctrl-C does not stop a finale** (the player runs in its own session): `mw fanfare stop` does. mw opens no dialog, popup or notification; it never plays anything for a board file under the temp directory (unless `MW_FANFARE_PLAYER` or `MW_FANFARE_BEEP` names a stub). The old `stop_dialog` key is ignored.
- Pairs with a track the player here cannot play are skipped when picking and shown as `unplayable here` in `mw fanfare` and `mw fanfare list`; `fetch` warns when no downloaded pair is playable. Only graduation-day has mp3 for both tracks, so a stock Mac without `ffplay`/`mpv` (`brew install ffmpeg`) hears just that pair, and Windows plays none of the built-in collection.
- `dir` set with `mw fanfare set` is stored as an absolute path (`~` expanded, relative paths resolved against the current folder; a value starting with `-` is refused); hand-edited values in `.miniwaves.json` are clamped (seconds 1..3600, volume up to 4).
- **Licences.** `mw fanfare fetch` downloads only recordings whose composition is public domain and whose performance is a US government band or a CC0/CC BY release by the performer (checked on the Wikimedia Commons file page; source page, full attribution and, for CC, the licence URL are written to each `LICENSE.txt`; the source list is generated by `scripts/gen_fanfare_sources.py`), labelled by the film that made the piece famous (2001: A Space Odyssey, Apocalypse Now, The Lone Ranger, Die Hard and others). Copyrighted film scores (Star Wars, Rocky, Indiana Jones, Top Gun, Chariots of Fire, The Good, the Bad and the Ugly) are never downloaded: those pair folders are empty "bring your own" slots with a `README.txt` saying which track to drop in as `fanfare.<ext>` / `finale.<ext>` from your own purchased copy; `mw fanfare list` shows them as `empty (bring your own)` and random selection skips them.
- Every built-in track carries a pinned sha256 that is verified on the streamed bytes before the file is renamed into place (a mismatch removes the `.part` file); a track without a pin is refused. Redirects are followed only to https on `upload.wikimedia.org`, a track is capped at 64 MB, and the transfer is bounded at 600 s (30 s for the response headers). `fetch` is idempotent (present files with the pinned sha256 are skipped), retries rate-limited requests and prints `ok` or `fail` per pair.

## Leave-alone cue

`mw leave` tells you, once, to leave the coding assistant working and go do something else, when the board holds enough planned work. Trigger: across all tenants of the workspace, count the rows that are `ready` (not waves, not in an archived tenant) and have a non-empty acceptance (their own or an ancestor's) and a cost estimate (`mw cost` shows it as `estimate`); the condition is true when that count is at least `leave.min_rows` (default 6) or their summed estimate is at least `leave.min_tokens` (default 1000000; 0 disables a half). It fires once per state **per workspace**: the armed flag is kept per board (absolute path) in `leave-state.json` in the user cache dir, so a write on another board never touches it; the cue fires when the condition turns true while armed and re-arms only after the condition has been false. It is evaluated after every command that wrote the board, never for a board under the temp dir, reads no network, and is independent of fanfare on/off. **It is on by default (`leave.mode=audio`); turn it off with `mw leave set mode=off`** (or `mw user set leave.mode=off`).

- Settings are per-user keys (`mw user set`, `mw configure`); `mw leave set mode=text pick=man min_rows=4` is short for `mw user set leave.mode=text ...`. `leave.mode`: `off`, `audio` (default), `video`, `text`, `cover`. `leave.pick`: `random` (default), `man`, `woman`, `child`. `leave.min_rows`, `leave.min_tokens`, `leave.lock` (`off` default, `on` only for cover).
- `mw leave fetch` downloads the three goodbye videos (`leave-man.mp4`, `leave-woman.mp4`, `leave-child.mp4`, about 4 MB each) from the GitHub release of the running version, falling back to v0.3.29 where they are attached, and checks a pinned sha256 for each. Downloads use `mw update`'s rules (GitHub hosts only, size limit, no token). Nothing is imported unless all three verify; then the import below runs. `mw leave import` with no DIR suggests it.
- `mw leave import DIR [--as man=FILE woman=FILE child=FILE]` copies the three goodbye videos into `<user config dir>/miniwaves/leave/` as man/woman/child (replacing an older copy with another extension) and extracts each soundtrack to `.m4a` (`afconvert`, else `ffmpeg`). Files are mapped by name (woman/girl, child/kid, man), else in sorted order; the mapping is printed and `--as` fixes it.
- The user must see or hear the cue, not the agent. audio plays the soundtrack through fanfare's detached player (`afplay`; `mw fanfare stop` stops it). video runs `open FILE` (`xdg-open`, `start`) on Linux and Windows. On macOS (QuickTime would open the video paused) it plays in VLC when `VLC.app` is in `/Applications` or `~/Applications` (started like fanfare clips: a newer cue replaces it and `mw fanfare stop` stops it; a launch error is noted, never retried elsewhere), otherwise it writes `leave-play.html` in the media dir (`<user config dir>/miniwaves/leave/`, overwritten each time), opens it in the default browser (a muted autoplay video) and plays the soundtrack through `afplay`; if the page cannot be written the line is spoken with `say`. text and cover run `open "mwkanban://leave?mode=text|cover&text=URLENCODED&media=URLENCODED_PATH_OR_EMPTY&lock=0|1"`, a URL scheme the mw kanban app registers (it works whether or not the app is running; cover is full-screen). The line is picked at random from nine. When `open` fails (scheme not registered, app missing), the line is printed on stderr and spoken with `say` (detached). Audio or video with no imported media is spoken with `say` too, with a hint to run `mw leave fetch`.
- `mw leave now [--reason TEXT]` is the cue on demand, for agents. It plays the cue with the same `leave.*` settings, does nothing when `leave.mode=off`, and stays silent for `leave.now_cooldown` minutes (default 30, 0 = no cooldown) after a cue it gave, so an agent cannot nag. Every call (time, reason of at most 200 characters, outcome `cue`, `off`, `quiet` or `cooldown`; `fanfare.hours` and `fanfare.quiet` silence the cue (outcome `quiet`), and a stored time in the future counts as inside the cooldown, unless it is further ahead than the cooldown itself, which is stale and ignored) is appended to `leave-state.json`, last 20 kept, and `mw leave status` shows the last one. Agent rule: coordinators only, never a worker on its own initiative; fire it only when every running job has what it needs (no question to the user is pending) and the user has sent at least two messages in about ten minutes that were status or progress questions, not decisions the work waits on.
- `mw leave test [mode]` fires the cue now; `mw leave status` shows the settings, media, the current rows and estimate, the condition and the armed flag of this workspace.
- Cost: with the cue on, each board write re-reads the tenant files (no network); the armed flag is written atomically, a corrupt file reads as armed.

## Machine load

Rules for every session on a shared machine (`mw help load` prints them; the mw skill, PLAN.md and NEWSDESK.md of the kit carry them too). Names and paths are examples.

1. Never cap background workers inside a session; use load control.
2. Run heavy steps (builds, tests, simulators) under one machine-wide lock, for example `buildlock -- CMD` (the kit's `./buildlock.sh CMD`). CI runner jobs take the same lock through job hooks.
3. Check the load before taking the lock, never while holding it, and wait until it is below the limit (the kit lock does this with `MW_LOAD_MAX=N`). Read the load locale-safe: `LC_ALL=C sysctl -n vm.loadavg` (macOS) or `/proc/loadavg` (Linux). `uptime` can print "16,95", which a naive parse reads as 1695 and then holds the lock for half an hour.
4. Boot a simulator or emulator only inside a test run and shut it down afterwards; an idle one runs dozens of daemons.
5. Poll no faster than once per 60 s per check; prefer waiting on the lock or on the process itself.
6. Keep worktrees and build output outside indexed folders (for example a scratch folder holding a `.metadata_never_index` file).
7. Workers report only results, verdicts, failures and questions; never "still waiting".

The kit lock implements 2, 3 and 5: `MW_LOAD_MAX=N ./buildlock.sh CMD` waits (checking every `MW_LOAD_POLL` seconds, default 60) until the 1-minute load average is below N, then takes the lock (one non-blocking try; a busy lock is waited for in steps of at most 2 s, without reading the load; once the lock looks free the load is checked, then the lock is taken, so a freed lock is taken within seconds and never while the load is high); a leading `--` is accepted (`./buildlock.sh -- CMD`); invalid `MW_LOAD_MAX` (must be a positive number), `MW_LOAD_POLL` (whole seconds, 1 or more) or `BUILDLOCK_TIMEOUT` exit 2 without running CMD; the load is read once per check with `LC_ALL=C`, never while the lock is held, and a decimal comma is read as a point. Unset = no gate. Load wait and lock wait together count toward `BUILDLOCK_TIMEOUT`, and the last sleep is cut to what is left, so the total never overshoots it. A workspace made before this change keeps its old buildlock files (init never overwrites); delete them and run `mw init --kit coordinated --job ID` again to get the gate. `buildlock.ps1` has no gate: Windows has no load average, so it prints a note and runs.

## Archive

`mw archive [--days N] [-t SLUG] [--dry-run]` moves done items older than N days (default 30) with
their events into `.miniwaves/<slug>.archive.json`, so every command loads less (5000 items:
the board file shrinks from 5.8 MB to 0.3 MB). Waves and parents that still
have open children stay. `mw show ID` finds archived items read-only; the board counts them in its
totals (`DONE (n, +N archived)` with `-v`, `archived` in `board -j`); IDs are never reused.
`mw list` and `mw log` no longer show archived items.

## Static page

`mw board --html [-o PATH]` writes one self-contained page (all tenants with counts and open items, last/today, the last 40 events; dark mode via `prefers-color-scheme`; no JS, no CDN). Set `"publish": {"html": "site/index.html", "auto": true}` in `.miniwaves.json` to regenerate it after writes. The page is rewritten only when the board changed (a hash of the rendered page is kept in `<page>.hash`) and the last write is at least `"interval"` seconds old (default 60, minimum 5; lower values clamp to 5); a change skipped inside the interval is marked `pending` in `<page>.hash`, and the next mw invocation after the interval (a read such as `mw list` too, while `publish.auto` is on) publishes it, so the last change is never lost; an explicit `mw board --html` always writes. The page is written through a unique temp file, then its hash. GitHub Pages: copy `docs/publish.yml` to `.github/workflows/`. Vercel: set the output directory to the folder that holds the page (no build command), or add `vercel.json` with `{"outputDirectory": "site"}`, and commit the page (`git add site/index.html`).

## Jobs view

`mw board --md [--job ID] [-o PATH|-]` renders every job as Markdown for the Claude desktop app's file view (the mw-jobs plugin's `/mw-jobs`). Layout per job: a headline (`! 2 need you`, else `◐ N awaiting review`, `⏱ N blocked`, `● N in progress`), then Needs you, Review, In progress (`●`, or `⏱ stalled` after 45 minutes), Ready (the queue, 10 then `… N more`), Recently done (`✓`, what was done today, at most 10, else the last 5; titles are cut at 80 characters with `…`), Milestones (open waves with a text bar, closed ones folded into `✓ N closed`), Harness (only with a job `metrics` file, with ▲▼ deltas against the latest release), Last events (6, without `created`; `HH:MM` for today, `Mon DD HH:MM` for older days) and one footer at the end of the file (`updated HH:MM` is the newest event of any job, then per job a link to its own `status.md` and, when that job has a valid http(s) `jobs.artifact-url` next to its page, the published page). Empty sections are left out. The first line under the title is a status line over every job: `! tiny 2 need you · C2 5/6 │ demo ▸ D1 1/2` (`3 in progress` or `2 blocked` instead of waves when a job has none; `quiet` only when nothing is going on). Default file: `<news.out>/jobs.md` per job (`docs/news/<job>/jobs.md`; `docs/news/jobs.md` with no job; jobs that share a file share one combined document); `-o PATH` writes one file with every job, `-o -` prints it. The file is rewritten only when its content changed (hash in `jobs.md.hash`); mw prints `wrote PATH` or `unchanged PATH`. Ages are in 5-minute steps (hours, then days) so an idle board does not rewrite the file. `mw news` is the tabloid edition (see "News").

## Status line

`mw status --explain [--plugins DIR]` prints the version line, the status line explained with the live numbers, the items that need the user, the user settings and (with `--plugins DIR`, the folder that holds the installed plugins, which `/mw-status` passes) the plugin versions and the description of every slash command; read-only.

`mw status --line` prints one short line for the Claude Code status bar: `mw:N2R1B1:12/40`. N = needs you (open ask, or blocked with no `--on`), R = awaiting review, B = blocked on another open item (a letter is left out when its count is zero; no item is counted twice), then `open/all` items after a `:` (open = not done; inbox drafts are in neither number). With N, R and B all zero the line is `mw:12/40`. It counts the nearest board (walking up from the cwd, or from `.workspace.current_dir` / `.cwd` of the status-line JSON on stdin) and prints nothing when the user key `status.show` is `false`. Outside a board it sums the boards up to 2 folder levels below the cwd (same rules, e.g. `mw:N1:12/180`; unreadable or newer-schema boards are skipped) and prints nothing when there are none; that result is cached for 30 s in `<user cache dir>/miniwaves/statusline-<hash>.txt` (the only file it ever writes; a failed write is ignored). It never writes a board, never fails (exit 0) and takes a few milliseconds. `--link` wraps the line in an OSC 8 hyperlink (`ESC ] 8 ; ; URL ESC \\ TEXT ESC ] 8 ; ; ESC \\`): in the below-the-cwd sum the link is left out unless exactly one board is found. URL is the published page from `jobs.artifact-url` next to `jobs.md` when that file exists, else the `file://` URL of `jobs.md`. To switch it on add `"statusLine":{"type":"command","command":"mw status --line --link"}` to `~/.claude/settings.json`; `mw status --explain` and the mw-jobs `/mw-status` explain the line.

## Drive

`mw drive` records a session-to-session drive on both boards: a driver session works through a remote session, on the same computer or another. mw sends nothing; the one-line messages travel over SendMessage (Remote Control between computers) and mw formats and parses them so the two records agree. A member is the tenant a session belongs to; a session does the work.

```
mw drive send open --to MEMBER [--id SLUG] GOAL...
mw drive send task|steer|note ID N TEXT...      (note N: 0 is the drive itself)
mw drive send result ID N pass|fail [TEXT...]   (remote)
mw drive send stop|close ID                     (driver)
mw drive send pause ID                          (remote: pauses when the driver is idle)
mw drive recv [LINE]                            (no LINE: reads it from stdin)
mw drive resume ID
mw drive status [-j]
mw drive check --idle DUR [--at RFC3339] [-j]
```

- Every send prints the wire line to send; `recv` prints the reply line when there is one (`busy`, `closed`, `dup`) and exits 0. A malformed line exits 1 (`USAGE`); an event that does not fit the drive's state exits 2 (`DRIVE_STATE`). Options (`-s`, `--to`, `--id`, `-j`) come before the event, the id or the goal; everything after `ID N` (and once the goal starts) is literal TEXT, so TEXT may contain `-j` or `--to`. `recv` without a LINE reads the line from stdin: pass a peer's line through a quoted heredoc (`<<'EOF'` in bash, `@'...'@ | mw drive recv` in PowerShell), never inside a shell-quoted argument. TEXT may not contain `[` or `]`. The open line names the remote member (`mw-drive ID 1 open MEMBER GOAL`); `recv open` refuses a line addressed to another tenant.
- Every drive command except `status` needs a named, registered and not stopped session (`-s NAME` or `MW_SESSION`, a valid mw name such as `mac-a`), else `USAGE`. A tenant whose job has a tracker refuses drive.
- The id is `<driver tenant>.<slug>`, at most 30 characters from `a-z 0-9 . -`; the ticket is `drive.<id>`. The driver's story is `drive>MEMBER: ID`, the remote's `drive by MEMBER: ID`, both claimed by the session; each task is a child titled `drive N`. TEXT is never a title: it lives only in notes `mw-drive SEQ EVENT [N] [data from MEMBER] TEXT`, which stay labelled wherever notes are shown again (`mw show`, the SessionStart context).
- One drive per remote session: `recv open` for a session that already holds a remote drive prints `busy PEER` (the peer of the drive that keeps the session busy). `recv open` also prints `busy` when the session holds a drive as the driver. A session that holds a drive as the remote cannot open one, and `resume` cannot take a remote drive into a driving session or the reverse (`DRIVE_STATE`). Task children are `ready` on both boards (the driver's are mirrors); `mw next` never serves the children of a drive, take them by id. `result N pass` is sent only after the remote finished task N with a normal `mw done` (gates apply there); on the driver the mirror child closes as no-evidence ("drive result from MEMBER", Judged empty when the judge gate is on); `fail` only notes it. `stop` and `pause` put the open children back to ready; `close`, `closed` and `busy` mark the story done as no-evidence (with the judge gate on it waits for review) and finish the children left open as no-evidence ("not done: left open at drive close") on both boards.
- `seq` counts per sender and drive from 1; a line with seq at or below the last applied one prints `dup`; a line past the next one is refused (`DRIVE_STATE`, "missing seq K"): deliver the lines in order. Questions and answers travel as `note N`; mw never writes an answer from a line.
- If a session dies, `mw session reap` releases its claim; another session of the same member runs `mw drive resume ID`, which re-claims the story and prints a `resumed` line for the peer. A story held by a live session is refused; a holder that is stopped or no longer registered counts as dead.
- `status` lists open drives (id, role, peer, holding session, last seq each way, age of the last event); `check --idle 30m` lists the remote drives held by the calling session whose last driver event is older than the limit (`--at` sets the clock, for tests).

## Fleets

The model in one line: a session is one agent; a fleet is the sessions on one computer (a node); a fleet of fleets is several nodes sharing one board through git. Everything here is optional; a board that never names a node behaves as before. Run mw 0.3.23 or later on every computer of a shared board (an older mw drops the new `node` fields of sessions and tenants when it saves).

```
mw node set NAME                 this computer's name (per user setting node.name, never on the board)
mw node beat [STATE] [--item ID] [-m TEXT] [--left PCT] [--resets TIME]   STATE: working|idle|blocked|off
mw fleet [-t SLUG] [-j] [--changed] [-s SESSION]
mw get-prompt fleet-coordinator [NAME] [-j]
```

- `beat` writes one small file per node, `.miniwaves/nodes/NAME.json`: time, state, the row in flight, the count of this node's sessions and of its ready and doing rows, the budget left, the mw version. Two computers never write the same file. STATE defaults to `working` when a row is doing here, else `idle`. `mw fleet` is the one place that lists nodes.
- A node with no beat for `node.silent` minutes (user setting, default 120) is silent. `node.stall` (default 240) is the minutes without a log entry after which a row in progress counts as stalled. Silence compares the beat's time with the reader's clock: keep the computers' clocks right (see the clock rule below).
- Routing: `mw edit ID node=NAME|any|-` (and `mw add ... --node NAME|any`) names who may take a row; `-` clears it, so the tenant default (`mw tenant node SLUG NAME|any|-`) applies; no default means anyone. `mw next --node NAME` and `mw list --node NAME` show the rows routed to NAME or to anyone. On a computer with a node name, `mw next` filters by it (`--node -` lifts that). With a node filter in effect, given or default, rows with an open ask are never offered.
- Budget and cost: `--left PCT` records the budget the node has left (0..100); `--resets TIME` (RFC3339 or a wait such as `3h`) says when it comes back. That is the one way to say a node is out: `--left 0`. `mw fleet` then shows `OUT until TIME`, does not count the node as silent, offers it nothing, lists its pinned ready rows as queued and makes its stalled `any` rows movable. At 10% or less (LOW), and when silent, a node is offered nothing new either. `mw edit ID cost=N|-` (add: `--cost N`) is a row's estimate in thousands of tokens; without any cost the view works the same.
- `mw start` records the node on the row (`started_on`) and `mw session start` on the session when `node.name` is set. The fields are optional; the schema stays 9.

### The fleets view: `mw fleet`

Per node: live or SILENT, state, budget left (LOW at 10% or less), sessions, ready rows and their cost, and the rows by kind: in flight (age, last log entry; `double claim` when a merge found two computers on the row), STALLED (in flight on a silent or out node, or no log entry for `node.stall` minutes), blocked, waiting on an answer (an open ask: never offered for dispatch, never listed as movable), and `next`, the row `mw next --node NAME` would serve (none for a silent, out or LOW node). Rows in flight with no node known sit under `?`. Below the nodes: ready rows for anyone, `movable` (stalled rows routed to anyone) and `held` (ready or stalled rows pinned to a silent node: `mw edit ID node=any` frees them). `mw reopen ID` puts a stalled row back to ready. A help row for another node: add it with `--node NAME`, then `mw block ID --on TENANT:ROW` (a row of another tenant is accepted); `mw fleet` shows the blocked row as `waiting on NODE TENANT:ROW`, lists it as stalled when unanswered past `node.stall`, and says when the target is done. A cross-tenant wait does not unblock by itself: whoever sees `is done` runs `mw ready ID`. `-t SLUG` shows one tenant; a wait whose target is in another tenant reads `waiting on any` there.

`--changed` compares the view (ages and beat times left out; the ready rows by id) with the last `--changed` run of the same session and prints the single line `no change` when nothing differs, else the full view. Name your coordinator session (`-s NAME` or `MW_SESSION`), or all runs share one state. The state is `fleet-<hash>.json` next to `mw-user.json`, one per board and session. The prompt `fleet-coordinator` tells a session how to run that loop.

### Shared boards: `mw merge-file`

Computers that commit `.miniwaves.json` and `.miniwaves/` to one git repo collide on rebase. `mw merge-file BASE OURS THEIRS [PATH]` is a git merge driver that merges the JSON instead of the lines; mw runs no git command. Once per clone:

```
# .gitattributes (committed)
.miniwaves.json merge=mw
.miniwaves/*.json merge=mw
.miniwaves/nodes/*.json merge=mw
# .gitignore (committed): lock and temp files are per computer
.miniwaves/*.lock
.miniwaves/*.lock.pid
.miniwaves/*.tmp
.miniwaves/nodes/*.tmp
.miniwaves.json.lock
.miniwaves.json.lock.pid
# per clone
git config merge.mw.driver "mw merge-file %O %A %B %P"
```

- Rows merge by id (tenants by slug, sessions by id). A field changed on one side only is taken; changed on both, the later writer wins: the later `updated`, then the later log entry (log entries carry nanosecond times; `updated` and `created` are whole seconds), then the larger value, so the result is the same whichever side git calls ours (a rebase swaps them; a test merges one state both ways and compares the bytes). When both sides changed `status`, `session` or `started_on` (two computers on one row) the row always gets a `merge` log entry starting `clash` that names what was kept and what was dropped, and `mw fleet` shows `double claim` until the row moves. Other same-second conflicts get a `conflict` entry.
- `events` are a union ordered by time (same instant: by content); `notes` and `evidence` a union (a cleared `evidence` list stays cleared); `next` counters the maximum, never behind an id in use; `archived` and `accept_streak` add both sides' changes. Rows come out in a fixed order: base order, then the new rows by creation time.
- A row added on both sides with the same id keeps both: the later one is renumbered, in the archive file too (the driver reads the sibling file next to PATH, tenant file and archive, so an id is never two rows). `parent`, `wave` and `--on` links of the rows added on the renumbered side follow it, and the session that owns the renumbered row keeps it (the `merge` entry names the old id and the session). Links of rows that exist on both sides are not rewritten. A row deleted on one side and untouched on the other stays deleted (archive moves), one that was edited is kept.
- Unknown fields of a newer mw are kept at the top level and in sessions, tenants and rows. Node beat files take the newer beat. Anything that is not a board file, or that does not parse, makes the driver exit 1 and git reports a normal conflict.
- Clock rule: "newest wins" trusts the computers' clocks. A computer whose clock runs ahead wins conflicts it should lose, and sees silent nodes as live. Keep clocks synced (NTP); the `merge` entries make a wrong pick visible.

## Help for agents (`mw help agents`)

`mw help agents` prints a paste-ready Markdown block for coding agents: the board commands, the fire-event rules, the leave rules, the sound schedule keys and the exit codes. The mw skill (`plugins/mw/skills/mw/SKILL.md`) embeds the same text between `mw-help-agents` markers; a test fails when they differ, and `scripts/sync-agents-skill.sh` copies `internal/mw/agents.md` into the skill.

## Exit codes

`0` success (also `mw update` when already current, and `mw next -j` with nothing ready); `1` the command failed or was refused; `2` a state-dependent refusal (drive state, worktree link); `3` `get-prompt session` when the name exists; `10` only `mw update --check --exit-code` with an update available; `70` internal error. Under `-j` a failure also prints the object below.

## Error codes (`-j`)

A command that fails and was run with `-j` also prints one JSON object on stdout: `{"error":MESSAGE,"code":CODE,"exit":N}`. `error` is the text of the stderr line without `mw: `. Stderr and the exit code are exactly what they were without `-j` (wr and scripts match them), and stdout stays empty on failure without `-j`. `ready|start|block|done|reopen` accept `-j` only for this: a success prints the same line as before. `get-prompt session NAME -j` keeps its own object byte for byte (`{"error":"session_exists","session":NAME}`, exit 3): its `error` token already is the stable code, so it has no `code` field. `next -j` with nothing ready still prints `null` and exits 0 (without `-j`: `mw: nothing ready`, exit 1).

| code | meaning |
|---|---|
| `USAGE` | wrong arguments, unknown command or option, `-j` not valid here |
| `NOT_FOUND` | item, tenant, session or job does not exist |
| `TASK_CLAIMED` | the item is owned by another session or already doing |
| `WIP_LIMIT` | the session already owns an item (see `wip.session`) |
| `GATE_REFUSED` | an evidence or judge gate refused the change |
| `HUMAN_ONLY` | a human-only command was run under `MW_SESSION` or `-s` |
| `DRIVE_STATE` | a drive event does not fit the drive's state (exit 2) |
| `LOCKED` | board lock wait timed out |
| `INTERNAL` | internal error (exit 70) |
| `ERROR` | any other failure |

The set only grows; codes are never renamed.

## Git

Git is the coding agent's job, not mw's. Commit `.miniwaves.json` and `.miniwaves/` (and the published page) together with your code changes and resolve board conflicts in git like any file; a board with merge markers is refused with "board has merge markers: resolve it in git". `mw init` adds `.miniwaves/*.lock*`, `.miniwaves/*.tmp` and `.miniwaves.json.tmp` to `.git/info/exclude` so commits never include them.

## Worktrees and clones

In a linked git worktree (`git worktree add`) whose main checkout has the board, mw reads and writes the **main checkout's board**, under its lock, exactly as if it ran there: claims, sessions, IDs, the WIP limit, reap and the gates are shared with everyone, and the main board always shows who works on what and the full history. After every command (reads included) mw byte-copies the main board's index and every tenant file this worktree holds or the command wrote into the worktree's own board, so the branch carries the record of its own work. Tenant and folder-default selection read the cwd `WT/X` as `MAIN/X`; board paths are never rewritten.

- The worktree is found from the `.git` file, its `gitdir` and `commondir` (mw runs no git). A plain checkout, a submodule, a bare repo and a `--separate-git-dir` repo are not worktrees and behave as before.
- No board in the worktree (an untracked board): the main board is used directly, with no copy. Main has no board: the worktree's board is used alone, as before.
- A tenant only the worktree's board has: exit 2, `mw: tenant SLUG is not on the main board; run mw tenant add in the main checkout` (`mw tenant add` in a worktree writes through).
- `mw: worktree board has N events not on main (TENANT); not synced (check, then delete .miniwaves/TENANT.lock.copied to resync)`: the worktree's copy of that tenant changed since mw last copied it and holds something main lacks (written by an older mw, with `MW_WORKTREE=off` or before main had the board; N counts its events main lacks and may be 0, e.g. for a session start); mw never overwrites it. A copy that only went back in time (a git checkout, pull, stash or branch switch, hand-back step 3: no events main lacks, its sessions all on main, equal or older) is overwritten silently. mw records each copy's hash in `.miniwaves/<slug>.lock.copied`. On the first sync, and on `mw link`, mw adds `**/.miniwaves/*.lock*`, `**/.miniwaves/*.tmp` and `**/.miniwaves.json.*.tmp` to the checkout's `info/exclude` (the common git dir's; mw runs no git), so locks and copy records stay out of commits in a clone and below the repo root too; never commit a `.lock.copied`. A failed copy prints `mw: worktree board not synced: ...` and keeps the command's exit code; the next command heals it.
- `MW_WORKTREE=off` keeps the old behaviour (the nearest board, the worktree's own); it also turns off `MW_MAIN`.

**Separate clones.** A second `git clone` has its own `.git` folder and no commondir, so mw cannot find the main checkout by itself. Start a clone worker with `MW_MAIN=<the main checkout's root>` and the clone behaves exactly like a worktree of it (write-through, cwd mapping, copies, the guard and the hand-back below). MW_MAIN must be absolute, exist and hold the board, and the clone must be a copy of it: its own board has the same name as main's, or `mw link` links it there (an unrelated repo prints `mw: MW_MAIN ignored; DIR is not a clone of it` and keeps its board); naming the current checkout itself is a no-op. Otherwise mw prints one `mw: MW_MAIN … ignored: …` warning and keeps the clone's own board; it never fails the command. In a real worktree its commondir wins: an MW_MAIN naming another checkout prints `mw: MW_MAIN ignored; worktree of DIR`.

To link a clone once instead, run `mw link MAIN_DIR` in it: it checks MAIN_DIR like MW_MAIN (made absolute; it must hold the board and not be this checkout) and writes the main root to `.git/mw-main` (one line; git never commits it). `mw link` shows the link (`not linked` without one; `-j` prints `{"main": ...}`), `mw link -` removes it; it is local, writes no board and is idempotent. In a submodule or a `--separate-git-dir` clone the link is `mw-main` in its git dir. In a linked worktree it refuses with exit 2, `mw: worktree already shares the main board`. The order is: a worktree's commondir, then MW_MAIN (it overrides the link; `MW_MAIN=`, set but empty, ignores the link), then `.git/mw-main`, then the nearest board. A link whose main moved or lost the board prints one `mw: .git/mw-main … ignored: …` warning and the command goes on with the clone's own board. Without MW_MAIN and a link nothing changes.

**Hand-back, before merging the branch** (in the worktree; skip it when main has no board):

1. `mw list`. It syncs and must print no "not synced" or "not on main" warning; if it does, stop: those events would be lost.
2. `git add .miniwaves.json '.miniwaves/*.json' && git commit -m "board: worktree record"` — the branch's record of the subtask (only the `.json` files: a clone has no exclude for the lock files).
3. `git checkout MAIN_BRANCH -- <the board files that exist on MAIN_BRANCH>` (in a clone, the main branch as of the clone or its last fetch), then `git rm` the board files only the branch has, e.g.
   `on=$(git ls-tree -r --name-only MAIN_BRANCH -- .miniwaves.json .miniwaves); [ -n "$on" ] && git checkout MAIN_BRANCH -- $on; for f in $(git ls-files .miniwaves.json .miniwaves); do echo "$on" | grep -qxF "$f" || git rm -q "$f"; done`
4. `git commit -m "board: hand back to main"`.

After the hand-back, commit no board files in the worktree. Any mw command there can re-dirty them (it copies main's index again once main's index changed, and copies the tenant files the checkout replaced again; main still gets every write), so if you ran one, redo steps 3–4 before merging. A clone's branch reaches main with `git fetch CLONE BRANCH` and `git merge FETCH_HEAD` in the main checkout (or a push and merge); the hand-back keeps that merge off the board files too.

The merge then changes no board file, so it never conflicts and never touches main's live (possibly uncommitted) board. If main's board commit moved in between, repeat steps 3–4. In the main checkout, commit the board with the merge or right after it: that commit is main's git history of the board. A squash merge drops step 2's commit from main's history; the board content is already on main.

## Windows

mw runs natively on Windows 10/11 (amd64, arm64); the same board works from PowerShell, cmd and Git Bash, and a board folder can be shared with macOS/Linux checkouts.

- Install: `install.ps1` also installs/updates the Claude Code plugins when `claude` is present (`MW_NO_PLUGINS=1` skips). It puts `mw.exe` in `%USERPROFILE%\.local\bin` and adds it to the user PATH (set `MINIWAVES_NO_PATH=1` to skip). The Claude Code plugin hook runs in Git Bash and installs the Windows release there.
- Home is `%USERPROFILE%`; `~/` and `~\` both expand in folders, `--evidence` and `publish.html`.
- Writes and reads: lockless readers open the board, tenant and index files with `FILE_SHARE_READ|WRITE|DELETE`, so they never block a writer's rename, and retry a sharing violation or access-denied open (50 x 20 ms); a writer retries its rename the same way before failing.
- Lock wait: a writer waits up to `MW_LOCK_WAIT` seconds for the board lock (default 15 on Windows, 5 elsewhere), then fails with `board locked (pid P): lock wait timed out ...`; raise it for many concurrent runners on a slow machine. Directory fsync is skipped (Windows cannot open a directory); file fsync stays. Locks are `LockFileEx` and are released when the process exits.
- File modes (0600 board, 0644 page) are not enforced; Windows ACLs of the folder apply.
- Prompts print PowerShell setup (`$env:MW_SESSION=...`, `Set-Location`).

## Changelog

### 0.3.5

No schema change. Details: `releases/0.3.5.md`.

- Ceremonies: job keys `ceremonies` (`review`, `planning`, `triage`, `spike`) and `ready_min` (1..20, default 3); a Ceremonies section in the dispatcher prompt for the listed names only; `review`, `planner` and `spike` role blocks in the session prompt, each rendered only when the session's job lists that ceremony. No new commands. See "Ceremonies".
- `mw log --follow [--exec]`: `alerts.exec` runs per `alerts.on` event; 5 s to release pipes after the 30 s limit; the first read of a from-now feed is retried; one cursor per tenant, so an archived and restored tenant does not replay; with `-A` the tenant list is fixed at start. On Windows a `.bat` or `.cmd` `alerts.exec` runs through `cmd.exe` (cmd argument parsing).
- `mw jobs show -j` has `news_path`.
- Build lock (kit): atomic PowerShell lock, pid-less lock folders older than a minute are taken over, tested under pwsh in CI.
- Fanfare: a hint when a pre-0.3.4 board's implicit `enabled=false` silences your setting; the default fanfare WAV is byte-identical on all OSes.
- mw-jobs: safe news-file open (no `HOME`, argv only), `review` and `metrics` alerts, `mw_panes_open` answers during a cold board scan, no OS notification banners.

### 0.3.4

Upgrading from 0.3.2 or 0.3.3: after `mw update`, run `mw update --plugins` once (the old binary updates its old plugin list). It installs `mw` and `mw-jobs`, then removes `tidewatch` and `mw-watch`.

- New `mw boards [DIR] [--depth N] [--up] [-j]` finds boards (depth 1..6, default `discover.depth`; index files over 1 MB are errors; Windows skips AppData; macOS `--up` does not stat ancestors inside protected folders unless it starts in one).
- `mw news --full` lifts the row caps (`full: true`, `trimmed_rows` in the json); only with `-o FILE`, `-o -`, `--format json` or `--format text`; never rewrites `status.md`; `--full --release` is refused.
- New `mw configure` (Fanfare, Chat bar, Discovery; Save or Discard; `--show [-j]`; `KEY=VALUE...` saves without prompting) and `mw user get [KEY] [-j]` (value, default, source `default|user|board`, group, choices). Writes to `mw-user.json` are locked.
- Fanfare: `mw user fanfare-defaults` (install, update) sets `fanfare.enabled=true` and `fanfare.use=all` only where unset (`MW_NO_FANFARE=1` or `MW_NO_PLUGINS=1` skips). A board that runs `mw fanfare set enabled=false` wins over the user layer; `mw fanfare use NAME` does not count as that. With no fanfare songs, a built-in fanfare plays.
- `alerts.kinds` accepts `new`, `none` and `all`.
- Plugins: `mw-jobs` is the only pane plugin; `mw-watch` (formerly `tidewatch`) is retired. `install.sh`, `install.ps1` and `mw update` install `mw` and `mw-jobs` first and only then uninstall `tidewatch` and `mw-watch`. The `tidewatch` plugin is gone from the marketplace; `mw update --plugins` removes an installed copy.
- mw-jobs: alerts show in the pane and as a toast plus a ping, never as macOS notification banners; alert text is `<job> ▸ <What>: <ref> <title>`; the chat-bar status shows per-job segments with zero setup; news releases are called issues in the pane (`mw news --release` is unchanged).

### 0.3.3

- Installing or upgrading mw also installs or updates the Claude Code plugins `mw` and `tidewatch` when `claude` is on PATH: `install.sh`, `install.ps1` and `mw update` (after a real update) do it, best effort; a failed plugin step never fails the install or changes the exit status. `MW_NO_PLUGINS=1` skips it. `mw update --plugins` runs only that step.
- tidewatch: one `Fanfare: off|all|<set>` button in the top row cycles off, all, each fanfare set, then off on every press (like `Auto:`); `/tidewatch fanfare next` does the same. The footer Fanfare and Set buttons are gone; Test stays.

### 0.3.2

- The tidewatch pane plugin ships in the miniwaves marketplace (`claude plugin install tidewatch@miniwaves`, then `/tidewatch`); 0.3.0 documented it but the install failed.

### 0.3.1

- `mw migrate` reads boards from 0.2.x with archived tenants (0.3.0 failed with `cannot unmarshal bool into ... Tenant.tenants.archived`); archived tenants stay archived.

### 0.3.0

See `releases/0.3.0.md` and MIGRATION.md (schema 9: run `mw migrate`; `mw review -j` has a new `review` list; the news pages are now a gopher-style bulletin drawn from a json model).

### 0.2.9

- Fanfare sets: `mw fanfare sets add|drop`, `mw fanfare use NAME|all` picks only from that set (falls back to all when it has no playable pair); `mw fanfare -j` keeps its keys and adds `enabled`, `use`, `sets`, `pairs`; plain `mw fanfare` shows `use:`.

### 0.2.8

- Fanfare: the finale's Stop dialog now says why it plays (tenant finished with its done count, or `mw fanfare test`), which song (manifest title, else file name and pair folder) and for how many seconds. Linux falls back to `kdialog` when `zenity` is missing. The text is passed to the dialog as data, never inside a script.

### 0.2.7

- Fanfare: the default finale is 60 s (was 300), and the finale shows a Stop dialog (macOS, Windows; Linux with `zenity`) that kills the player; `mw fanfare set stop_dialog=false` disables it. `mw fanfare stop` also closes the dialog.

### 0.2.6

- `mw update` accepts the `release-assets.githubusercontent.com` redirect GitHub now uses for release downloads (0.2.5 and older refuse it; update those once via `install.sh` or the plugin update). Hosts still match exactly over https.

### 0.2.5

- Gate levels: `mw gate level trust|proof|spec|judged [-t SLUG|--workspace]` sets evidence/acceptance/judge cumulatively (trust none, proof evidence, spec + acceptance, judged + judge). The default is now `proof`: evidence is on for every tenant, not only product tenants; `mw gate level trust` restores the old non-product behaviour.
- `mw gate` prints `level NAME (...)` first (`level custom` for a mix that matches no level); `mw gate -j` now prints `{"level", "gates"}` instead of a bare array. The gates line on board/context/next is `gates: proof` when the level has a name.
- Upgrade: boards whose tenants left evidence on `auto` now require evidence on `done`; set `mw gate level trust` to keep the previous behaviour.

### 0.2.4

- Fanfare (see the Fanfare section): `mw fanfare [set|test|fetch|list|stop]` plays a clip on `wave close` and a finale when a tenant is finished; off by default; the public-domain/CC collection is fetched into `~/fanfare-finale-songs`, copyrighted film scores are bring-your-own slots only.
- `mw tenant protocol SLUG [set STEP... | reset]` (and `--workspace`): per-tenant wave steps, stored as `protocol` in `.miniwaves/<slug>.json`; precedence tenant > workspace > embedded default; show prints the source.

### 0.2.3

A killed session (controller stopped, context lost) no longer holds its items and its record forever; no schema change, no migration.

- `mw session stop NAME -t T --release` sets every `doing` item the session owns back to `ready` (owner cleared, note `released: session NAME stopped with --release`), then stops the session. Without `--release` the refusal stays.
- `mw session reap [-t T | -A] [--older-than DUR] [-n|--dry-run] [-j]` does the same for every session idle longer than DUR (default `2h`; `90m`, `2h`, `1d`; at most `365d`), note `reaped: no activity since <last> (> DUR)`; `--except NAME,NAME` (comma-separated) skips those sessions. The event actor is the reaper (`-s`/`MW_SESSION`, else `reap`). One line per session and item; `-j` prints `{"reaped":[{"session","tenant","items":[...]}]}` (`"dry_run":true` added with `-n`). Takes the tenant lock(s). The implicit `local` session is never reaped.
- Last activity per session (`updated`) is now set by every start/ready/block/done/reopen, `note` and `edit` the session runs, and by `session start`.
- `mw board` shows the age of each doing item (`doing 3h`); `mw review` lists doing items older than 2h under `STALE` (and `stale` in `-j`); `session list -v` gains `age`.
- Prompts: "Before you idle: `mw done`, `mw block`, or `mw session stop NAME -t T --release`."

### 0.2.2

- Windows: files are replaced with a POSIX-semantics rename (`SetFileInformationByHandle`), so a writer no longer fails with `Access is denied` while a lock-free reader holds the board open; falls back to `MoveFileEx` with retries where unsupported.
- Windows: board, tenant, index, pid and page-hash files are read with `FILE_SHARE_READ|WRITE|DELETE` and a read that hits a sharing violation or access denied is retried (50 x 20 ms), as is a `stat` of the board; fixes `The process cannot access the file because it is being used by another process` from `mw list` while writers rename.
- `MW_LOCK_WAIT` (seconds) sets how long a writer waits for its locks: default 5, 15 on Windows. The timeout message now says it was a lock wait timeout and names `MW_LOCK_WAIT` (it still starts with `board locked (pid P)`).
- Every non-zero exit prints a one-line `mw: <reason>` on stderr, also for `-j` errors (`session_exists`), and panics (`mw: internal error: ...`, exit 70).

### 0.2.1 (schema 8: run `mw migrate`)

The first working release after 0.1.0 (the v0.2.0 tag never produced release assets). mw reads schema 8 only; boards from 0.1.0 are upgraded with `mw migrate` (see [MIGRATION.md](MIGRATION.md)). Git is the agent's job: mw never commits, sessions are told to commit the board with their code.

- `mw next --claim [-s NAME] [-a ROLE] [-j]` picks and starts atomically; `--prompt -j` adds the inline headless prompt for the role.
- `mw start` guard: only inbox/ready (or your own) items start; `mw reopen` for done ones.
- `mw archive` moves done items out of the hot board file (archived tenants are skipped).
- `mw tenant archive` refuses while a tenant has a `doing` item or a live session (names them); `--force` overrides. Archived tenants no longer show in `wave list -A` or the gate lines of `board --html`.
- `mw update` plugin step: each `claude` call has a 60 s timeout; output is one line per plugin. `mw update`: 120 s timeout for the downloads (5 s for the API call); asset URLs are pinned to github.com and objects.githubusercontent.com (redirects too); on Windows a failed swap restores the old exe. Renames retry only on Windows (50 x 20 ms).
- Schema 8, per-tenant storage: `.miniwaves.json` is the index, each tenant lives in `.miniwaves/<slug>.json` (+ `.archive.json`); `mw migrate` converts older boards in place (backup `.miniwaves.json.bak7`).
- Kernel locks for writers (per tenant, 5 s deadline) and lockless reads; 40 runners on one board finish every item exactly once.
- `mw board --html` and `publish` write a static page, rewritten only when the board changed and at most every `publish.interval` seconds (default 60, minimum 5).
- Embedded prompts are at most 20 lines each.
- Waves, gates (evidence, acceptance, judge), `mw log`, `mw show` full brief, `mw note`, `mw edit`.
- Claude Code plugin (`claude plugin marketplace add stormovermars/miniwaves && claude plugin install mw@miniwaves`), install scripts for macOS, Linux and Windows, CI with `go vet` and `go test -race` (plain `go test` on Windows).
- `mw tenant archive|restore SLUG`: an archived tenant keeps its files but is hidden from `board -A`, `list -A`, `log -A`, `next`, `tenant list` (shown with `-v`) and the page (shown greyed with `--archived`); `version -j` marks it `archived` so runners skip it; `-t SLUG` on it fails with "SLUG is archived: mw tenant restore SLUG".
- `mw tenant tag SLUG +TAG -TAG...` (lowercase, unique, sorted; stored in the index); `--tag T` (repeatable, AND) filters `tenant list`, `board -A`, `list -A`, `log -A`; tags show in `board`, `tenant list`, `version -j` and as chips on the page.
- `mw update [--check [--exit-code]] [--plugins] [--notes [FROM..TO]]` replaces the binary with the latest GitHub release (checksum verified, exit 0 when current); `mw version` and `mw help` print the releases URL, `version -j` adds `repo` and `releases_url`.
- Windows: rename retry for writes over an open board file, `~\` paths, `install.ps1` adds mw to the user PATH, the plugin hook installs the Windows asset from Git Bash, CI on windows-latest is a gate (see [Windows](#windows)).
- Removed since 0.1.0: `mw tenant use` (folder default, tenant path, `MW_TENANT` and the first tenant select the tenant; `tenant default` stays).

- Global flags `-t SLUG`, `-A`, `-j` work before or after the command; `tenant:ID` (for example `redact-win:STR-104`) names an item in another tenant for show, note, done and the other id commands.
