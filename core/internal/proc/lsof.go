package proc

import (
	"path/filepath"
	"strconv"
	"strings"
)

// Resolved is a path and, when it differs, its symlink-resolved form (/tmp is /private/tmp on macOS).
func Resolved(p string) []string {
	p = filepath.Clean(p)
	out := []string{p}
	if r, err := filepath.EvalSymlinks(p); err == nil && r != p {
		out = append(out, r)
	}
	return out
}

// Under says whether p is one of dirs or lies below one; "" and "/" own nothing.
func Under(p string, dirs []string) bool {
	for _, d := range dirs {
		if d != "" && d != "/" && (p == d || strings.HasPrefix(p, d+"/")) {
			return true
		}
	}
	return false
}

// ParseLsof reads `lsof -F pn` or `-F pcn` output into pid → (command, names), in pid order.
func ParseLsof(out string) (pids []int, comm map[int]string, names map[int][]string) {
	comm, names = map[int]string{}, map[int][]string{}
	cur := 0
	for _, l := range strings.Split(out, "\n") {
		if len(l) < 2 {
			continue
		}
		switch l[0] {
		case 'p':
			n, err := strconv.Atoi(l[1:])
			if err != nil {
				cur = 0
				continue
			}
			cur = n
			pids = append(pids, n)
		case 'c':
			if cur != 0 {
				comm[cur] = l[1:]
			}
		case 'n':
			if cur != 0 && strings.HasPrefix(l[1:], "/") { // a path; "->0x…" is the far end of a socketpair
				names[cur] = append(names[cur], l[1:])
			}
		}
	}
	return
}

// HerdrOwnDirs are the person's own herdr directories, under their HOME: no instance may hold one, and no leak is one.
var HerdrOwnDirs = []string{".local/state/herdr-core", ".local/share/herdr-core", ".config/herdr-app", ".config/herdr"}

// HerdrRegistry is where `herdr-isolated start` records its instances for done-invoker, under a run's $HW_ARTIFACTS.
func HerdrRegistry(artifacts string) string {
	return filepath.Join(artifacts, "tmp", "herdr-instances")
}
