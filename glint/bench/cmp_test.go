package bench

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/alecthomas/chroma/v2"
	chromalexers "github.com/alecthomas/chroma/v2/lexers"
	"samouly.fun/twig/crayon"
	"tuios.dev/glint"
)

var corpus = func() string {
	if c := os.Getenv("CORPUS"); c != "" {
		return c
	}
	return "corpus/real"
}()

type file struct {
	lang, path string
	lines      []string
	ref        [][]byte // coarse class per byte, 0 where not scored
}

// Coarse classes: what a reader tells apart on screen.
const (
	cPlain = '_'
	cKw    = 'K'
	cType  = 'T'
	cFunc  = 'F'
	cBuilt = 'B'
	cStr   = 'S'
	cNum   = 'N'
	cCmt   = 'C'
	cOp    = 'O'
	cTag   = 'G'
	cAttr  = 'A'
	cPre   = 'P'
	cHead  = 'H'
)

func loadFiles(tb testing.TB) []file {
	var out []file
	dirs, _ := os.ReadDir(corpus)
	only := os.Getenv("LANGS")
	for _, d := range dirs {
		if only != "" && !strings.Contains(" "+only+" ", " "+d.Name()+" ") {
			continue
		}
		ents, _ := os.ReadDir(filepath.Join(corpus, d.Name()))
		for _, e := range ents {
			n := e.Name()
			if strings.HasSuffix(n, ".ref") || n == "SOURCES" {
				continue
			}
			p := filepath.Join(corpus, d.Name(), n)
			data, err := os.ReadFile(p)
			if err != nil {
				tb.Fatal(err)
			}
			src := strings.ReplaceAll(string(data), "\r\n", "\n")
			src = strings.TrimSuffix(src, "\n")
			f := file{lang: d.Name(), path: p, lines: strings.Split(src, "\n")}
			f.ref = loadRef(p+".ref", f.lines)
			out = append(out, f)
		}
	}
	return out
}

func loadRef(path string, lines []string) [][]byte {
	data, err := os.ReadFile(path)
	if err != nil || strings.HasPrefix(string(data), "ERROR") {
		return nil
	}
	ref := make([][]byte, len(lines))
	for i, l := range lines {
		ref[i] = make([]byte, len(l))
		for j := range ref[i] {
			ref[i][j] = cPlain
		}
	}
	for _, row := range strings.Split(string(data), "\n") {
		f := strings.Fields(row)
		if len(f) != 4 {
			continue
		}
		r, _ := strconv.Atoi(f[0])
		s, _ := strconv.Atoi(f[1])
		e, _ := strconv.Atoi(f[2])
		if r >= len(ref) {
			continue
		}
		c := refClass(f[3])
		for j := s; j < e && j < len(ref[r]); j++ {
			ref[r][j] = c
		}
	}
	return ref
}

// refClass maps a tree-sitter capture to a coarse class. Lower case marks
// a lenient class: 'p' property, 'k' keyword or operator, 'i' keyword or
// preproc, 'c' type or function, 'v' builtin variable, 'u' url, 'm' macro
// constant, 'y' keyword or type.
func refClass(name string) byte {
	switch {
	case strings.HasPrefix(name, "keyword.directive"), name == "preproc", name == "define":
		return cPre
	case name == "keyword.import":
		return 'i'
	case name == "keyword.operator":
		return 'k'
	case name == "keyword.type":
		return 'y'
	case strings.HasPrefix(name, "keyword"), name == "conditional", name == "repeat", name == "include", name == "exception":
		return cKw
	case name == "constructor":
		return 'c'
	case strings.HasPrefix(name, "type"):
		return cType
	case strings.HasPrefix(name, "function"), strings.HasPrefix(name, "method"):
		return cFunc
	case strings.HasPrefix(name, "attribute"):
		return cPre
	case name == "string.special.url", name == "markup.link.url":
		return 'u'
	case strings.HasPrefix(name, "string"), strings.HasPrefix(name, "character"), strings.HasPrefix(name, "markup.raw"):
		return cStr
	case name == "constant.macro":
		return 'm'
	case strings.HasPrefix(name, "number"), name == "boolean", name == "float", strings.HasPrefix(name, "constant"):
		return cNum
	case strings.HasPrefix(name, "comment"):
		return cCmt
	case name == "operator", strings.HasPrefix(name, "punctuation"):
		return cOp
	case name == "tag.attribute":
		return cAttr
	case name == "tag.delimiter":
		return cOp
	case strings.HasPrefix(name, "tag"):
		return cTag
	case name == "property":
		return 'p'
	case name == "variable.builtin":
		return 'v'
	case strings.HasPrefix(name, "markup.heading"):
		return cHead
	case strings.HasPrefix(name, "markup.link"):
		return cTag
	case strings.HasPrefix(name, "markup.list"):
		return cKw
	}
	return cPlain
}

func agree(ref, got byte) bool {
	if ref == got {
		return true
	}
	switch ref {
	case 'p':
		return got == cAttr || got == cTag || got == cPlain
	case 'k':
		return got == cKw || got == cOp
	case 'i':
		return got == cKw || got == cPre
	case 'c':
		return got == cType || got == cFunc
	case 'v':
		return got == cKw || got == cBuilt
	case 'u':
		return got == cAttr || got == cStr
	case 'm':
		return got == cNum || got == cPre
	case 'y':
		return got == cKw || got == cType
	case cFunc, cType:
		return got == cBuilt
	}
	return false
}

func glintCoarse(c glint.Class) byte {
	switch {
	case c == glint.CommentPreproc || c == glint.CommentPreprocFile:
		return cPre
	case c.Category() == glint.Comment:
		return cCmt
	case c == glint.KeywordType:
		return cType
	case c == glint.KeywordConstant:
		return cNum
	case c.Category() == glint.Keyword:
		return cKw
	case c == glint.NameFunction || c == glint.NameFunctionMagic:
		return cFunc
	case c == glint.NameBuiltin || c == glint.NameBuiltinPseudo:
		return cBuilt
	case c == glint.NameClass || c == glint.NameException:
		return cType
	case c == glint.NameConstant:
		return cNum
	case c == glint.NameDecorator:
		return cPre
	case c == glint.NameTag:
		return cTag
	case c == glint.NameAttribute || c == glint.NameProperty:
		return cAttr
	case c.Category() == glint.String:
		return cStr
	case c.Category() == glint.Number:
		return cNum
	case c == glint.Literal || c == glint.LiteralDate:
		return cStr
	case c.Category() == glint.Operator || c == glint.Punctuation:
		return cOp
	case c == glint.GenericHeading || c == glint.GenericSubheading:
		return cHead
	}
	return cPlain
}

func chromaCoarse(t chroma.TokenType) byte {
	switch {
	case t == chroma.CommentPreproc || t == chroma.CommentPreprocFile:
		return cPre
	case t.InCategory(chroma.Comment):
		return cCmt
	case t == chroma.KeywordType:
		return cType
	case t == chroma.KeywordConstant:
		return cNum
	case t.InCategory(chroma.Keyword):
		return cKw
	case t == chroma.NameFunction || t == chroma.NameFunctionMagic:
		return cFunc
	case t == chroma.NameBuiltin || t == chroma.NameBuiltinPseudo:
		return cBuilt
	case t == chroma.NameClass || t == chroma.NameException:
		return cType
	case t == chroma.NameConstant:
		return cNum
	case t == chroma.NameDecorator:
		return cPre
	case t == chroma.NameTag:
		return cTag
	case t == chroma.NameAttribute || t == chroma.NameProperty:
		return cAttr
	case t.InSubCategory(chroma.LiteralString):
		return cStr
	case t.InSubCategory(chroma.LiteralNumber):
		return cNum
	case t == chroma.Literal || t == chroma.LiteralDate:
		return cStr
	case t.InCategory(chroma.Operator):
		return cOp
	case t == chroma.Punctuation:
		return cOp
	case t == chroma.GenericHeading || t == chroma.GenericSubheading:
		return cHead
	}
	return cPlain
}

func crayonCoarse(c crayon.Class) byte {
	switch c {
	case crayon.Keyword:
		return cKw
	case crayon.Type:
		return cType
	case crayon.Function:
		return cFunc
	case crayon.String, crayon.Escape:
		return cStr
	case crayon.Number, crayon.Constant, crayon.Boolean:
		return cNum
	case crayon.Key:
		return cAttr
	case crayon.Tag:
		return cTag
	case crayon.Comment, crayon.Doc:
		return cCmt
	case crayon.Operator, crayon.Punct:
		return cOp
	}
	return cPlain
}

func plainGrid(lines []string) [][]byte {
	g := make([][]byte, len(lines))
	for i, l := range lines {
		g[i] = make([]byte, len(l))
		for j := range g[i] {
			g[i][j] = cPlain
		}
	}
	return g
}

func glintGrid(f file) [][]byte {
	g := plainGrid(f.lines)
	l := glint.Detect(f.path, f.lines[0])
	var st glint.State
	var toks []glint.Token
	for i, line := range f.lines {
		st, toks = l.Line(st, line, toks[:0])
		for start, t := range glint.Spans(toks) {
			c := glintCoarse(t.Class())
			for j := start; j < t.End(); j++ {
				g[i][j] = c
			}
		}
	}
	return g
}

func chromaLexer(f file) chroma.Lexer {
	l := chromalexers.Match(filepath.Base(f.path))
	if l == nil {
		l = chromalexers.Analyse(strings.Join(f.lines, "\n"))
	}
	if l == nil {
		return nil
	}
	return chroma.Coalesce(l)
}

func chromaGrid(f file) [][]byte {
	g := plainGrid(f.lines)
	l := chromaLexer(f)
	if l == nil {
		return g
	}
	it, err := l.Tokenise(nil, strings.Join(f.lines, "\n")+"\n")
	if err != nil {
		return g
	}
	line, off := 0, 0
	for tok := it(); tok != chroma.EOF; tok = it() {
		v := tok.Value
		c := chromaCoarse(tok.Type)
		for v != "" && line < len(f.lines) {
			piece, rest, nl := strings.Cut(v, "\n")
			for j := 0; j < len(piece) && off+j < len(g[line]); j++ {
				g[line][off+j] = c
			}
			off += len(piece)
			if !nl {
				break
			}
			line, off, v = line+1, 0, rest
		}
	}
	return g
}

func crayonGrid(f file) [][]byte {
	g := plainGrid(f.lines)
	l := crayon.Detect(f.path, f.lines[0])
	if l == nil {
		return g
	}
	s := crayon.NewScanner(l)
	var spans []crayon.Span
	for i, line := range f.lines {
		spans = s.ScanLine(spans[:0], line)
		for _, sp := range spans {
			c := crayonCoarse(sp.Class)
			for j := int(sp.Start); j < int(sp.End) && j < len(g[i]); j++ {
				g[i][j] = c
			}
		}
	}
	return g
}

func score(f file, g [][]byte) (agreeN, total int) {
	for i, row := range f.ref {
		line := f.lines[i]
		for j, r := range row {
			if line[j] == ' ' || line[j] == '\t' {
				continue
			}
			total++
			if agree(r, g[i][j]) {
				agreeN++
			}
		}
	}
	return
}

func TestAccuracy(t *testing.T) {
	files := loadFiles(t)
	type acc struct{ g, c, k, n int }
	per := map[string]*acc{}
	for _, f := range files {
		if f.ref == nil {
			continue
		}
		a := per[f.lang]
		if a == nil {
			a = &acc{}
			per[f.lang] = a
		}
		gg, n := score(f, glintGrid(f))
		cc, _ := score(f, chromaGrid(f))
		kk, _ := score(f, crayonGrid(f))
		a.g += gg
		a.c += cc
		a.k += kk
		a.n += n
		if os.Getenv("PERFILE") != "" {
			t.Logf("%-40s glint %5.1f chroma %5.1f crayon %5.1f", f.path, pct(gg, n), pct(cc, n), pct(kk, n))
		}
	}
	var names []string
	for k := range per {
		names = append(names, k)
	}
	sort.Strings(names)
	var b strings.Builder
	fmt.Fprintf(&b, "\n%-12s %8s %8s %8s %8s\n", "lang", "bytes", "glint", "chroma", "crayon")
	var tg, tc, tk, tn int
	for _, n := range names {
		a := per[n]
		fmt.Fprintf(&b, "%-12s %8d %7.1f%% %7.1f%% %7.1f%%\n", n, a.n, pct(a.g, a.n), pct(a.c, a.n), pct(a.k, a.n))
		tg += a.g
		tc += a.c
		tk += a.k
		tn += a.n
	}
	fmt.Fprintf(&b, "%-12s %8d %7.1f%% %7.1f%% %7.1f%%\n", "all", tn, pct(tg, tn), pct(tc, tn), pct(tk, tn))
	t.Log(b.String())
}

func pct(a, n int) float64 {
	if n == 0 {
		return 0
	}
	return 100 * float64(a) / float64(n)
}

// TestDiff prints the bytes of FILE where glint disagrees with the
// reference.
func TestDiff(t *testing.T) {
	path := os.Getenv("FILE")
	if path == "" {
		t.Skip()
	}
	for _, f := range loadFiles(t) {
		if !strings.HasSuffix(f.path, path) {
			continue
		}
		g := glintGrid(f)
		var b strings.Builder
		for i, row := range f.ref {
			bad := false
			for j, r := range row {
				if f.lines[i][j] != ' ' && f.lines[i][j] != '\t' && !agree(r, g[i][j]) {
					bad = true
				}
			}
			if bad {
				fmt.Fprintf(&b, "%4d %s\n     %s\n     %s\n", i+1, f.lines[i], string(row), string(g[i]))
			}
		}
		t.Log("\n" + b.String())
	}
}

func BenchmarkEngines(b *testing.B) {
	files := loadFiles(b)
	byLang := map[string][]file{}
	for _, f := range files {
		byLang[f.lang] = append(byLang[f.lang], f)
	}
	var names []string
	for k := range byLang {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, n := range names {
		fs := byLang[n]
		lines, bytes := 0, 0
		for _, f := range fs {
			lines += len(f.lines)
			for _, l := range f.lines {
				bytes += len(l) + 1
			}
		}
		b.Run(n+"/glint", func(b *testing.B) {
			b.SetBytes(int64(bytes))
			b.ReportAllocs()
			toks := make([]glint.Token, 0, 256)
			langs := make([]glint.Lang, len(fs))
			for i, f := range fs {
				langs[i] = glint.Detect(f.path, f.lines[0])
			}
			for b.Loop() {
				for i, f := range fs {
					var st glint.State
					for _, line := range f.lines {
						st, toks = langs[i].Line(st, line, toks[:0])
					}
				}
			}
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(lines), "ns/line")
		})
		b.Run(n+"/crayon", func(b *testing.B) {
			b.SetBytes(int64(bytes))
			b.ReportAllocs()
			buf := make([]crayon.Span, 0, 256)
			ls := make([]*crayon.Language, len(fs))
			for i, f := range fs {
				ls[i] = crayon.Detect(f.path, f.lines[0])
			}
			for b.Loop() {
				for i, f := range fs {
					s := crayon.NewScanner(ls[i])
					for _, line := range f.lines {
						buf = s.ScanLine(buf[:0], line)
					}
				}
			}
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(lines), "ns/line")
		})
		b.Run(n+"/chroma", func(b *testing.B) {
			b.SetBytes(int64(bytes))
			b.ReportAllocs()
			texts := make([]string, len(fs))
			lx := make([]chroma.Lexer, len(fs))
			for i, f := range fs {
				texts[i] = strings.Join(f.lines, "\n") + "\n"
				lx[i] = chromaLexer(f)
			}
			for b.Loop() {
				for i := range fs {
					if lx[i] == nil {
						continue
					}
					it, _ := lx[i].Tokenise(nil, texts[i])
					for tok := it(); tok != chroma.EOF; tok = it() {
					}
				}
			}
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(lines), "ns/line")
		})
	}
}
