package logingroups

import (
	"bytes"
	"strconv"
)

func itoa(n int) string { return strconv.Itoa(n) }

func statusGroups(status []byte) ([]int, bool) {
	for line := range bytes.SplitSeq(status, []byte("\n")) {
		rest, found := bytes.CutPrefix(line, []byte("Groups:"))
		if !found {
			continue
		}
		var out []int
		for f := range bytes.FieldsSeq(rest) {
			if id, err := strconv.Atoi(string(f)); err == nil {
				out = append(out, id)
			}
		}
		return out, true
	}
	return nil, false
}
