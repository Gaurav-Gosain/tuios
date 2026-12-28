package vt

import (
	"bytes"
	"strconv"
)

type semanticOSC struct {
	mark      SemanticMarkerType
	freshLine bool
	exitCode  int
	key       string
}

const maxSemanticKey = 64

func semanticKey(opts [][]byte) string {
	for _, o := range opts {
		if v, ok := bytes.CutPrefix(o, []byte("tuios=")); ok && len(v) <= maxSemanticKey {
			return string(v)
		}
	}
	return ""
}

func parseSemanticOSC(payload []byte) (semanticOSC, bool) {
	parts := bytes.Split(payload, []byte{';'})
	if len(parts) < 2 || len(parts[1]) != 1 {
		return semanticOSC{}, false
	}
	cmd := semanticOSC{exitCode: -1, key: semanticKey(parts[2:])}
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
