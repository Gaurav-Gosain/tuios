// Command trpperson is what a program in a pane of the hub would run to act as
// the person on a host. It attaches to a session of the host through the hub,
// prints whether the attach gave it a nonce, asks for the nonce of a person who
// is present with no attach, and reads a transcript with the nonce of the
// attach and with one it was handed.
//
// Usage: trpperson SOCKET HOST SESSION WINDOW NONCE
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

type conn struct {
	net.Conn
	br *bufio.Reader
}

func dial(attach bool) *conn {
	c, err := net.Dial("unix", os.Args[1])
	if err != nil {
		fail(err)
	}
	h := &conn{c, bufio.NewReader(c)}
	if code := h.call("open-host-connection", map[string]any{"host": os.Args[2], "attach": attach}); code != "ok" {
		fail(fmt.Errorf("open-host-connection: %s", code))
	}
	return h
}

func (c *conn) call(verb string, params map[string]any) string {
	line, _ := json.Marshal(map[string]any{"id": 1, "verb": verb, "params": params})
	if _, err := c.Write(append(line, '\n')); err != nil {
		return err.Error()
	}
	reply, err := c.br.ReadBytes('\n')
	if err != nil {
		return err.Error()
	}
	var env struct {
		Error *struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(reply, &env); err != nil {
		return err.Error()
	}
	if env.Error != nil {
		return env.Error.Code
	}
	return "ok"
}

func (c *conn) send(t session.MessageType, payload any) {
	m, err := session.NewMessage(t, payload)
	if err == nil {
		err = session.WriteMessage(c, m)
	}
	if err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Println("FAILED=" + err.Error())
	os.Exit(1)
}

func main() {
	if len(os.Args) != 6 {
		fmt.Fprintln(os.Stderr, "usage: trpperson SOCKET HOST SESSION WINDOW NONCE")
		os.Exit(2)
	}
	at := dial(true)
	at.send(session.MsgHello, &session.HelloPayload{Version: "e2e", Protocol: session.ProtocolVersion, Width: 80, Height: 24})
	at.send(session.MsgAttach, &session.AttachPayload{SessionName: os.Args[3], Width: 80, Height: 24, AllowNested: true})
	var got session.AttachedPayload
	for {
		m, err := session.ReadMessage(at.br)
		if err != nil {
			fail(err)
		}
		if m.Type == session.MsgError {
			fail(fmt.Errorf("the attach was refused: %s", m.Payload))
		}
		if m.Type == session.MsgAttached {
			if err := m.ParsePayload(&got); err != nil {
				fail(err)
			}
			break
		}
	}
	fmt.Printf("ATTACH_NONCE=%v\n", got.HumanNonce != "")
	fmt.Println("PRESENCE=" + dial(false).call("attach-presence", map[string]any{}))
	for name, nonce := range map[string]string{"OWN": got.HumanNonce, "HANDED": os.Args[5]} {
		fmt.Println(name + "=" + dial(false).call("agent-transcript", map[string]any{"session": os.Args[3], "window": os.Args[4], "human_nonce": nonce}))
	}
	fmt.Println("DONE")
}
