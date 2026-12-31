package app

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/pastebuf"
)

// PasteBufferAppendedMsg is the end of AppendToNewestBuffer: the buffer that
// got the text, and all of its text after the append.
type PasteBufferAppendedMsg struct {
	seq   uint64
	Name  string
	Data  string
	Added int
	Err   error
}

// AppendToNewestBuffer adds text to the end of the newest paste buffer, and
// puts the whole buffer on the clipboard. With no buffer, it makes one. A
// line selection added to a buffer with no newline at its end starts on a
// new line.
func (m *OS) AppendToNewestBuffer(text string, line bool) tea.Cmd {
	if text == "" {
		return nil
	}
	m.CancelPendingCopy()
	if !m.buffersInDaemon() {
		store := m.localBuffers()
		var b pastebuf.Buffer
		var err error
		if newest, gerr := store.Get("", 0, nil); gerr == nil && newest.Name != "" {
			text = appendSep(newest.Data, line) + text
			b, err = store.Set(newest.Name, text, true, pastebuf.Owner{}, nil)
		} else {
			b, err = store.Add(text, pastebuf.Owner{})
		}
		return m.handlePasteBufferAppended(PasteBufferAppendedMsg{seq: m.selectionSeq, Name: b.Name, Data: b.Data, Added: utf8.RuneCountInString(text), Err: err})
	}
	seq := m.selectionSeq
	call := m.bufferCall()
	return func() tea.Msg {
		var res struct {
			Name    string  `json:"name"`
			Data    *string `json:"data"`
			DataB64 *string `json:"data_b64"`
		}
		var prev string
		if raw, err := call("show-buffer", map[string]any{"encoding": "base64"}); err == nil {
			if err := jsonx.Unmarshal(raw, &res); err != nil {
				return PasteBufferAppendedMsg{Err: err}
			}
			if res.Name == "" || res.Data == nil && res.DataB64 == nil {
				return PasteBufferAppendedMsg{Err: errors.New("the buffer reply is incomplete")}
			}
			if res.Data != nil {
				prev = *res.Data
			}
			if res.DataB64 != nil && *res.DataB64 != "" {
				b, err := base64.StdEncoding.DecodeString(*res.DataB64)
				if err != nil {
					return PasteBufferAppendedMsg{Err: err}
				}
				prev = string(b)
			}
		} else if !isNoBufferErr(err) {
			return PasteBufferAppendedMsg{Err: err}
		}
		params := map[string]any{"data": text}
		add, whole := text, text
		if res.Name != "" {
			add = appendSep(prev, line) + text
			params = map[string]any{"name": res.Name, "data": add, "append": true}
			whole = prev + add
		}
		raw, err := call("set-buffer", params)
		if err != nil {
			return PasteBufferAppendedMsg{Err: err}
		}
		var set struct {
			Name string `json:"name"`
		}
		_ = jsonx.Unmarshal(raw, &set)
		return PasteBufferAppendedMsg{seq: seq, Name: set.Name, Data: whole, Added: utf8.RuneCountInString(add)}
	}
}

func appendSep(prev string, line bool) string {
	if line && prev != "" && !strings.HasSuffix(prev, "\n") {
		return "\n"
	}
	return ""
}

func (m *OS) handlePasteBufferAppended(msg PasteBufferAppendedMsg) tea.Cmd {
	d := m.Settings.NotificationDuration
	if msg.Err != nil {
		m.ShowNotification(fmt.Sprintf("Could not add the text to the paste buffer: %v.", msg.Err), "error", 2*d)
		return nil
	}
	m.ShowNotification(fmt.Sprintf("Added %d chars to buffer %s.", msg.Added, msg.Name), "success", d)
	if msg.seq != m.selectionSeq {
		return nil
	}
	return tea.SetClipboard(msg.Data)
}
