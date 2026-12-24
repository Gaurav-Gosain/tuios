package linediff

import (
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func apply(t *testing.T, ops []Op, a, b []string) {
	t.Helper()
	var ga, gb []string
	for _, o := range ops {
		if o.Op != '+' {
			ga = append(ga, o.Line)
		}
		if o.Op != '-' {
			gb = append(gb, o.Line)
		}
	}
	if strings.Join(ga, "\n") != strings.Join(a, "\n") || strings.Join(gb, "\n") != strings.Join(b, "\n") {
		t.Fatalf("script does not rebuild the texts:\na=%q\nb=%q\nops=%q", a, b, ops)
	}
}

func lcsLen(a, b []string) int {
	t := make([][]int, len(a)+1)
	for i := range t {
		t[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				t[i][j] = t[i+1][j+1] + 1
			} else {
				t[i][j] = max(t[i+1][j], t[i][j+1])
			}
		}
	}
	return t[0][0]
}

func randomText(r *rand.Rand, n, alphabet int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = strconv.Itoa(r.IntN(alphabet))
	}
	return out
}

// TestDiffIsMinimalOnSmallTexts: below the cost cap the script keeps a
// longest common subsequence, so it is as short as a script can be.
func TestDiffIsMinimalOnSmallTexts(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 3000 {
		a := randomText(r, r.IntN(40), 1+r.IntN(6))
		b := randomText(r, r.IntN(40), 1+r.IntN(6))
		ops := Diff(a, b)
		apply(t, ops, a, b)
		kept := 0
		for _, o := range ops {
			if o.Op == ' ' {
				kept++
			}
		}
		if want := lcsLen(a, b); kept != want {
			t.Fatalf("kept %d lines, a longest common subsequence has %d\na=%q\nb=%q", kept, want, a, b)
		}
	}
}

// TestDiffRebuildsBigTexts: past the cost cap and the patience cut the
// script is still correct.
func TestDiffRebuildsBigTexts(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	for range 20 {
		a := randomText(r, 2000+r.IntN(3000), 50+r.IntN(5000))
		b := append([]string{}, a...)
		for range r.IntN(400) {
			i := r.IntN(len(b))
			switch r.IntN(3) {
			case 0:
				b = append(b[:i], b[i+1:]...)
			case 1:
				b[i] = "x" + strconv.Itoa(r.IntN(100))
			default:
				b = append(b[:i], append([]string{"new" + strconv.Itoa(i)}, b[i:]...)...)
			}
		}
		apply(t, Diff(a, b), a, b)
	}
	a, b := randomText(r, 30000, 1<<30), randomText(r, 30000, 1<<30)
	apply(t, Diff(a, b), a, b)
}

func TestDiffKeepsDeletesBeforeAdds(t *testing.T) {
	ops := Diff([]string{"a", "b", "c"}, []string{"a", "x", "c"})
	got := ""
	for _, o := range ops {
		got += string(o.Op)
	}
	if got != " -+ " {
		t.Fatalf("ops = %q, want \" -+ \"", got)
	}
}

func BenchmarkDiffLongFile(b *testing.B) {
	r := rand.New(rand.NewPCG(5, 6))
	x := randomText(r, 20000, 1<<20)
	y := append([]string{}, x...)
	for i := 0; i < len(y); i += 40 {
		y[i] += " changed"
	}
	y = append(y[:3000], append(append([]string{}, x[8000:8050]...), y[3000:]...)...)
	b.ReportAllocs()
	for b.Loop() {
		Diff(x, y)
	}
}

func ops(s []Op) string {
	var b strings.Builder
	for _, o := range s {
		b.WriteByte(o.Op)
		b.WriteString(o.Line)
		b.WriteByte('\n')
	}
	return b.String()
}

// TestDiffSlidesRunsToBlankLines: an added or removed function between
// blank lines is shown whole, ending on its own blank line, and a changed
// line next to repeated lines stays beside the line that replaced it.
func TestDiffSlidesRunsToBlankLines(t *testing.T) {
	for _, c := range []struct {
		name string
		a, b []string
		want string
	}{
		{
			name: "added function",
			a:    []string{"func a() {", "}", "", "func z() {", "}"},
			b:    []string{"func a() {", "}", "", "func m() {", "}", "", "func z() {", "}"},
			want: " func a() {\n }\n \n+func m() {\n+}\n+\n func z() {\n }\n",
		},
		{
			name: "removed function",
			a:    []string{"func a() {", "\tx()", "}", "", "func m() {", "\tx()", "}", "", "func z() {", "}"},
			b:    []string{"func a() {", "\tx()", "}", "", "func z() {", "}"},
			want: " func a() {\n \tx()\n }\n \n-func m() {\n-\tx()\n-}\n-\n func z() {\n }\n",
		},
		{
			name: "function copied above itself and edited",
			a:    []string{"package p", "", "func f() {", "\tx()", "}"},
			b:    []string{"package p", "", "func f() {", "\ty()", "}", "", "func f() {", "\tx()", "}"},
			want: " package p\n \n+func f() {\n+\ty()\n+}\n+\n func f() {\n \tx()\n }\n",
		},
		{
			name: "replaced line among repeats",
			a:    []string{"x", "x", "old", "x"},
			b:    []string{"x", "x", "new", "x"},
			want: " x\n x\n-old\n+new\n x\n",
		},
	} {
		got := ops(Diff(c.a, c.b))
		if got != c.want {
			t.Errorf("%s:\ngot\n%s\nwant\n%s", c.name, got, c.want)
		}
	}
}

// TestChangesUntilStops: a comparison that would take many seconds ends soon
// after stop reports true, and one that is never stopped gives the marks of
// Changes.
func TestChangesUntilStops(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	a, b := randomText(r, 300000, 50), randomText(r, 300000, 50)
	start := time.Now()
	until := start.Add(50 * time.Millisecond)
	if _, _, ok := ChangesUntil(a, b, func() bool { return time.Now().After(until) }); ok {
		t.Error("the comparison ended before its stop, so the test proves nothing")
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("the comparison ran for %v after a stop at 50 ms", took)
	}
	a, b = a[:3000], b[:3000]
	ra, rb := Changes(a, b)
	ua, ub, ok := ChangesUntil(a, b, func() bool { return false })
	if !ok || !slices.Equal(ra, ua) || !slices.Equal(rb, ub) {
		t.Error("ChangesUntil that is not stopped differs from Changes")
	}
	rem, add, ok := ChangesCountUntil(a, b, func() bool { return false })
	wantRem, wantAdd := 0, 0
	for _, r := range ra {
		if r {
			wantRem++
		}
	}
	for _, x := range rb {
		if x {
			wantAdd++
		}
	}
	if !ok || rem != wantRem || add != wantAdd {
		t.Errorf("ChangesCountUntil = (%d, %d, %v), want (%d, %d, true)", rem, add, ok, wantRem, wantAdd)
	}
}
