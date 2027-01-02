package slicex_test

import (
	"slices"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/slicex"
)

func TestAppendHelpers(t *testing.T) {
	var ss []string
	ss = slicex.AppendString(ss, "a")
	ss = slicex.AppendString2(ss, "b", "c")
	ss = slicex.AppendString3(ss, "d", "e", "f")
	ss = slicex.AppendStrings(ss, []string{"g", "h"})
	if want := []string{"a", "b", "c", "d", "e", "f", "g", "h"}; !slices.Equal(ss, want) {
		t.Fatalf("strings = %v, want %v", ss, want)
	}

	var bs []byte
	bs = slicex.AppendByte(bs, 'a')
	bs = slicex.AppendByte2(bs, 'b', 'c')
	bs = slicex.AppendByte3(bs, 'd', 'e', 'f')
	if string(bs) != "abcdef" {
		t.Fatalf("bytes = %q, want abcdef", bs)
	}

	var is []int
	is = slicex.AppendInt(is, 1)
	is = slicex.AppendInt2(is, 2, 3)
	if want := []int{1, 2, 3}; !slices.Equal(is, want) {
		t.Fatalf("ints = %v, want %v", is, want)
	}

	var as []any
	as = slicex.AppendAny(as, "x")
	as = slicex.AppendAny2(as, 42, nil)
	if len(as) != 3 || as[0] != "x" || as[1] != 42 || as[2] != nil {
		t.Fatalf("any = %v", as)
	}

	type item struct{ v int }
	var items []item
	items = slicex.Append(items, item{1})
	items = slicex.Append2(items, item{2}, item{3})
	items = slicex.Append3(items, item{4}, item{5}, item{6})
	items = slicex.AppendSlice(items, []item{{7}, {8}})
	if len(items) != 8 || items[7].v != 8 {
		t.Fatalf("items = %v", items)
	}

	var ptrs []*item
	a := &item{9}
	ptrs = slicex.Append(ptrs, a)
	ptrs = slicex.Append(ptrs, nil)
	if len(ptrs) != 2 || ptrs[0] != a || ptrs[1] != nil {
		t.Fatalf("ptrs = %v", ptrs)
	}
}
