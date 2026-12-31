package client

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

func TestFolderResultAllocations(t *testing.T) {
	dir := t.TempDir()
	for i := range 256 {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("item%03d", i)), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	p := proto.FSListParams{Dir: dir}
	c := new(Client)
	direct := testing.AllocsPerRun(5, func() {
		if _, err := fsList(p); err != nil {
			t.Fatal(err)
		}
	})
	call := testing.AllocsPerRun(5, func() {
		var res proto.FSList
		if err := c.Call("fs.list", p, &res); err != nil {
			t.Fatal(err)
		}
		if len(res.Entries) != 256 || res.Entries[255].Name != "item255" {
			t.Fatal("wrong folder contents")
		}
	})
	t.Logf("direct %.0f, client %.0f", direct, call)
	if call-direct > 32 {
		t.Fatalf("the client allocated %.0f extra times", call-direct)
	}
}
