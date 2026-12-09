# Token cost per row (STR-194)

Goal: see which rows, plans and apps use the token budget. Coordinators record each worker/reviewer agent's token usage on its row when it reports; mw sums it per row and rolls it up through parents and waves.

Out of scope: price conversion, automatic capture from transcripts, editing or deleting recorded usage.

## What mw already has

- `Item.Cost` (json `cost`): an *estimate* in thousands of tokens, set by `mw edit ID cost=N`. Unchanged. Shown beside actual usage as "estimate".
- `Item.Events`: activity log; `Event` keeps unknown JSON fields (0.3.24), so an older mw preserves new event fields.

## Storage (no schema change, still 9)

A usage record is an event on the row:

```json
{"at": "...", "action": "cost", "by": "SESSION", "tokens": 48211, "model": "sonnet", "note": "TEXT"}
```

- `Event` gains `Tokens int` (json `tokens,omitempty`) and `Model string` (json `model,omitempty`); add both to `eventJSONKeys`.
- `tokens` is a whole number of tokens, > 0. `model` is free text (≤ 40 chars, no spaces), optional. `note` optional.
- An older mw keeps both fields (unknown-field passthrough) and shows the event as action `cost`.
- Recording usage does not change status, owner or judgement, and does **not** bump `Updated` (it is bookkeeping, often recorded after done; item age must not reset). A cost event is not activity: the "last event" helpers (`lastLogEvent` for fleet stall detection, `lastActivity` for the board "last:" line, `board -A` order and news LastChange) skip it; `mw log` still shows it. No `touchSession`.

## Commands

### Record

```
mw cost ID --tokens N [--model M] [--note TEXT] [-t SLUG] [-s NAME]
mw done ID VERIFICATION... --tokens N [--model M] ...    # also appends a cost event (after the done event)
mw note ID TEXT... --tokens N [--model M] ...            # also appends a cost event (the note text is the note)
```

- `N` accepts `48211`, `48k`, `1.2M` (k = 1 000, M = 1 000 000; case-insensitive; result rounded to a whole token). 0, negative, non-numeric or > 10 000 000 000 → USAGE error, exit 1, nothing written.
- Works on any state, including done. An archived item: error "ID is archived: mw restore ID first" (exit 1).
- `--model` without `--tokens` (also an empty `--model ""`) → USAGE error. The 40 limit counts characters, not bytes.
- `note`/`done ... --tokens` on an archived row → `ID is archived: mw restore ID first` (without `--tokens` they keep the plain "item not found"). `mw cost ID` with `-n`/`--full` → USAGE error.
- `--tokens` may be given once per command.
- `done --tokens` on a done row: `done` already fails (0.3.25); `--evidence` attach-only on a done row may carry `--tokens` too (the cost event is appended, no re-close).
- Prints `[SLUG] ID cost +48.2k tokens (row 120k)`; `-j` prints the cost JSON of the row (below).

### Read (read-only, shared lock)

```
mw cost [-t SLUG|-A] [ID] [-j]
```

With ID:

```
STR-194  story  doing  token cost per row
  own        12.0k   (2 records)
  children  408.5k   (5 rows)
  total     420.5k   estimate 300k
  by model  sonnet 380.1k · opus 40.4k
TSK-201  task  done   21.0k  ...
  (one line per descendant with a total > 0, depth-indented, sorted by total desc)
```

- Descendants = items whose `parent` chain reaches ID, plus, when ID is a wave, items with `wave` = ID (and their descendants). Each item is counted once (dedupe by id), cycles are guarded.
- Archived items of the same tenant (archive file) are included in sums and marked `(archived)`; their usage was spent.
- `-j`: `{"tenant","id","own","children","total","estimate","records","by_model":{...},"rows":[{"id","kind","status","title","own","total","archived"}]}` (tokens as integers; `estimate` = `cost*1000` or omitted).

Without ID: top spenders of the scope (default: the current tenant as other read commands do; `-A` all tenants):

```
tokens recorded: 1.84M in 37 rows (mac 1.20M, android 0.64M)
STR-194  mac      story  420.5k  token cost per row
STR-180  android  story  300.0k  ...
```

- Lists top-level rows only (no parent, or parent not on the board), by rolled-up total desc, top 15 (`-n N`; `--full` for every one); a row with total 0 is not listed.
- `-j`: `{"total","rows_with_usage","by_tenant":{...},"by_model":{...},"top":[{"tenant","id","kind","status","title","total"}]}`.
- Nothing recorded: `no token usage recorded` (exit 0).

### Board

`mw board` prints one extra line after the totals only when the scope has recorded usage: `tokens: 1.84M · top STR-194 420k, STR-180 300k, TSK-77 90k`. Nothing when zero (existing goldens unchanged), and not in `mw context`. When no top-level row exists (a parent cycle) the line is only `tokens: N`.

### Display format

`fmtTokens`: < 1 000 → `950`; < 1 000 000 → `48.2k` (one decimal, drop `.0`); else `1.84M` (two decimals, trailing zeros dropped).

## Elsewhere

- `mw show ID`: a `tokens: 420.5k (own 12.0k) estimate 300k` line when any usage is recorded in the row or its descendants; `show -j` adds `tokens_own`, `tokens_total` (omitted when 0).
- `mw log`: a cost event reads `cost +48.2k sonnet NOTE`.
- USAGE.md (commands and the coordinator recipe: record each agent's reported `subagent_tokens` on the row it worked), TECHNICAL.md (storage, rollup), CHANGELOG.md Unreleased.

## Tests

- parse: `48k`, `1.2M`, `1.25m`, `950`, rejects `0`, `-5`, `abc`, `1e3`, empty, too large.
- record on inbox/doing/done rows; archived refused; `--model` without `--tokens` refused; nothing written on refusal; `Updated` unchanged.
- `done --tokens` and `note --tokens` append exactly one cost event after their own event.
- golden: `mw cost -t mac STR-1` on a fixture with a parent, 2 children, a grandchild, a wave member and an archived child sums correctly (acceptance of STR-194).
- `mw cost` without ID: top list order, `-A` by tenant, nothing-recorded message.
- older-mw round trip: an Event with tokens/model survives unmarshal/marshal of a build that does not know them (already covered by the passthrough tests; add one asserting the fields stay).
- board line present only with usage.
