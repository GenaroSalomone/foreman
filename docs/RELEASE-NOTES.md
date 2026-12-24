# foreman 2.1.0

foreman 2.1.0 makes long sessions lighter and safer: a brainer starts and restarts with less in its context, gets back every order you gave it, and stops losing reports, branches and running work in the cases listed below.

```sh
foreman-setup upgrade --brain DIR
```

## Highlights

- **Orders survive compaction, whole.** After a compaction, a restart or a resume, a brainer receives its complete ledger. Before, long ledgers arrived cut, oldest orders first. Claude reads it in up to four pages that name what is left; Pi also gets it back in the middle of a long run.
- **A lighter start.** A Claude brainer no longer loads the connectors, tools and skills that no lane uses, and computes no summary ahead of time.
- **Give a key with one button.** A brainer asks for a Bitwarden value by name with `ask-invoker --secret`, and the cockpit shows a Give button for that request. You paste into a hidden prompt; the brainer learns only whether the value is ready or declined.
- **Less lost work.** `hw done`, `hw reap`, `brain restore`, automatic reuse and refused dispatches no longer close, delete or take what is still in use.
- **Pi closer to Claude.** `hw revive` resumes a Pi run in the herdr app with its session and model, Pi reviewers there close with their report, and Pi tasks show their subagents in the cockpit.
- **Safer upgrades.** An upgrade keeps your permissions choice and your Claude settings links, and leaves the installed tools working if the new core fails to build.

## What changed

25 changes since 2.0.0.

### Added
- Claude and Pi brainers can request a named Bitwarden value with `ask-invoker --secret`. The Herdr cockpit's Give button opens a hidden prompt with the name already set and tells the brainer only whether the value is ready or declined.
- The Claude guard dispatcher logs one metadata-only row per refusal, naming the guard without recording the command. A logging failure does not change the refusal.
- The 29-second tour plays on the website home page and in the README, instead of being a download link.

### Changed
- A Claude brainer starts without the connectors, tools and skills no lane uses, and computes no compaction summary ahead of time.
- Foreman's prompts match the code again: the judge prompts return their ledger inline, retro saves with a topic key, and the lane, skill and help texts no longer describe retired flags or tools.

### Removed
- The cockpit's unnamed Save to vault and Give a value buttons. Give now starts from a request.

### Fixed

<details>
<summary>19 fixes</summary>

- `pi_profile`: a lane moved to the default Claude account keeps its Pi profile, so a Pi executor it asks for has the readable view, `/jobs` and the profile's subagent models. ([REFERENCE](REFERENCE.md))
- Claude's context bar is readable again, and Pi tasks show their subagents, the same meta line and a running subagent's age.
- Working rows draw one full-color spinner in every look, so a work row and a personal row look the same.
- A Pi brainer shows an accepted report in its next conversation.
- `decisions archive` and `supersede` refuse to overwrite a file that changed.
- A blocked, later-task or redelivered report is no longer lost or sent twice.
- Automatic reuse no longer takes an executor that waits for a ruling.
- `hw done` after `hw revive` checks the revived terminal before closing.
- A refused dispatch no longer deletes a branch that already existed.
- `brain restore` and `brain --reset` no longer end a live brainer that is waiting, or that cannot be replaced.
- `hw reap --apply` no longer removes the containers of an open task whose temporary directory is gone.
- `hw status` lists missing installer-managed Claude hooks on one line and still flags installed copies that differ from the tree.
- Upgrades keep the permissions choice already on disk and leave the installed tools working if the new core fails to build.
- The installer preserves Claude settings symlinks and file permissions when merging hooks.
- Release cuts push `main` and the tag atomically and publish the draft only after uploading and verifying release assets.
- The clone quickstart starts with the demo repository, and the install and review guides show the current settings and brief syntax.
- Claude brainers in every lane get up to four numbered ledger pages, with `bin/ledger show` for overflow. Pi restores the ledger on retries and between tool calls without starting unsolicited turns.
- `hw revive` resumes a Pi run in the herdr app, with its recorded session and model.
- Pi reviewers in the herdr app close with their report, and their turn-end checks run.

</details>

Every limit: [`KNOWN-LIMITATIONS.md`](https://github.com/GenaroSalomone/foreman/blob/main/docs/KNOWN-LIMITATIONS.md).

---

[Full changelog](https://github.com/GenaroSalomone/foreman/blob/main/CHANGELOG.md#210--2026-12-24) · [Compare v2.0.0…v2.1.0](https://github.com/GenaroSalomone/foreman/compare/v2.0.0...v2.1.0) · [Install and upgrade](https://github.com/GenaroSalomone/foreman/blob/main/docs/INSTALL.md)
