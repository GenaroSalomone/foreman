package setup

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hwcore/internal/jsonval"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// The pinned review plugins: an optional copy into <brain>/plugins, never into an agent's config.

// PluginAt is whether the plugin n is installed under a brain root: its directory holds a .claude-plugin/plugin.json.
func PluginAt(root, n string) bool {
	return jsonval.PyIsFile(root + "/plugins/" + n + "/.claude-plugin/plugin.json")
}

func vendored(source string) (dir string, names []string) {
	dir = source + "/setup/vendor/plugins"
	manifests, _ := filepath.Glob(dir + "/*/.claude-plugin/plugin.json")
	for _, m := range manifests {
		names = append(names, filepath.Base(filepath.Dir(filepath.Dir(m))))
	}
	return dir, names
}

// PluginsState is "installed", "partial" or "absent" for a brain.
func PluginsState(source, brain string) string {
	_, names := vendored(source)
	have := len(slices.DeleteFunc(slices.Clone(names), func(n string) bool { return !PluginAt(brain, n) }))
	switch have {
	case 0:
		return "absent"
	case len(names):
		return "installed"
	}
	return "partial"
}

// Plugins proves the pinned copies against their manifests and, with write, installs them and proves
// what it copied. Without write it is every refusal of --with-review-plugins.
func Plugins(o *Brain, log *Log, write bool) error {
	dir, names := vendored(o.Source)
	if len(names) == 0 {
		return errors.New("--with-review-plugins: this checkout ships no setup/vendor/plugins. Nothing was written")
	}
	into, home := o.Brain+"/plugins", os.Getenv("HOME")
	refused := func(why, instead string) error {
		return fmt.Errorf("could not install the review plugins: install: refuses %s: it is inside %s, and a plugin installed there would be global.%s Nothing was written.", into, why, instead)
	}
	for _, g := range []string{home + "/.claude", home + "/.pi", os.Getenv("CLAUDE_CONFIG_DIR"), os.Getenv("PI_CODING_AGENT_DIR")} {
		if g != "" && (strings.HasPrefix(into+"/", g+"/") || strings.HasPrefix(into+"/", g+"-")) {
			return refused(g, " Install into the brain (the default) instead.")
		}
	}
	if s := into + "/"; strings.Contains(s, "/.claude/") || strings.Contains(s, "/.claude-") || strings.Contains(s, "/.pi/") {
		return refused("an agent's configuration directory", "")
	}
	for _, n := range names {
		if err := verifyPlugin(dir, n); err != nil {
			return fmt.Errorf("could not install the review plugins: %w\ninstall: the pinned copies in %s do not match their manifests. Nothing was written.", err, dir)
		}
	}
	if !write {
		return nil
	}
	log.head("Review plugins → " + into)
	if err := os.MkdirAll(into, 0o777); err != nil {
		return err
	}
	for _, n := range names {
		// mirrorDir leaves an equal copy untouched, so a second run writes nothing.
		if _, err := mirrorDir(dir+"/"+n, into+"/"+n); err != nil {
			return fmt.Errorf("could not install the review plugins: install: could not copy %s into %s: %w", n, into, err)
		}
		if err := verifyPlugin(into, n); err != nil {
			return fmt.Errorf("could not install the review plugins: %w\ninstall: the copy in %s does not match the manifests", err, into)
		}
	}
	log.ok(fmt.Sprintf("installed %s into %s (a brief's review: loads them into its own executor; nothing is written to ~/.claude or ~/.pi)", strings.Join(names, ", "), into))
	return nil
}

// verifyPlugin: the files are the ones MANIFEST.sha256 lists, byte for byte. That every hook goes
// through hw/hook-env is setup/vendor/plugins/verify's, run on the source by the suite (979).
func verifyPlugin(root, name string) error {
	dir := root + "/" + name
	bad := func(what string) error { return fmt.Errorf("vendor/plugins/%s: %s", name, what) }
	manifest, err := os.ReadFile(dir + "/MANIFEST.sha256")
	if err != nil {
		return bad("no MANIFEST.sha256")
	}
	var sums []string // the manifest the files on disk make, in shasum's own lines
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || d.Name() == "MANIFEST.sha256" || d.Name() == ".DS_Store" {
			return err
		}
		data, err := os.ReadFile(path)
		sum := sha256.Sum256(data)
		sums = append(sums, hex.EncodeToString(sum[:])+"  "+strings.TrimPrefix(path, dir+"/"))
		return err
	})
	listed := strings.Split(strings.ReplaceAll(strings.TrimSpace(string(manifest)), "  ./", "  "), "\n")
	slices.Sort(listed)
	slices.Sort(sums)
	if err != nil || !slices.Equal(listed, sums) || !jsonval.PyIsFile(dir+"/UPSTREAM.md") {
		return bad("the files on disk and the manifest differ")
	}
	return nil
}
