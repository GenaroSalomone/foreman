package runstate

import "testing"

func TestLastFieldIsTheLastOne(t *testing.T) {
	dir := run(t, map[string]string{"lease": "until=1\nother=x\nuntil=2\n"})
	if got := LastField(dir+"/lease", "until"); got != "2" {
		t.Fatalf("LastField = %q, want 2", got)
	}
}
