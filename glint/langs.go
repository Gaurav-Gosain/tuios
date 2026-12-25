package glint

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"io"
	"sync"
)

//go:generate go run gen_langs.go

type scanFunc func(l *langDef, st State, s string, toks []Token) (State, []Token)

type langDef struct {
	name    string
	aliases string
	scan    scanFunc
	nested  scanFunc
	code    *codeSpec
	shell   *shellSpec
	conf    uint8
	embed   Lang
	tmpl    *tmplSpec
	exts    string
	files   string
}

const (
	langNone Lang = iota
	langGo
	langRust
	langPython
	langJavaScript
	langTypeScript
	langJSX
	langTSX
	langBash
	langZsh
	langFish
	langJSON
	langYAML
	langTOML
	langMarkdown
	langC
	langCpp
	langObjC
	langCSharp
	langJava
	langKotlin
	langScala
	langSwift
	langDart
	langGroovy
	langD
	langGLSL
	langHLSL
	langSolidity
	langProto
	langZig
	langPHP
	langRuby
	langLua
	langPerl
	langCrystal
	langElixir
	langErlang
	langHaskell
	langElm
	langOCaml
	langFSharp
	langGleam
	langOdin
	langV
	langCue
	langJsonnet
	langKDL
	langGraphQL
	langThrift
	langJulia
	langNim
	langR
	langMatlab
	langNix
	langHCL
	langTerraform
	langRego
	langSQL
	langVerilog
	langSystemVerilog
	langVHDL
	langFortran
	langNASM
	langTcl
	langPowerShell
	langAwk
	langVHS
	langVim
	langMeson
	langCMake
	langDocker
	langMake
	langBatch
	langSed
	langClojure
	langCSS
	langSCSS
	langSass
	langNginx
	langTeX
	langTypst
	langINI
	langProperties
	langSystemd
	langDiff
	langSession
	langHTML
	langXML
	langVue
	langTempl
	langGoTmpl
	langCUDA
	langLisp
	langPureScript
	langRaku
	langMojo
	langGDScript
	langWGSL
	langPrisma
	langNu
	langWat
	langLLVM
	langPascal
	langVB
	langMermaid
	langRST
	langAsciidoc
	langSvelte
	langAstro
	langHEEx
	langERB
	langEJS
	langJinja
	langLiquid
	langHandlebars
	langAda
	langBibTeX
	langBicep
	langCapnp
	langDot
	langGitignore
	langGN
	langGoMod
	langHaxe
	langHTTP
	langJust
	langKconfig
	langLinker
	langNinja
	langPkl
	langRequirements
	langReScript
	langRON
	langScheme
	langSSHConfig
	langTableGen
	langTextproto
	langTmux
	langTurtle
	langStarlark
	langCount
)

//go:embed langs.bin.gz
var langsBinGZ []byte

var (
	langTable  [langCount]langDef
	langs      = &langTable
	pythonSpec *codeSpec
	langsOnce  sync.Once
)

var (
	langJinjaCode  = langDef{scan: scanCode}
	langLiquidCode = langDef{scan: scanCode}
	langHbsCode    = langDef{scan: scanCode}
)

const erbClose = "%>"

var svelteTmpl = tmplSpec{brace: langTypeScript, blocks: true}

var astroTmpl = tmplSpec{brace: langTSX, front: langTypeScript}

var heexTmpl = tmplSpec{
	delims: []tmplDelim{
		{open: "<%!--", close: "--%>", cls: Comment},
		{open: "<%#", close: erbClose, cls: Comment},
		{open: "<%", close: erbClose, marks: "=", lang: langElixir, cls: CommentPreproc},
	},
	brace: langElixir,
}

var erbTmpl = tmplSpec{delims: []tmplDelim{
	{open: "<%#", close: erbClose, cls: Comment},
	{open: "<%", close: erbClose, marks: "=-%", lang: langRuby, cls: CommentPreproc},
}}

var ejsTmpl = tmplSpec{delims: []tmplDelim{
	{open: "<%#", close: erbClose, cls: Comment},
	{open: "<%", close: erbClose, marks: "=-_%", lang: langJavaScript, cls: CommentPreproc},
}}

var jinjaTmpl = tmplSpec{delims: []tmplDelim{
	{open: "{#", close: "#}", cls: Comment},
	{open: "{{", close: "}}", marks: "-+", code: &langJinjaCode, cls: CommentPreproc},
	{open: "{%", close: "%}", marks: "-+", code: &langJinjaCode, cls: CommentPreproc},
	{open: "##", eol: true, cls: CommentSingle},
}}

var liquidTmpl = tmplSpec{delims: []tmplDelim{
	{open: "{% comment %}", close: "{% endcomment %}", cls: Comment},
	{open: "{%- comment -%}", close: "{%- endcomment -%}", cls: Comment},
	{open: "{{", close: "}}", marks: "-", code: &langLiquidCode, cls: Punctuation},
	{open: "{%", close: "%}", marks: "-", code: &langLiquidCode, cls: Punctuation},
}}

var hbsTmpl = tmplSpec{delims: []tmplDelim{
	{open: "{{!--", close: "--}}", cls: Comment},
	{open: "{{!", close: "}}", cls: Comment},
	{open: "{{{", close: "}}}", marks: "~", code: &langHbsCode, cls: Punctuation},
	{open: "{{", close: "}}", marks: "~", code: &langHbsCode, cls: Punctuation},
}}

func ensureLangs() {
	langsOnce.Do(initLangs)
}

type langBinReader struct {
	s string
	i int
}

func (r *langBinReader) uvarint() uint64 {
	var v uint64
	var s uint
	for {
		b := r.s[r.i]
		r.i++
		if b < 0x80 {
			return v | uint64(b)<<s
		}
		v |= uint64(b&0x7f) << s
		s += 7
	}
}

func (r *langBinReader) byte() byte {
	b := r.s[r.i]
	r.i++
	return b
}

func (r *langBinReader) str() string {
	n := int(r.uvarint())
	if n == 0 {
		return ""
	}
	v := r.s[r.i : r.i+n]
	r.i += n
	return v
}

func (r *langBinReader) strs() []string {
	n := int(r.uvarint())
	if n == 0 {
		return nil
	}
	out := make([]string, n)
	for i := range out {
		out[i] = r.str()
	}
	return out
}

func initLangs() {
	gz, err := gzip.NewReader(bytes.NewReader(langsBinGZ))
	if err != nil {
		panic(err)
	}
	raw, err := io.ReadAll(gz)
	_ = gz.Close()
	if err != nil {
		panic(err)
	}
	r := langBinReader{s: string(raw)}

	numLangs := int(r.uvarint())
	numSpecs := int(r.uvarint())
	var extra [3]int
	for i := range extra {
		extra[i] = int(r.uvarint())
	}

	specs := make([]codeSpec, numSpecs)
	for i := range specs {
		sp := &specs[i]
		sp.flags = r.uvarint()
		sp.line = r.strs()
		sp.docs = r.strs()
		sp.lineCls = Class(r.byte())
		if n := int(r.uvarint()); n > 0 {
			sp.block = make([]blockPair, n)
			for j := range sp.block {
				sp.block[j] = blockPair{
					open:  r.str(),
					close: r.str(),
					nest:  r.byte() != 0,
					cls:   Class(r.byte()),
				}
			}
		}
		if n := int(r.uvarint()); n > 0 {
			sp.strs = make([]strKind, n)
			for j := range sp.strs {
				sp.strs[j] = strKind{
					open:  r.str(),
					close: r.str(),
					cls:   Class(r.byte()),
					flags: r.byte(),
				}
			}
		}
		sp.prefixes = r.str()
		if n := int(r.uvarint()); n > 0 {
			sp.kw = make([]kwGroup, n)
			for j := range sp.kw {
				sp.kw[j] = kwGroup{
					c:     Class(r.byte()),
					words: r.str(),
					role:  r.byte(),
				}
			}
		}
		sp.ci = r.byte() != 0
		sp.extra = r.str()
		sp.startX = r.str()
		sp.ops = r.str()
		sp.punct = r.str()
		sp.lineStr = r.str()
		sp.memberKw = r.str()
		if n := int(r.uvarint()); n > 0 {
			sp.sigils = make([]sigil, n)
			for j := range sp.sigils {
				b := r.byte()
				c := Class(r.byte())
				fl := r.byte()
				sp.sigils[j] = sigil{
					b:     b,
					cls:   c,
					first: fl&1 != 0,
					loose: fl&2 != 0,
				}
			}
		}
		sp.firstCls = Class(r.byte())
		sp.nameCls = Class(r.byte())
	}

	scans := [...]scanFunc{
		nil,
		scanCode,
		scanShell,
		scanConf,
		scanMarkdown,
		scanDiff,
		scanSession,
		scanMarkup,
		scanTmpl,
		scanRST,
		scanAsciidoc,
	}
	shells := [...]*shellSpec{nil, &bashSpec, &fishSpec}
	tmpls := [...]*tmplSpec{
		nil,
		&svelteTmpl,
		&astroTmpl,
		&heexTmpl,
		&erbTmpl,
		&ejsTmpl,
		&jinjaTmpl,
		&liquidTmpl,
		&hbsTmpl,
	}

	for i := 0; i < numLangs; i++ {
		l := &langTable[i]
		l.name = r.str()
		l.aliases = r.str()
		l.exts = r.str()
		l.files = r.str()
		l.scan = scans[r.byte()]
		if r.byte() == 1 {
			l.nested = scanMarkdownNested
		}
		l.shell = shells[r.byte()]
		l.conf = r.byte()
		l.embed = Lang(r.byte())
		l.tmpl = tmpls[r.byte()]
		if codeIdx := int(r.uvarint()); codeIdx > 0 {
			l.code = &specs[codeIdx-1]
		}
	}

	langJinjaCode.code = &specs[extra[0]-1]
	langLiquidCode.code = &specs[extra[1]-1]
	langHbsCode.code = &specs[extra[2]-1]
	pythonSpec = langTable[langPython].code

	for _, t := range tmpls[1:] {
		t.init()
	}
}
