package token

import "testing"

func BenchmarkDerive(b *testing.B) {
	s := testThemes[0].s
	b.ReportAllocs()
	for b.Loop() {
		_, _ = Derive(s)
	}
}

func BenchmarkFit(b *testing.B) {
	tm := MustDerive(testThemes[0].s)
	for _, d := range []Depth{TrueColor, Color256, Color16} {
		b.Run(d.String(), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = tm.Fit(d)
			}
		})
	}
}

var sinkFill Fill
var sinkInks Inks

// BenchmarkLookup is the per-cell cost a component pays: a fill and its inks
// for a slot in a state.
func BenchmarkLookup(b *testing.B) {
	f := MustDerive(testThemes[0].s).Fit(Color256)
	b.ReportAllocs()
	i := 0
	for b.Loop() {
		g, s := Ground(i%5), State(i%32)
		sinkFill = f.Fill(g, s)
		sinkInks = f.Ink(g, s)
		i++
	}
}

func BenchmarkOn(b *testing.B) {
	f := MustDerive(testThemes[0].s).Fit(TrueColor)
	bg := Hex("#7aa2f7")
	b.ReportAllocs()
	for b.Loop() {
		sinkInks = f.On(bg)
	}
}

func BenchmarkLerp(b *testing.B) {
	x := MustDerive(testThemes[0].s).Fit(TrueColor)
	y := MustDerive(testThemes[1].s).Fit(TrueColor)
	b.ReportAllocs()
	for b.Loop() {
		_ = x.Lerp(y, 0.5)
	}
}
