package main

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
)

// checkCards goes over the question of a command in each size of tile, and
// returns how many of them allow a request that is not on the screen. With
// pictures it draws each step of the cards whose name has the text only.
func checkCards(out, only string, pictures bool) int {
	bad, all := 0, 0
	for _, c := range phonetest.Cards(1, 1.3, 1.8, 2, 2.76, 3.12) {
		if !strings.Contains(c.String(), only) {
			continue
		}
		all++
		tt := c.Open(true)
		n := 0
		faults := c.Faults(tt, func(step string) {
			if !pictures {
				return
			}
			n++
			name := strings.ReplaceAll(fmt.Sprintf("card-%s-%d%s", c, n, step), ".", "_")
			if err := savePicture(filepath.Join(out, name+".png"), tt); err != nil {
				fmt.Println(err)
			}
		})
		tt.Close()
		for _, f := range faults {
			bad++
			fmt.Printf("%s: %s\n", c, f)
		}
	}
	fmt.Printf("%d cards, %d faults\n", all, bad)
	return bad
}

func savePicture(path string, tt *ui.Tester) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, tt.Image())
}
