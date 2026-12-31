package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/charmbracelet/x/ansi/kitty"
	"tuios.dev/vt"
)

func shownRows(m *OS, win *terminal.Window) []int {
	m.GetKittyGraphicsCmd()
	kp := m.KittyPassthrough
	kp.mu.Lock()
	defer kp.mu.Unlock()
	top := win.TopRowNumber()
	var rows []int
	for _, p := range kp.placements[win.ID] {
		if !p.Hidden {
			rows = append(rows, p.AbsoluteLine-top)
		}
	}
	slices.Sort(rows)
	return rows
}

type moveStep struct {
	row  int
	body string
}

const moveUpload = "f=32,s=20,v=40,t=d,i=7,c=2,r=2,C=1,q=2;AAAA"

func TestAMovedPictureIsDrawnOnce(t *testing.T) {
	for _, tc := range []struct {
		name  string
		alt   bool
		steps []moveStep
		want  []int
	}{
		{"the same placement id moves the picture", false, []moveStep{{3, "a=T,p=5," + moveUpload}, {12, "a=p,i=7,p=5,c=2,r=2,C=1,q=2"}}, []int{12}},
		{"on the alternate screen", true, []moveStep{{3, "a=T,p=5," + moveUpload}, {12, "a=p,i=7,p=5,c=2,r=2,C=1,q=2"}}, []int{12}},
		{"it moves two times", false, []moveStep{{3, "a=T,p=5," + moveUpload}, {8, "a=p,i=7,p=5,c=2,r=2,C=1,q=2"}, {12, "a=p,i=7,p=5,c=2,r=2,C=1,q=2"}}, []int{12}},
		{"no placement id adds a picture", false, []moveStep{{3, "a=T," + moveUpload}, {12, "a=p,i=7,c=2,r=2,C=1,q=2"}}, []int{3, 12}},
		{"another placement id adds a picture", false, []moveStep{{3, "a=T,p=5," + moveUpload}, {12, "a=p,i=7,p=6,c=2,r=2,C=1,q=2"}}, []int{3, 12}},
		{"the image is sent again", false, []moveStep{{3, "a=T," + moveUpload}, {12, "a=T," + moveUpload}}, []int{12}},
		{"the image is sent again with a placement id", false, []moveStep{{3, "a=T,p=5," + moveUpload}, {12, "a=T,p=5," + moveUpload}}, []int{12}},
		{"a delete between them", false, []moveStep{{3, "a=T,p=5," + moveUpload}, {3, "a=d,d=i,i=7,p=5,q=2"}, {12, "a=p,i=7,p=5,c=2,r=2,C=1,q=2"}}, []int{12}},
		{"a delete after the move", false, []moveStep{{3, "a=T,p=5," + moveUpload}, {12, "a=p,i=7,p=5,c=2,r=2,C=1,q=2"}, {12, "a=d,d=i,i=7,p=5,q=2"}}, nil},
	} {
		start := func(t *testing.T) (*OS, *terminal.Window) {
			m, win := newScrollKittyOS(t, 0)
			if tc.alt {
				writePane(t, win, "\x1b[?1049h\x1b[2J")
			}
			return m, win
		}
		check := func(t *testing.T, m *OS, win *terminal.Window) {
			t.Helper()
			if got := shownRows(m, win); !slices.Equal(got, tc.want) {
				t.Fatalf("pictures on rows %v, want %v", got, tc.want)
			}
		}
		t.Run(tc.name+"/as the program draws", func(t *testing.T) {
			m, win := start(t)
			for _, s := range tc.steps {
				writePane(t, win, fmt.Sprintf("\x1b[%d;5H\x1b_G%s\x1b\\", s.row+1, s.body))
				m.GetKittyGraphicsCmd()
			}
			check(t, m, win)
		})
		t.Run(tc.name+"/in one write", func(t *testing.T) {
			m, win := start(t)
			var b strings.Builder
			for _, s := range tc.steps {
				fmt.Fprintf(&b, "\x1b[%d;5H\x1b_G%s\x1b\\", s.row+1, s.body)
			}
			writePane(t, win, b.String())
			check(t, m, win)
		})
		t.Run(tc.name+"/after a reattach", func(t *testing.T) {
			m, win := start(t)
			var cmds []session.KittyReplay
			for _, s := range tc.steps {
				cmds = append(cmds, session.KittyReplay{Body: []byte("G" + s.body), Row: s.row, Col: 4})
			}
			m.replayKittyGraphics(win, cmds)
			check(t, m, win)
		})
	}
}

func placeholderCells(row, place int) string {
	var b strings.Builder
	for r := range 2 {
		fmt.Fprintf(&b, "\x1b[%d;5H\x1b[38;5;7m", row+r+1)
		if place != 0 {
			fmt.Fprintf(&b, "\x1b[58;5;%dm", place)
		}
		for c := range 2 {
			b.WriteString(string(kitty.Placeholder) + string(kitty.Diacritic(r)) + string(kitty.Diacritic(c)))
		}
		b.WriteString("\x1b[39;59m")
	}
	return b.String()
}

func TestAPicturePrintedAgainAfterAReattachIsDrawnOnce(t *testing.T) {
	for _, tc := range []struct {
		host   bool
		place  int
		key    string
		placed string
	}{
		{false, 0, "", ",p=4294967294"},
		{true, 0, "", ",p=4294967294"},
		{false, 9, ",p=9", ",p=9"},
		{true, 9, ",p=9", ",p=9"},
	} {
		host := tc.host
		t.Run(fmt.Sprintf("host draws placeholder cells %v, placement id %d", host, tc.place), func(t *testing.T) {
			if !host && vt.Backend == "ghostty" {
				t.Skip("the ghostty backend places no picture for the cells it drops")
			}
			m, win := newScrollKittyOS(t, 0)
			if host {
				m.Settings.KittyPlaceholders = "on"
			} else {
				m.Settings.KittyPlaceholders = "off"
			}
			m.refreshKittyPlaceholderMode()
			m.replayKittyGraphics(win, []session.KittyReplay{
				{Body: []byte("Ga=t,f=32,s=20,v=40,t=d,i=7,q=2;AAAA"), Row: 0},
				{Body: []byte("Ga=p,U=1,i=7,c=2,r=2,q=2" + tc.key), Row: 0},
				{Body: []byte("Ga=p,i=7,C=1,q=2,c=2,r=2" + tc.placed), Row: 3, Col: 4},
			})
			if got := shownRows(m, win); !slices.Equal(got, []int{3}) {
				t.Fatalf("pictures on rows %v after the reattach, want 3", got)
			}
			writePane(t, win, placeholderCells(12, tc.place))
			_ = win.Terminal.Render()
			want := []int{12}
			if host {
				want = nil
			}
			if got := shownRows(m, win); !slices.Equal(got, want) {
				t.Fatalf("placed pictures on rows %v after the program printed it on row 12, want %v", got, want)
			}
		})
	}
}
