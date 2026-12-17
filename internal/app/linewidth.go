package app

import "tuios.dev/cellstr"

func framesWidth(lines []string) int {
	widest := 0
	for _, line := range lines {
		if w := cellstr.Width(line); w > widest {
			widest = w
		}
	}
	return widest
}
