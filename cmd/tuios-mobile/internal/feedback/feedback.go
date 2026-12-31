// Package feedback translates machine replies for the mobile app.
package feedback

import (
	"strings"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// Older reports whether the machine does not know the operation or one of its options.
func Older(code, detail string) bool {
	return code == dc.ErrVerbUnknownVerb || strings.Contains(strings.ToLower(detail), "has no parameter ")
}

// Update tells the person how to use a feature the machine does not support.
const Update = "This machine runs an older version of tuios. Update tuios and try again."
