package session

import (
	"bytes"
	"errors"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

func TestSingleConnectionAttachMetadataAndRestoredMark(t *testing.T) {
	d, _ := startTestDaemon(t)
	sess, err := d.manager.CreateSession("work", &SessionConfig{}, 100, 30)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	_, _ = sess.mutateStateLocked(func(st *SessionState) error {
		st.Restored = true
		return nil
	})

	c1 := NewTUIClient()
	c1.EarlyAttach = &EarlyAttach{Name: "work"}
	if err := c1.ConnectWithCapabilities("test", 100, 30, nil); err != nil {
		t.Fatalf("c1 connect: %v", err)
	}
	defer func() { _ = c1.Close() }()
	if _, err := c1.AttachSession("work", false, 100, 30); err != nil {
		t.Fatalf("c1 attach: %v", err)
	}
	if !c1.AttachedWasRestored() {
		t.Fatal("first attach to a restored session must report AttachedWasRestored=true")
	}
	if c1.AttachedClientCount() != 1 {
		t.Fatalf("c1 ClientCount = %d, want 1", c1.AttachedClientCount())
	}

	c2 := NewTUIClient()
	c2.EarlyAttach = &EarlyAttach{Name: "work"}
	if err := c2.ConnectWithCapabilities("test", 100, 30, nil); err != nil {
		t.Fatalf("c2 connect: %v", err)
	}
	defer func() { _ = c2.Close() }()
	if _, err := c2.AttachSession("work", false, 100, 30); err != nil {
		t.Fatalf("c2 attach: %v", err)
	}
	if c2.AttachedWasRestored() {
		t.Fatal("second attach after restored was cleared must report AttachedWasRestored=false")
	}
	if c2.AttachedClientCount() != 2 {
		t.Fatalf("c2 ClientCount = %d, want 2", c2.AttachedClientCount())
	}
	if c2.AttachedSizePolicy() == "" {
		t.Fatal("c2 AttachedSizePolicy is empty")
	}
}

func TestEarlyAttachVersionMismatchAndOlderDaemonNestProbe(t *testing.T) {
	t.Run("v0.7.0 numbering mismatch with EarlyAttach", func(t *testing.T) {
		const v070Welcome = MessageType(22)
		fakeDaemonReplying(t, v070Welcome, &WelcomePayload{Version: "0.7.0"})

		c := NewTUIClient()
		c.EarlyAttach = &EarlyAttach{Name: "work"}
		err := c.ConnectWithCapabilities("0.15.0", 80, 24, nil)
		if err == nil {
			_ = c.Close()
			t.Fatal("accepted v0.7.0 daemon")
		}
		if _, ok := errors.AsType[*ProtocolMismatchError](err); !ok {
			t.Fatalf("expected *ProtocolMismatchError, got %T: %v", err, err)
		}
		if !strings.Contains(err.Error(), "tuios kill-server") {
			t.Fatalf("error does not name fix: %v", err)
		}
	})

	t.Run("older protocol version with EarlyAttach", func(t *testing.T) {
		fakeDaemon(t, &WelcomePayload{Version: "0.7.0", Protocol: LegacyProtocolVersion})

		c := NewTUIClient()
		c.EarlyAttach = &EarlyAttach{Name: "work"}
		err := c.ConnectWithCapabilities("0.15.0", 80, 24, nil)
		if err == nil {
			_ = c.Close()
			t.Fatal("accepted legacy protocol daemon")
		}
		var mismatch *ProtocolMismatchError
		if !errors.As(err, &mismatch) {
			t.Fatalf("expected *ProtocolMismatchError, got %T: %v", err, err)
		}
		if mismatch.DaemonProtocol != LegacyProtocolVersion {
			t.Fatalf("DaemonProtocol = %d, want %d", mismatch.DaemonProtocol, LegacyProtocolVersion)
		}
	})

	t.Run("older v0.14.0 daemon receives NestProbe and returns ClientCount Policy without Restored", func(t *testing.T) {
		t.Setenv("XDG_RUNTIME_DIR", testutil.RuntimeDir(t))
		socketPath, err := GetSocketPath()
		if err != nil {
			t.Fatal(err)
		}
		ln, err := net.Listen("unix", socketPath)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = ln.Close() })

		gotAttach := make(chan AttachPayload, 1)
		go func() {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			defer func() { _ = conn.Close() }()
			hello, err := ReadMessage(conn)
			if err != nil || hello.Type != MsgHello {
				return
			}
			welcome, _ := NewMessage(MsgWelcome, &WelcomePayload{
				Version:      "0.14.0",
				Protocol:     ProtocolVersion,
				SessionNames: []string{"work"},
			})
			_ = WriteMessage(conn, welcome)

			att, err := ReadMessage(conn)
			if err != nil || att.Type != MsgAttach {
				return
			}
			var ap AttachPayload
			if err := att.ParsePayload(&ap); err != nil {
				return
			}
			gotAttach <- ap
			reply, _ := NewMessage(MsgAttached, &AttachedPayload{
				SessionName: "work",
				SessionID:   "s1",
				Width:       80,
				Height:      24,
				Policy:      "largest",
				ClientCount: 2,
				State:       &SessionState{Name: "work", Width: 80, Height: 24, CurrentWorkspace: 1},
			})
			_ = WriteMessage(conn, reply)
			time.Sleep(time.Second)
		}()

		var tty bytes.Buffer
		probe := WriteNestProbe(&tty)
		if !strings.Contains(tty.String(), "7717;tuios-nest;") {
			t.Fatalf("nest probe not written: %q", tty.String())
		}

		c := NewTUIClient()
		c.SetNestProbe(probe)
		c.EarlyAttach = &EarlyAttach{Name: "work"}
		if err := c.ConnectWithCapabilities("0.15.0", 80, 24, nil); err != nil {
			t.Fatalf("connect: %v", err)
		}
		defer func() { _ = c.Close() }()
		if cb, db := c.BuildMismatch(); cb != "0.15.0" || db != "0.14.0" {
			t.Fatalf("BuildMismatch = (%q, %q), want (0.15.0, 0.14.0)", cb, db)
		}
		if _, err := c.AttachSession("work", false, 80, 24); err != nil {
			t.Fatalf("attach: %v", err)
		}
		if c.AttachedClientCount() != 2 || c.AttachedSizePolicy() != "largest" || c.AttachedWasRestored() {
			t.Fatalf("attach metadata = count:%d policy:%q restored:%v", c.AttachedClientCount(), c.AttachedSizePolicy(), c.AttachedWasRestored())
		}
		select {
		case ap := <-gotAttach:
			if ap.NestProbe == "" || !strings.Contains(tty.String(), ap.NestProbe) {
				t.Fatalf("AttachPayload.NestProbe = %q does not match written probe %q", ap.NestProbe, tty.String())
			}
		case <-time.After(3 * time.Second):
			t.Fatal("older daemon never received AttachPayload")
		}
	})
}

func TestHelloCountsAndSessionNamesMatchListSessions(t *testing.T) {
	d, _ := startTestDaemon(t)
	s1, err := d.manager.CreateSession("alpha", &SessionConfig{}, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	s2, err := d.manager.CreateSession("beta", &SessionConfig{}, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = s1.mutateStateLocked(func(st *SessionState) error {
		st.Windows = []WindowState{
			{ID: "w1", AgentState: AgentStateWorking},
			{ID: "w2", AgentState: AgentStateWorking, AgentReason: AgentReasonSilent},
			{ID: "w3", AgentState: AgentStateWorking, AgentWaitsOn: "for reply"},
			{ID: "w4", AgentState: AgentStateIdle},
		}
		return nil
	})
	_, _ = s2.mutateStateLocked(func(st *SessionState) error {
		st.Windows = []WindowState{
			{ID: "w5", AgentState: AgentStateWorking},
		}
		return nil
	})

	infos := d.manager.ListSessions()
	wantNames := make([]string, len(infos))
	wantWorking := 0
	for i, s := range infos {
		wantNames[i] = s.Name
		for _, w := range s.Windows {
			if w.AgentState == string(AgentStateWorking) {
				wantWorking++
			}
		}
	}

	gotNames := d.manager.SessionNames()
	if !slices.Equal(gotNames, wantNames) {
		t.Fatalf("SessionNames = %v, want %v", gotNames, wantNames)
	}
	gotSessions, gotWorking := d.manager.HelloCounts()
	if gotSessions != len(infos) || gotWorking != wantWorking {
		t.Fatalf("HelloCounts = (%d, %d), want (%d, %d)", gotSessions, gotWorking, len(infos), wantWorking)
	}
}
