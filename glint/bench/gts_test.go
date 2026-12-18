package bench

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/alecthomas/chroma/v2"
	"tuios.dev/glint"
)

var refExt = func() string {
	if os.Getenv("REF") == "gts" {
		return ".gts.ref"
	}
	return ".ref"
}()

func refName(name string) string {
	if refExt == ".ref" {
		return name
	}
	return gtsName(name)
}

func gtsName(name string) string {
	name = strings.TrimSuffix(name, ".elm")
	switch name {
	case "field", "variable.member":
		return "property"
	case "parameter", "identifier.parameter":
		return "variable.parameter"
	case "method.call":
		return "function.method"
	case "text.title":
		return "markup.heading"
	case "text.literal":
		return "markup.raw"
	case "delimiter":
		return "punctuation.delimiter"
	case "escape":
		return "string.escape"
	case "regexp":
		return "string.regexp"
	case "storage.type", "union":
		return "keyword"
	case "local.function":
		return "function"
	}
	return name
}

const (
	sPlain = '_'
	sKw    = 'K'
	sType  = 'T'
	sFunc  = 'F'
	sStr   = 'S'
	sEsc   = 'E'
	sNum   = 'N'
	sConst = 'C'
	sBool  = 'B'
	sKey   = 'Y'
	sTag   = 'G'
	sCmt   = 'M'
	sDoc   = 'D'
	sOp    = 'O'
	sPunct = 'U'
)

func strictCapture(name string) byte {
	name = strings.TrimSuffix(name, ".elm")
	has := func(p string) bool { return name == p || strings.HasPrefix(name, p+".") }
	switch {
	case name == "comment.documentation" || name == "comment.doc" || name == "string.documentation":
		return sDoc
	case has("comment"):
		return sCmt
	case has("keyword") || name == "conditional" || name == "repeat" || name == "include" ||
		name == "exception" || name == "storage.type" || name == "preproc" || name == "define":
		return sKw
	case has("type") || name == "union":
		return sType
	case has("function") || has("method") || name == "constructor" || name == "local.function":
		return sFunc
	case name == "string.escape" || name == "escape":
		return sEsc
	case name == "string.special.key":
		return sKey
	case has("string") || has("character") || name == "regexp":
		return sStr
	case name == "boolean":
		return sBool
	case has("number") || name == "float":
		return sNum
	case has("constant"):
		return sConst
	case name == "property" || name == "field" || name == "variable.member" || name == "attribute" || name == "tag.attribute":
		return sKey
	case has("tag"):
		return sTag
	case name == "operator":
		return sOp
	case has("punctuation") || name == "delimiter":
		return sPunct
	}
	return sPlain
}

func strictGlint(c glint.Class) byte {
	switch {
	case c == glint.StringDoc:
		return sDoc
	case c.Category() == glint.Comment && c != glint.CommentPreproc && c != glint.CommentPreprocFile:
		if c == glint.CommentSpecial {
			return sDoc
		}
		return sCmt
	case c == glint.CommentPreproc || c == glint.CommentPreprocFile:
		return sKw
	case c == glint.KeywordType || c == glint.NameClass || c == glint.NameException:
		return sType
	case c == glint.KeywordConstant:
		return sBool
	case c.Category() == glint.Keyword || c == glint.OperatorWord:
		return sKw
	case c == glint.NameFunction || c == glint.NameFunctionMagic || c == glint.NameBuiltin:
		return sFunc
	case c == glint.NameConstant:
		return sConst
	case c == glint.NameTag:
		return sTag
	case c == glint.NameAttribute || c == glint.NameProperty:
		return sKey
	case c == glint.StringEscape:
		return sEsc
	case c.Category() == glint.String || c == glint.Literal || c == glint.LiteralDate:
		return sStr
	case c.Category() == glint.Number:
		return sNum
	case c == glint.Operator:
		return sOp
	case c == glint.Punctuation:
		return sPunct
	}
	return sPlain
}

func strictChroma(t chroma.TokenType) byte {
	switch {
	case t == chroma.LiteralStringDoc || t == chroma.CommentSpecial:
		return sDoc
	case t == chroma.CommentPreproc || t == chroma.CommentPreprocFile:
		return sKw
	case t.InCategory(chroma.Comment):
		return sCmt
	case t == chroma.KeywordType || t == chroma.NameClass || t == chroma.NameException:
		return sType
	case t == chroma.KeywordConstant:
		return sBool
	case t.InCategory(chroma.Keyword) || t == chroma.OperatorWord:
		return sKw
	case t == chroma.NameFunction || t == chroma.NameFunctionMagic || t == chroma.NameBuiltin:
		return sFunc
	case t == chroma.NameConstant:
		return sConst
	case t == chroma.NameTag:
		return sTag
	case t == chroma.NameAttribute || t == chroma.NameProperty:
		return sKey
	case t == chroma.LiteralStringEscape:
		return sEsc
	case t.InSubCategory(chroma.LiteralString) || t == chroma.Literal || t == chroma.LiteralDate:
		return sStr
	case t.InSubCategory(chroma.LiteralNumber):
		return sNum
	case t == chroma.Operator:
		return sOp
	case t == chroma.Punctuation:
		return sPunct
	}
	return sPlain
}

func strictRef(path string, lines []string) [][]byte {
	data, err := os.ReadFile(path)
	if err != nil || strings.HasPrefix(string(data), "ERROR") {
		return nil
	}
	ref := plainGrid(lines)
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
		c := strictCapture(f[3])
		for j := s; j < e && j < len(ref[r]); j++ {
			ref[r][j] = c
		}
	}
	return ref
}

func glintStrictGrid(f file) [][]byte {
	g := plainGrid(f.lines)
	l := glint.Detect(f.path, f.lines[0])
	var st glint.State
	var toks []glint.Token
	for i, line := range f.lines {
		st, toks = l.Line(st, line, toks[:0])
		for start, t := range glint.Spans(toks) {
			c := strictGlint(t.Class())
			for j := start; j < t.End(); j++ {
				g[i][j] = c
			}
		}
	}
	return g
}

func strictScore(f file, ref, g [][]byte) (agreeN, total int) {
	for i, row := range ref {
		for j, r := range row {
			if c := f.lines[i][j]; c == ' ' || c == '\t' {
				continue
			}
			total++
			if r == g[i][j] {
				agreeN++
			}
		}
	}
	return
}

// TestSplit scores glint against gotreesitter's reference (FILE.gts.ref)
// and splits the bytes it loses per language into four parts:
//
//   - unknown: files in a language glint does not know, scored as plain text;
//   - mapping: bytes the strict check fails and the default check passes;
//   - refdiff: bytes both checks fail where glint agrees with the
//     nvim-treesitter reference (FILE.ref), so the two references differ;
//   - errors: bytes that fail every check.
//
// It also prints the strict score of glint, chroma and crayon (with the
// crayon tag), to compare with a table that scores each engine on its own
// classes. Set CONFUSE=N to print the N most common capture and class pairs
// among the error bytes of each language.
func TestSplit(t *testing.T) {
	files := loadFiles(t)
	type acc struct{ n, strict, chromaS, crayonS, unknown, mapping, refdiff, errs, files, unkFiles int }
	per := map[string]*acc{}
	conf := map[string]map[string]int{}
	topN, _ := strconv.Atoi(os.Getenv("CONFUSE"))
	oppN, _ := strconv.Atoi(os.Getenv("OPP"))
	opp := map[string]map[string]int{}
	for _, f := range files {
		gpath := f.path + ".gts.ref"
		sref := strictRef(gpath, f.lines)
		gref := loadRefWith(gpath, f.lines, gtsName)
		if sref == nil || gref == nil {
			continue
		}
		nref := loadRefWith(f.path+".ref", f.lines, func(s string) string { return s })
		a := per[f.lang]
		if a == nil {
			a = &acc{}
			per[f.lang] = a
		}
		a.files++
		known := glint.Detect(f.path, f.lines[0]) != 0
		if !known {
			a.unkFiles++
		}
		gg := glintGrid(f)
		gs := glintStrictGrid(f)
		cs := chromaStrictGrid(f)
		var ks [][]byte
		if crayonStrictGrid != nil {
			ks = crayonStrictGrid(f)
		}
		caps := captureNames(gpath, f.lines)
		classes := glintClasses(f)
		for i, row := range sref {
			for j, r := range row {
				if c := f.lines[i][j]; c == ' ' || c == '\t' {
					continue
				}
				a.n++
				if cs[i][j] == r {
					a.chromaS++
				}
				if ks != nil && ks[i][j] == r {
					a.crayonS++
				}
				switch {
				case gs[i][j] == r:
					a.strict++
				case !known:
					a.unknown++
				case agree(gref[i][j], gg[i][j]):
					a.mapping++
				case nref != nil && agree(nref[i][j], gg[i][j]):
					a.refdiff++
				default:
					a.errs++
				}
				if oppN > 0 && known && gs[i][j] != r {
					key := caps[i][j] + " " + cssName(classes[i][j])
					fix := "conflict"
					if nref == nil {
						fix = "fixable"
					} else {
						for x := glint.Class(0); x < 90; x++ {
							if strictGlint(x) == r && agree(nref[i][j], glintCoarse(x)) {
								fix = "fixable"
								break
							}
						}
					}
					m := opp[f.lang+" "+fix]
					if m == nil {
						m = map[string]int{}
						opp[f.lang+" "+fix] = m
					}
					m[key]++
					if topN > 0 {
						m := conf[f.lang]
						if m == nil {
							m = map[string]int{}
							conf[f.lang] = m
						}
						m[caps[i][j]+" -> "+cssName(classes[i][j])]++
					}
				}
			}
		}
	}
	var names []string
	for k := range per {
		names = append(names, k)
	}
	sort.Strings(names)
	var b strings.Builder
	fmt.Fprintf(&b, "\n%-14s %8s %7s %7s %7s | %7s %7s %7s %7s\n", "lang", "bytes", "strict", "chromaS", "crayonS", "unknown", "mapping", "refdiff", "errors")
	var T acc
	row := func(k string, a *acc) {
		fmt.Fprintf(&b, "%-14s %8d %6.1f%% %6.1f%% %6.1f%% | %6.1f%% %6.1f%% %6.1f%% %6.1f%%\n", k, a.n,
			pct(a.strict, a.n), pct(a.chromaS, a.n), pct(a.crayonS, a.n),
			pct(a.unknown, a.n), pct(a.mapping, a.n), pct(a.refdiff, a.n), pct(a.errs, a.n))
	}
	for _, k := range names {
		a := per[k]
		row(k, a)
		T.n += a.n
		T.strict += a.strict
		T.chromaS += a.chromaS
		T.crayonS += a.crayonS
		T.unknown += a.unknown
		T.mapping += a.mapping
		T.refdiff += a.refdiff
		T.errs += a.errs
		T.files += a.files
		T.unkFiles += a.unkFiles
	}
	row("all", &T)
	fmt.Fprintf(&b, "files %d, in a language glint does not know %d\n", T.files, T.unkFiles)
	for _, k := range names {
		m := conf[k]
		if len(m) == 0 {
			continue
		}
		type kv struct {
			k string
			v int
		}
		var l []kv
		for x, v := range m {
			l = append(l, kv{x, v})
		}
		sort.Slice(l, func(i, j int) bool { return l[i].v > l[j].v })
		fmt.Fprintf(&b, "%s:", k)
		for i := 0; i < len(l) && i < topN; i++ {
			fmt.Fprintf(&b, " [%s %d]", l[i].k, l[i].v)
		}
		b.WriteString("\n")
	}
	var okeys []string
	for k := range opp {
		okeys = append(okeys, k)
	}
	sort.Strings(okeys)
	for _, k := range okeys {
		m := opp[k]
		type kv struct {
			k string
			v int
		}
		var l []kv
		tot := 0
		for x, v := range m {
			l = append(l, kv{x, v})
			tot += v
		}
		sort.Slice(l, func(i, j int) bool { return l[i].v > l[j].v })
		fmt.Fprintf(&b, "%s %d:", k, tot)
		for i := 0; i < len(l) && i < oppN; i++ {
			fmt.Fprintf(&b, " [%s %d]", l[i].k, l[i].v)
		}
		b.WriteString("\n")
	}
	t.Log(b.String())
}

// TestGTS prints the default score of glint, chroma and crayon against
// gotreesitter's reference, as TestAccuracy does against nvim-treesitter's.
func TestGTS(t *testing.T) {
	if refExt != ".gts.ref" {
		t.Skip("set REF=gts")
	}
	TestAccuracy(t)
}

func loadRefWith(path string, lines []string, norm func(string) string) [][]byte {
	data, err := os.ReadFile(path)
	if err != nil || strings.HasPrefix(string(data), "ERROR") {
		return nil
	}
	ref := plainGrid(lines)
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
		c := refClass(norm(f[3]))
		for j := s; j < e && j < len(ref[r]); j++ {
			ref[r][j] = c
		}
	}
	return ref
}

func captureNames(path string, lines []string) [][]string {
	g := make([][]string, len(lines))
	for i, l := range lines {
		g[i] = make([]string, len(l))
		for j := range g[i] {
			g[i][j] = "-"
		}
	}
	data, _ := os.ReadFile(path)
	for _, row := range strings.Split(string(data), "\n") {
		f := strings.Fields(row)
		if len(f) != 4 {
			continue
		}
		r, _ := strconv.Atoi(f[0])
		s, _ := strconv.Atoi(f[1])
		e, _ := strconv.Atoi(f[2])
		if r >= len(g) {
			continue
		}
		for j := s; j < e && j < len(g[r]); j++ {
			g[r][j] = f[3]
		}
	}
	return g
}

func cssName(c glint.Class) string {
	if s := c.CSS(); s != "" {
		return s
	}
	return "text"
}

func glintClasses(f file) [][]glint.Class {
	g := make([][]glint.Class, len(f.lines))
	l := glint.Detect(f.path, f.lines[0])
	var st glint.State
	var toks []glint.Token
	for i, line := range f.lines {
		g[i] = make([]glint.Class, len(line))
		st, toks = l.Line(st, line, toks[:0])
		for start, t := range glint.Spans(toks) {
			for j := start; j < t.End(); j++ {
				g[i][j] = t.Class()
			}
		}
	}
	return g
}

var crayonStrictGrid func(file) [][]byte

func chromaStrictGrid(f file) [][]byte {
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
		c := strictChroma(tok.Type)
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
