//go:build !windows && !js

package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/charmbracelet/x/xpty"
)

type returnTerminal struct {
	bytes.Buffer
	fd uintptr
}

func (w *returnTerminal) Fd() uintptr { return w.fd }

func TestReturnCommandStaysOnOneLine(t *testing.T) {
	const name = "the team's log for 東京 on the old server"
	p, err := xpty.NewUnixPty(60, 12)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	w := &returnTerminal{fd: p.Slave().Fd()}
	styles := errorStyles()
	styles.ErrorText = styles.ErrorText.Width(56)
	diagnosticErrorHandler(w, styles, explainRenamedSession("past", name, nil))
	if want := agentAttachCommand("", name); !strings.Contains(w.String(), want) {
		t.Fatalf("want one command %q, got %q", want, w.String())
	}
}
