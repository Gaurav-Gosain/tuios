package rows

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"tuios.dev/tml"
)

func TestMarksRoundTrip(t *testing.T) {
	data := []any{map[string]any{"n": 1.0}, map[string]any{"n": 2.0}}
	Mark(data, -1, true)
	Mark(data, 0, false)
	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	doc, _, err := tml.Check([]byte(`<tml version="1"><bar y="n" data='`+string(raw)+`'/></tml>`), nil)
	if err != nil {
		t.Fatal(err)
	}
	doc, err = tml.ParseXML(tml.FormatXML(doc), nil)
	if err != nil {
		t.Fatal(err)
	}
	v, _ := doc.Children[0].Attr("data")
	saved, err := v.Decode()
	if err != nil {
		t.Fatal(err)
	}
	rows := saved.([]any)
	if Samples(rows) != 1 || rows[1].(map[string]any)["_sample"] != true {
		t.Fatal(rows)
	}
	Mark(rows, -1, false)
	if Samples(rows) != 0 {
		t.Fatal(rows)
	}
}

func TestShare(t *testing.T) {
	doc, _, err := tml.Check([]byte(`<tml id="tuios-app" version="1" on-key="close('secret')">
 <state>{"sales":[{"time":"private","cups":9001}],"path":"/home/secret","sales_error":"secret"}</state>
 <data bind="state.sales" format="csv" cmd="cat /home/secret"/>
 <col>
 <bar data="state.sales" x="time" y="cups"/>
 <stat label="Cups" value="{sum(state.sales, 'cups')}"/>
 <table rows='[{"who":"private","n":9001}]'><column field="who" title="Name"/><column field="n" title="Count"/></table>
 <text><a href="file:private/secret.png">secret</a></text>
 <image src="file:private/secret.png" alt="private"/>
 <button on-press="run('state.path', 'secret')">Go</button>
 </col></tml>`), nil)
	if err != nil {
		t.Fatal(err)
	}
	before := tml.FormatXML(doc)
	copyDoc, err := Share(doc)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, tml.FormatXML(doc)) {
		t.Fatal("changed original")
	}
	out := string(tml.FormatXML(copyDoc))
	for _, bad := range []string{"secret", "9001", "private", "on-press", "on-key", "<data ", "file:", "cmd="} {
		if strings.Contains(out, bad) {
			t.Fatalf("kept %q: %s", bad, out)
		}
	}
	state, err := copyDoc.State()
	if err != nil {
		t.Fatal(err)
	}
	data := state["sales"].([]any)
	if Samples(data) != 3 || Calculate(data, "time", "cups", "sum").Value != 26 || !strings.Contains(out, "Sample A") {
		t.Fatal(out)
	}
}
