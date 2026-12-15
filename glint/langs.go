package glint

type scanFunc func(l *langDef, st State, s string, toks []Token) (State, []Token)

// langDef is one language: its name, its aliases, its scanner and the
// scanner's data.
type langDef struct {
	name    string
	aliases string
	scan    scanFunc
	nested  scanFunc // scan inside another language's region; scan if nil
	code    *codeSpec
	shell   *shellSpec
	conf    uint8 // the config format, for scanConf
	embed   Lang  // the language a markup scanner embeds
}

// The languages, in the order of the langs table.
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
	langCount
)

var langs [langCount]langDef

func init() {
	langs = [langCount]langDef{
		langNone:          {name: "text"},
		langGo:            {name: "go", aliases: "golang", scan: scanCode, code: &goSpec},
		langRust:          {name: "rust", aliases: "rs", scan: scanCode, code: &rustSpec},
		langPython:        {name: "python", aliases: "py py3 python3 python2 py2 sage gyp bazel starlark bzl", scan: scanCode, code: &pythonSpec},
		langJavaScript:    {name: "javascript", aliases: "js mjs cjs node", scan: scanCode, code: &jsSpec},
		langTypeScript:    {name: "typescript", aliases: "ts mts cts", scan: scanCode, code: &tsSpec},
		langJSX:           {name: "jsx", aliases: "react", scan: scanCode, code: &jsxSpec},
		langTSX:           {name: "tsx", scan: scanCode, code: &tsxSpec},
		langBash:          {name: "bash", aliases: "sh shell ksh shellscript", scan: scanShell, shell: &bashSpec},
		langZsh:           {name: "zsh", scan: scanShell, shell: &bashSpec},
		langFish:          {name: "fish", scan: scanShell, shell: &fishSpec},
		langJSON:          {name: "json", aliases: "jsonc json5 jsonl ndjson", scan: scanConf, conf: confJSON},
		langYAML:          {name: "yaml", aliases: "yml", scan: scanConf, conf: confYAML},
		langTOML:          {name: "toml", scan: scanConf, conf: confTOML},
		langMarkdown:      {name: "markdown", aliases: "md mkd mdx", scan: scanMarkdown, nested: scanMarkdownNested},
		langC:             {name: "c", aliases: "h", scan: scanCode, code: &cSpec},
		langCpp:           {name: "cpp", aliases: "c++ cxx cc hpp hxx hh h++ ino", scan: scanCode, code: &cppSpec},
		langObjC:          {name: "objective-c", aliases: "objc objectivec m mm", scan: scanCode, code: &objcSpec},
		langCSharp:        {name: "csharp", aliases: "c# cs", scan: scanCode, code: &csSpec},
		langJava:          {name: "java", scan: scanCode, code: &javaSpec},
		langKotlin:        {name: "kotlin", aliases: "kt kts", scan: scanCode, code: &kotlinSpec},
		langScala:         {name: "scala", aliases: "sc sbt", scan: scanCode, code: &scalaSpec},
		langSwift:         {name: "swift", scan: scanCode, code: &swiftSpec},
		langDart:          {name: "dart", scan: scanCode, code: &dartSpec},
		langGroovy:        {name: "groovy", aliases: "gradle gvy", scan: scanCode, code: &groovySpec},
		langD:             {name: "d", scan: scanCode, code: &dSpec},
		langGLSL:          {name: "glsl", aliases: "vert frag geom comp tesc tese", scan: scanCode, code: &glslSpec},
		langHLSL:          {name: "hlsl", aliases: "fx fxh hlsli", scan: scanCode, code: &hlslSpec},
		langSolidity:      {name: "solidity", aliases: "sol", scan: scanCode, code: &soliditySpec},
		langProto:         {name: "protobuf", aliases: "proto protocol_buffer protocol-buffer", scan: scanCode, code: &protoSpec},
		langZig:           {name: "zig", scan: scanCode, code: &zigSpec},
		langPHP:           {name: "php", aliases: "php3 php4 php5 php8 phtml", scan: scanCode, code: &phpSpec},
		langRuby:          {name: "ruby", aliases: "rb duby gemspec rake", scan: scanCode, code: &rubySpec},
		langLua:           {name: "lua", aliases: "luau", scan: scanCode, code: &luaSpec},
		langPerl:          {name: "perl", aliases: "pl pm perl5", scan: scanCode, code: &perlSpec},
		langCrystal:       {name: "crystal", aliases: "cr", scan: scanCode, code: &crystalSpec},
		langElixir:        {name: "elixir", aliases: "ex exs", scan: scanCode, code: &elixirSpec},
		langErlang:        {name: "erlang", aliases: "erl hrl", scan: scanCode, code: &erlangSpec},
		langHaskell:       {name: "haskell", aliases: "hs", scan: scanCode, code: &haskellSpec},
		langElm:           {name: "elm", scan: scanCode, code: &elmSpec},
		langOCaml:         {name: "ocaml", aliases: "ml mli", scan: scanCode, code: &ocamlSpec},
		langFSharp:        {name: "fsharp", aliases: "f# fs", scan: scanCode, code: &fsharpSpec},
		langGleam:         {name: "gleam", scan: scanCode, code: &gleamSpec},
		langOdin:          {name: "odin", scan: scanCode, code: &odinSpec},
		langV:             {name: "v", aliases: "vlang", scan: scanCode, code: &vSpec},
		langCue:           {name: "cue", scan: scanCode, code: &cueSpec},
		langJsonnet:       {name: "jsonnet", aliases: "libsonnet", scan: scanCode, code: &jsonnetSpec},
		langKDL:           {name: "kdl", scan: scanCode, code: &kdlSpec},
		langGraphQL:       {name: "graphql", aliases: "gql", scan: scanCode, code: &graphqlSpec},
		langThrift:        {name: "thrift", scan: scanCode, code: &thriftSpec},
		langJulia:         {name: "julia", aliases: "jl", scan: scanCode, code: &juliaSpec},
		langNim:           {name: "nim", aliases: "nimrod", scan: scanCode, code: &nimSpec},
		langR:             {name: "r", aliases: "splus s", scan: scanCode, code: &rSpec},
		langMatlab:        {name: "matlab", aliases: "octave", scan: scanCode, code: &matlabSpec},
		langNix:           {name: "nix", aliases: "nixos", scan: scanCode, code: &nixSpec},
		langHCL:           {name: "hcl", scan: scanCode, code: &hclSpec},
		langTerraform:     {name: "terraform", aliases: "tf tofu opentofu", scan: scanCode, code: &hclSpec},
		langRego:          {name: "rego", scan: scanCode, code: &regoSpec},
		langSQL:           {name: "sql", aliases: "mysql postgresql psql sqlite plsql tsql", scan: scanCode, code: &sqlSpec},
		langVerilog:       {name: "verilog", scan: scanCode, code: &verilogSpec},
		langSystemVerilog: {name: "systemverilog", aliases: "sv", scan: scanCode, code: &svSpec},
		langVHDL:          {name: "vhdl", scan: scanCode, code: &vhdlSpec},
		langFortran:       {name: "fortran", aliases: "f90", scan: scanCode, code: &fortranSpec},
		langNASM:          {name: "nasm", aliases: "asm", scan: scanCode, code: &nasmSpec},
		langTcl:           {name: "tcl", scan: scanCode, code: &tclSpec},
		langPowerShell:    {name: "powershell", aliases: "posh ps1 pwsh", scan: scanCode, code: &powershellSpec},
		langAwk:           {name: "awk", aliases: "gawk mawk nawk", scan: scanCode, code: &awkSpec},
		langVHS:           {name: "vhs", aliases: "tape", scan: scanCode, code: &vhsSpec},
		langVim:           {name: "viml", aliases: "vim vimscript", scan: scanCode, code: &vimSpec},
		langMeson:         {name: "meson", scan: scanCode, code: &mesonSpec},
		langCMake:         {name: "cmake", scan: scanCode, code: &cmakeSpec},
		langDocker:        {name: "docker", aliases: "dockerfile containerfile", scan: scanCode, code: &dockerSpec},
		langMake:          {name: "makefile", aliases: "make mf bsdmake gnumake", scan: scanCode, code: &makeSpec},
		langBatch:         {name: "batchfile", aliases: "bat cmd batch dosbatch winbatch", scan: scanCode, code: &batchSpec},
		langSed:           {name: "sed", aliases: "gsed ssed", scan: scanCode, code: &sedSpec},
		langClojure:       {name: "clojure", aliases: "clj cljs cljc edn", scan: scanCode, code: &clojureSpec},
		langCSS:           {name: "css", scan: scanCode, code: &cssSpec},
		langSCSS:          {name: "scss", scan: scanCode, code: &scssSpec},
		langSass:          {name: "sass", scan: scanCode, code: &scssSpec},
		langNginx:         {name: "nginx", aliases: "nginx_configuration_file nginxconf", scan: scanCode, code: &nginxSpec},
		langTeX:           {name: "tex", aliases: "latex", scan: scanCode, code: &texSpec},
		langTypst:         {name: "typst", aliases: "typ", scan: scanCode, code: &typstSpec},
		langINI:           {name: "ini", aliases: "cfg dosini", scan: scanConf, conf: confINI},
		langProperties:    {name: "properties", aliases: "java-properties", scan: scanConf, conf: confProps},
		langSystemd:       {name: "systemd", aliases: "unit", scan: scanConf, conf: confINI},
		langDiff:          {name: "diff", aliases: "udiff patch", scan: scanDiff},
		langSession:       {name: "console", aliases: "bash-session shell-session sh-session", scan: scanSession},
		langHTML:          {name: "html", aliases: "htm xhtml", scan: scanMarkup, conf: mkEmbed, embed: langJavaScript},
		langXML:           {name: "xml", aliases: "svg plist xsd xsl xslt rss atom", scan: scanMarkup},
		langVue:           {name: "vue", scan: scanMarkup, conf: mkEmbed | mkInterp, embed: langTypeScript},
		langTempl:         {name: "templ", scan: scanCode, code: &templSpec},
		langGoTmpl:        {name: "go-text-template", aliases: "gotmpl go-template gotemplate tmpl", scan: scanTmpl},
	}
}

var cBlock = []blockPair{{open: "/*", close: "*/"}}
var cNestBlock = []blockPair{{open: "/*", close: "*/", nest: true}}
var slashLine = []string{"//"}
var hashLine = []string{"#"}

var goSpec = codeSpec{
	flags: fCall | fCharLit | fGoTypes,
	line:  slashLine,
	block: cBlock,
	strs: []strKind{
		{open: "\"", close: "\"", cls: StringDouble},
		{open: "`", close: "`", cls: String, flags: sRaw | sMulti},
	},
	kw: []kwGroup{
		{c: Keyword, words: "break case continue default defer else fallthrough for go goto if range return select switch"},
		{c: KeywordDeclaration, words: "chan const interface struct var"},
		{c: KeywordType, words: "map"},
		{c: KeywordDeclaration, words: "func", role: roleFunc},
		{c: KeywordDeclaration, words: "type", role: roleType},
		{c: KeywordNamespace, words: "import package"},
		{c: KeywordConstant, words: "true false iota nil", role: roleValue},
		{c: KeywordType, words: "uint uint8 uint16 uint32 uint64 int int8 int16 int32 int64 float32 float64 complex64 complex128 byte rune string bool error uintptr any comparable"},
		{c: NameBuiltin, words: "append cap clear close complex copy delete imag len make max min new panic print println real recover"},
	},
}

var rustSpec = codeSpec{
	flags:    fCall | fCharLit | fLifetime | fRustRaw | fRustAttr | fMacroBang | fCapsType | fCapsConst | fCapsCall,
	memberKw: "await",
	line:     slashLine,
	block:    cNestBlock,
	prefixes: "r b br c cr",
	strs: []strKind{
		{open: "\"", close: "\"", cls: StringDouble, flags: sMulti},
	},
	kw: []kwGroup{
		{c: Keyword, words: "as async await break continue else for if in loop match move return unsafe where while yield dyn ref box try"},
		{c: KeywordDeclaration, words: "const let mut pub static extern macro_rules"},
		{c: KeywordDeclaration, words: "fn", role: roleFunc},
		{c: KeywordDeclaration, words: "struct enum trait type union impl mod", role: roleType},
		{c: KeywordNamespace, words: "use crate super"},
		{c: Keyword, words: "self Self", role: roleValue},
		{c: KeywordConstant, words: "true false", role: roleValue},
		{c: KeywordType, words: "i8 i16 i32 i64 i128 isize u8 u16 u32 u64 u128 usize f32 f64 bool char str"},
		{c: NameBuiltin, words: "Box Vec String Option Result drop"},
		{c: NameConstant, words: "Some None Ok Err", role: roleValue},
	},
}

var pyPrefixes = "r u f b t br rb fr rf R U F B T BR RB FR RF Rb bR rB Br fR Fr rF Rf"

var pythonSpec = codeSpec{
	flags:    fCall | fDecorator | fCapsConst,
	line:     hashLine,
	prefixes: pyPrefixes,
	strs: []strKind{
		{open: `"""`, close: `"""`, cls: StringDouble, flags: sMulti},
		{open: "'''", close: "'''", cls: StringSingle, flags: sMulti},
		{open: "\"", close: "\"", cls: StringDouble},
		{open: "'", close: "'", cls: StringSingle},
	},
	kw: []kwGroup{
		{c: Keyword, words: "assert async await break continue del elif else except finally for global if lambda nonlocal pass raise return try while with yield match case as print exec"},
		{c: Keyword, words: "def", role: roleFunc},
		{c: Keyword, words: "class", role: roleType},
		{c: KeywordNamespace, words: "import from"},
		{c: OperatorWord, words: "and or not in is"},
		{c: KeywordConstant, words: "True False None", role: roleValue},
		{c: NameBuiltinPseudo, words: "self cls", role: roleValue},
		{c: NameBuiltin, words: "abs all any ascii bin bool breakpoint bytearray bytes callable chr classmethod compile complex delattr dict dir divmod enumerate eval filter float format frozenset getattr globals hasattr hash help hex id input int isinstance issubclass iter len list locals map max memoryview min next object oct open ord pow property range repr reversed round set setattr slice sorted staticmethod str sum super tuple type vars zip __import__ NotImplemented Ellipsis __name__ __file__"},
		{c: NameException, words: "ArithmeticError AssertionError AttributeError BaseException BlockingIOError BrokenPipeError BufferError ConnectionError EOFError Exception FileExistsError FileNotFoundError FloatingPointError GeneratorExit ImportError IndentationError IndexError InterruptedError KeyError KeyboardInterrupt LookupError MemoryError ModuleNotFoundError NameError NotImplementedError OSError OverflowError PermissionError RecursionError ReferenceError RuntimeError StopAsyncIteration StopIteration SyntaxError SystemError SystemExit TabError TimeoutError TypeError UnboundLocalError UnicodeError ValueError Warning DeprecationWarning UserWarning ZeroDivisionError"},
	},
}

var jsKw = []kwGroup{
	{c: Keyword, words: "break case catch continue debugger default delete do else finally for if in instanceof new of return switch throw try typeof void while with yield async await static get set as"},
	{c: KeywordDeclaration, words: "var let const"},
	{c: KeywordDeclaration, words: "function", role: roleFunc},
	{c: KeywordDeclaration, words: "class extends", role: roleType},
	{c: KeywordNamespace, words: "import export from"},
	{c: KeywordConstant, words: "true false null undefined NaN Infinity", role: roleValue},
	{c: KeywordPseudo, words: "this super arguments", role: roleValue},
	{c: NameBuiltin, words: "Array Object String Number Boolean Map Set WeakMap WeakSet Promise JSON Math console window document globalThis require module exports Symbol Date RegExp Error TypeError RangeError BigInt Reflect Proxy parseInt parseFloat isNaN process"},
}

var tsKw = append(append([]kwGroup{}, jsKw...),
	kwGroup{c: Keyword, words: "declare abstract implements private protected public readonly keyof infer is asserts satisfies override unique accessor"},
	kwGroup{c: KeywordDeclaration, words: "interface type enum namespace module", role: roleType},
	kwGroup{c: KeywordType, words: "any string number boolean void never unknown object bigint symbol"},
)

var jsStrs = []strKind{
	{open: "\"", close: "\"", cls: StringDouble},
	{open: "'", close: "'", cls: StringSingle},
	{open: "`", close: "`", cls: StringBacktick, flags: sMulti | sDollarBrace},
}

const jsFlags = fCall | fRegex | fCapsConst | fCapsType | fCapsCall

var jsSpec = codeSpec{flags: jsFlags, line: slashLine, block: cBlock, strs: jsStrs, kw: jsKw, startX: "$", extra: "$"}
var tsSpec = codeSpec{flags: jsFlags, line: slashLine, block: cBlock, strs: jsStrs, kw: tsKw, startX: "$", extra: "$"}
var jsxSpec = codeSpec{flags: jsFlags | fJSX, line: slashLine, block: cBlock, strs: jsStrs, kw: jsKw, startX: "$", extra: "$"}
var tsxSpec = codeSpec{flags: jsFlags | fJSX, line: slashLine, block: cBlock, strs: jsStrs, kw: tsKw, startX: "$", extra: "$"}
