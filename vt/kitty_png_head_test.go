package vt_test

import (
	"strings"
	"testing"

	"tuios.dev/vt"
)

func wrapEvery(s string, n int) string {
	var b strings.Builder
	for i := 0; i < len(s); i += n {
		b.WriteString(s[i:min(i+n, len(s))])
		b.WriteString("\r\n")
	}
	return b.String()
}

// TestAPNGPayloadKeepsItsSize checks that both kitty parses read the size of
// a 3x2 PNG from its head however the base64 is laid out: in one run, wrapped
// with line breaks, or as padded groups of two bytes each.
func TestAPNGPayloadKeepsItsSize(t *testing.T) {
	const png = "iVBORw0KGgoAAAANSUhEUgAAAAMAAAACCAYAAACddGYa"
	const padded = "iVA=Tkc=DQo=Ggo=AAA=AA0=SUg=RFI=AAA=AAM=AAA=AAI=CAY=AAA=AJ0=dGY=Gg=="
	for name, payload := range map[string]string{
		"plain":            png,
		"wrapped every 4":  wrapEvery(png, 4),
		"wrapped every 13": wrapEvery(png, 13),
		"padded groups":    padded,
		"padded, wrapped":  wrapEvery(padded, 4),
	} {
		data := []byte("a=T,i=1,f=100;" + payload)
		for parser, parse := range map[string]func([]byte) (*vt.KittyCommand, error){
			"full": vt.ParseKittyCommand, "header": vt.ParseKittyHeader,
		} {
			cmd, err := parse(data)
			if err != nil {
				t.Fatalf("%s parse, %s: %v", parser, name, err)
			}
			if rows, cols := vt.KittyPlacementCells(cmd, 1, 1); rows != 2 || cols != 3 {
				t.Errorf("%s parse, %s: %dx%d cells, want 2x3", parser, name, rows, cols)
			}
		}
	}
}
