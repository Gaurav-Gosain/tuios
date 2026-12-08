package vt

import (
	"bytes"
	"strconv"
)

// semanticOSC is one OSC 133 command read by parseSemanticOSC.
type semanticOSC struct {
	// mark is the marker to record. It is 0 for a command that records
	// none (L and P).
	mark SemanticMarkerType
	// freshLine is set for L, A and N, which move the cursor to the start
	// of a new line when it is not in the first column.
	freshLine bool
	// exitCode is the status a D reports, -1 when it gives none.
	exitCode int
}

// parseSemanticOSC reads an OSC 133 payload ("133;X;options") as the
// semantic prompts proposal (freedesktop terminal-wg, 2019-05-11) defines it:
// L fresh line; A and N prompt start with a fresh line; P an explicit prompt;
// B and I start of input; C start of output; D end of command, with an
// optional exit code and an err= option that wins over it. An empty err= is
// success, an integer is that status, and any other value is a failure with
// no number, recorded as 1.
func parseSemanticOSC(payload []byte) (semanticOSC, bool) {
	parts := bytes.Split(payload, []byte{';'})
	if len(parts) < 2 || len(parts[1]) != 1 {
		return semanticOSC{}, false
	}
	cmd := semanticOSC{exitCode: -1}
	switch parts[1][0] {
	case 'L':
		cmd.freshLine = true
	case 'A', 'N':
		cmd.mark, cmd.freshLine = MarkerPromptStart, true
	case 'P':
	case 'B', 'I':
		cmd.mark = MarkerCommandStart
	case 'C':
		cmd.mark = MarkerCommandExecuted
	case 'D':
		cmd.mark = MarkerCommandFinished
		opts := parts[2:]
		if len(opts) > 0 && bytes.IndexByte(opts[0], '=') < 0 {
			if n, err := strconv.Atoi(string(opts[0])); err == nil {
				cmd.exitCode = n
			}
			opts = opts[1:]
		}
		for _, o := range opts {
			v, ok := bytes.CutPrefix(o, []byte("err="))
			if !ok {
				continue
			}
			switch n, err := strconv.Atoi(string(v)); {
			case len(v) == 0:
				cmd.exitCode = 0
			case err == nil && n != 0:
				cmd.exitCode = n
			default:
				cmd.exitCode = 1
			}
		}
	default:
		return semanticOSC{}, false
	}
	return cmd, true
}
