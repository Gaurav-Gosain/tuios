package trpclient_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/msg"
	"tuios.dev/trp/session"
	"tuios.dev/trp/transport"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/invisible"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	tuiosession "github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/trpclient"
)

var evil = "EVIL" + string([]rune{0x1b, ']', '0', ';', 't', 0x07, 0x1b, '[', '2', 'J', 0x9b, 0x7f, '\r', '\n', 0x202e, 0x200b, 0x2028})

type evilServer struct {
	addr string
	pin  transport.Pin
}

func startEvil(t *testing.T, noQUIC bool, serve func(transport.Conn, *transport.Identity)) evilServer {
	t.Helper()
	id, err := transport.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	ln, err := transport.Listen("127.0.0.1:0", id, transport.ListenOptions{NoQUIC: noQUIC})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Shutdown() })
	go func() {
		for {
			c, err := ln.Accept(t.Context())
			if err != nil {
				return
			}
			go serve(c, id)
		}
	}()
	return evilServer{ln.Addr().String(), id.Pin()}
}

func evilError(st transport.Stream, code uint64) {
	e := session.ErrorMsg{Code: code, Message: evil}
	_ = frame.NewWriter(st).WriteFrame(frame.TypeError, e.Append(nil))
	_ = st.Close()
}

func evilStreams(ctx context.Context, c transport.Conn) {
	uploads := 0
	for {
		open, st, err := session.AcceptStream(ctx, c)
		if err != nil {
			return
		}
		if frame.Family(open.Family) != frame.FamilyTransfer {
			evilError(st, session.CodeNotAllowed)
			continue
		}
		uploads++
		w := frame.NewWriter(st)
		if _, err := frame.NewReader(st).Next(); err != nil {
			return
		}
		switch uploads {
		case 1:
			evilError(st, session.CodeNotAllowed)
		case 2:
			a := msg.TransferAccept{Transfer: open.Transfer, Refuse: true, Reason: evil}
			_ = w.WriteFrame(frame.TypeTransferAccept, a.AppendProto(nil))
		default:
			a := msg.TransferAccept{Transfer: open.Transfer}
			_ = w.WriteFrame(frame.TypeTransferAccept, a.AppendProto(nil))
			e := msg.TransferEnd{Transfer: open.Transfer, Error: evil}
			_ = w.WriteFrame(frame.TypeTransferEnd, e.AppendProto(nil))
		}
	}
}

func evilVerbs(ctx context.Context, c transport.Conn, ss *session.ServerSession) {
	for {
		f, err := ss.Reader.Next()
		if err != nil {
			return
		}
		var v msg.Verb
		if f.Type != frame.TypeVerb || v.Unmarshal(f.Body) != nil {
			continue
		}
		r := msg.VerbResult{ID: v.ID, Error: evil}
		switch v.Name {
		case "coded":
			h := tuiosession.VerbHint{Verb: evil, Command: evil, Param: evil, Accepted: []string{evil}, DidYouMean: evil, Available: []string{evil}, Detail: evil, Confirm: evil, Missing: []string{evil}, Table: evil, Host: evil}
			r.Result, _ = jsonx.Marshal(map[string]any{"code": evil, "message": evil, "hint": h})
		case trpclient.GetVerb:
			var p struct{ Transfer uint64 }
			_ = jsonx.Unmarshal(v.Params, &p)
			r.Error, r.Result = "", []byte("{}")
			go func() {
				st, err := session.OpenStream(ctx, c, session.StreamOpen{Family: uint32(frame.FamilyTransfer), Transfer: p.Transfer}, nil)
				if err == nil {
					evilError(st, session.CodeNotAllowed)
				}
			}()
		}
		_ = ss.Writer.WriteFrame(frame.TypeVerbResult, r.AppendProto(nil))
	}
}

func carries(t *testing.T, paths []string, try func(note func(what string, err error))) {
	t.Helper()
	arrived := map[string]bool{}
	missing := func(what string) bool { return !arrived[what] }
	for range 10 {
		try(func(what string, err error) {
			t.Helper()
			if err != nil {
				wantClean(t, what, err)
				arrived[what] = arrived[what] || strings.Contains(err.Error(), "EVIL")
			}
		})
		if !slices.ContainsFunc(paths, missing) {
			return
		}
	}
	for _, what := range slices.DeleteFunc(paths, func(what string) bool { return arrived[what] }) {
		t.Errorf("%s never carried the text of the server", what)
	}
}

func wantClean(t *testing.T, what string, err error) {
	t.Helper()
	texts := []string{err.Error()}
	if r, _ := trpclient.Refusal(err); r != "" {
		texts = append(texts, r)
	}
	if ce, ok := errors.AsType[*transport.CloseError](err); ok {
		texts = append(texts, ce.Reason)
	}
	if te, ok := errors.AsType[*session.TokenRefusedError](err); ok {
		texts = append(texts, te.Reason)
	}
	if ve, ok := errors.AsType[*tuiosession.VerbCallError](err); ok {
		texts = append(texts, ve.Code)
		if ve.Hint != nil {
			texts = append(texts, strings.Split(fmt.Sprintf("%#v", *ve.Hint), ",")...)
			for _, l := range [][]string{ve.Hint.Accepted, ve.Hint.Available, ve.Hint.Missing} {
				texts = append(texts, l...)
			}
			texts = append(texts, ve.Hint.Verb, ve.Hint.Command, ve.Hint.Param, ve.Hint.DidYouMean, ve.Hint.Detail, ve.Hint.Confirm, ve.Hint.Table, ve.Hint.Host)
		}
	}
	for _, s := range texts {
		if invisible.OneLine(s) != s {
			t.Errorf("%s gives raw text: %q", what, s)
		}
	}
}

// TestNoPathGivesRawTextOfTheServer: a server puts control characters in the
// text of each frame and each close that has text, over QUIC and over TCP. No
// error and no log entry of the client has one. On a busy machine a connection
// can end before the text arrives, so each path has ten tries to carry it.
func TestNoPathGivesRawTextOfTheServer(t *testing.T) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(src, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for carrier, noQUIC := range map[string]bool{"quic": false, "tcp": true} {
		var mu sync.Mutex
		var logs []string
		dial := func(s evilServer, o trpclient.Options) (*trpclient.Client, error) {
			o.Addr, o.Pin, o.Once = s.addr, s.pin, true
			if o.Token == nil {
				o.Signers = []ssh.Signer{signer}
			}
			o.Logf = func(format string, args ...any) {
				mu.Lock()
				defer mu.Unlock()
				logs = append(logs, fmt.Sprintf(format, args...))
			}
			c, err := trpclient.Dial(t.Context(), o)
			if err == nil {
				t.Cleanup(func() { _ = c.Close() })
			}
			return c, err
		}
		accept := func(c transport.Conn, id *transport.Identity) *session.ServerSession {
			ss, err := session.Accept(t.Context(), c, &session.ServerConfig{Authorizer: anyKey{}, Node: id.Node()})
			if err != nil {
				return nil
			}
			return ss
		}
		for _, code := range []uint64{session.CodeOK, session.CodeProtocol, session.CodeNotAuthorized, session.CodeNotAllowed, 77} {
			t.Run(fmt.Sprintf("%s/close %d", carrier, code), func(t *testing.T) {
				before := startEvil(t, noQUIC, func(c transport.Conn, _ *transport.Identity) {
					time.Sleep(100 * time.Millisecond)
					_ = c.CloseWithError(code, evil)
				})
				after := startEvil(t, noQUIC, func(c transport.Conn, id *transport.Identity) {
					if accept(c, id) != nil {
						time.AfterFunc(200*time.Millisecond, func() { _ = c.CloseWithError(code, evil) })
					}
				})
				carries(t, []string{"a close before sign-in", "a close after sign-in"}, func(note func(string, error)) {
					_, err := dial(before, trpclient.Options{})
					note("a close before sign-in", err)
					c, err := dial(after, trpclient.Options{})
					for end := time.Now().Add(5 * time.Second); err == nil && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
						_, err = c.Attach()
					}
					note("a close after sign-in", err)
				})
			})
		}
		t.Run(carrier+"/token", func(t *testing.T) {
			s := startEvil(t, noQUIC, func(c transport.Conn, _ *transport.Identity) {
				st, err := c.AcceptStream(t.Context())
				if err != nil {
					return
				}
				for r := frame.NewReader(st); ; {
					f, err := r.Next()
					if err != nil {
						return
					}
					if f.Type == frame.TypeAuth {
						res := session.AuthResult{Message: evil}
						_ = frame.NewWriter(st).WriteFrame(frame.TypeAuthResult, res.Append(nil))
					}
				}
			})
			carries(t, []string{"a refused token"}, func(note func(string, error)) {
				_, err := dial(s, trpclient.Options{Token: []byte("token")})
				note("a refused token", err)
			})
		})
		t.Run(carrier+"/streams", func(t *testing.T) {
			s := startEvil(t, noQUIC, func(c transport.Conn, id *transport.Identity) {
				if ss := accept(c, id); ss != nil {
					go evilStreams(t.Context(), c)
					evilVerbs(t.Context(), c, ss)
				}
			})
			puts := []string{"a refused stream", "a refused offer", "a failed end"}
			paths := append([]string{"a verb", "a verb with a code", "a subscribe", "a forward", "a download", "an attach", "a link"}, puts...)
			carries(t, paths, func(note func(string, error)) {
				c, err := dial(s, trpclient.Options{})
				if err != nil {
					note("a connection", err)
					return
				}
				_, err = c.Call("plain", nil)
				note("a verb", err)
				_, err = c.Call("coded", nil)
				note("a verb with a code", err)
				_, err = c.Subscribe(nil)
				note("a subscribe", err)
				_, err = c.Forward(t.Context(), 80)
				note("a forward", err)
				for _, what := range puts {
					_, err = c.Put(t.Context(), src, "f", nil)
					note(what, err)
				}
				_, err = c.Get(t.Context(), "f", filepath.Join(t.TempDir(), "g"), nil)
				note("a download", err)
				for what, open := range map[string]func() (net.Conn, error){
					"an attach": c.Attach,
					"a link":    func() (net.Conn, error) { return c.OpenLink(t.Context(), federation.StreamOpen{}) },
				} {
					nc, err := open()
					if err == nil {
						_ = nc.SetReadDeadline(time.Now().Add(5 * time.Second))
						_, err = io.ReadAll(nc)
					}
					note(what, err)
				}
			})
		})
		mu.Lock()
		for _, l := range logs {
			if invisible.OneLine(l) != l {
				t.Errorf("the log has raw text: %q", l)
			}
		}
		if !strings.Contains(strings.Join(logs, ""), "EVIL") {
			t.Error("the log has no text of the server")
		}
		mu.Unlock()
	}
}

// TestOnlyWireGoCallsTheLibrary finds each function and method of the TRP
// library that this package uses and that returns an error. The error can hold
// text of the server, so the use belongs in wire.go, which cleans it. The list
// has the ones that are safe elsewhere, and why.
func TestOnlyWireGoCallsTheLibrary(t *testing.T) {
	const (
		stream = "it reads or writes a stream from wire.go, which cleans the errors"
		parse  = "its error names a rule of the format and no text"
		here   = "its error comes from this side"
	)
	safe := map[string]string{
		"(transport.Stream).Close":            stream,
		"(transport.Stream).CloseWrite":       stream,
		"(transport.Stream).SetReadDeadline":  stream,
		"(transport.Stream).SetWriteDeadline": stream,
		"(*frame.Reader).Next":                stream,
		"session.ReadPaneOutput":              stream,
		"(*session.PaneOutput).Read":          stream,
		"session.NewInputSender":              stream,
		"(*session.InputSender).Send":         stream,
		"session.ReadImageReserved":           stream,
		"session.WriteImageHave":              stream,
		"(*msg.VerbResult).Unmarshal":         parse,
		"(*msg.Event).Unmarshal":              parse,
		"(*msg.PaneState).Unmarshal":          parse,
		"(*session.ErrorMsg).Decode":          parse,
		"frame.Parse":                         parse,
		"state.Apply":                         parse,
		"(transport.Conn).CloseWithError":     here,
		"(*session.InputLog).Add":             here,
		"session.LoadSigners":                 here,
		"transport.ParsePin":                  here,
		"transport.ParseNodeID":               here,
		"frame.Append":                        here,
		"relay.NormalizeURL":                  here,
		"(*reach.PathConn).AddTicket":         parse,
		"(*reach.PathConn).Close":             here,
		"(*transport.PacketTransport).Close":  here,
	}
	out, err := exec.CommandContext(t.Context(), "go", "list", "-buildvcs=false", "-export", "-deps", "-json=ImportPath,Export,GoFiles,Dir", ".").Output()
	if err != nil {
		t.Fatal(err)
	}
	type pkg struct {
		ImportPath, Export, Dir string
		GoFiles                 []string
	}
	exports, self := map[string]string{}, pkg{}
	for dec := json.NewDecoder(bytes.NewReader(out)); ; {
		var p pkg
		if err := dec.Decode(&p); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		exports[p.ImportPath], self = p.Export, p
	}
	fset := token.NewFileSet()
	var files []*ast.File
	for _, name := range self.GoFiles {
		f, err := parser.ParseFile(fset, filepath.Join(self.Dir, name), nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	info := &types.Info{Uses: map[*ast.Ident]types.Object{}}
	conf := types.Config{Importer: importer.ForCompiler(fset, "gc", func(path string) (io.ReadCloser, error) { return os.Open(exports[path]) })}
	if _, err := conf.Check(self.ImportPath, fset, files, info); err != nil {
		t.Fatal(err)
	}
	inWire, used := 0, map[string]bool{}
	for id, obj := range info.Uses {
		fn, ok := obj.(*types.Func)
		if !ok || fn.Pkg() == nil || !strings.HasPrefix(fn.Pkg().Path(), "tuios.dev/trp/") {
			continue
		}
		res := fn.Signature().Results()
		if res.Len() == 0 || res.At(res.Len()-1).Type().String() != "error" {
			continue
		}
		at := fset.Position(id.Pos())
		if filepath.Base(at.Filename) == "wire.go" {
			inWire++
			continue
		}
		name := strings.ReplaceAll(fn.FullName(), "tuios.dev/trp/", "")
		used[name] = true
		if safe[name] == "" {
			t.Errorf("%s:%d uses %s. Its error can hold text of the server: use the function in wire.go", filepath.Base(at.Filename), at.Line, name)
		}
	}
	if inWire == 0 {
		t.Error("no use of the library is in wire.go")
	}
	for name := range safe {
		if !used[name] {
			t.Errorf("%s is in the list and not in use", name)
		}
	}
}
