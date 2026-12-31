package files

import (
	"fmt"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

func TestLargeFolderAllocations(t *testing.T) {
	tr := New(Options{Root: func() string { return "/sample" }})
	entries := make([]proto.FSEntry, 5000)
	for i := range entries {
		entries[i].Name = fmt.Sprintf("Source%04d.go", i)
	}
	tr.dir("/sample").entries.Set(entries)
	n := testing.AllocsPerRun(5, func() {
		rows := tr.flatten()
		if len(rows) != len(entries) || rows[4999].path != "/sample/Source4999.go" || rows[0].rel != "Source0000.go" {
			t.Fatal("wrong folder contents")
		}
	})
	t.Logf("%.0f allocations", n)
	if n > float64(len(entries)+5) {
		t.Fatalf("the tree allocated %.0f times for %d files", n, len(entries))
	}
}
