package suite

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"hwcore/internal/verdict"
)

// sparsePattern is the file that makes this checkout sparse, "" for a whole one or no checkout at all.
func sparsePattern(root string) string {
	dir, err := (verdict.Repo{Dir: root}).Git("rev-parse", "--absolute-git-dir")
	if err != nil {
		return ""
	}
	pattern := filepath.Join(dir, "info", "sparse-checkout")
	if st, err := os.Stat(pattern); err != nil || !st.Mode().IsRegular() {
		return ""
	}
	return pattern
}

// WidenSparse makes a review checkout whole before a runner reads goldens. It is best effort
// and preserves the index (read-tree -mu HEAD would revert staged changes).
func WidenSparse(root, subject string, stderr io.Writer) {
	repo, pattern := verdict.Repo{Dir: root}, sparsePattern(root)
	if pattern == "" || avoidsGoldens(root, subject) {
		return
	}
	if err := os.WriteFile(pattern, []byte("/*\n"), 0o644); err != nil {
		return
	}
	if _, err := repo.Git("-c", "core.sparseCheckout=true", "-c", "core.sparseCheckoutCone=false", "sparse-checkout", "reapply"); err != nil {
		return
	}
	if os.Remove(pattern) == nil {
		fmt.Fprintf(stderr, "sparse-widen: %s was a sparse review checkout; it is whole now (a runner reads the goldens)\n", root)
	}
}

func avoidsGoldens(root, subject string) bool {
	if subject == "" {
		return false
	}
	raw, err := os.ReadFile(subject)
	if err != nil || strings.Contains(string(raw), "contract-hw") {
		return false
	}
	table, err := os.ReadFile(filepath.Join(root, "setup/suite-data/subject-deps.txt"))
	if err != nil {
		return false
	}
	name, measured := filepath.Base(subject), false
	for _, l := range strings.Split(string(table), "\n") {
		path, files, _ := strings.Cut(l, "\t")
		files, _, _ = strings.Cut(files, "\t")
		if path == "SUBJECT" && files == name {
			measured = true
		}
		if strings.HasPrefix(path, "setup/tests/contract-hw/golden") {
			for _, f := range strings.Split(files, " ") {
				if f == name {
					return false
				}
			}
		}
	}
	return measured
}
