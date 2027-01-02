package loom

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"sort"
	"strings"
	"testing"

	"tuios.dev/tml"
)

func sortRowsByLookup(rows []any, spec SortSpec) []any {
	out := append([]any(nil), rows...)
	fieldOf := func(r any) any {
		if m, ok := r.(map[string]any); ok {
			return m[spec.Field]
		}
		return nil
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := fieldOf(out[i]), fieldOf(out[j])
		if a == nil || b == nil {
			return a != nil && b == nil
		}
		if as, ok := a.(string); ok {
			a = strings.ToLower(as)
		}
		if bs, ok := b.(string); ok {
			b = strings.ToLower(bs)
		}
		x, xok := a.(float64)
		y, yok := b.(float64)
		c := strings.Compare(tml.Stringify(a), tml.Stringify(b))
		if xok && yok {
			c = 0
			if x < y {
				c = -1
			} else if x > y {
				c = 1
			}
		}
		if spec.Desc {
			return c > 0
		}
		return c < 0
	})
	return out
}

// TestSortRowsKeepsTheOrder compares sortRows with a sort that reads the
// field in every comparison, over numbers, text, mixed kinds and rows with no
// such field.
func TestSortRowsKeepsTheOrder(t *testing.T) {
	r := rand.New(rand.NewPCG(72, 1))
	for round := range 600 {
		rows := make([]any, r.IntN(120))
		for i := range rows {
			row := map[string]any{"id": float64(i)}
			rows[i] = row
			switch kind := r.IntN(8); {
			case kind < 3 || round%3 == 0:
				row["v"] = float64(r.IntN(40)) / 4
			case kind < 5:
				row["v"] = fmt.Sprintf("%c%d", 'A'+rune(r.IntN(3))+rune(r.IntN(2)*32), r.IntN(12))
			case kind == 5:
				row["v"] = r.IntN(2) == 0
			case kind == 6:
				row["v"] = []any{float64(r.IntN(3))}
			case r.IntN(3) == 0:
				rows[i] = float64(i)
			}
		}
		spec := SortSpec{Field: "v", Desc: round%2 == 0}
		if got, want := sortRows(rows, spec), sortRowsByLookup(rows, spec); !reflect.DeepEqual(got, want) {
			t.Fatalf("round %d, %+v:\n%v\nwant\n%v", round, spec, got, want)
		}
	}
}
