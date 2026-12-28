# foreman 2.6.2

foreman 2.6.2 closes the small issues left by 2.6.1, most of them on Pi.

```sh
foreman-setup upgrade --brain DIR
```

## Highlights

- **One memory server per Pi executor.** Runs with a private Pi profile start only Foreman's memory server, not a second one they could not use.
- **A slow memory no longer blocks finished work.** The report closes as done and names the write that is missing.
- **Give cannot save twice.** While a value is still being saved, the same request does not offer Give again, and its row keeps its name.
- **Pi reviews close when they should.** Reading a skill at the exact path the brief names counts as proof.

## What changed

8 changes since 2.6.1.

### Fixed
- Pi completion reports can waive Engram verification only for a named write that timed out. Independent review reports retain that declaration when their findings are rewritten.
- Pi replaces its private MCP configuration atomically, with mode `0600`.
- Pi’s Engram timeout waiver ignores indented and fenced examples. The Pi prompt keeps one declaration example within its existing size budget.
- Pi executors with an existing private agent directory disable the raw Engram server without trusting project configuration. Finished tasks can report a missing memory write after an MCP timeout without closing as blocked.
- Background cleanup publishes complete orphan snapshots atomically, keeps the previous snapshot when an export is invalid or missing, and counts each expired archive directory once, even when its name contains a newline.
- Pi 0.91 chain re-judgments use only their own step’s prompt, so a previous step cannot silently broaden the review scope.
- Pi reviewers can close after directly reading a skill at the exact path declared in their brief. Failed, indirect, and alternate-path reads don’t count. Refusals tell reviewers which pieces to read and which agents to run.
- Cockpit Give keeps visible prompts cancellable after connection errors and prevents a duplicate save on the same request while it checks the original. Other requests stay usable after the sheet closes.

Every limit: [`KNOWN-LIMITATIONS.md`](https://github.com/GenaroSalomone/foreman/blob/main/docs/KNOWN-LIMITATIONS.md).

---

[Full changelog](https://github.com/GenaroSalomone/foreman/blob/main/CHANGELOG.md#262--2026-12-28) · [Compare v2.6.1…v2.6.2](https://github.com/GenaroSalomone/foreman/compare/v2.6.1...v2.6.2) · [Install and upgrade](https://github.com/GenaroSalomone/foreman/blob/main/docs/INSTALL.md)
