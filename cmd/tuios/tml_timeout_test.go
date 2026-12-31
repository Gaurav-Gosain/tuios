package main

import (
	"strconv"
	"testing"
)

func TestTMLShowTimeoutBeforeOpening(t *testing.T) {
	for _, tc := range []struct {
		flags []string
		ok    bool
	}{
		{[]string{"--wait", "--timeout=-1"}, false},
		{[]string{"--wait", "--timeout=9223372026854"}, strconv.IntSize == 64},
		{[]string{"--wait", "--timeout=9223372026855"}, false},
		{[]string{"--events", "--timeout=30"}, false},
		{[]string{"--wait", "--timeout=0"}, true},
		{[]string{"--wait", "--timeout=1500"}, true},
		{nil, true},
	} {
		cmd := newTMLShowCommand()
		err := cmd.ParseFlags(tc.flags)
		if err == nil {
			err = cmd.ValidateArgs([]string{"form.tml"})
		}
		if (err == nil) != tc.ok {
			t.Errorf("Flags %v gave error %v. Expected success %v.", tc.flags, err, tc.ok)
		}
	}
}
