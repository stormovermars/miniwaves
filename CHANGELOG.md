# Changelog

Release notes per version are in `releases/`. This file lists what is merged and not yet released.

## Unreleased

`mw cost`: token usage per row (STR-194). `mw cost ID --tokens N [--model M] [--note TEXT]`, `mw done|note ... --tokens N` record a `cost` event (no schema change, `updated` untouched); `mw cost [ID]` rolls usage up through parents, waves and the archive; `mw board`, `mw show` and `mw log` show it.

Released in 0.3.26: per-item `mw archive` from any state, `mw restore`, `mw list --archived`.
