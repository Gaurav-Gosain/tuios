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
