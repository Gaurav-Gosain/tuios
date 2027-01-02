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
	ss = slicex.AppendString4(ss, "g", "h", "i", "j")
	ss = slicex.AppendStrings(ss, []string{"k", "l"})
	if want := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l"}; !slices.Equal(ss, want) {
		t.Fatalf("strings = %v, want %v", ss, want)
	}

	var bs []byte
	bs = slicex.AppendByte(bs, 'a')
	bs = slicex.AppendByte2(bs, 'b', 'c')
	bs = slicex.AppendByte3(bs, 'd', 'e', 'f')
	bs = slicex.AppendByte4(bs, 'g', 'h', 'i', 'j')
	bs = slicex.AppendBytes(bs, []byte("kl"))
	bs = slicex.AppendBytes(bs, "mn")
	if string(bs) != "abcdefghijklmn" {
		t.Fatalf("bytes = %q, want abcdefghijklmn", bs)
	}

	var is []int
	is = slicex.AppendInt(is, 1)
	is = slicex.AppendInt2(is, 2, 3)
	is = slicex.AppendInts(is, []int{4, 5})
	if want := []int{1, 2, 3, 4, 5}; !slices.Equal(is, want) {
		t.Fatalf("ints = %v, want %v", is, want)
	}

	var as []any
	as = slicex.AppendAny(as, "x")
	as = slicex.AppendAny2(as, 42, nil)
	as = slicex.AppendAnys(as, []any{true})
	if len(as) != 4 || as[0] != "x" || as[1] != 42 || as[2] != nil || as[3] != true {
		t.Fatalf("any = %v", as)
	}

	type item struct{ v int }
	var items []item
	items = slicex.Append(items, item{1})
	items = slicex.Append2(items, item{2}, item{3})
	items = slicex.Append3(items, item{4}, item{5}, item{6})
	items = slicex.Append4(items, item{7}, item{8}, item{9}, item{10})
	items = slicex.AppendSlice(items, []item{{11}, {12}})
	if len(items) != 12 || items[11].v != 12 {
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
