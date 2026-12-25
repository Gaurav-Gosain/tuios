package phonetest

import (
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/review"
)

// Repo stands in for the changes in the folder of an agent.
type Repo struct {
	mu    sync.Mutex
	files []review.File
	err   error
	asked [][]string
}

// Set changes the files that the next read gives.
func (r *Repo) Set(files ...review.File) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.files, r.err = files, nil
}

// Fail makes the next reads fail.
func (r *Repo) Fail(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.err = err
}

// Asked is the paths of each read. A read of all files has none.
func (r *Repo) Asked() [][]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.asked)
}

// AddChanges makes b answer for the changes of its agents with files.
func (b *Backend) AddChanges(files ...review.File) *Repo {
	r := &Repo{files: files}
	answer := func(base string) func(string, map[string]any) (any, error) {
		return func(_ string, p map[string]any) (any, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			paths, _ := p["paths"].([]string)
			r.asked = append(r.asked, paths)
			if r.err != nil {
				return nil, r.err
			}
			files := r.files
			if len(paths) > 0 {
				files = nil
				for _, f := range r.files {
					if f.Path == paths[0] {
						if f.Truncated && f.Added < 100 {
							f.Hunks, f.Truncated = Added(f.Path, 1, f.Added).Hunks, false
						}
						files = append(files, f)
					}
				}
			}
			return map[string]any{"base": base, "files": files}, nil
		}
	}
	if b.On == nil {
		b.On = map[string]func(string, map[string]any) (any, error){}
	}
	b.On["review-diff"], b.On["checkpoint-diff"] = answer("main"), answer("checkpoint 3")
	b.On["list-checkpoints"] = func(string, map[string]any) (any, error) {
		return map[string]any{"checkpoints": []map[string]any{
			{"n": 1, "kind": "turn", "label": "Read the token code", "turn": 1, "at": Now.UnixNano() - 16*60e9},
			{"n": 2, "kind": "turn", "label": "Refresh tokens inside the skew", "turn": 2, "at": Now.UnixNano() - 12*60e9},
			{"n": 3, "kind": "turn", "turn": 3, "at": Now.UnixNano() - 5*60e9},
		}}, nil
	}
	return r
}

// AddedText is the text of the added line n of path.
func AddedText(path string, n int) string {
	if n == 20 {
		return strings.Repeat("a long line that wraps ", 8) + path
	}
	return fmt.Sprintf("text %d of %s", n, path)
}

// Added is a file with the added lines from and to, and those between.
func Added(path string, from, to int) review.File {
	h := review.Hunk{Header: fmt.Sprintf("@@ -%d,0 +%d,%d @@", from, from, to-from+1), OldStart: from, NewStart: from, NewLines: to - from + 1}
	for n := from; n <= to; n++ {
		h.Lines = append(h.Lines, review.Line{Op: review.OpAdd, New: n, Text: AddedText(path, n)})
	}
	return review.File{Path: path, Status: "M", Added: to - from + 1, Hunks: []review.Hunk{h}}
}

func changed(path, status, diff string) review.File {
	f := review.File{Path: path, Status: status, Hunks: []review.Hunk{}}
	was, is := 0, 0
	for line := range strings.SplitSeq(strings.Trim(diff, "\n"), "\n") {
		if strings.HasPrefix(line, "@@") {
			h := review.Hunk{Header: line}
			var err error
			if h.OldStart, h.OldLines, h.NewStart, h.NewLines, err = review.ParseHunkHeader(line); err != nil {
				panic(err)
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

// Changes are the changes of an agent of the frames: files of each kind.
func Changes() []review.File {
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

