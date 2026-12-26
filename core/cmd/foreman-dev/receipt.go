package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
)

// receipt leaves an executor's own run in its run receipt (setup/gate-receipt.sh, the verdict writer until part 4
// takes it). The returned func ends the row with the run's exit.
func receipt(root, line, paths string) func(int) {
	c := exec.Command("bash", "-c", `. "$1" 2>/dev/null || exit 0; gate_receipt_begin "$2" "$3" "$4"; echo; read -r rc && gate_receipt_end "$rc"`,
		"_", filepath.Join(root, "setup", "gate-receipt.sh"), root, line, paths)
	in, err := c.StdinPipe()
	out, err2 := c.StdoutPipe()
	c.Stderr = os.Stderr
	if err != nil || err2 != nil || c.Start() != nil {
		return func(int) {}
	}
	io.ReadFull(out, make([]byte, 1)) // the head is read before the run starts
	return func(rc int) {
		fmt.Fprintln(in, rc)
		in.Close()
		c.Wait()
	}
}
