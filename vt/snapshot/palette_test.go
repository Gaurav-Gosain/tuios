package snapshot_test

import (
	"reflect"
	"testing"

	"tuios.dev/vt"
	"tuios.dev/vt/snapshot"
)

func TestRepeatedFrameKeepsEarlierPaletteCells(t *testing.T) {
	src := vt.NewEmulator(20, 3)
	defer src.Close()
	dst := vt.NewEmulator(20, 3)
	defer dst.Close()
	_, _ = src.Write([]byte("\x1b[31mA\x1b]4;1;#11aa33\a\x1b[31mB"))
	for i := range 2 {
		frame, finish := snapshot.CapturePacked(src, 20, 3, -1, 0)
		finish()
		if err := snapshot.Apply(dst, frame); err != nil {
			t.Fatal(err)
		}
		for x := range 2 {
			got, want := dst.CellAt(x, 0).Style.Fg, src.CellAt(x, 0).Style.Fg
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("frame %d, column %d: got %#v, want %#v", i, x, got, want)
			}
		}
	}
}
