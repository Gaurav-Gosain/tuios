package terminal

import (
	"fmt"
	"os"

	"github.com/Gaurav-Gosain/tuios/internal/ttymode"
)

// ResetSequence is ttymode.ResetSequence.
const ResetSequence = ttymode.ResetSequence

// ResetTerminal sends escape sequences to reset the terminal to a clean state.
// This should be called when exiting the application to restore the terminal.
func ResetTerminal() {
	fmt.Print(ResetSequence)
	_ = os.Stdout.Sync()
}
