package invokers

import (
	"fmt"
	"os"
	"path/filepath"

	"hwcore/internal/lifecycle"
)

func (c *Ctx) publishOwnedReport(owner *lifecycle.Owner, state, envelope, msg, status, approval string) error {
	release, err := owner.Lock()
	if err != nil {
		return err
	}
	defer release()
	inc, err := owner.Incarnation()
	if err != nil {
		return err
	}
	current, err := lifecycle.Generation(state, owner.Run, inc)
	if err != nil {
		return err
	}
	if inc != c.incarnation || c.stateDir() != state || current != envelope || (isRegular(state+"/done") && !isRegular(state+"/reopened")) {
		return fmt.Errorf("the task incarnation, ruling generation, or report gate changed")
	}
	if isRegular(filepath.Join(c.outboxDir(), outboxKey(envelope)+".meta")) {
		return fmt.Errorf("this generation already owns a report")
	}
	// The final outbox metadata rename publishes the report to the flusher.
	// Finish preparing its queue marker before making the report discoverable.
	queued := filepath.Join(state, "queued")
	if err := lifecycle.Atomic(queued, []byte("envelope="+envelope+"\nstatus="+status+"\nat="+c.stamp()+"\n"+c.piReportTurn)); err != nil {
		return err
	}
	if err := c.outboxPut(envelope, msg, status, approval); err != nil {
		os.Remove(queued)
		return err
	}
	return nil
}
