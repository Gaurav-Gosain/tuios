package cli

import "testing"

func TestTableKeepsIntegerDigits(t *testing.T) {
	const id = "9007199254740993"
	for _, input := range []string{`[{"id":` + id + `}]`, "[[" + id + "]]"} {
		_, rows, err := readTable([]byte(input), "")
		if err != nil || len(rows) != 1 || len(rows[0]) != 1 || rows[0][0] != id {
			t.Fatalf("got %v, %v", rows, err)
		}
	}
	if _, _, err := readTable([]byte("[[1]] [[2]]"), ""); err == nil {
		t.Fatal("accepted a second document")
	}
}
