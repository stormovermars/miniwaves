# Changelog

Release notes per version are in `releases/`. This file lists what is merged and not yet released.

## Unreleased

- `mw archive -t SLUG ID... [--reason TEXT] [--with-children]` archives items from any state (inbox, ready, doing, blocked, done) with an `archive` event (previous state, who, when, reason). A parent or wave with children on the board is refused unless `--with-children`; a claimed doing item is archived with its claim cleared and a warning naming the session. The bulk form (`--days`) is unchanged.
- `mw restore -t SLUG ID...` (alias `unarchive`) brings archived items back with their previous state; doing comes back ready, unclaimed; bulk-archived done items are restorable too. `mw reopen` on an archived item now points to `mw restore`.
- `mw list -t SLUG --archived` lists archived items (was, archived date, reason; `-j` rows carry `tenant`, `archived`, `archived_from`, `archived_at`, `archived_reason`; `--kind` and `--status` (the previous state) filter); `mw show` says "archived (was: STATE)" and `show -j` adds `archived`, `archived_from`, `archived_at`, `archived_reason`. Board totals unchanged.
- Archiving an item that is already in the archive file (crash or merge leftover) replaces the stale entry with the board copy.
- No schema change: archive items gain optional `archived_from` / `archived_at`; files without them read as done (older mw keeps the fields).

Released in 0.3.25: evidence in place, `mw add --dry-run`, `mw done` refuses done rows.
