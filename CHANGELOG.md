# Changelog

Release notes per version are in `releases/`. This file lists what is merged and not yet released.

## Unreleased

- `mw done --evidence PATH` accepts a path that is, or lies inside, the row's evidence folder (symlinks resolved): no copy, no error. A refused done removes the evidence files it just copied. `mw done` on a row that is already done now fails (exit 1, nothing changed) instead of silently re-closing it.
- `mw add --dry-run` prints the row it would create (tenant, next id, kind, title, body, acceptance, cost, parent) and writes nothing.
- `mw ask --option ""` (a blank first option) is refused like any blank option; before, it was dropped and the ask could be recorded as free text or with the remaining options. USAGE.md now says an older mw drops `options` (it said keeps).

Released in 0.3.24: closed questions (`mw ask --option`) and events keeping unknown fields.
