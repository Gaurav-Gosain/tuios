// Package fonts holds the UI typeface of design v2: Inter at weights 400,
// 500 and 600, the same files tuios-mobile embeds.
package fonts

import (
	"embed"
	"errors"

	"github.com/Gaurav-Gosain/mygo/ui"
)

// UI is the family the fonts register as.
const UI = "tuios UI"

//go:embed Inter-400.ttf Inter-500.ttf Inter-600.ttf
var files embed.FS

// Register registers the three weights as UI. It reports the files that
// failed; a family with no weight registered is not usable.
func Register() error {
	var err error
	for _, f := range []string{"Inter-400.ttf", "Inter-500.ttf", "Inter-600.ttf"} {
		data, rerr := files.ReadFile(f)
		if rerr == nil {
			rerr = ui.RegisterFont(data, UI)
		}
		err = errors.Join(err, rerr)
	}
	return err
}
