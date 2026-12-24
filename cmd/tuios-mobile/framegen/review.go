//go:build mygo0

package main

import (
	"encoding/json"
	"log"
	"strings"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/review"
)

func changed(path, status, diff string) review.File {
	f := review.File{Path: path, Status: status, Hunks: []review.Hunk{}}
	was, is := 0, 0
	for line := range strings.SplitSeq(strings.Trim(diff, "\n"), "\n") {
		if strings.HasPrefix(line, "@@") {
			h := review.Hunk{Header: line}
			var err error
			if h.OldStart, h.OldLines, h.NewStart, h.NewLines, err = review.ParseHunkHeader(line); err != nil {
				log.Fatal(err)
			}
			was, is = h.OldStart, h.NewStart
			f.Hunks = append(f.Hunks, h)
			continue
		}
		l := review.Line{}
		if line != "" {
			l.Text = line[1:]
		}
		switch {
		case strings.HasPrefix(line, "+"):
			l.Op, l.New = review.OpAdd, is
			is++
			f.Added++
		case strings.HasPrefix(line, "-"):
			l.Op, l.Old = review.OpDelete, was
			was++
			f.Removed++
		default:
			l.Op, l.Old, l.New = review.OpContext, was, is
			was++
			is++
		}
		h := &f.Hunks[len(f.Hunks)-1]
		h.Lines = append(h.Lines, l)
	}
	return f
}

const tokenDiff = `
@@ -36,10 +36,18 @@ type Token struct {
 	ExpiresAt time.Time
 }
 
+// refreshSkew is how early a token refreshes, so that a request that starts now does not end with a token that expired on the way.
+const refreshSkew = 30 * time.Second
+
 // Stale reports whether the token needs a refresh.
 func (t Token) Stale() bool {
-	return time.Now().Before(t.ExpiresAt)
+	return t.ExpiresWithin(refreshSkew)
 }
 
+// ExpiresWithin reports whether less than d is left.
+func (t Token) ExpiresWithin(d time.Duration) bool {
+	return time.Until(t.ExpiresAt) <= d
+}
+
 // Valid reports whether the server still takes the token.
 func (t Token) Valid() bool {
@@ -88,7 +96,7 @@ func (s *Store) Refresh(ctx context.Context, id string) (Token, error) {
 	s.mu.Lock()
 	defer s.mu.Unlock()
 	t, ok := s.tokens[id]
-	if !ok || t.Stale() == false {
+	if !ok || !t.Stale() {
 		return t, nil
 	}
 	next, err := s.client.Refresh(ctx, t.RefreshToken)
`

const testDiff = `
@@ -14,8 +14,31 @@ import (
 	"github.com/stretchr/testify/require"
 )
 
+func TestTokenRefreshesInsideTheSkew(t *testing.T) {
+	for _, tc := range []struct {
+		name  string
+		left  time.Duration
+		stale bool
+	}{
+		{"a minute left", time.Minute, false},
+		{"31 seconds left", 31 * time.Second, false},
+		{"30 seconds left", 30 * time.Second, true},
+		{"29 seconds left", 29 * time.Second, true},
+		{"expired", -time.Second, true},
+	} {
+		tok := Token{ExpiresAt: time.Now().Add(tc.left)}
+		t.Run(tc.name, func(t *testing.T) {
+			time.Sleep(10 * time.Millisecond)
+			require.Equal(t, tc.stale, tok.Stale())
+		})
+	}
+}
+
 func TestStoreKeepsTheOldToken(t *testing.T) {
 	s := NewStore(failingClient{})
 	s.Put("a", Token{ExpiresAt: time.Now()})
+	_, err := s.Refresh(t.Context(), "a")
+	require.Error(t, err)
+	require.Equal(t, 1, s.Len())
 }
`

func changes() []review.File {
	small := func(path, was, is string) review.File {
		return changed(path, "M", "@@ -21,3 +21,3 @@\n \n-"+was+"\n+"+is+"\n \n")
	}
	icon := review.File{Path: "web/static/lock.png", Status: "A", Binary: true, Hunks: []review.Hunk{}}
	lock := review.File{Path: "web/package-lock.json", Status: "M", Added: 6120, Removed: 2090, Truncated: true, Hunks: []review.Hunk{}}
	moved := small("internal/auth/client/refresh.go", "\treturn c.post(ctx, \"/token\", body)", "\treturn c.postRetry(ctx, \"/token\", body, 3)")
	moved.Status, moved.OldPath = "R", "internal/auth/refresh_client.go"
	return []review.File{
		changed("internal/auth/token.go", "M", tokenDiff),
		moved,
		small("internal/auth/middleware.go", "\tif tok.Stale() {", "\tif tok.ExpiresWithin(refreshSkew) {"),
		changed("internal/auth/errors.go", "A", "@@ -0,0 +1,6 @@\n+package auth\n+\n+import \"errors\"\n+\n+// ErrRefreshRefused is what the server answers for a token it revoked.\n+var ErrRefreshRefused = errors.New(\"the server refused the refresh token\")\n"),
		changed("internal/auth/legacy_clock.go", "D", "@@ -1,7 +0,0 @@\n-package auth\n-\n-import \"time\"\n-\n-func now() time.Time {\n-\treturn time.Now()\n-}\n"),
		small("internal/api/session.go", "\ttok, err := s.store.Refresh(ctx, id)", "\ttok, err := s.store.Refresh(req.Context(), id)"),
		small("internal/api/session_test.go", "\t\twantCalls: 0,", "\t\twantCalls: 1,"),
		small("docs/auth.md", "Tokens refresh when they expire.", "Tokens refresh 30 seconds before they expire."),
		small("web/src/session/useSession.ts", "  const left = expiresAt - Date.now()", "  const left = expiresAt - Date.now() - REFRESH_SKEW_MS"),
		lock,
		icon,
		changed("internal/auth/token_test.go", "M", testDiff),
	}
}

func (f *fixture) reviewReply(verb string, params map[string]any) (map[string]any, error) {
	if f.changes == "norepo" {
		return nil, &dc.VerbCallError{Code: "not_repo", Message: "no repository"}
	}
	base, files := "main", changes()
	if verb == "checkpoint-diff" {
		base = "checkpoint 3"
	}
	if f.changes == "empty" {
		files = []review.File{}
	}
	if paths, ok := params["paths"].([]string); ok {
		for _, x := range files {
			if x.Path == paths[0] {
				files = []review.File{x}
				break
			}
		}
	}
	return map[string]any{"base": base, "files": files}, nil
}

func (f *fixture) Call(_, verb string, params map[string]any, out any) error {
	var v any
	switch verb {
	case "list-keys":
		v = map[string]any{"leader": "ctrl+b", "prefix_keys": map[string][]string{"split_vertical": {"|"}, "split_horizontal": {"-"}, "new_window": {"c"}, "close_window": {"x"},
			"prefix_next_window": {"n"}, "prefix_fullscreen": {"z"}, "last_pane": {"l"}, "prefix_detach": {"d"}}}
	case "queue-prompt":
		if f.waitFor != nil {
			<-f.waitFor
		}
		if f.answer != nil {
			return f.answer
		}
		v = map[string]bool{"images": true}
	case "read-agent-messages":
		v = f.mailReply(params)
	case "review-diff", "checkpoint-diff":
		reply, err := f.reviewReply(verb, params)
		if err != nil {
			return err
		}
		v = reply
	case "agent-readiness", "list-conversations", "session-info":
		reply, err := f.starts(verb)
		if err != nil {
			return err
		}
		v = reply
	case "list-ports":
		return f.web.ports(out)
	case "list-checkpoints":
		v = map[string]any{"checkpoints": []map[string]any{
			{"n": 1, "kind": "turn", "label": "Read the token code", "turn": 1, "at": ago(16 * 60e9)},
			{"n": 2, "kind": "turn", "label": "Refresh tokens inside the skew", "turn": 2, "at": ago(12 * 60e9)},
			{"n": 3, "kind": "safety", "at": ago(9 * 60e9)},
			{"n": 4, "kind": "turn", "label": "Add a test for a token with 29 seconds left", "turn": 3, "at": ago(4 * 60e9)},
		}}
	default:
		return nil
	}
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}

func keptNotes(notes ...review.Note) map[string]string {
	data, err := json.Marshal(map[string]any{"devbox\x00web\x00w1\x000": map[string]any{"base": "main", "notes": notes}})
	if err != nil {
		log.Fatal(err)
	}
	return map[string]string{"review-notes": string(data)}
}

func reviewShots(click func(tt *ui.Tester, name string)) []shot {
	route := phone.Route{Kind: 9, Machine: "devbox", Session: "web", Window: "w1", Title: "auth-refresh", Harness: "claude-code"}
	open := func(a *phone.App, f *fixture) {
		a.OpenAgent("devbox", "web", "w1")
		a.Open(route, false)
	}
	past := route
	past.Kind, past.N, past.Label = 7, 4, "Add a test for a token with 29 seconds left"
	checkpoint := func(a *phone.App, f *fixture) {
		a.OpenAgent("devbox", "web", "w1")
		a.Open(past, false)
	}
	with := func(kind string) func(a *phone.App, f *fixture) {
		return func(a *phone.App, f *fixture) {
			f.changes = kind
			open(a, f)
		}
	}
	file := func(tt *ui.Tester, path string) {
		if _, ok := tt.Access(path); !ok {
			click(tt, "Jump to file. This is internal/auth/token.go")
		}
		for range 40 {
			if tt.Click(path) == nil {
				tt.Frame()
				return
			}
			for _, near := range []string{"internal/auth/middleware.go", "internal/api/session.go", "web/src/session/useSession.ts"} {
				if n, ok := tt.Access(near); ok {
					tt.Scroll(n.Bounds.X+20, max(n.Bounds.Y+10, 240), 0, 50)
					break
				}
			}
			tt.Frame()
		}
		log.Fatal(path + " does not show")
	}
	add := func(tt *ui.Tester) {
		file(tt, "internal/auth/token_test.go")
		name := "Added line 29: \t\ttok := Token{ExpiresAt: time.Now().Add(tc.left)}"
		for range 30 {
			if tt.Click(name) == nil {
				tt.Frame()
				return
			}
			if n, ok := tt.Access("Restore this checkpoint"); ok {
				tt.Scroll(n.Bounds.X, 300, 0, 60)
			}
			tt.Frame()
		}
		log.Fatal("line 29 does not show")
	}
	seek := func(tt *ui.Tester, name string, by float32) {
		for range 60 {
			if tt.Click(name) == nil {
				tt.Frame()
				return
			}
			if n, ok := tt.Access("Conversation menu"); ok {
				tt.Scroll(n.Bounds.X, n.Bounds.Y+80, 0, by)
			}
			tt.Frame()
		}
		log.Fatal(name + " does not show")
	}
	edited := func(tt *ui.Tester) { seek(tt, "Edited internal/auth/token.go", -40) }
	two := keptNotes(
		review.Note{ID: "n1", Path: "internal/auth/token.go", Side: "new", Line: 44, Quote: "return t.ExpiresWithin(refreshSkew)", Text: "Read the skew from the settings, so that the tests can set it to zero.", By: "human"},
		review.Note{ID: "n2", Path: "internal/auth/token_test.go", Side: "new", Line: 29, Quote: "tok := Token{ExpiresAt: time.Now().Add(tc.left)}", Text: "Use a fixed clock here.", By: "human"})
	stale := keptNotes(review.Note{ID: "n1", Path: "internal/auth/token.go", Side: "new", Line: 44, Quote: "return t.Left() <= refreshSkew", Text: "Give this check a name.", By: "human"})
	var out []shot
	each := func(name string, prep func(a *phone.App, f *fixture), kept map[string]string, act func(tt *ui.Tester)) {
		for _, size := range sizes {
			out = append(out, shot{name: "review-" + name + "-" + size.name, w: size.w, h: size.h, zoom: size.zoom, prep: prep, kept: kept, act: act})
		}
	}
	each("list", func(a *phone.App, f *fixture) {
		a.OpenAgent("devbox", "web", "w1")
		r := route
		r.Kind = 6
		a.Open(r, false)
	}, nil, nil)
	each("checkpoint", checkpoint, nil, nil)
	each("restore", checkpoint, nil, func(tt *ui.Tester) { click(tt, "Restore this checkpoint") })
	each("changes", open, nil, nil)
	each("jump", open, two, func(tt *ui.Tester) {
		if _, ok := tt.Access("internal/auth/token.go"); !ok {
			click(tt, "Jump to file. This is internal/auth/token.go")
		}
	})
	each("write", checkpoint, nil, func(tt *ui.Tester) {
		add(tt)
		tt.Type("Use a fixed clock here. A slow machine can pass the limit between these two lines.")
	})
	each("keyboard", checkpoint, nil, func(tt *ui.Tester) {
		add(tt)
		low := float32(300)
		if n, ok := tt.Access("Restore this checkpoint"); ok && n.Bounds.X > 400 {
			low = 210
		}
		tt.SetInsets(24, 0, low, 0)
		tt.Frame()
		tt.Type("Use a fixed clock here.")
	})
	each("notes", open, two, nil)
	each("old-note", open, stale, nil)
	each("large-file", open, nil, func(tt *ui.Tester) { file(tt, "web/package-lock.json") })
	each("binary", open, nil, func(tt *ui.Tester) { file(tt, "web/static/lock.png") })
	each("deleted", open, nil, func(tt *ui.Tester) { file(tt, "internal/auth/legacy_clock.go") })
	each("empty", with("empty"), nil, nil)
	each("no-repo", with("norepo"), nil, nil)
	each("offline", func(a *phone.App, f *fixture) {
		f.machines[0] = offline(f.machines[0])
		open(a, f)
	}, nil, nil)
	quiet := func(a *phone.App, f *fixture) {
		f.machines[0].State.Items = nil
		f.machines[0].State.Agents[0].State = dc.AgentIdle
		a.OpenAgent("devbox", "web", "w1")
	}
	each("edit", quiet, nil, edited)
	each("from-edit", quiet, nil, func(tt *ui.Tester) {
		edited(tt)
		seek(tt, "Review in Changes", 40)
	})
	return out
}
