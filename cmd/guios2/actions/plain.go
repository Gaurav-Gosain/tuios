package actions

import "strings"

// PlainErr is err as a sentence to show on the screen.
func PlainErr(err error) string {
	msg := err.Error()
	if msg == "" {
		return "tuios could not do that."
	}
	msg = strings.ToUpper(msg[:1]) + msg[1:]
	if !strings.HasSuffix(msg, ".") {
		msg += "."
	}
	return msg
}
