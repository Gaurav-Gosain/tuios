//go:build !windows

package main

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/rexclient"
)

// TestRexAttachInputPassesOnlyTheDetachKey: rex-attach sends the keys of its
// pane to a Rex shell. A terminal answer is an OSC, DCS or APC string that a
// keyboard never sends, so it must not reach the shell. The detach key is an
// APC string too, and must still detach, also when it arrives in pieces.
//
// How it could pass wrongly, written down first:
//   - The filter could drop the detach key with every other APC: detach must
//     fire for the key whole and in pieces.
//   - The filter could pass any APC that starts like the key: a longer body,
//     a shorter body and a BEL end must be dropped.
//   - Keys after the detach key could still reach the shell.
func TestRexAttachInputPassesOnlyTheDetachKey(t *testing.T) {
	key := rexclient.DetachSequence
	run := func(in string, chunk int) (string, int) {
		detach := make(chan struct{}, 4)
		var sent []byte
		r := &rexInput{send: func(p []byte) { sent = append(sent, p...) }, detach: detach}
		f := inputFilter{keep: key}
		for len(in) > 0 {
			n := min(chunk, len(in))
			if out := f.Write([]byte(in[:n])); len(out) > 0 {
				r.write(out)
			}
			in = in[n:]
		}
		if out := f.Flush(); len(out) > 0 {
			r.write(out)
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		return string(append(sent, r.held...)), len(detach)
	}
	cases := []struct {
		name, in, want string
		detach         int
	}{
		{"the detach key", "ab" + key + "cd", "ab", 1},
		{"an OSC 52 answer", "a\x1b]52;c;c2VjcmV0\x1b\\b", "ab", 0},
		{"an OSC 11 answer ended by BEL", "\x1b]11;rgb:0000/0000/0000\ax", "x", 0},
		{"a kitty graphics answer", "\x1b_Gi=31;OK\x1b\\y", "y", 0},
		{"a DECRQSS answer", "\x1bP1$r0m\x1b\\z", "z", 0},
		{"the detach body with more after it", "\x1b_tuios-rex-detachX\x1b\\q", "q", 0},
		{"the detach body cut short", "\x1b_tuios-rex-detac\x1b\\q", "q", 0},
		{"the detach body ended by BEL", "\x1b_tuios-rex-detach\aq", "q", 0},
		{"the detach body as an OSC", "\x1b]tuios-rex-detach\x1b\\q", "q", 0},
		{"typed text and arrow keys", "hi\x1b[A\x1bOB", "hi\x1b[A\x1bOB", 0},
	}
	for _, c := range cases {
		for _, chunk := range []int{1 << 20, 1, 7} {
			got, n := run(c.in, chunk)
			if got != c.want || n != c.detach {
				t.Errorf("ASSERTION: %s (pieces of %d): %q reached the shell as %q with %d detaches, want %q with %d",
					c.name, chunk, c.in, got, n, c.want, c.detach)
			}
		}
	}
}
