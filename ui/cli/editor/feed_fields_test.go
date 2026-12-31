package editor

import (
	"strings"
	"testing"
	"time"

	"tuios.dev/tml/edit"
	"tuios.dev/tml/rows"
)

func TestNewFileKeepsStateFields(t *testing.T) {
	src := strings.Replace(string(idea2(t, "shop")), "<tml ", `<tml state='{"sales_time":"Noon","sales2_at":5,"sales3_error":"Pending"}' `, 1)
	d := &disk{files: map[string]string{"sales.csv": "Time,Cups\n7 am,5\n8 am,9\n"}}
	e, h := host(t, Options{Source: []byte(src), Read: d.read, List: d.list}, 150, 44)
	x, y := at(t, h, "Cups by hour")
	tap(h, x+4, y+6)
	tap(h, x+4, y+6)
	click(t, h, "Open a file")
	click(t, h, "sales.csv")
	click(t, h, "Use this file")
	root := e.doc.Root()
	if keyOfFile(root, "sales.csv") != "sales4" {
		t.Fatalf("Expected a free field name. Got %s", e.Source())
	}
	st := stateOf(root)
	if string(st.vals["sales_time"]) != `"Noon"` || string(st.vals["sales2_at"]) != "5" || string(st.vals["sales3_error"]) != `"Pending"` {
		t.Fatalf("The file replaced a value. Got %s", e.Source())
	}
}

func TestExistingRowsKeepStateFields(t *testing.T) {
	src := `<tml version="1" state='{"sales":[],"sales_time":"Noon"}'><text>{state.sales_time}</text></tml>`
	d, err := edit.Open([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	table, err := rows.Parse("Time,Cups\n7 am,5\n")
	if err != nil {
		t.Fatal(err)
	}
	if err := setFeed(d, "sales", "sales.csv", table, time.Time{}); err != errFeedField || string(d.Source()) != src {
		t.Fatalf("Expected a conflict without a write. Got %v and %s", err, d.Source())
	}
}
