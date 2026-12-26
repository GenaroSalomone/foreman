package setup

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Args is one command line of the installer.
type Args struct {
	Brain, Lane, Repo, Base, BinDir, Operator, MinModel, ReqBy, Permissions, To string
	Check, JD, Plugins, Recommended, Upgrade, DryRun, Help, Version, Init, Yes  bool
}

// usageError is one the usage text goes with.
type usageError struct{ error }

var (
	laneRE    = regexp.MustCompile(`^[a-z][a-z-]*$`)
	reserved  = []string{"brain", "setup", "work", "bin", "lib", "layouts", "lanes"}
	tiers     = []string{"haiku", "sonnet", "opus", "none"}
	reqRules  = []string{"required", "warn", "none"}
	permModes = []string{"ask", "skip"}
)

func validOperator(s string) bool {
	return s != "" && len([]rune(s)) <= 60 && !strings.ContainsFunc(s, func(r rune) bool { return r < 32 || r == 127 })
}

// checkLane is the rule every command that names a lane holds it to.
func checkLane(lane string) error {
	if !laneRE.MatchString(lane) {
		return fmt.Errorf("lane name '%s' is not a lowercase word (a-z and '-')", lane)
	}
	if slices.Contains(reserved, lane) {
		return fmt.Errorf("lane name '%s' is reserved by the brain's own layout", lane)
	}
	return nil
}

// ParseArgs reads the flags and refuses what does not go together.
func ParseArgs(argv []string) (a Args, err error) {
	need := map[string]*string{
		"--brain": &a.Brain, "--lane": &a.Lane, "--repo": &a.Repo, "--base": &a.Base, "--operator": &a.Operator,
		"--min-model": &a.MinModel, "--requested-by": &a.ReqBy, "--bin-dir": &a.BinDir, "--to": &a.To, "--permissions": &a.Permissions,
	}
	bools := map[string]*bool{
		"upgrade": &a.Upgrade, "--upgrade": &a.Upgrade, "--dry-run": &a.DryRun, "--check": &a.Check, "--with-judgment-day": &a.JD,
		"--with-review-plugins": &a.Plugins, "--with-recommended": &a.Recommended,
	}
	if len(argv) > 0 && argv[0] == "init" {
		bools["--yes"], bools["-y"], a.Init, argv = &a.Yes, &a.Yes, true, argv[1:]
	}
	for i := 0; i < len(argv); i++ {
		switch arg := argv[i]; {
		case need[arg] != nil:
			if i+1 >= len(argv) {
				return a, fmt.Errorf("%s needs a value", arg)
			}
			i++
			*need[arg] = argv[i]
		case bools[arg] != nil:
			*bools[arg] = true
		case arg == "-h" || arg == "--help":
			a.Help = true
			return a, nil
		case arg == "-V" || arg == "--version":
			a.Version = true
			return a, nil
		default:
			return a, usageError{fmt.Errorf("unknown argument: %s", arg)}
		}
	}
	return a, a.check()
}

func (a Args) check() error {
	switch {
	case a.Init:
		if a.Base+a.Operator+a.MinModel+a.ReqBy+a.Permissions+a.To != "" || a.Check || a.JD || a.Recommended || a.Upgrade {
			return usageError{errors.New("init takes only --brain, --lane, --repo, --bin-dir, --with-review-plugins, --yes and --dry-run")}
		}
		if a.Lane != "" {
			return checkLane(a.Lane)
		}
		return nil
	case a.Brain == "" && !a.Recommended:
		return usageError{errors.New("--brain is required")}
	case !a.Upgrade && a.To != "":
		return errors.New("--to only means something with upgrade")
	case !a.Upgrade && a.DryRun:
		return errors.New("--dry-run only means something with upgrade")
	case a.Upgrade && a.Brain == "":
		return errors.New("upgrade needs --brain DIR")
	case a.Upgrade && (a.Lane+a.Repo+a.Base+a.Operator+a.MinModel+a.ReqBy+a.Permissions+a.BinDir != "" || a.Check || a.JD || a.Plugins || a.Recommended):
		return errors.New("upgrade takes only --brain, --to and --dry-run: it reinstalls with the flags the install recorded")
	case a.Permissions != "" && !slices.Contains(permModes, a.Permissions):
		return fmt.Errorf("--permissions must be ask or skip (got: %s)", a.Permissions)
	case (a.Lane == "") != (a.Repo == ""):
		return errors.New("--lane and --repo go together")
	}
	if a.Lane != "" {
		if err := checkLane(a.Lane); err != nil {
			return err
		}
	}
	switch {
	case a.Base != "" && a.Lane == "":
		return errors.New("--base only means something with --lane")
	case a.Operator+a.MinModel+a.ReqBy != "" && a.Lane == "":
		return errors.New("--operator, --min-model and --requested-by only mean something with --lane")
	case a.Operator != "" && !validOperator(a.Operator):
		return errors.New("--operator must be one line of 1 to 60 characters")
	case a.MinModel != "" && !slices.Contains(tiers, a.MinModel):
		return fmt.Errorf("--min-model must be haiku, sonnet, opus or none (got: %s)", a.MinModel)
	case a.ReqBy != "" && !slices.Contains(reqRules, a.ReqBy):
		return fmt.Errorf("--requested-by must be required, warn or none (got: %s)", a.ReqBy)
	}
	return nil
}

const usageText = `usage: install.sh init [--brain DIR] [--lane NAME] [--repo PATH] [--yes] [--dry-run]
       install.sh upgrade --brain DIR [--to VERSION] [--dry-run]
       install.sh --brain DIR [--lane NAME --repo PATH [--base BRANCH]]
                  [--operator NAME] [--min-model haiku|sonnet|opus|none] [--requested-by required|warn|none]
                  [--bin-dir DIR] [--with-judgment-day] [--with-review-plugins] [--with-recommended] [--permissions ask|skip] [--check]

  --brain DIR     where your brain lives (created if absent)
  --lane NAME     a lane for one product repository (lowercase word)
  --repo PATH     that repository's checkout (a git repo; never written to)
  --base BRANCH   the branch task worktrees start from (default: the repo's current branch)
  --operator NAME the name hw's messages give for whoever decides (default: "the operator")
  --min-model T   the lowest Claude tier the lane launches without a reason (default: none)
  --requested-by M  whether every dispatch must cite the request it answers: required, warn or none (default)
  --bin-dir DIR   where hw, brain and the invokers are linked (default: ~/.local/bin)
  --with-judgment-day  also copy the Judgment Day skill and its three agents into the Claude Code config
  --with-review-plugins  also install the pinned review plugins (thermo, ponytail, pstack) into <brain>/plugins
  --permissions P skip (recommended, the default) or ask: whether Claude Code launches skip its permission prompts
  --with-recommended  install what is missing with Homebrew, one package at a time; alone, only that
  --check         verify everything in one pass, list the fixes in order and end with one "Next step"; write nothing
  init            from a fresh install to a first dispatch, in one command: --brain defaults to ~/brain, --lane to demo
                  (on a toy repository), --yes answers every question, --dry-run prints the plan
  upgrade         reinstall with the flags this brain recorded, from the newest release (--to VERSION: that one)
  -V, --version   print the version
  -h, --help      this text

With a terminal, a new lane is asked for each of --operator, --min-model and --requested-by that was not given.
The Claude Code settings merged are $CLAUDE_CONFIG_DIR/settings.json when that is set, ~/.claude/settings.json otherwise.
`
