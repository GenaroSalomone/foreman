package setup

import (
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
)

// golden compares each case with its section of testdata/<file>.txt: the whole expected output, as a person reads it.
// UPDATE_GOLDEN=1 rewrites the file; read the diff before committing it.
func golden(t *testing.T, file string, names []string, got map[string]string) {
	t.Helper()
	path := "testdata/" + file + ".txt"
	if os.Getenv("UPDATE_GOLDEN") != "" {
		var b strings.Builder
		for _, n := range names {
			b.WriteString("=== " + n + "\n" + got[n])
		}
		if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{}
	for _, sec := range strings.Split("\n"+string(data), "\n=== ")[1:] {
		n, body, _ := strings.Cut(sec, "\n")
		want[n] = strings.TrimSuffix(body, "\n") + "\n"
	}
	for _, n := range names {
		if got[n] != want[n] {
			t.Errorf("%s %q:\n--- want\n%s--- got\n%s", path, n, want[n], got[n])
		}
	}
	for n := range want {
		if !slices.Contains(names, n) {
			t.Errorf("%s has a section with no case: %q", path, n)
		}
	}
}

// each runs the cases side by side (every one has its own box) and answers their outputs by name, in table order.
func each[C any](t *testing.T, cases []C, name func(C) string, run func(*testing.T, C) string) ([]string, map[string]string) {
	t.Helper()
	names, got := []string{}, map[string]string{}
	var mu sync.Mutex
	t.Run("cases", func(t *testing.T) {
		for _, c := range cases {
			names = append(names, name(c))
			t.Run(name(c), func(t *testing.T) {
				t.Parallel()
				out := run(t, c)
				mu.Lock()
				defer mu.Unlock()
				got[name(c)] = out
			})
		}
	})
	return names, got
}
