package app

import (
	"testing"
	"time"
)

func warmGalleryTab(pi int) (*Model, time.Time) {
	m := New(200, 50)
	m.Show(pi, 0, 0)
	t := ShotTime.Add(time.Second)
	for step := range 5 {
		m.frameDur = 0
		_ = m.host.Draw(t.Add(time.Duration(step)*50*time.Millisecond), m.Draw)
		_ = m.host.View()
	}
	return m, t.Add(250 * time.Millisecond)
}

// BenchmarkGalleryTabs measures every gallery tab at 200x50 for a no-change
// frame, an animation step, and a full draw.
func BenchmarkGalleryTabs(b *testing.B) {
	for pi, p := range pages {
		b.Run(p.Name, func(b *testing.B) {
			b.Run("NoChange", func(b *testing.B) {
				m, t := warmGalleryTab(pi)
				b.ReportAllocs()
				for b.Loop() {
					m.frameDur = 0
					_ = m.host.Draw(t, m.Draw)
					_ = m.host.View()
				}
			})
			b.Run("AnimStep", func(b *testing.B) {
				m, t := warmGalleryTab(pi)
				b.ReportAllocs()
				for b.Loop() {
					t = t.Add(50 * time.Millisecond)
					m.frameDur = 0
					_ = m.host.Draw(t, m.Draw)
					_ = m.host.View()
				}
			})
			b.Run("FullDraw", func(b *testing.B) {
				m, t := warmGalleryTab(pi)
				b.ReportAllocs()
				for b.Loop() {
					m.host.Frame.Buf.Tab.Reset()
					m.frameDur = 0
					_ = m.host.Draw(t, m.Draw)
					_ = m.host.View()
				}
			})
		})
	}
}
