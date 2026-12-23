package cli

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"tuios.dev/loom"
	"tuios.dev/tml"
	"tuios.dev/ui/cli/editor"
	"tuios.dev/ui/token"
)

func TestAppKeepsItsColors(t *testing.T) {
	theme := token.MustDerive(token.Seeds{Ground: token.Hex("#101010"), Accent: token.Hex("#808080")}).Fit(token.TrueColor)
	app, other, own, kit := paletteOf(true, theme), paletteOf(false, theme), editor.Palette(theme), loom.ThemePalette(theme, false)
	for _, role := range tml.Roles() {
		if app.Color(role) != own.Color(role) || other.Color(role) != kit.Color(role) {
			t.Errorf("%s: %v in an app, %v in another file", role, app.Color(role), other.Color(role))
		}
	}
	if app.Color("series1") == other.Color("series1") || app.Color("panel") != other.Color("panel") {
		t.Error("an app has its own colours on the ground of the terminal")
	}
}

func TestAppSourceRefresh(t *testing.T) {
	doc, _, err := tml.Check([]byte(`<tml version="1" id="tuios-app">
 <state>{"sales":[{"Time":"7 am","Cups":1}],"sales_time":"09:00","sales_error":""}</state>
 <bar data="state.sales" x="Time" y="Cups"/>
 <text>{state.sales_time} {state.sales_error}</text>
 </tml>`), nil)
	if err != nil {
		t.Fatal(err)
	}
	limits := tml.DefaultLimits()
	limits.Rows = 2
	s, err := loom.New(doc, &loom.Options{Limits: &limits})
	if err != nil {
		t.Fatal(err)
	}
	app := tmlApp{s: s, wake: func() {}}
	d := &dataSource{ptr: "/sales", format: "csv", app: true, fields: sourceFields(doc)["state.sales"]}
	now := time.Date(2026, 1, 1, 10, 42, 0, 0, time.UTC)
	refresh := func(text string) map[string]any {
		app.receive(d, []byte(text), now)
		app.apply()
		now = now.Add(time.Minute)
		return s.State()
	}
	first := refresh("Time;Cups\r\n10 am;$98\r\n")
	if first["sales_time"] != "10:42" || first["sales_error"] != "" || first["sales"].([]any)[0].(map[string]any)["Cups"] != 98.0 {
		t.Fatal(first)
	}
	for _, bad := range []string{"", "Time,Cups\n\"", "Time,Price\n2 pm,3", "Time,Cups\n3 pm,closed", "Time,Cups\nA,1\nB,2\nC,3"} {
		state := refresh(bad)
		if state["sales_time"] != "10:42" || state["sales_error"] == "" || !reflect.DeepEqual(state["sales"], first["sales"]) {
			t.Fatalf("%q: %v", bad, state)
		}
		if strings.Contains(bad, "closed") && !strings.Contains(state["sales_error"].(string), "3 pm") {
			t.Fatal(state)
		}
		if got := s.Render(90, 12).String(); !strings.Contains(got, "10:42") {
			t.Fatal(got)
		}
	}
	last := refresh("Time\tCups\n11 am\t2")
	if last["sales_time"] != "10:48" || last["sales_error"] != "" || reflect.DeepEqual(last["sales"], first["sales"]) {
		t.Fatal(last)
	}
}

func TestSourceKeepsLegacyCSV(t *testing.T) {
	d := &dataSource{format: "csv"}
	got, err := d.decode([]byte("day,cost\nMon,$3"))
	if err != nil || got.([]any)[0].(map[string]any)["cost"] != "$3" {
		t.Fatal(got, err)
	}
}
