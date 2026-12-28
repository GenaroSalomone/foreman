# foreman 2.6.1

foreman 2.6.1 fixes a lost secret in the cockpit, a cleanup hold that one path ignored, and support for pi-subagents 0.91.

```sh
foreman-setup upgrade --brain DIR
```

## Highlights

- **Give keeps your value.** Clicking beside the sheet after submitting no longer loses the secret or the notice to the brainer.
- **One cleanup, one hold.** Brainer startup and `hw status` share one daily cleanup per lane, and both respect the same hold.
- **Dead executors free their place.** An executor whose terminal is gone no longer counts toward the launch cap.
- **Works with pi-subagents 0.91.** Judgment Day launches both judges with the new form.

## Upgrade notes

- On Pi, update pi-subagents to **0.91.0** or newer together with Foreman. That version no longer accepts the older parallel launch form.

## What changed

8 changes since 2.6.0.

### Changed
- Judgment Day pairs on Pi use `subagent({tasks:[…],async:false})`; scripts use `subagent_workflow`. The gates still read 0.90 transcripts. Both launch tools require the child write guard.

### Fixed
- The launch cap excludes executors whose terminals are gone, ended, or plain shells. Runs still count when the listing is unreadable, no terminal is recorded, or the hc core is not confirmed as local.
- Release debt metrics ignore findings telemetry in every run ledger without losing setup completion times.
- Cockpit Give keeps a submitted value: clicking beside the sheet no longer interrupts the save or its notification. Before submitting, it still cancels.
- When Give cannot confirm a save, the row says so and Give stays usable. Check whether the value arrived before giving it again.
- Cockpit vault requests show the correct age when their timestamps have a UTC offset.
- Foreman recognizes completed Pi 0.91 chain steps with inherited tasks and named reviews with surrounding whitespace. Sequential judge steps trigger the serial warning unless both judges share a parallel step.
- Brainer startup and `hw status` now share one daily cleanup per lane and both respect the same hold. Background cleanup reports expired archive folders separately from worktree removals; manual cleanup is unchanged.

Every limit: [`KNOWN-LIMITATIONS.md`](https://github.com/GenaroSalomone/foreman/blob/main/docs/KNOWN-LIMITATIONS.md).

---

[Full changelog](https://github.com/GenaroSalomone/foreman/blob/main/CHANGELOG.md#261--2026-12-28) · [Compare v2.6.0…v2.6.1](https://github.com/GenaroSalomone/foreman/compare/v2.6.0...v2.6.1) · [Install and upgrade](https://github.com/GenaroSalomone/foreman/blob/main/docs/INSTALL.md)
