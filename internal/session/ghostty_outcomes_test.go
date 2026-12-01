//go:build ghostty

package session

func init() {
	exampleOutcomes["pane-history#0"] = exampleOutcome{
		errCode: ErrVerbNoRowIDs,
		why:     "the libghostty-vt emulator gives its history rows no ids",
	}
}
