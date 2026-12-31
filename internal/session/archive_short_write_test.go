package session

import (
	"os"
	"testing"
)

func TestArchiveRecoversAfterInterruptedLine(t *testing.T) {
	a := mailArchive{dir: t.TempDir()}
	path, err := a.path("work")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte(`{"id":1}`+"\n"+`{"id":`), 0600); err != nil {
		t.Fatal(err)
	}
	if err = a.write("work", [][]byte{[]byte(`{"id":3}`)}); err != nil {
		t.Fatal(err)
	}
	msgs, n, err := a.read("work", 0, func(*AgentMessage) bool { return true })
	if err != nil || n != 2 || msgs[0].ID != 1 || msgs[1].ID != 3 {
		t.Fatalf("after interrupted line: %v total %d error %v", msgs, n, err)
	}
}
