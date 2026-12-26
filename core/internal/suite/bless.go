package suite

// `--bless`: run the golden consumers once with HW_INPROC_DUMP on, then setup/golden-bless rewrites what a change moved.

import (
	"cmp"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"hwcore/internal/proc"
)

var neverCompared = regexp.MustCompile(`(?m)^panic:|\[build failed\]|test timed out|^FAIL\s.*\[setup failed\]`)

// Bless blesses the goldens of parts (none: the table's GOLDEN=). self is the program that runs a batch. patternsFile
// holds the lines that are allowed to differ; setup/golden-bless reads them.
func (g *GoTests) Bless(self, patternsFile string, parts []string) (int, error) {
	if !regularFile(patternsFile) {
		return 2, refuse(2, "--bless needs a readable PATTERNS file: one regex per line, each a line that is ALLOWED to differ (see --help)")
	}
	patternsFile, _ = filepath.Abs(patternsFile)
	named := len(parts) > 0
	if !named {
		parts = strings.Fields(g.Table.Keys["GOLDEN"])
	}
	if len(parts) == 0 {
		return 2, refuse(2, "no golden consumers: the table has no GOLDEN= line and no partition was named")
	}
	dump, err := os.MkdirTemp(cmp.Or(g.Env("HW_ARTIFACTS"), g.Env("TMPDIR")), "golden-dump.")
	if err != nil {
		return 1, refuse(1, "%v", err)
	}
	if g.Env("HW_TASK") != "" && !named { // every consumer is over an executor's budget
		fmt.Fprintln(g.Err, "not ok - go-test-core: --bless of every golden consumer is over an executor's budget: the brainer runs it. By hand, for the corpus your change reaches:")
		g.focusHint(parts, "HW_INPROC_DUMP="+dump+" ")
		fmt.Fprintf(g.Err, "  then: python3 setup/golden-bless %s --patterns %s --goldens setup/tests/contract-hw   (only \"differs from the golden\" reds are expected; after a timeout or a panic the dump is partial: do not bless)\n", dump, patternsFile)
		return 75, nil
	}
	fmt.Fprintf(g.Err, "go-test-core: --bless: running %s with HW_INPROC_DUMP=%s (reds are expected: they are the differences)\n", strings.Join(parts, ","), dump)
	log, err := os.Create(dump + ".log")
	if err != nil {
		return 1, refuse(1, "%v", err)
	}
	defer log.Close()
	c := exec.Command(self, "go", "+"+strings.Join(parts, ","))
	c.Dir, c.Stdout, c.Stderr = g.Root, log, log
	c.Env = append(os.Environ(), "HW_INPROC_DUMP="+dump)
	brc := proc.DoneExit(c.Run())
	fmt.Fprintf(g.Err, "go-test-core: --bless: the batch ended with %d (its whole output: %s.log)\n", brc, dump)
	raw, _ := os.ReadFile(dump + ".log")
	said := lines(string(raw))
	if brc == 75 || brc == 2 {
		fmt.Fprintln(g.Err, strings.Join(said[max(len(said)-5, 0):], "\n"))
		return brc, refuse(brc, "--bless: the batch did not run (exit %d), so there is no dump to apply", brc)
	}
	// a red that is a difference is what the dump holds; a batch that never compared would read as blessed
	if list, _ := files(dump); brc != 0 && (len(list) == 0 || neverCompared.Match(raw)) {
		return 1, refuse(1, "--bless: the batch ended with %d without comparing every case (an empty dump, or a panic / build error / timeout in %s.log): nothing was written. Fix that first; the batch repeats from the start", brc, dump)
	}
	c = exec.Command("python3", filepath.Join(g.Root, "setup/golden-bless"), dump, "--patterns", patternsFile, "--goldens", filepath.Join(g.Root, "setup/tests/contract-hw"))
	c.Stdout, c.Stderr = g.Out, g.Err
	return proc.DoneExit(c.Run()), nil
}
