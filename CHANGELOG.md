# Changelog

Release notes per version are in `releases/`. This file lists what is merged and not yet released.

## Unreleased

**Behaviour change (STR-032): sounds are now quiet outside work hours by default.** New key `fanfare.hours` (days plus `HH:MM-HH:MM`, several entries with `;`, `workdays`, `weekend`, `always`, `never`), default `workdays 08:00-18:00`: fanfare, finale, `mw fanfare play`, the leave cue and `mw leave now` stay silent at night and on weekends (your region's weekend, from CLDR weekData and the OS locale; Sat/Sun when unknown). `mw fanfare set hours=always` (or `mw user set fanfare.hours=always`) restores the old behaviour. `fanfare.quiet` still works on top and wins. `mw fanfare` and `mw fanfare list` show the active hours; `mw fanfare test` and `mw leave test` ignore them. Released in 0.3.29: `mw leave fetch` (STR-031) and leave cooldown/fanfare docs fixes (CHR-031). Released in 0.3.28: fanfare events, per-event sets, the `im` set and quiet hours (STR-029), and `mw leave now` (STR-030).
