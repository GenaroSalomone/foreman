# Upgrading from 1.x to 2.0

```sh
foreman-setup upgrade --brain ~/brain
```

A removed verb or flag fails and names its replacement. Close or finish running tasks first: **a chaining lease still counting when you upgrade was scheduled with a removed verb, so its timer fails and the pane stays open.** Close it with `hw done <lane> <task>`.

## Verbs

| Removed | Use instead |
|---|---|
| `hw wait-one`, `hw wait-monitor` | `hw wait <pane> [pane ...]` |
| `hw cockpit-state` | `bin/cockpit-state` in the brain |
| `hw preview` | `hw done` (`--keep-pane --why "<who>"` at dispatch keeps the executor); a lease written by 1.x ends at its `until`, or when you delete `<run dir>/lease` |
| `hw worktrees` | `git worktree list` and `hw reap`; `hw status` still warns about strays. `worktrees --migrate` is gone |
| `hw ledger` | `hw status <lane>` |
| `hw briefs` | in your brain, `mkdir -p <lane>/briefs/archive/<yyyy-mm>`, then `mv <lane>/briefs/<task>.md <lane>/briefs/archive/<yyyy-mm>/` (`git mv` if your brain is a repository); `mv` it back to restore. The `N finished briefs` line of `hw status` is gone |
| `hw retro-done` | nothing: ask your brainer for a retro |
| `hw handle` | `hw <lane> <task> --dry-run` names a handle that does not resolve |
| `hw chaining-lease-start`, `-expire`, `-verdict` | internal: `hw chaining-lease <start\|expire\|verdict>` |

## Flags

| Removed | Use instead |
|---|---|
| `--tab` | `--placement project-tab` |
| `--space` | `--placement legacy-space` |
| `--here` | `--placement here --worktree none` |
| `hw review --here` | nothing: the reviewer gets its own tab |
| `--no-handle-check` | create the handle or Bitwarden item before dispatching |
| `--allow-stale-hooks` (dispatch and `hw next`) | merge the lane's base branch into the worktree's branch, then run the command again |
| `hw done --keep-preview` | `hw done` without it; `--keep-pane --why "<who>"` at dispatch keeps the executor |
| `hw done --why` | nothing: it only labelled `--keep-preview` |
| `hw next --wait-ms` | the `HW_NEXT_WAIT_MS` environment variable |
| `--subagent-model` | `subagent_model` in `projects.json` |
| `--no-brief` | a one-line brief (`--brief <file>`) |
| `--requested-by` | `requested_by:` in the brief's frontmatter |
| `--model-why` | `decision:` in the brief's frontmatter |

## Brief keys that refuse the dispatch

| Removed | Use instead |
|---|---|
| `placement:` | `--placement` |
| `database:` | `--no-db` for the main database |
| `invoker:` | `--report-to`, typed by a person |
| `worktree:` | `--worktree new\|none` |
| `plugins:` | review plugins in `review: [<plugin>, …]`; for another vendored skill, name the path of its `SKILL.md` in the brief's text |
| `skills:` | name the skill in the brief's body |
| `review: plugins` | `review: [thermo, …]` |

## Brief keys ignored with one line

| Removed | Use instead |
|---|---|
| `delivery:` | nothing: delete the line |
| `sandbox:` | nothing: delete the line |
| `sdd:` | nothing: delete the line |
| `deployed_check:` | `requires: browser` |
| `epic:` | `after: [<task>, …]` |

## Brief keys that behave differently

No action is needed for a brief that dispatched in 1.x.

| Key | In 2.0 |
|---|---|
| `authorizes:` | also reads a YAML list; an unreadable entry is refused instead of dropped |
| `effort:` | `hw next` with another value warns and goes on; another `model:` is still refused |
| `review: none` | on a fix round it is ignored with a warning: the review is still owed |
| `simplest:` | any wording that names what was rejected |
| `asked:` | optional: it comes from `kind`; an explore that builds writes `asked: build` |
| `agent: antigravity` | Antigravity (`--agent antigravity`) is experimental: it works as before and may change or leave in a minor version. |

## Lane settings

`migrations` in `projects.json` is accepted and ignored.
