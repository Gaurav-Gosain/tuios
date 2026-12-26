package app

import (
	"bufio"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestHostReconnectStopsOnGreetingRefusal(t *testing.T) {
	message := func(typ session.MessageType, data any) *session.Message {
		t.Helper()
		m, err := session.NewMessage(typ, data)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	refusal := func(code int, text string) *session.Message {
		return message(session.MsgError, &session.ErrorPayload{Code: code, Message: text})
	}
	welcome := message(session.MsgWelcome, &session.WelcomePayload{Protocol: session.ProtocolVersion})
	for _, tc := range []struct {
		name   string
		first  *session.Message
		reason string
	}{
		{"refused", refusal(session.ErrCodeInvalidMessage, "The attach protocol differs."), "protocol differs"},
		{"size", refusal(session.ErrCodeInvalidMessage, "The message is too large."), "too large"},
		{"denied", refusal(session.ErrCodeForbidden, "denied"), "denied access"},
		{"busy", refusal(session.ErrCodeBusy, "busy"), ""},
		{"temporary", refusal(session.ErrCodeInternal, "try again"), ""},
		{"unreadable", &session.Message{Type: session.MsgError, Payload: []byte{3, 1}}, ""},
		{"empty", &session.Message{Type: session.MsgError}, ""},
		{"closed", nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reply := tc.first
			session.SetRemoteDaemon(&session.RemoteDaemon{Name: "hub", Daemon: func() (net.Conn, error) {
				a, b := net.Pipe()
				go func(out *session.Message) {
					defer func() { _ = b.Close() }()
					_ = b.SetDeadline(time.Now().Add(5 * time.Second))
					line, err := bufio.NewReader(b).ReadString('\n')
					if err != nil || !strings.Contains(line, "open-host-connection") {
						return
					}
					if _, err := io.WriteString(b, `{"id":1,"result":{"type":"host_connection","host":"far","protocol":1}}`+"\n"); err != nil {
						return
					}
					if hello, err := session.ReadMessage(b); err == nil && hello.Type == session.MsgHello && out != nil {
						_ = session.WriteMessage(b, out)
					}
				}(reply)
				return a, nil
			}})
			t.Cleanup(func() { session.SetRemoteDaemon(nil) })
			connect := func() error {
				c := session.NewTUIClient()
				_, err := c.ConnectThroughHost("far", "test", 80, 24, nil)
				_ = c.Close()
				return err
			}
			err := connect()
			if err == nil || hostReconnectFinal(err) != (tc.reason != "") {
				t.Fatalf("Unexpected retry decision for %v", err)
			}
			if tc.reason == "" {
				reply = welcome
				if err := connect(); err != nil {
					t.Fatal(err)
				}
				return
			}
			got := hostReconnectReason("far", err)
			if !strings.Contains(got, "far") || !strings.Contains(got, tc.reason) || strings.Contains(got, "Upgrade") {
				t.Fatalf("Unexpected refusal %q", got)
			}
		})
	}
}
