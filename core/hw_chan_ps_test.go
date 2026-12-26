//go:build darwin

package main

// The value is in NO process's argv, not even for the instant of the write. A sampler reads the argv of every process of
// the user straight from the kernel (sysctl KERN_PROC_ALL + KERN_PROCARGS2, no `ps` to spawn, so a pass is a few ms and
// several run side by side: a line is read every ~2 ms or less) while 200 gives run. OLD (`security -i` on stdin, or
// `security add-generic-password -w <value>`): the process title or argv carried the value for ~18 ms of every write.

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func sysctlRaw(mib []int32, old []byte) (int, bool) {
	n := uintptr(len(old))
	var p unsafe.Pointer
	if len(old) > 0 {
		p = unsafe.Pointer(&old[0])
	}
	_, _, e := syscall.Syscall6(syscall.SYS___SYSCTL, uintptr(unsafe.Pointer(&mib[0])), uintptr(len(mib)), uintptr(p), uintptr(unsafe.Pointer(&n)), 0, 0)
	return int(n), e == 0
}

// psArgvs is every process's argv, one string each (arguments joined by a space), as `ps -Ao command` would list them.
func psArgvs(procs, args []byte) []string {
	n, ok := sysctlRaw([]int32{1, 14, 0}, procs) // CTL_KERN, KERN_PROC, KERN_PROC_ALL
	if !ok {
		return nil
	}
	const kinfo = 648 // sizeof(struct kinfo_proc), darwin/arm64 and amd64
	var out []string
	for off := 0; off+kinfo <= n; off += kinfo {
		pid := *(*int32)(unsafe.Pointer(&procs[off+40])) // kp_proc.p_pid
		m, ok := sysctlRaw([]int32{1, 49, pid}, args)    // KERN_PROCARGS2
		if !ok || m < 8 {
			continue
		}
		argc := int(*(*int32)(unsafe.Pointer(&args[0])))
		b := args[4:m]
		if i := bytes.IndexByte(b, 0); i >= 0 { // skip the exec path and the NUL padding after it
			b = bytes.TrimLeft(b[i:], "\x00")
		}
		parts := bytes.SplitN(b, []byte{0}, argc+1)
		if len(parts) > argc {
			parts = parts[:argc]
		}
		out = append(out, string(bytes.Join(parts, []byte(" "))))
	}
	return out
}

func TestChanGiveNeverShowsTheValueInPs(t *testing.T) {
	if testing.Short() {
		t.Skip("200 gives under an argv sampler")
	}
	c := newChanT(t)
	marker := fmt.Sprintf("PS-SAMPLER-MARK-%d", os.Getpid()) // of this run: another run on the machine shows its own decoy
	value := marker + "-value"
	b64 := base64.StdEncoding.EncodeToString([]byte(value)) // `security -i` showed the value in this form
	var mu sync.Mutex
	var seen []string
	samples := 0
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			procs, args := make([]byte, 1<<22), make([]byte, 1<<20)
			for {
				select {
				case <-stop:
					return
				default:
				}
				lines := psArgvs(procs, args)
				mu.Lock()
				samples++
				for _, l := range lines {
					if strings.Contains(l, marker) || strings.Contains(l, b64) {
						seen = append(seen, l)
					}
				}
				mu.Unlock()
			}
		}()
	}
	decoy := exec.Command("sh", "-c", "sleep 1; :", marker) // the marker in an argv, for a second
	decoy.Start()
	time.Sleep(1200 * time.Millisecond)
	decoy.Wait()
	mu.Lock()
	control := len(seen)
	seen, samples = nil, 0
	mu.Unlock()
	if control == 0 {
		close(stop)
		wg.Wait()
		t.Fatalf("the sampler is blind: it did not see a marker in an argv")
	}
	t0 := time.Now()
	gives := 200
	for i := 0; i < gives; i++ {
		if rc := c.give("ta", fmt.Sprintf("tok%d", i%7), value, true); rc != 0 {
			t.Fatalf("give %d exited %d: %s", i, rc, c.err)
		}
	}
	elapsed := time.Since(t0)
	close(stop)
	wg.Wait()
	mu.Lock()
	defer mu.Unlock()
	interval := float64(elapsed.Microseconds()) / 1000 / float64(samples)
	t.Logf("%d gives, %d passes over every process in %s: one pass every %.2f ms; control saw the marker %d times", gives, samples, elapsed.Round(time.Millisecond), interval, control)
	// The window the proof must catch is the OLD ~18 ms per write; a pass every 6 ms still lands three samples in it.
	// 2 ms was the quiet-machine speed, not the need: under load a pass took 2.2-3.1 ms and failed a sound proof.
	if interval > 6.0 {
		t.Errorf("one pass every %.2f ms, slower than the 6 ms the proof needs (a third of the ~18 ms OLD window)", interval)
	}
	if len(seen) != 0 {
		t.Errorf("ps showed the value in %d samples, e.g. %q", len(seen), seen[0])
	}
}
