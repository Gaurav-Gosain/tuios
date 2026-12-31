package app

import (
	"testing"
	"tuios.dev/ui"
)

func TestMusicShuffleChoice(t *testing.T) {
	d := newMusicDemo().(*musicDemo)
	d.Update(ui.Key("s"))
	for i := 1; i < len(d.queue); i++ {
		got := d.nextTrack(1, func(n int) int {
			if n != len(d.queue)-1 {
				t.Fatal("The current track must stay out of the draw.")
			}
			return i - 1
		})
		if got != i {
			t.Fatalf("Got track %d. Expected %d.", got, i)
		}
	}
	d.Update(ui.Key("s"))
	d.Update(ui.Key("n"))
	if d.cur != 1 {
		t.Fatal("The next track did not follow the queue.")
	}
}
