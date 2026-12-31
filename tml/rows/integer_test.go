package rows

import "testing"

func TestRowsKeepIntegerDigits(t *testing.T) {
	table, err := Parse("ID,Team\n9007199254740992,A\n9007199254740993,B\n-9007199254740993,C\n")
	if err != nil {
		t.Fatal(err)
	}
	data := table.Data()
	for i, want := range []any{float64(1 << 53), "9007199254740993", "-9007199254740993"} {
		if got := data[i].(map[string]any)["ID"]; got != want {
			t.Errorf("Row %d has ID %v. Expected %v.", i+1, got, want)
		}
	}
}

func TestExactKeepsLargeCellDigits(t *testing.T) {
	for _, s := range []string{"9007199254740993.0", "-9.007199254740993e15", "$9,007,199,254,740,993.00", "1000000000000000100"} {
		if v, ok := Exact(s); ok {
			t.Errorf("The cell %q became %.0f.", s, v)
		}
	}
	for _, s := range []string{"9007199254740992.0", "-9.007199254740992e15", "$9,007,199,254,740,992.00", "1e18"} {
		if _, ok := Exact(s); !ok {
			t.Errorf("The cell %q must stay numeric.", s)
		}
	}
}
