# foreman 1.6.0-rc.1

foreman 1.6.0-rc.1 adds a secure channel for secrets in the cockpit, queued sends to a working executor, and read-only investigation tools.

```sh
foreman-setup upgrade --brain DIR
```

## Highlights

- **Secure channel in the cockpit.** Give and Look move a secret between a person and an executor without it passing through a transcript.
- **Queued sends.** A message sent to an executor that is still working is queued and delivered when it can take it.
- **Read-only investigation.** A shared ops-investigator base with read-only CLIs for production and data lookups.
- **Gate races fixed.** The gates no longer race each other into false reds.
- **Guard runs the docker shim.** The guard now exercises the docker shim it protects.

## What changed

26 changes since 1.5.0.

### Added
- A lane's `migrations` glob in `projects.json`: a brief with `epic: <name>` is refused while another live phase of that epic names a migration path. `--ignore-after --why` overrides it. ([REFERENCE](REFERENCE.md))
- A brief with `after:` and no `epic:` prints the hint `¿épica? hw help epic`.
- Herdr app Cockpit: **Give** on a secret an agent asked for, **Look** on a value left for you; each opens a dialog with one terminal. The queue counts them and the **Done** confirm names unseen values.
- `cockpit/verbs.txt` gains `secret-give` and `secret-look`, with an optional fifth column `tty=yes`.
- `hw secret leave <name> "<what>"` hands a person a piped value; `hw secret look <project>/<task> <name>` shows it once on the alternate screen (`c` copies, cleared after 30 s). `hw done` names what was never looked at.
- Limit: whether Universal Clipboard or a clipboard manager keeps a copy of what `c` copies is not established, and nothing here handles it.
- `ask-invoker --secret <name> [--read] "<why>"` asks for a value by name, with its own budget of 3. `hw secret give` then wakes the executor with a fixed line, never the value.
- `hw secret read <name>` prints a value only for an item asked with `--read`.
- Cockpit state: `ask.kind` may be `secret`, with an optional `ask.secret` (`name`, `read`).
- `channel-send --queue <herdr|hc> <pane> - <message>` hands a working hw executor a message without waiting for its idle: it returns at once, exit 0, saying it is QUEUED and where. The executor gets it at its next turn end, once.

### Changed
- The release cut's mutation-step estimate batches the partitions with the budget gate's own `batch_wall` and `GO_CAP` instead of a second copy of the rule.
- The org chief how-to names the lane folder it needs: `CLAUDE.md`, an empty `decisions.md` and `briefs/`.
- The overlap warning at dispatch recognises the paths of the lane's own repository, not only foreman's directories.
- The short lane's cap counts the seconds a job ran, not the seconds its process tree was frozen by the memory guard: a frozen short job is no longer killed at 120 s of wall time.
- `done-invoker`'s "already notified the brainer" refusal names the marker it found and when it was written, and says when a ruling resumed the task before it, so a blocked, ruling, done cycle is not read as a second completion.
- The reviewer's brief names the focused `setup/heavy --short -- sh -c 'cd core && go test … -run <T> .'` for when `--affected` refuses a batch over budget.
- Editing a shipped doc or a site page under the overlay now selects the site subjects (1412, 1437) at commit instead of in the full gate.
- A queued message rides the ruling queue; PostToolUse leaves it for the turn end, as it does not for a ruling.
- The shared rules now name both read-only routes for a production database lookup on the VPS: the parameterised-SELECT CLI and the fixed-query helper. The old local script is no longer named as a route.

### Fixed
- `hw help epic` cites a lane decision instead of a brief; `--affected` on `core/help/epic-1.txt` now selects the help partitions.
- Herdr app Cockpit: a row with an `ask.kind` it does not know is skipped; it used to make the whole state file dead.
- Docker reap tests: a stub `docker` is no longer cut by `dockerList`'s 5 s bound on a loaded machine, which read "the docker daemon does not answer" for containers the stub listed.
- Cockpit tests: the stub herdr's `pane list` is no longer cut on a loaded gate (`HW_COCKPIT_HERDR_TIMEOUT_S`, default 5, 0 is no bound), and the reload check waits on beats, not seconds.
- `hw status`: `HW_STATUS_CTX_TIMEOUT=0` is no bound on the pane read, as `HW_CTX_READ_TIMEOUT=0` already was; it used to be a deadline already past, so the context read "not measured".
- A product executor's bare `docker …` (it resolves to the `bin/docker` label shim) is no longer refused by the brain guard: `bin/docker` is in `setup/suite-data/brain-guard-programs.txt`, any subcommand, as `/usr/local/bin/docker` already was.
- A full run's timing subject no longer waits without end for other runs' jobs to drain: the drain counts toward `HW_TEST_YIELD_MAX`, then its turn comes.

3 internal changes not listed ([compare](https://github.com/GenaroSalomone/foreman/compare/v1.5.0...v1.6.0-rc.1)).

Every limit: [`KNOWN-LIMITATIONS.md`](https://github.com/GenaroSalomone/foreman/blob/main/docs/KNOWN-LIMITATIONS.md).

---

[Full changelog](https://github.com/GenaroSalomone/foreman/blob/main/CHANGELOG.md#160-rc1--2026-12-03) · [Compare v1.5.0…v1.6.0-rc.1](https://github.com/GenaroSalomone/foreman/compare/v1.5.0...v1.6.0-rc.1) · [Install and upgrade](https://github.com/GenaroSalomone/foreman/blob/main/docs/INSTALL.md)
