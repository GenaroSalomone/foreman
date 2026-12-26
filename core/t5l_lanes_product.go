package main

// The export carries one lane builder, git-worktree. Any other name is refused by refuseForeignHook
// (hw has no bash left to source it into), so this answers false.

func (l *lch) laneBuildProduct(name string) bool { return false }

// worktreeAddMain is the checkout a lane's builder hands to laneWorktreeAdd, or "" when the builder owns its branch handling.
func (d *dsp) worktreeAddMain(name string) string {
	if name == "git-worktree" {
		return d.c.Checkout(d.proj)
	}
	return ""
}
