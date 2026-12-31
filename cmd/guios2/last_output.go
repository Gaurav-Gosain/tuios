package main

import (
	"encoding/json"
	"fmt"
	"strings"
)

func (a *app) copyLastOutput() {
	s := a.st.Session(a.st.Selected.Peek())
	if s == nil || s.Focus.Peek() == "" {
		a.notify("Open a pane and run a command first.")
		return
	}
	args := map[string]any{"window": s.Focus.Peek(), "source": "last-command-output", "unwrap": true}
	a.st.VerbRaw(s.ID, "capture-pane", args, func(raw json.RawMessage, err error) {
		var out struct {
			Content   string `json:"content"`
			Truncated bool   `json:"truncated"`
		}
		if err == nil {
			err = json.Unmarshal(raw, &out)
		}
		a.postUI(func() {
			if err != nil {
				a.notify("Cannot read the output. Check shell integration and run a command.")
				return
			}
			text := strings.TrimRight(out.Content, "\n")
			if strings.TrimSpace(text) == "" {
				a.notify("The last command printed no output.")
				return
			}
			a.uiCtx.WriteClipboard(text)
			a.st.SetBuffer(s.ID, text)
			note := "Copied 1 line."
			if lines := strings.Count(text, "\n") + 1; lines > 1 {
				note = fmt.Sprintf("Copied %d lines.", lines)
			}
			if out.Truncated {
				note += " The start is missing from scrollback."
			}
			a.notify(note)
		})
	})
}
