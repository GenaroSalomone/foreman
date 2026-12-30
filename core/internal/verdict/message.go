package verdict

import (
	_ "embed"
	"fmt"
	"regexp"
	"strings"
)

// A trailer starts at column 1; an indented quotation is evidence.
//
//go:embed attribution-pattern.txt
var attributionData string

const AttributionPatternFile = "core/internal/verdict/attribution-pattern.txt"

var attributionPattern = strings.TrimSuffix(attributionData, "\n")

var (
	attribution = regexp.MustCompile(`(?i)` + attributionPattern)
	diffLine    = regexp.MustCompile(`^([-+ @]|diff --git |index [0-9a-f])`)
)

// Offending names each attribution line of a message.
func Offending(msg string) []string {
	var out []string
	for i, l := range strings.Split(msg, "\n") {
		if attribution.MatchString(l) {
			out = append(out, fmt.Sprintf("line %d, column 1: %s", i+1, l))
		}
	}
	return out
}

// Edited is the message file without the diff `git commit -v` appends under its own three-line marker; a forged
// scissors line alone drops nothing. The other lines keep their numbers only above the marker.
func Edited(msg string) string {
	lines := strings.Split(msg, "\n")
	has := func(i int, s ...string) bool {
		for _, want := range s {
			if i >= len(lines) || !strings.Contains(lines[i], want) {
				return false
			}
		}
		return true
	}
	for i := range lines {
		if !has(i, ">8", "--------") || !has(i+1, "Do not modify or remove the line above") || !has(i+2, "Everything below it will be ignored") {
			continue
		}
		kept := lines[:i+1]
		for _, l := range lines[i+1:] {
			if !diffLine.MatchString(l) {
				kept = append(kept, l)
			}
		}
		return strings.Join(kept, "\n")
	}
	return msg
}

// Recipe rebuilds a refused commit without its attribution, keeping its tree and so its verdict.
var Recipe = "  git log --format=%B -1 <sha> | LC_ALL=C grep -ivE '" + attributionPattern + "' | git commit-tree <sha>^{tree} -p <parent>\n" +
	"A rebuilt commit has a new sha, so every later commit of the branch must be rebuilt too, each with -p <the new sha of its parent>, and the branch moved to the last one.\n"
