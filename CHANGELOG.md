# Changelog

Release notes per version are in `releases/`. This file lists what is merged and not yet released.

## Unreleased

Nothing yet. Released in 0.3.34 (see `releases/0.3.34.md`; it supersedes the 0.3.33 tag, which was never released):

- Fixes a test that relied on a board in the home folder.

- **STR-035:** `mw news --style bluf|rag|ppp` prints a short plain-language report with a red, amber or green mark per item (red: blocked or last event reject; amber: reopened, rejected or stalled; green: other active items and items done in the window). Formats `md|text|html|json`, `-o PATH`, `--since DATE|CURSOR`, `-A`, `-t`, `--job`, `--archived`. Optional item fields `plain` (`mw edit ID plain=TEXT|-`) and `outcome` (`mw done ID ... --says TEXT`, `mw edit ID outcome=`), `outcome` is cleared on reopen, reject and release; `plain` stays. USAGE has a "Reports for humans" section; `mw help agents` and the skill say when to set them.

Released in 0.3.32 (see `releases/0.3.32.md`):

- **`mw leave` video on macOS:** plays in VLC when installed (started like fanfare clips, so `mw fanfare stop` stops it), else as a muted autoplay video in the default browser (`leave-play.html` next to the media) with the soundtrack through `afplay`; QuickTime opened it paused. Linux and Windows unchanged.

Released in 0.3.31 (see `releases/0.3.31.md`):

- **CHR-033:** `mw user` shows `fanfare.schedule` as `do-not-disturb` when only `fanfare.quiet` is set (the compatibility rule: an explicit quiet with no explicit schedule, hours or lunch; with explicit hours it stays `work-hours` plus quiet on top), matching what actually plays.
- **STR-034:** `mw fanfare events` (and a compact block in `mw fanfare list`, USAGE, the skill and `mw help agents`) says what each event means, who fires it and whether mw fires it itself (`online` never). `mw fanfare fetch im [--force]` downloads the `im` sounds (npm `nodebb-plugin-soundpack-vintage-im` 0.1.0, MIT, from registry.npmjs.org, sha512 pinned): six distinct files, one per event, including the ICQ uh-oh for `needs-you`; staged, all-or-nothing, never overwrites your files without `--force`. The repository holds no audio.
Released in 0.3.30 (see `releases/0.3.30.md`):

- **STR-033:** `mw update` and `mw update --check` exit 0 when already up to date (no more exit 2); `--check --exit-code` exits 10 when an update is available. `mw update --notes [FROM..TO]` prints release notes. `releases/TEMPLATE.md` plus enforcement in `scripts/check-release.sh` (0.3.30+). `mw help agents` (same text as the mw skill, test-checked). The fanfare events are documented with when to fire each.
- **Sound schedule:** `fanfare.schedule` = `work-hours` (default), `do-not-disturb`, `always`, `custom`; `fanfare.custom` rules; `fanfare.lunch` (default 12:00-13:00, quiet on workdays under work-hours); `fanfare.quiet` takes days and times and defaults to `22:00-08:00` (an explicit `fanfare.quiet` without a schedule behaves as do-not-disturb). Per-region default hours and lunch from an embedded table (`scripts/gen_work_hours.py`).
- **STR-032 r2:** the macOS `@rg=` region override, the injectable clock in the wave-close and leave-cue paths, CLDR 48 weekend table, `LC_ALL=C` stops the locale search, cached locale lookup.
- **CHR-032:** `mw leave fetch` lows: redirect test, one limited GET, no stray hint, atomic import, newest release with the videos.

**Behaviour change (STR-032): sounds are now quiet outside work hours by default.** New key `fanfare.hours` (days plus `HH:MM-HH:MM`, several entries with `;`, `workdays`, `weekend`, `always`, `never`), default `workdays 08:00-18:00`: fanfare, finale, `mw fanfare play`, the leave cue and `mw leave now` stay silent at night and on weekends (your region's weekend, from CLDR weekData and the OS locale; Sat/Sun when unknown). `mw fanfare set hours=always` (or `mw user set fanfare.hours=always`) restores the old behaviour. `fanfare.quiet` still works on top and wins. `mw fanfare` and `mw fanfare list` show the active hours; `mw fanfare test` and `mw leave test` ignore them. Released in 0.3.29: `mw leave fetch` (STR-031) and leave cooldown/fanfare docs fixes (CHR-031). Released in 0.3.28: fanfare events, per-event sets, the `im` set and quiet hours (STR-029), and `mw leave now` (STR-030).
