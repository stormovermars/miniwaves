#!/bin/sh
# Build lock for job "@@JOB@@": run one heavy build or test at a time.
# Usage: ./buildlock.sh [--] COMMAND [ARGS...]   (exit code = the command's; 75 = timed out waiting)
# Env: BUILDLOCK_DIR (lock folder), BUILDLOCK_TIMEOUT (seconds to wait, default 1800).
# Optional load gate (default off): MW_LOAD_MAX=N (positive number) waits, BEFORE taking the lock and never while holding it, until the 1-minute load average is below N; a busy lock is waited for in steps of at most 2 s without reading the load, and the gate runs when the lock looks free, before each acquire attempt. The total wait never passes BUILDLOCK_TIMEOUT.
# MW_LOAD_POLL = whole seconds between checks (default 60; lower only in tests). Invalid MW_LOAD_MAX/MW_LOAD_POLL/BUILDLOCK_TIMEOUT exit 2. Load wait and lock wait together count toward BUILDLOCK_TIMEOUT (exit 75). Load is read with LC_ALL=C
# (Linux /proc/loadavg, else `sysctl -n vm.loadavg`, "{ 1.23 4.56 7.89 }"); MW_LOAD_CMD overrides the source (tests). A comma is read as a decimal point; an unreadable load lets the command run, with a note.
# The lock is a folder; who may create it is decided by a noclobber file "$lock.own" (a shell builtin, O_EXCL: coreutils mkdir is not atomic everywhere, e.g. uutils on Ubuntu 26.04); a lock whose owner process is gone, or that has no pid file for over a minute (its owner died before writing it), is taken over (one waiter at a time, through a "$lock.takeover" file).
[ "${1:-}" = -- ] && shift
[ $# -gt 0 ] || { echo "usage: $0 [--] COMMAND [ARGS...]" >&2; exit 2; }
lock="${BUILDLOCK_DIR:-${TMPDIR:-/tmp}/buildlock-@@JOB@@}"
timeout="${BUILDLOCK_TIMEOUT:-1800}"
case "$timeout" in ''|*[!0-9]*) echo "buildlock: BUILDLOCK_TIMEOUT must be a whole number of seconds, got '$timeout'" >&2; exit 2 ;; esac
while [ "${#timeout}" -gt 1 ] && [ "${timeout#0}" != "$timeout" ]; do timeout="${timeout#0}"; done # base 10: 09 is 9, 010 is 10
waited=0
gate=0 step=1
if [ -n "${MW_LOAD_MAX:-}" ]; then
  max=$(printf '%s' "$MW_LOAD_MAX" | LC_ALL=C tr ',' '.')
  poll="${MW_LOAD_POLL:-60}"
  case "$max" in ''|*[!0-9.]*|*.*.*|.) echo "buildlock: MW_LOAD_MAX must be a positive number, got '$MW_LOAD_MAX'" >&2; exit 2 ;; esac
  LC_ALL=C awk -v m="$max" 'BEGIN { exit !(m+0 > 0) }' || { echo "buildlock: MW_LOAD_MAX must be a positive number, got '$MW_LOAD_MAX'" >&2; exit 2; }
  case "$poll" in ''|*[!0-9]*|0*) echo "buildlock: MW_LOAD_POLL must be a whole number of seconds, 1 or more, got '$poll'" >&2; exit 2 ;; esac
  gate=1 step="$poll"
fi
load_now() {
  if [ -n "${MW_LOAD_CMD:-}" ]; then raw=$(LC_ALL=C sh -c "$MW_LOAD_CMD" 2>/dev/null)
  elif [ -r /proc/loadavg ]; then raw=$(LC_ALL=C cat /proc/loadavg 2>/dev/null)
  else raw=$(LC_ALL=C sysctl -n vm.loadavg 2>/dev/null); fi
  # first number of the first line, braces dropped, decimal comma turned into a point (never read "16,95" as 1695)
  printf '%s\n' "$raw" | LC_ALL=C tr -d '{}' | LC_ALL=C tr ',' '.' | LC_ALL=C awk 'NR==1 && $1 ~ /^[0-9]+(\.[0-9]*)?$/ {print $1}'
}
# One load check, always made while NOT holding the lock. Returns 0 when the load is below MW_LOAD_MAX (or the gate is off or the load unreadable), 1 when too high.
told_load=0 told_busy=0
load_ok() {
  [ "$gate" = 1 ] || return 0
  load=$(load_now)
  if [ -z "$load" ]; then echo "buildlock: cannot read the load average; load gate skipped" >&2; gate=0 step=1; return 0; fi
  LC_ALL=C awk -v l="$load" -v m="$max" 'BEGIN { exit !(l+0 < m+0) }' && { told_load=0; return 0; }
  if [ "$told_load" = 0 ]; then echo "buildlock: load $load >= $max, waiting" >&2; told_load=1; fi
  return 1
}
# Sleep $1 seconds, never past the total budget (BUILDLOCK_TIMEOUT), and count it.
nap() {
  n="$1"; left=$((timeout - waited))
  [ "$n" -le "$left" ] || n="$left"
  [ "$n" -gt 0 ] || return 0
  sleep "$n"; waited=$((waited + n))
}
give_up() {
  if [ "$waited" -ge "$timeout" ]; then
    echo "buildlock: timed out after ${timeout}s waiting ($1)" >&2
    exit 75
  fi
}
acquire() {
  ( set -C; : > "$lock.own" ) 2>/dev/null || return 1
  mkdir "$lock" 2>/dev/null || { rm -f "$lock.own"; return 1; }
}
while :; do
  # With the gate on, the load is read only when the lock looks free: load gate first, then one non-blocking try for the lock.
  # A lock that looks busy is waited for in steps of at most 2 s without reading the load (the stale check below still runs).
  busy_now=0
  [ "$gate" = 1 ] && [ -d "$lock" ] && busy_now=1
  if [ "$busy_now" = 0 ]; then
    if ! load_ok; then give_up "load $load >= $max"; nap "$step"; continue; fi
    acquire && break
  fi
  owner=$(cat "$lock/pid" 2>/dev/null)
  # stale = owner process gone (kill -0, then ps: another user's live owner makes kill -0 fail with EPERM, which is not "dead"),
  # or no pid file and the folder is older than a minute (a live owner writes the pid within milliseconds of the mkdir)
  stale=0
  if [ -n "$owner" ]; then
    kill -0 "$owner" 2>/dev/null || ps -p "$owner" >/dev/null 2>&1 || stale=1
  elif [ -d "$lock" ] && [ -z "$(find "$lock" -maxdepth 0 -mmin -1 2>/dev/null)" ]; then
    stale=1
  fi
  if [ "$stale" = 1 ] && ( set -C; : > "$lock.takeover" ) 2>/dev/null; then
    # only the holder of $lock.takeover removes a stale lock, so the lock cannot be replaced under us;
    # re-read the owner first, another waiter may have finished the takeover already (a fresh lock has a new pid or is under a minute old)
    if [ "$(cat "$lock/pid" 2>/dev/null)" = "$owner" ] && { [ -n "$owner" ] || [ -z "$(find "$lock" -maxdepth 0 -mmin -1 2>/dev/null)" ]; }; then
      rm -rf "$lock" "$lock.own"
    fi
    rm -rf "$lock.takeover"
    continue
  fi
  # a takeover folder left by a crashed waiter is cleared after a minute
  [ -e "$lock.takeover" ] && find "$lock.takeover" -maxdepth 0 -mmin +1 -exec rm -rf {} \; 2>/dev/null
  [ -e "$lock.own" ] && [ ! -d "$lock" ] && find "$lock.own" -maxdepth 0 -mmin +1 -exec rm -f {} \; 2>/dev/null
  give_up "lock $lock, owner ${owner:-unknown}"
  if [ "$gate" = 1 ] && [ "$told_busy" = 0 ]; then echo "buildlock: lock busy (owner ${owner:-unknown}), waiting" >&2; told_busy=1; fi
  # a busy lock is waited for in short steps (at most 2 s) so a freed lock is taken soon; the load is not read while it looks busy
  busy="$step"; [ "$busy" -le 2 ] || busy=2
  nap "$busy"
done
echo $$ > "$lock/pid"
trap 'rm -rf "$lock" "$lock.own"' EXIT
trap 'exit 130' INT TERM HUP
"$@"
