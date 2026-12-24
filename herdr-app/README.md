# herdr-app: foreman in the Herdr app

Three layouts for [the Herdr app](https://herdr.dev) (C, D and G), their themes, and the mods they place. The **Cockpit**
mod, `mods/foreman-cockpit/`, draws the same state file the Claude Code cockpit reads (`bin/cockpit-state`, contract in
[`cockpit/schema.json`](../cockpit/schema.json)). It reads that file and changes nothing in it.

## What the cockpit gives

- One section per live brainer, named by its lane, with a card per executor: task, status and how long it has held it,
  vendor, model and effort, context percentage, commits, and what waits on the brainer (an ask, a challenge, a blocked
  report, a queued ruling, no progress).
- A queue above the sections of everything that waits on you, oldest first, and a filter (all, needs you, working, done).
- Buttons on a queue row, run through [`cockpit/verbs.txt`](../cockpit/verbs.txt): **Reply** to an ask, **Rule** on a
  challenge or a blocked report, **Done** on a report (it asks to confirm first), **Give** to a secret an agent asked for,
  and **Look** at a value an agent left for you (the value never reaches the mod; `c` in Look copies it, cleared after 30 s).
- Claude and Pi brainers use `ask-invoker --secret <item>[.<field>] "<why>"` from the lane directory. **Give** opens a terminal with the name set: paste the hidden value to store it in the lane's Bitwarden folder, or submit empty to decline.
- A state file older than 15 s is marked `stale`; older than 60 s, unreadable or of another schema, it shows `NO STATE`.

## Install

`install.sh` does it when the app is installed (`~/.config/herdr-app` exists): it writes the layouts with your folders,
copies the themes and links the mods into your brain. A layout, theme or mod you already have with other content is
kept and named. If you installed the app afterwards, run `install.sh --brain ~/brain` again.

Switch with the `C D G` labels above the right column, or `herdr-app do layout.switch '{"name":"foreman-d"}'`
(`foreman` is C, `foreman-g` is G). If a layout breaks the window, `ctrl-alt-shift-escape` restores `main`.

## Update

`foreman-setup upgrade --brain ~/brain` refreshes the brain, the mods with it, and every layout and theme you did not edit.

## Remove

Delete `foreman*` from `~/.config/herdr-app/layouts`, the three themes, and the `foreman-*` links in `mods`.
