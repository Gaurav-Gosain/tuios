package vt_test

import (
	"reflect"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"tuios.dev/vt"
)

type lineShift struct {
	alt  bool
	y, n int
	area uv.Rectangle
}

func TestLineShiftReportsRowsThatMoveInsideTheScreen(t *testing.T) {
	full := uv.Rect(0, 0, 20, 10)
	region := uv.Rect(0, 3, 20, 4)
	for _, tc := range []struct {
		name string
		in   string
		want []lineShift
	}{
		{
			name: "the alternate screen scrolls at its bottom",
			in:   "\x1b[?1049h\x1b[10;1H\n\n",
			want: []lineShift{{true, 0, -1, full}, {true, 0, -1, full}},
		},
		{
			name: "the alternate screen scrolls by SU",
			in:   "\x1b[?1049h\x1b[3S",
			want: []lineShift{{true, 0, -3, full}},
		},
		{
			name: "the alternate screen scrolls back by SD",
			in:   "\x1b[?1049h\x1b[2T",
			want: []lineShift{{true, 0, 2, full}},
		},
		{
			name: "the alternate screen scrolls inside DECSTBM margins",
			in:   "\x1b[?1049h\x1b[4;7r\x1b[7;1H\n",
			want: []lineShift{{true, 3, -1, region}},
		},
		{
			name: "a line deleted on the alternate screen",
			in:   "\x1b[?1049h\x1b[5;1H\x1b[2M",
			want: []lineShift{{true, 4, -2, full}},
		},
		{
			name: "the main screen scrolls into its history",
			in:   "\x1b[10;1H\n\n",
		},
		{
			name: "a line inserted on the main screen",
			in:   "\x1b[5;1H\x1b[L",
			want: []lineShift{{false, 4, 1, full}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			emu := vt.New(20, 10)
			defer emu.Close()
			var got []lineShift
			emu.SetLineShiftFunc(func(alt bool, y, n int, area uv.Rectangle) {
				got = append(got, lineShift{alt, y, n, area})
			})
			_, _ = emu.Write([]byte(tc.in))
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("reported %v, want %v", got, tc.want)
			}
		})
	}
}
