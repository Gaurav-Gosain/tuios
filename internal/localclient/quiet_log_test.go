package localclient

import (
	"log"
	"os"
	"testing"
)

func TestQuietStdLogKeepsLinesOffTheTerminal(t *testing.T) {
	prev := log.Writer()
	t.Cleanup(func() { log.SetOutput(prev) })
	log.SetOutput(os.Stderr)

	restore := quietStdLog()
	if log.Writer() == os.Stderr {
		t.Fatal("the standard logger still writes to stderr while the client runs")
	}
	restore()
	if log.Writer() != os.Stderr {
		t.Fatal("the standard logger does not write to stderr after the client ends")
	}
}
