package rows

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestShop(t *testing.T) {
	const shop = "\ufeffDay;Time;Cups;Money\r\n22 Dec;7 am;9;$27\r\n22 Dec;10 am;31;$98\r\n22 Dec;3 pm;closed;$0\r\n22 Dec;4 pm;8;\"1,234.50\"\r\n"
	table, err := Read(strings.NewReader(shop))
	if err != nil {
		t.Fatal(err)
	}
	if !table.Header || table.X != 1 || table.Y != 2 || !slices.Equal(table.Names, []int{0, 1}) || !slices.Equal(table.Heights, []int{2, 3}) {
		t.Fatalf("%+v", table)
	}
	for i, want := range []string{"date", "time", "mixed", "money"} {
		if table.Columns[i].Kind != want {
			t.Errorf("%+v", table.Columns[i])
		}
	}
	if len(table.Issues) != 1 || table.Issues[0].Name != "3 pm" || table.HeaderRow[2] != "Cups" {
		t.Fatal(table)
	}
	data := table.Data()
	if data[3].(map[string]any)["Money"] != 1234.5 || data[1].(map[string]any)["Money"] != 98.0 {
		t.Fatal(data)
	}
	for op, want := range map[string]float64{"sum": 48, "last": 8, "max": 31, "count": 4} {
		r := Calculate(data, "Time", "Cups", op)
		if !r.OK || r.Value != want || len(r.Issues) != 1 {
			t.Fatalf("%s: %+v", op, r)
		}
		bad := r.Issues[0]
		if bad.Row != 2 || bad.Name != "3 pm" || bad.Value != "closed" || bad.Reason == "" {
			t.Fatal(bad)
		}
	}
	if r := Calculate(data[:3], "Time", "Cups", "last"); r.OK {
		t.Fatalf("last skipped closed: %+v", r)
	}
}

func TestNumbers(t *testing.T) {
	for _, bad := range []string{"", "10 am", "$", "1,23", "1,234.5,6", "0x1p10", "1_2", "++3", "NaN", "-Inf", "1e999"} {
		if _, ok := Number(bad); ok {
			t.Errorf("accepted %q", bad)
		}
	}
	for s, want := range map[string]float64{"-$1,234.50": -1234.5, "$98": 98, " +.5 ": 0.5, "1e3": 1000, "$-3": -3} {
		if v, ok := Number(s); !ok || v != want {
			t.Errorf("%q = %v %v", s, v, ok)
		}
	}
	if r := Calculate([]any{-2.0, nil, -4.0, math.NaN()}, "", "", "max"); r.Value != -2 || len(r.Issues) != 2 || r.Issues[0].Name != "Row 2" {
		t.Fatal(r)
	}
	if r := Calculate([]any{"closed"}, "", "", "sum"); r.OK || len(r.Issues) != 1 {
		t.Fatal(r)
	}
}

func TestRecords(t *testing.T) {
	for _, tc := range []struct {
		input  string
		header bool
		rows   [][]string
	}{
		{"A\t2\nB\t3\n", false, [][]string{{"A", "2"}, {"B", "3"}}},
		{"\"a,b\",1\r\n\"c\"\"d\",2", false, [][]string{{"a,b", "1"}, {`c"d`, "2"}}},
		{"Name,Value\r\n\"a\r\nb\",1\r\n\r\nB\r\n", true, [][]string{{"a\nb", "1"}, {"B", ""}}},
		{"7 am,4\r8 am,5", false, [][]string{{"7 am", "4"}, {"8 am", "5"}}},
		{"\n1\n\n2\n\n", false, [][]string{{""}, {"1"}, {""}, {"2"}}},
		{"A,closed\nB,4", false, [][]string{{"A", "closed"}, {"B", "4"}}},
		{"closed\n2", false, [][]string{{"closed"}, {"2"}}},
		{"Name,Value\nA,closed\nB,", true, [][]string{{"A", "closed"}, {"B", ""}}},
	} {
		tab, err := Parse(tc.input)
		if err != nil || tab.Header != tc.header || !reflect.DeepEqual(tab.Rows, tc.rows) {
			t.Errorf("%q gives %+v %v", tc.input, tab, err)
		}
	}
	table, err := ParseHeader("role,_sample,foo,foo,,9!\na,b,c,d,e,f", true)
	if err != nil {
		t.Fatal(err)
	}
	m := table.Data()[0].(map[string]any)
	if len(m) != 6 || m["role"] != nil || m["_sample"] != nil {
		t.Fatal(m)
	}
	if tab, err := ParseHeader("Name,Value\nA,2", false); err != nil || len(tab.Rows) != 2 {
		t.Fatal(tab, err)
	}
}

func TestExcel(t *testing.T) {
	b, err := os.ReadFile("testdata/sales.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	table, err := Read(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"22 Dec 2026", "07:00", "9", "27.5", "a <b> & c"}, {"22 Dec 2026", "10:00", "31", "98", ""}, {"22 Dec 2026", "15:00", "closed", "0", ""}, {"", "note", "", "", ""}}
	if !table.Header || !reflect.DeepEqual(table.HeaderRow, []string{"Day", "Time", "Cups", "Money"}) || !reflect.DeepEqual(table.Rows, want) {
		t.Fatalf("%q %q", table.HeaderRow, table.Rows)
	}
	for i := range b {
		bad := bytes.Clone(b)
		bad[i] ^= 0x41
		if table, err := Parse(string(bad)); err == nil && len(table.Rows) == 0 {
			t.Fatal("no rows and no error")
		}
	}
}

func TestBounds(t *testing.T) {
	for _, tc := range []struct{ input, reason string }{
		{strings.Repeat("1", MaxBytes+1), "1 MB"},
		{strings.Repeat("1\n", MaxRows+1), "rows"},
		{strings.Repeat(",", MaxColumns), "columns"},
		{strings.Repeat("1"+strings.Repeat(",", 99)+"\n", 1001), "cells"},
		{"a,\"b", "quotes"}, {"\xff", "Excel"}, {"", "no data"},
	} {
		if tab, err := Read(strings.NewReader(tc.input)); tab != nil || err == nil || !strings.Contains(err.Error(), tc.reason) {
			t.Errorf("%s: %v", tc.reason, err)
		}
	}
}

func TestRefresh(t *testing.T) {
	var s Source
	now := time.Date(2026, 1, 1, 10, 42, 0, 0, time.UTC)
	s.Update([]any{1.0}, nil, now)
	s.Update(nil, errors.New("missing"), now.Add(time.Minute))
	if s.Time != "10:42" || s.Error != "missing" || s.Data[0] != 1.0 {
		t.Fatal(s)
	}
	s.Update([]any{2.0}, nil, now.Add(2*time.Minute))
	if s.Time != "10:44" || s.Error != "" || s.Data[0] != 2.0 {
		t.Fatal(s)
	}
}

func FuzzParse(f *testing.F) {
	for _, seed := range []string{"", "Time,Cups\n10 am,2\n3 pm,closed", "\ufeffa;b\r\n1;\"1,000\"", "1\t\"x\ny\"\n\n", "\"", "\xff", "role,role,,\n1,2,3,4"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		table, err := Parse(s)
		if err != nil {
			return
		}
		if len(table.Rows) == 0 || len(table.Rows) > MaxRows || len(table.Columns) > MaxColumns || len(table.Rows)*len(table.Columns) > MaxCells {
			t.Fatal("bad dimensions")
		}
		data := table.Data()
		if _, err := json.Marshal(data); err != nil {
			t.Fatal(err)
		}
		for i, row := range table.Rows {
			m := data[i].(map[string]any)
			if len(row) != len(table.Columns) || len(m) != len(row) {
				t.Fatal("lost a cell")
			}
			for j, c := range table.Columns {
				if v, ok := m[c.Key].(string); ok && v != row[j] {
					t.Fatal("changed text")
				}
			}
		}
		for _, j := range append(slices.Clone(table.Names), table.Heights...) {
			if j < 0 || j >= len(table.Columns) {
				t.Fatal("bad column")
			}
		}
	})
}

func TestExplicitlyVisibleSheet(t *testing.T) {
	files := map[string]string{
		"xl/workbook.xml":            `<sheets><sheet state="visible" r:id="rId1"/><sheet r:id="rId2"/></sheets>`,
		"xl/_rels/workbook.xml.rels": `<Relationship Id="rId1" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Target="worksheets/sheet2.xml"/>`,
	}
	got := firstSheet(func(name string) string { return files[name] })
	if got != "xl/worksheets/sheet1.xml" {
		t.Fatal(got)
	}
}
