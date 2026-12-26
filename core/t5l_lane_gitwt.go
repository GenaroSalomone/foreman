package main

// the git-worktree builder — the build for a lane whose repo has no worktree tooling of its own: a plain
// `git worktree add`, no ports, no database, no dev server, and the two-pane layout. NO `git fetch`: the base is
// the table's `base_ref_prefix` + `base`.

// laneBuildGitWorktree is the git-worktree builder, run by buildLane.
func (l *lch) laneBuildGitWorktree() { l.laneGitWorktree(nil, nil) }

// laneGitWorktree is its body. A lane that is a plain git worktree plus one thing (a builder of its own) passes it here:
// beforeCut runs once the checkout is known to be a repository and before the worktree is added (a fetch of the base);
// localConfig is what step 2 carries beyond what git tracks, and runs on a reused worktree too. Nil means nothing.
func (l *lch) laneGitWorktree(beforeCut func(main, base string), localConfig func(main, wt string)) {
	main := l.laneCheckout(l.proj)
	base := l.taskBase()
	ref := l.baseRef() // what the worktree is cut from: origin/main, not a local main nobody updates; a commit as given
	wt := l.laneWtDir(l.proj, l.task)
	l.wt = wt
	if main == "" || !laneIsDir(main) { // # MUTATION-ANCHOR: 847-D1-20
		m := main
		if m == "" {
			m = "<none in projects.json>"
		}
		l.Die("checkout not found: " + m)
	}
	if _, rc := l.sh(cmdSpec{name: "git", args: []string{"-C", main, "rev-parse", "--git-dir"}, merge: true}); rc != 0 { // # MUTATION-ANCHOR: 847-D1-21
		l.Die(main + " is not a git repository — this build adds a git worktree to it")
	}

	l.Step("1/4  worktree")
	if beforeCut != nil {
		beforeCut(main, base)
	}
	created := false
	if laneExists(wt + "/.git") { // # MUTATION-ANCHOR: 847-D1-22
		l.Ok("worktree already exists, reusing: " + wt + " (HEAD " + l.laneHead(wt) + ")")
	} else if laneExists(wt) { // # MUTATION-ANCHOR: 847-D1-23
		l.Die(wt + " exists and is not a git worktree — dispatch under another task name, or move it aside. Nothing was created.")
	} else {
		created = l.laneWorktreeAdd(main, wt, ref)
	}
	if !laneExists(wt+"/.git") && !(l.readonly && created) {
		l.Die("worktree creation reported success but " + wt + " is not a worktree")
	}
	l.receiptWorktree(wt)
	l.refuseIfStaleHooks(wt, main, base)
	l.laneRules(main, wt, laneScopeFull)

	l.Step("2/4  local config")
	l.Info("plain git worktree: only what git tracks is here — an ignored .env, .venv or node_modules in " + main + " was NOT carried over")
	if localConfig != nil {
		localConfig(main, wt)
	}
	if !l.wantDB {
		l.Info("--no-db has no effect here: this lane provisions no database")
	}

	if l.here {
		l.runHere(wt)
		return
	}

	l.trustDir(wt)

	l.Step("3/4  space + layout")
	l.laneSpaceTwoPane(wt)

	l.Step("4/4  agent")
	l.agentStep()

	l.Printf("\n  %s%s%s  %s\n  branch %s off %s  ·  no ports, no database\n\n", l.CB, l.label, l.C0, wt, l.branch, ref)
}
