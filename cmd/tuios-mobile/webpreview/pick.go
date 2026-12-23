package webpreview

import (
	_ "embed"
	"fmt"
	"strings"
)

//go:embed pick.js
var pickScript string

// PickCode is the script that finds the element at x and y of a page, which
// are parts of the width and the height of what the web view shows, 0 to 1.
// Its value is null, or an object with role, words, selector, path, width,
// height and box, where box is left, top, right and bottom in the same parts.
// It reads no value that a person typed. All of it is text of the page.
func PickCode(x, y float64) string {
	return fmt.Sprintf("(%s)(%g, %g)", strings.TrimSpace(pickScript), x, y)
}
