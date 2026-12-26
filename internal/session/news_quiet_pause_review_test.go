package session

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestNewsQuietOldPause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var table childWaitTable
		if !table.tell("w", childPrompt{key: "approval", clock: "1:00"}, PaneRef{Window: "lead"}) {
			t.Fatal("the first wait was not recorded")
		}
		started, release := make(chan struct{}), make(chan struct{})
		ended := make(chan *childWait, 1)
		table.pauseWait("w", func(pause *childPause) {
			close(started)
			<-release
			ended <- table.end("w", pause)
		})
		<-started
		table.goOn("w")
		table.pauseWait("w", func(pause *childPause) { table.end("w", pause) })
		close(release)
		if <-ended != nil {
			t.Error("the previous timer ended the new pause")
		}
		time.Sleep(childEndSettle + time.Millisecond)
		synctest.Wait()
		if table.count.Load() != 0 {
			t.Error("the second timer did not end the wait")
		}
	})
}
