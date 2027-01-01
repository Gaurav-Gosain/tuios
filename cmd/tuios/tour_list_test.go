package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/tour"
	"tuios.dev/shot"
)

func TestTourList(t *testing.T) {
	var ids []string
	for _, tr := range tour.All() {
		ids = append(ids, tr.ID)
	}
	result := &session.CommandResultPayload{Success: true, Data: map[string]any{"tours": strings.Join(ids, " ")}}
	var b strings.Builder
	listTours(&b, result)
	before, after, ok := strings.Cut(b.String(), "Advanced tours\n")
	if !ok || !strings.HasPrefix(before, "start ") {
		t.Fatal(b.String())
	}
	for _, tr := range tour.All() {
		group := before
		if tr.Advanced() {
			group = after
		}
		if !strings.Contains("\n"+group, "\n"+tr.ID+" ") {
			t.Errorf("Wrong group for %s", tr.ID)
		}
	}
	lines := strings.Split(strings.TrimSuffix(b.String(), "\n"), "\n")
	for _, line := range lines {
		if len(line) > 80 {
			t.Errorf("Long line %q", line)
		}
	}
	if dir := os.Getenv("TOUR_PICS"); dir != "" {
		font, err := os.ReadFile(os.Getenv("TOUR_FONT"))
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range []int{80, 140} {
			g := shot.NewGrid(w, max(24, len(lines)), shot.XTermFg, shot.XTermBg)
			for y, line := range lines {
				for x, r := range line {
					g.Cells[y][x] = shot.Cell{Cluster: string(r), Width: 1, FG: shot.XTermFg, BG: shot.XTermBg, Bold: line == "Advanced tours"}
				}
			}
			png, err := shot.RenderPNG(g, &shot.Frame{Scale: 1, Font: shot.Font{Data: font}})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%d-list.png", w)), png, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}
