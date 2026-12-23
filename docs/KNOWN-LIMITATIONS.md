# Known limitations

What a user of foreman can hit, each as: the limit, why, what to do about it. A limitation is not a promise to fix it.
How the guards are meant to hold, and where they stop, is in [`THREAT-MODEL.md`](THREAT-MODEL.md).

### L1. macOS and Linux only
- **Limit:** foreman runs on macOS and Linux. Windows (native, Git Bash) is not supported; WSL2 is a Linux and may work, untested.
- **Why:** macOS is where it is developed and tested. Linux is checked in a Debian container (the suite, green) but not
  with a live herdr and a live agent, and it has no keychain backend: handles are not checked and `secret-unlock --setup|--auto` is macOS only.
- **Workaround:** on Linux, unlock the Bitwarden vault by hand before a dispatch; elsewhere use a macOS or Linux machine.

### L2. The guards are a tripwire, not a boundary
- **Limit:** every agent runs as your user, so nothing enforces a boundary between agents. The write guards (a brainer into its
  repository, an executor into the brain or another product repository) read the tool call they are shown and refuse the
  careless one. They do not contain a process that is trying to get around them: a path
  computed at run time, a script, or a secret already in a child's environment gets past them.
  - foreman ships no Bitwarden guard, and no Claude Code guard on Keychain reads: nothing refuses a Claude Code agent that
    runs `bw` or `security` itself. The pi extension refuses a pi tool call that names `~/Library/Keychains`.
  - The brain guard judges a command that names the brain only when it is plain (simple commands, quotes, literal variables,
    data heredocs) and refuses the rest, naming the construct and the spelling that passes. It can refuse a harmless command.
  - The Bitwarden session token (`~/.cache/hw/bw-session`) opens the whole vault, not only the folder `agents`, and the master
    password sits in your login Keychain: any process of yours can read them.
- **Why:** a guard that runs as the account it watches cannot be stronger than that account.
- **Workaround:** keep in the folder `agents` only what an agent may be trusted with and lock the vault when done
  (`secret-unlock --lock`); for a hard boundary keep protected repositories on an account or mount the agent user cannot write.

### L3. foreman needs herdr and Claude Code, and inherits their behaviour
- **Limit:** every brainer and executor is an herdr pane (or herdr app terminal); Claude Code is the default and Pi is optional. Without
  herdr running and its Claude integration installed, `hw` dispatches nothing on the default setup. foreman does not answer first-run screens.
  [Personal Pi continuity](HOW-TO.md#use-continuity-in-a-personal-pi-brainer) cannot detect a false `none` for unregistered work or restart a missing process.
- **Why:** `hw` reads an agent's state, and delivers reports, through herdr; the agents are the vendors' own CLIs.
- **Workaround:** run Claude Code once and accept its screens before the first dispatch, then `herdr integration install claude`
  (setup steps and versions: [`INSTALL.md`](INSTALL.md), [`REFERENCE.md`](REFERENCE.md)).

### L4. An Antigravity CLI executor is not at full parity
- **Status:** Antigravity (`--agent antigravity`) is experimental: it works as before and may change or leave in a minor version.
- **Limit:** `--agent antigravity` launches on the herdr app (`hc`) only; the herdr TUI route is refused. It refuses
  `kind: review` briefs; no specialist or cheap explorer is delegable; every agy tool the
  guard translator does not translate or know to be inert is denied, which today includes `run_workflow`, `swarm`, a
  subagent sent to another workspace and every MCP server but engram (whose tools are allowed by exact name); hw has no reader for
  its transcript (retro, usage) and cannot see its quota; a review of its build runs on claude (`hw review` takes no
  `--agent`); a model agy bills that is not Gemini is refused unless asked for; the stall watcher (claude's background
  shells) is not applied, and the context percent is not shown (agy reports no window size); its per-conversation state under `~/.gemini/antigravity-cli/` stays after `hw done`; the deny of agy's own doors off the machine (`remote-control`, `--remote-agent`, `mic-serve`) reads the command line, so a command built at run time (a variable, `eval`, a decoded string) is not seen. Its engram is the label proxy that
  `install.sh` registers in `~/.gemini/config/mcp_config.json`, shared with every agy session on the machine (outside the
  org root the proxy only relays).
- **Why:** each of these was measured on agy 1.5.19 to need a mechanism foreman has not built or proved: agy loads a
  plugin's MCP servers only after its login is read, it takes no `--agents` JSON, and nothing proves a skill ran in its
  transcript (measured on agy 1.5.19; the source tree keeps the measurements).
- **Workaround:** dispatch reviews, plugin work and specialist-heavy tasks with `--agent claude`.

### L5. One brain per user
- **Limit:** the Stop hook in your Claude Code settings belongs to one brain. A second brain's install refuses and names it.
- **Why:** Claude Code reads one set of settings per account, and the hook that delivers reports is in them.
- **Workaround:** use one brain, with one lane per line of work.

### L6. A worktree carries no ignored files
- **Limit:** a task's worktree is a plain `git worktree add`. Ignored files such as `.env`, `.venv` or `node_modules` are not carried over.
- **Why:** git does not track them, so a new worktree has none.
- **Workaround:** a repository that needs them gets its own `lanes/<lane>.sh` that calls its own setup script.

### L7. First-run screens are matched by their text
- **Limit:** `brain` and `hw` recognise Claude Code's first-run screens by what they say. The handling was tested against Claude Code 2.1.281's screens: live for the welcome and for a brainer whose agent exited, and with a stub for the Bypass Permissions warning and the fullscreen-renderer offer.
- **Why:** the screens are text in a terminal, so a Claude Code release that rewords one is not recognised until the match is updated.
- **Workaround:** to repeat the check on a new user, run `./install.sh --check`, then `brain <lane>` before the first-run command in [INSTALL.md](INSTALL.md#claude-codes-first-run-is-yours) (it names the waiting screen), then that command, then `hw <lane> probe --brief ~/brain/<lane>/briefs/probe.md --model haiku`.

### L8. Your repository's own hooks must resolve
- **Limit:** `hw` refuses to launch into a worktree whose versioned `.claude/settings.json` hooks name a missing binary.
- **Why:** a hook that cannot run would fail inside an executor that runs unattended.
- **Workaround:** install the binary, or merge the base branch into the worktree's branch.

### L9. The autonomous loop runs only in a migrated lane
- **Limit:** a lane is on the loop only after `ledger work migrate`, run in its personal Pi brainer with an existing `assignments.json` and `ledger.md`. After that, `ledger work` answers the lane's brainer, in Claude Code on the account the lane declares or in Pi on the personal one, and never an executor. In Claude Code a subagent acts as its brainer: the code cannot tell them apart.
- **Why:** it is a pilot, and it does not change lanes that did not ask for it.
- **Workaround:** other lanes keep the usual reports and ledger.

### L10. A Claude Code brainer has no idle check
- **Limit:** a Claude Code brainer asks the book when a turn ends. An expired deadline, a finished backoff or a changed order starts nothing while the session is idle. A Pi brainer checks once a minute. No check restarts a brainer whose process is gone.
- **Why:** the check runs from the Stop hook; only the Pi extension has a timer.
- **Workaround:** send the brainer any message, or run `ledger work ready` in it.

### L11. The loop knows only what was recorded
- **Limit:** work that was never registered as a goal or step is not tracked. Whether a report meets the criterion, and whether an action needs your authority, is the brainer's call: the code checks neither. A step's authority requirement grants no permission.
- **Why:** nothing is inferred from conversation text.
- **Workaround:** record the goal and its criterion when you give the order, and read what was finished.

### L12. A goal cannot be dropped
- **Limit:** `ledger work revoke` drops one pending step; a goal with nothing else pending then asks for a new decision. Only a `FinishGoal` decision that follows a `done` report closes a goal.
- **Why:** there is no command that cancels a goal.
- **Workaround:** park the decision with `WaitUntil`, for at most 24 hours at a time.

### L13. Outside the herdr app, a long attempt looks overdue
- **Limit:** after one hour without a report, an attempt is offered for verification. Only in the herdr app does the loop see that the executor is still working and extend the deadline.
- **Why:** the liveness probe reads the app's terminal state.
- **Workaround:** record what you see with `ledger work verify`; do not send the brief again.

### L14. A Pi brainer that opens a new conversation can miss a report
- **Limit:** a report that reaches a Pi brainer in the middle of a turn is recorded in the open conversation. If you run `/new` before Pi has shown it, the new conversation does not show it and the sender does not send it again.
- **Why:** the Pi extension confirms a report when it is written to the conversation, not when the model reads it.
- **Workaround:** let the turn end before `/new`. A missed report is still in the previous conversation: resume it to read it.
