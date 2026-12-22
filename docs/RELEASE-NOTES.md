# foreman 1.8.0-rc.1

foreman 1.8.0-rc.1 is about continuity: a brainer keeps its agreed work moving across turns, restarts and delivery failures, on Pi and on Claude Code, and finished agents close on their own.

```sh
foreman-setup upgrade --brain DIR
```

## Highlights

- **An autonomous loop you can read.** `ledger work` keeps goals, their steps and what proves each one done. Only authenticated evidence completes a step, and a step that becomes ready is due until it is dispatched, decided or revoked. [CONCEPTS](CONCEPTS.md#the-autonomous-loop) explains each concept with the problem it solves.
- **Nothing waits for you unless it is yours.** Pi's turn end, its idle wake and the Claude Stop hook read the same work query. A retry that produces nothing slows down, and you see one notice when your authority is the only thing missing.
- **A report is never lost quietly.** Delivery is proven from the receiver's own record, an uncertain delivery settles by itself, and a retry does not send the same report twice.
- **Finished agents close.** A Pi executor closes after its report even when the brainer was busy, and a fix round closes the agents it replaces. `hw revive` reopens them.
- **DeepSeek on Pi.** A personal Pi executor brief can ask for `opencode-go/deepseek-v4.1-flash`. The defaults do not change.
- **The model in the sidebar.** The sidebar names the Claude model each agent is really running.

## What changed

62 changes since 1.7.1.

### Added
- `ledger work` exposes the ready obligations from the durable work book. Dispatch admission, executor return and the brainer's decision are separate; only authenticated evidence matching the goal's criterion completes it.
- `ledger work migrate` records a justification for each imported row without changing the original assignments or orders. `ledger work rollback-migration` reverses an untouched migration.
- The docs and site explain the autonomous loop, its concepts, `ledger work` and its limits ([CONCEPTS](CONCEPTS.md#the-autonomous-loop)).
- Turn-close reserves follow-up work before delivery and preserves it if delivery is refused. A linked dispatch or explicit revocation clears it. Every build brief delivered through `hw next --brief` must declare `next`.
- Confirmed approval of a build or recorded fix (or completion with `review: none`) makes the follow-up due even after worktree cleanup. Duplicate runs at the approved SHA cannot hide it. Local bookkeeping retries do not resend the report.

### Changed

<details>
<summary>11 changes</summary>

- Personal Pi brainers run GPT-6.2 Sol at medium thinking, on a fresh start and on a resume; design and audit executors run GPT-6.3 Astra at low thinking.
- Migrated lanes use one work query for Pi's turn end and idle wake and the Claude Stop hook. Closing declarations and per-input limits no longer decide migrated work; uncertain dispatches keep their exact binding instead of replaying a brief.
- Pi includes new Stop refusals in resumed escalations and counts only refusals sent to the model. An uncertain `hw next` keeps the report generation without claiming admission.
- `ledger work` evaluates real reports against goal criteria without guessing a digest. Decisions can wait for a deadline; sterile retries slow down, and the operator sees one notice when authority is the only remaining blocker.
- A report to a pi brainer is handed to its adapter, which proves it arrived even in the middle of a turn. Reopen open pi brainers and executors to get it (invoker-channel).
- Personal Pi executor briefs can explicitly request `opencode-go/deepseek-v4.1-flash`. The OpenAI defaults and subagent models are unchanged.
- Pi brainers and executors show one compact row per tool call, with a short diagnostic for failures. Ctrl+O reveals full results, including images. Launch with `HW_PI_VERBOSE_TRANSCRIPT=1` for the previous view.
- Brainer footers show the number of open items; `/turn-status` still shows the full diagnostic.
- Personal Pi brainers show one short Foreman status only when a turn needs attention. `/turn-status` shows the full diagnostic on request. Pi's editor, footer layout, context meter, theme and transcript remain unchanged.
- `/jobs` uses safe activity titles, clear job states and elapsed time. Details retain the command, original label, timestamps and log; stop still requires confirmation.
- Keep PR descriptions focused on the change. Fix-round briefs direct review findings, responses, and notes to commits or `review.md` instead.

</details>

### Fixed

<details>
<summary>46 fixes</summary>

- A task that reports blocked, is ruled on, and reports blocked again without a delivery proof can now finish: the next ruling's report is accepted even if the middle one never settled.
- A `next:` successor whose brief is `kind: review` launches on the step the build reserved for it, by slug or by `--work-claim`.
- An approved build with no successor closes with `ledger work decide`; its wake no longer asks to launch the finished build again.
- A report is recorded even when `hc` takes up to 5 seconds to identify its executor; it used to be dropped after 400 ms. Checks at a turn end keep the short limit.
- `channel-send --report --outcome` exits 8 and says the report can be sent again when `hc` never identifies its executor; it used to exit 0 with nothing recorded.
- A timed-out HC launch can recover its exact executor and admission without resending. Confirmed receipts survive book contention, uncertain reports survive until settlement, and the original wake token remains usable until its version or claimant changes.
- `hw review` no longer redispatches a head with an authenticated return. Fresh Pi on HC proves admission from the launch input receipt for the exact brief, without waiting for a receiver turn.
- Apply a delivered outbox report before retiring it; retry local projection without resending. Preserve ruling-successor outcomes on the same task and publish `hw next`'s report generation before delivery.
- Wakes launch the exact claimed step even if goals share a brief. Historical reviews cannot consume build approvals; migration retains confirmed legacy approvals from Owed entries and bound verdicts.
- Pi retries an interrupted authority notice until display. `ledger work wait` can park a dispatch until a specific local install is recorded, then make it ready without a message.
- An admitted fix-round dispatch (`round_of:`) closes the parent family's reported panes; `hw revive` reopens them.
- A review whose report delivery is uncertain still applies its verdict to the build's lease.
- Personal Pi executors using DeepSeek Flash can delegate to `cheap-explorer` on its configured OpenAI tier without widening the child model allowlist.
- Pi’s exploration reminder is optional, appears only when a usable explorer is available and the task permits delegation, and tells the executor to keep reading inline if exploration fails.
- Personal Pi executors no longer abort guarded foreground subagents before their first turn.
- Removed vertical terminal padding from Foreman looks D and G so the PTY grid fills the pane to within one row, like look C.
- The sidebar names any Claude model (`claude-opus-5-6` reads `Opus 5.6`), and shows the running model of an app executor whose dispatch never proved admission, read from its current session.
- The cockpit no longer shows an escalation whose step is already resolved in the migrated obligations book.
- A pi executor closes by itself after its report, also when the brainer was busy, after a ruling, and when the confirmation comes late. Later input, a queued prompt or a draft still keeps it open.
- `hw outbox flush` no longer takes a Claude running inside a pi brainer's terminal as proof that the brainer got the report.
- Pi reports no longer mistake unrelated turns for delivery. Offline fixtures exercise receiver-owned ruling admission and incarnation-bound close recovery.
- Pi executors show background jobs in the footer and open the same `/jobs` view as personal brainers, so job status and stop controls no longer reach the model.
- Settle confirmed Claude outbox receipts after both flush contention and sender exit. Close-only retries no longer rewrite settled task state or repeat the report audit.
- Publish owned reports only after their queue marker is ready, require a Pi receipt adapter before sending, and dispatch the review only after publication.
- Keep Pi reports filed while a ruling is in flight on the successor envelope, and restore the brainer’s receipt listener when its temporary directory is swept.
- Owned Pi reports reject non-UTF-8 summaries before queuing, so JSON encoding cannot change a report before the receiver records it.
- Personal Pi revive restores DeepSeek Flash only for runs originally dispatched with that model, which requires an explicit brief opt-in.
- Make the tests review rubric discoverable by Pi without changing its review criteria or integrity checks.
- Pi’s `/jobs` list now shows the same short job ID as its stop confirmation, so jobs with identical titles can be told apart in wide and narrow terminals.
- A blocked report that the stop hook files while `hw ruling` is being delivered is answered by that ruling, so a Claude executor's final report is accepted again.
- The marker files of a run are no longer created writable by group and others.
- Late Pi replies now clear the confirmed ask and its stale turn state without clearing a replacement ask.
- Reports deferred across Pi settlement now record a fresh input identity only when they enter the session.
- Pi executors no longer trigger a stall alert while the background shell they are waiting for is still alive, including when it is queued for a test worker. A vanished shell without a follow-up turn still triggers an alert.
- `channel-send --report` to a Pi executor confirms delivery from the on-disk receipt, even in fresh sessions. Late confirmed answers clear their original reply holds; undelivered offers no longer invalidate close proof.
- Pi turn close after the bounded attempts sends brain-setup a notification (lane, item, what stays open, that the lane keeps working) with no question or pause; `hw status` no longer lists a delivered notice as waiting on the operator.
- Pi brainers latch an explicit OK refusal for the whole unsettled run, cleared at final settle or abort; a refused OK is not refused again after a reminder, fresh prompts are guarded, `Checked:` passes, money-expense is not refused.
- `hw status` counts a live hc terminal address (such as a lane's brainer pane) as live when explaining an orphan, while a finished terminal still reads as gone.
- Personal Pi brainers revisit each escalated item generation once. If still escalated, Pi shows a closed question and reports it to the setup brainer (except from setup itself). `hw status` shows the item waiting only after delivery.
- Pi resumes an unrun continuation after restart without repeating its prompt. Setup reports with receipts are not resent. Reports without receipts retry with a visible key, so Claude can recognize a duplicate after an interrupted send.
- Pi turn close no longer counts a tool response as the end of an escalated continuation. It resumes an interrupted continuation and, after three failed attempts across reopens, stops retrying and sends the existing notice to brain-setup.
- Enforced `turn_close` lists unacted approvals, including older reviews and `next: none` builds. A delivered follow-up on a linked base or task clears the approval even if it later reports blocked. Otherwise, an authorized revocation is required.
- Foreman immediately escalates due turn-close work unless its declaration cites a live ledger order containing the matching `hold:<assignment/item>` token. A new order reopens work marked `human`, including after upgrading an older mark.
- A due wake or reservation can only be cleared by a linked dispatch or a live order containing `revoke:<assignment/item>`. Unreadable ledgers preserve holds and report an unavailable check without escalating.
- When Pi exhausts its two turn-close continuations, due reservations and approved reviews stay open and appear in the cockpit attention queue. Only a linked admitted dispatch or a referenced revocation clears the escalation.
- Cutting a release no longer refuses a public `main` that has commits on top of its last release: it lists them and keeps `main` as the parent of the new release commit.

</details>

16 internal changes not listed ([compare](https://github.com/GenaroSalomone/foreman/compare/v1.7.1...v1.8.0-rc.1)).

Every limit: [`KNOWN-LIMITATIONS.md`](https://github.com/GenaroSalomone/foreman/blob/main/docs/KNOWN-LIMITATIONS.md).

---

[Full changelog](https://github.com/GenaroSalomone/foreman/blob/main/CHANGELOG.md#180-rc1--2026-12-22) · [Compare v1.7.1…v1.8.0-rc.1](https://github.com/GenaroSalomone/foreman/compare/v1.7.1...v1.8.0-rc.1) · [Install and upgrade](https://github.com/GenaroSalomone/foreman/blob/main/docs/INSTALL.md)
