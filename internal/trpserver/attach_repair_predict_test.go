package trpserver_test

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"tuios.dev/vt"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
	"github.com/Gaurav-Gosain/tuios/internal/trpclient"
	"github.com/Gaurav-Gosain/tuios/internal/trpserver"
)

func TestEarlyVisibleBatchPrimesPredictor(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", testutil.RuntimeDir(t))
	d := session.NewDaemon(&session.DaemonConfig{
		Version:            "test",
		DisableAutoRestore: true,
	})
	if err := d.Start(); err != nil {
		t.Fatalf("daemon start: %v", err)
	}
	t.Cleanup(d.Stop)

	sp, err := session.GetSocketPath()
	if err != nil {
		t.Fatalf("GetSocketPath: %v", err)
	}

	signer := newSigner(t)
	keys := filepath.Join(t.TempDir(), "authorized_keys")
	if err := os.WriteFile(keys, []byte(keyLine("", signer)), 0o600); err != nil {
		t.Fatal(err)
	}
	srv, err := trpserver.New(trpserver.Config{
		Listen:         "127.0.0.1:0",
		AuthorizedKeys: keys,
		SocketPath:     sp,
	})
	if err != nil {
		t.Fatalf("trpserver.New: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { _ = srv.Serve(ctx) }()

	client, err := trpclient.Dial(ctx, trpclient.Options{
		Addr:      srv.Addr().String(),
		Pin:       srv.Pin(),
		Signers:   []ssh.Signer{signer},
		StateSync: true,
		Predict:   trpclient.PredictAlways,
	})
	if err != nil {
		t.Fatalf("trpclient.Dial: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })

	if _, err := client.Call("new-session", map[string]any{"name": "pred"}); err != nil {
		t.Fatalf("new-session: %v", err)
	}
	raw, err := client.Call("new-window", map[string]any{
		"session": "pred",
		"name":    "p",
		"command": []string{"sh", "-c", "stty -icanon echo; printf 'prompt> '; exec sleep 60"},
	})
	if err != nil {
		t.Fatalf("new-window: %v", err)
	}
	var created struct {
		WindowID string `json:"window_id"`
	}
	if err := json.Unmarshal(raw, &created); err != nil {
		t.Fatalf("unmarshal new-window: %v", err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		capRaw, err := client.Call("capture-pane", map[string]any{"session": "pred", "window": created.WindowID})
		if err == nil && strings.Contains(string(capRaw), "prompt") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("pane never showed prompt> : %s %v", string(capRaw), err)
		}
		time.Sleep(20 * time.Millisecond)
	}

	conn, err := client.Attach()
	if err != nil {
		t.Fatalf("client.Attach: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	br := bufio.NewReaderSize(conn, 64<<10)

	send := func(mt session.MessageType, reqID uint64, payload any) {
		t.Helper()
		m, err := session.NewMessage(mt, payload)
		if err != nil {
			t.Fatal(err)
		}
		m.ReqID = reqID
		if err := session.WriteMessage(conn, m); err != nil {
			t.Fatal(err)
		}
	}

	send(session.MsgHello, 0, &session.HelloPayload{
		Version:  "test",
		Protocol: session.ProtocolVersion,
		Width:    80,
		Height:   24,
	})
	send(session.MsgAttach, 0, &session.AttachPayload{
		SessionName: "pred",
		Width:       80,
		Height:      24,
	})
	send(session.MsgGetTerminalState, 1, &session.GetTerminalStatePayload{
		PTYID:             session.VisibleWorkspaceScreens,
		Packed:            true,
		IncludeScrollback: true,
		Visible:           true,
	})

	var ptyID string
	var st *session.TerminalState
	for st == nil {
		m, err := session.ReadMessage(br)
		if err != nil {
			t.Fatalf("read attach replies: %v", err)
		}
		switch m.Type {
		case session.MsgAttached:
			var ap session.AttachedPayload
			if err := m.ParsePayload(&ap); err != nil {
				t.Fatal(err)
			}
			for _, w := range ap.State.Windows {
				if w.ID == created.WindowID {
					ptyID = w.PTYID
				}
			}
		case session.MsgTerminalState:
			if m.ReqID == 1 {
				st = m.VisibleScreens(true)[ptyID]
				if st == nil {
					t.Fatal("expected an early snapshot for the echo pane")
				}
			}
		}
	}

	emu := vt.NewEmulator(st.Width, st.Height)
	t.Cleanup(func() { _ = emu.Close() })
	session.ApplyTerminalState(emu, st)

	send(session.MsgSubscribePTY, 0, &session.SubscribePTYPayload{
		PTYID:        ptyID,
		FromSeq:      st.Seq,
		FromSnapshot: true,
	})

	resized := make(chan struct{}, 1)
	outCh := make(chan []byte, 64)
	go func() {
		for {
			m, err := session.ReadMessage(br)
			if err != nil {
				return
			}
			switch m.Type {
			case session.MsgPTYResized:
				select {
				case resized <- struct{}{}:
				default:
				}
			case session.MsgPTYOutput:
				if id, data, err := session.ParseBinaryPTYMessage(m.Payload); err == nil && id == ptyID {
					outCh <- append([]byte(nil), data...)
				}
			}
		}
	}()

	select {
	case <-resized:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for MsgPTYResized")
	}

	readLine0 := func() string {
		var b strings.Builder
		for x := range emu.Width() {
			if c := emu.CellAt(x, 0); c != nil && c.Content != "" {
				b.WriteString(c.Content)
			} else {
				b.WriteByte(' ')
			}
		}
		return strings.TrimRight(b.String(), " ")
	}

	drainFor := func(d time.Duration) {
		timer := time.NewTimer(d)
		defer timer.Stop()
		for {
			select {
			case data := <-outCh:
				_, _ = emu.Write(data)
			case <-timer.C:
				return
			}
		}
	}

	if err := session.WritePTYInput(conn, ptyID, []byte("a")); err != nil {
		t.Fatal(err)
	}
	drainFor(200 * time.Millisecond)

	if err := session.WritePTYInput(conn, ptyID, []byte("b")); err != nil {
		t.Fatal(err)
	}
	drainFor(250 * time.Millisecond)

	gotLine := readLine0()
	gotPos := emu.CursorPosition()
	if gotLine != "prompt> ab" || gotPos.X != 10 || gotPos.Y != 0 {
		t.Fatalf("predictive echo corrupted screen after early batch: line0=%q cursor=(%d,%d), want \"prompt> ab\" cursor=(10,0)",
			gotLine, gotPos.X, gotPos.Y)
	}
}
