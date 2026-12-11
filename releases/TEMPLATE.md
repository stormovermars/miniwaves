---
version: X.Y.Z
date: YYYY-MM-DD
build: build/mw
tested: [go test ok, go vet ok, GOOS=windows go vet ok]
items: [ITEM-001]
---

Copy this file to `releases/<version>.md`. From 0.3.30 on, `scripts/check-release.sh` requires these four sections, in this order, with these exact headings, and one example command in backticks under each audience.

## Restart needed?

Say whether a running coordinator, worker or session must restart to pick the change up (for example "No: the next `mw` call uses it" or "Yes: restart sessions that loaded the old skill").

## Defaults after upgrading

What turns on or off by itself, and the one command that undoes it. Write "Nothing changes by default." when so.

## Side effects

Sound, downloads, files written (and where), network calls, plugin changes. Write "None." when so.

## Features by audience

### Coordinator

- What it does for someone running several sessions. Example: `mw fanfare play released`

### Worker

- What it does for a session working one item. Example: `mw next --claim -j`

### Human

- What it does for the person at the keyboard. Example: `mw update --notes`
