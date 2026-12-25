package cell

import "testing"

// BenchmarkBufferFill measures filling a 200x50 buffer.
func BenchmarkBufferFill(b *testing.B) {
	buf := NewBuffer(200, 50, nil)
	c := BlankStyle(1)
	r := Rect{W: 200, H: 50}
	b.ReportAllocs()
	for b.Loop() {
		buf.Fill(r, c)
	}
}

// BenchmarkBufferFillCard measures filling a 60x18 card rect inside a 200x50 buffer.
func BenchmarkBufferFillCard(b *testing.B) {
	buf := NewBuffer(200, 50, nil)
	c := BlankStyle(1)
	r := Rect{X: 10, Y: 5, W: 60, H: 18}
	b.ReportAllocs()
	for b.Loop() {
		buf.Fill(r, c)
	}
}

// BenchmarkBufferSetASCII measures setting 100 ASCII cells across a row.
func BenchmarkBufferSetASCII(b *testing.B) {
	buf := NewBuffer(200, 50, nil)
	c := Cell{Rune: 'a', Style: 1, Width: 1}
	b.ReportAllocs()
	for b.Loop() {
		for x := range 100 {
			buf.Set(x, 10, c)
		}
	}
}
