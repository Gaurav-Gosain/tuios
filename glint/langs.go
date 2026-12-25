package glint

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

var langs *[langCount]langDef

func init() { langs = &langTable }

var langTable = [langCount]langDef{
	langNone:          {name: "text"},
	langGo:            {name: "go", aliases: "golang", scan: scanCode, code: &goSpec, exts: "go"},
	langRust:          {name: "rust", aliases: "rs", scan: scanCode, code: &rustSpec, exts: "rs"},
	langPython:        {name: "python", aliases: "py py3 python3 python2 py2 sage gyp", scan: scanCode, code: &pythonSpec, exts: "py pyw pyi py3 gyp sconscript tac", files: "SConstruct SConscript"},
	langJavaScript:    {name: "javascript", aliases: "js mjs cjs node", scan: scanCode, code: &jsSpec, exts: "js mjs cjs"},
	langTypeScript:    {name: "typescript", aliases: "ts mts cts", scan: scanCode, code: &tsSpec, exts: "ts mts cts"},
	langJSX:           {name: "jsx", aliases: "react", scan: scanCode, code: &jsxSpec, exts: "jsx"},
	langTSX:           {name: "tsx", scan: scanCode, code: &tsxSpec, exts: "tsx"},
	langBash:          {name: "bash", aliases: "sh shell ksh shellscript", scan: scanShell, shell: &bashSpec, exts: "sh bash ksh ebuild eclass exheres-0 exlib bats command", files: ".bashrc .bash_profile .bash_login .bash_logout .profile bashrc PKGBUILD APKBUILD .envrc"},
	langZsh:           {name: "zsh", scan: scanShell, shell: &bashSpec, exts: "zsh zsh-theme", files: ".zshrc .zshenv .zprofile .zlogin .zlogout zshrc"},
	langFish:          {name: "fish", scan: scanShell, shell: &fishSpec, exts: "fish"},
	langJSON:          {name: "json", aliases: "jsonc json5 jsonl ndjson", scan: scanConf, conf: confJSON, exts: "json jsonc json5 jsonl ndjson geojson avsc webmanifest har ipynb", files: ".babelrc .eslintrc .prettierrc composer.lock .jshintrc flake.lock"},
	langYAML:          {name: "yaml", aliases: "yml", scan: scanConf, conf: confYAML, exts: "yaml yml", files: ".clang-format .clang-tidy .gemrc"},
	langTOML:          {name: "toml", scan: scanConf, conf: confTOML, exts: "toml", files: "Cargo.lock Pipfile poetry.lock uv.lock"},
	langMarkdown:      {name: "markdown", aliases: "md mkd mdx", scan: scanMarkdown, nested: scanMarkdownNested, exts: "md mkd mkdn markdown mdx mdown"},
	langC:             {name: "c", aliases: "h", scan: scanCode, code: &cSpec, exts: "c h"},
	langCpp:           {name: "cpp", aliases: "c++ cxx cc hpp hxx hh h++ ino", scan: scanCode, code: &cppSpec, exts: "cpp cc cxx c++ hpp hh hxx h++ ino ipp tpp inl"},
	langObjC:          {name: "objective-c", aliases: "objc objectivec m mm", scan: scanCode, code: &objcSpec, exts: "m mm"},
	langCSharp:        {name: "csharp", aliases: "c# cs", scan: scanCode, code: &csSpec, exts: "cs csx"},
	langJava:          {name: "java", scan: scanCode, code: &javaSpec, exts: "java"},
	langKotlin:        {name: "kotlin", aliases: "kt kts", scan: scanCode, code: &kotlinSpec, exts: "kt kts"},
	langScala:         {name: "scala", aliases: "sc sbt", scan: scanCode, code: &scalaSpec, exts: "scala sc sbt"},
	langSwift:         {name: "swift", scan: scanCode, code: &swiftSpec, exts: "swift"},
	langDart:          {name: "dart", scan: scanCode, code: &dartSpec, exts: "dart"},
	langGroovy:        {name: "groovy", aliases: "gradle gvy", scan: scanCode, code: &groovySpec, exts: "groovy gradle gvy jenkinsfile", files: "Jenkinsfile"},
	langD:             {name: "d", scan: scanCode, code: &dSpec, exts: "d di"},
	langGLSL:          {name: "glsl", aliases: "vert frag geom comp tesc tese", scan: scanCode, code: &glslSpec, exts: "glsl vert frag geom comp tesc tese"},
	langHLSL:          {name: "hlsl", aliases: "fx fxh hlsli", scan: scanCode, code: &hlslSpec, exts: "hlsl hlsli fx fxh"},
	langSolidity:      {name: "solidity", aliases: "sol", scan: scanCode, code: &soliditySpec, exts: "sol"},
	langProto:         {name: "protobuf", aliases: "proto protocol_buffer protocol-buffer", scan: scanCode, code: &protoSpec, exts: "proto"},
	langZig:           {name: "zig", scan: scanCode, code: &zigSpec, exts: "zig zon"},
	langPHP:           {name: "php", aliases: "php3 php4 php5 php8 phtml", scan: scanCode, code: &phpSpec, exts: "php php3 php4 php5 php8 phtml"},
	langRuby:          {name: "ruby", aliases: "rb duby gemspec rake", scan: scanCode, code: &rubySpec, exts: "rb rake gemspec ru rbw podspec thor jbuilder", files: "Gemfile Rakefile Guardfile Podfile Brewfile Vagrantfile Fastfile Appfile Dangerfile .pryrc .irbrc"},
	langLua:           {name: "lua", aliases: "luau", scan: scanCode, code: &luaSpec, exts: "lua luau rockspec"},
	langPerl:          {name: "perl", aliases: "pl pm perl5", scan: scanCode, code: &perlSpec, exts: "pl pm t perl"},
	langCrystal:       {name: "crystal", aliases: "cr", scan: scanCode, code: &crystalSpec, exts: "cr"},
	langElixir:        {name: "elixir", aliases: "ex exs", scan: scanCode, code: &elixirSpec, exts: "ex exs", files: "mix.lock"},
	langErlang:        {name: "erlang", aliases: "erl hrl", scan: scanCode, code: &erlangSpec, exts: "erl hrl es escript", files: "rebar.config sys.config"},
	langHaskell:       {name: "haskell", aliases: "hs", scan: scanCode, code: &haskellSpec, exts: "hs lhs"},
	langElm:           {name: "elm", scan: scanCode, code: &elmSpec, exts: "elm"},
	langOCaml:         {name: "ocaml", aliases: "ml mli", scan: scanCode, code: &ocamlSpec, exts: "ml mli mll mly"},
	langFSharp:        {name: "fsharp", aliases: "f# fs", scan: scanCode, code: &fsharpSpec, exts: "fs fsi fsx"},
	langGleam:         {name: "gleam", scan: scanCode, code: &gleamSpec, exts: "gleam"},
	langOdin:          {name: "odin", scan: scanCode, code: &odinSpec, exts: "odin"},
	langV:             {name: "v", aliases: "vlang", scan: scanCode, code: &vSpec, exts: "v vsh"},
	langCue:           {name: "cue", scan: scanCode, code: &cueSpec, exts: "cue"},
	langJsonnet:       {name: "jsonnet", aliases: "libsonnet", scan: scanCode, code: &jsonnetSpec, exts: "jsonnet libsonnet"},
	langKDL:           {name: "kdl", scan: scanCode, code: &kdlSpec, exts: "kdl"},
	langGraphQL:       {name: "graphql", aliases: "gql", scan: scanCode, code: &graphqlSpec, exts: "graphql graphqls gql"},
	langThrift:        {name: "thrift", scan: scanCode, code: &thriftSpec, exts: "thrift"},
	langJulia:         {name: "julia", aliases: "jl", scan: scanCode, code: &juliaSpec, exts: "jl"},
	langNim:           {name: "nim", aliases: "nimrod", scan: scanCode, code: &nimSpec, exts: "nim nims nimble"},
	langR:             {name: "r", aliases: "splus s", scan: scanCode, code: &rSpec, exts: "r rprofile"},
	langMatlab:        {name: "matlab", aliases: "octave", scan: scanCode, code: &matlabSpec},
	langNix:           {name: "nix", aliases: "nixos", scan: scanCode, code: &nixSpec, exts: "nix"},
	langHCL:           {name: "hcl", scan: scanCode, code: &hclSpec, exts: "hcl nomad"},
	langTerraform:     {name: "terraform", aliases: "tf tofu opentofu", scan: scanCode, code: &hclSpec, exts: "tf tfvars tofu"},
	langRego:          {name: "rego", scan: scanCode, code: &regoSpec, exts: "rego"},
	langSQL:           {name: "sql", aliases: "mysql postgresql psql sqlite plsql tsql", scan: scanCode, code: &sqlSpec, exts: "sql psql ddl"},
	langVerilog:       {name: "verilog", scan: scanCode, code: &verilogSpec, exts: "vh"},
	langSystemVerilog: {name: "systemverilog", aliases: "sv", scan: scanCode, code: &svSpec, exts: "sv svh"},
	langVHDL:          {name: "vhdl", scan: scanCode, code: &vhdlSpec, exts: "vhd vhdl"},
	langFortran:       {name: "fortran", aliases: "f90", scan: scanCode, code: &fortranSpec, exts: "f90 f95 f03 f08 f for ftn"},
	langNASM:          {name: "nasm", aliases: "asm", scan: scanCode, code: &nasmSpec, exts: "asm nasm"},
	langTcl:           {name: "tcl", scan: scanCode, code: &tclSpec, exts: "tcl tk"},
	langPowerShell:    {name: "powershell", aliases: "posh ps1 pwsh", scan: scanCode, code: &powershellSpec, exts: "ps1 psm1 psd1"},
	langAwk:           {name: "awk", aliases: "gawk mawk nawk", scan: scanCode, code: &awkSpec, exts: "awk"},
	langVHS:           {name: "vhs", aliases: "tape", scan: scanCode, code: &vhsSpec, exts: "tape"},
	langVim:           {name: "viml", aliases: "vim vimscript", scan: scanCode, code: &vimSpec, exts: "vim vimrc", files: ".vimrc _vimrc .gvimrc .exrc"},
	langMeson:         {name: "meson", scan: scanCode, code: &mesonSpec, files: "meson.build meson_options.txt meson.options"},
	langCMake:         {name: "cmake", scan: scanCode, code: &cmakeSpec, exts: "cmake", files: "CMakeLists.txt"},
	langDocker:        {name: "docker", aliases: "dockerfile containerfile", scan: scanCode, code: &dockerSpec, exts: "dockerfile containerfile", files: "Dockerfile Containerfile dockerfile"},
	langMake:          {name: "makefile", aliases: "make mf bsdmake gnumake", scan: scanCode, code: &makeSpec, exts: "mk mak make", files: "Makefile makefile GNUmakefile BSDmakefile"},
	langBatch:         {name: "batchfile", aliases: "bat cmd batch dosbatch winbatch", scan: scanCode, code: &batchSpec, exts: "bat cmd"},
	langSed:           {name: "sed", aliases: "gsed ssed", scan: scanCode, code: &sedSpec, exts: "sed"},
	langClojure:       {name: "clojure", aliases: "clj cljs cljc edn", scan: scanCode, code: &clojureSpec, exts: "clj cljs cljc edn"},
	langCSS:           {name: "css", scan: scanCode, code: &cssSpec, exts: "css"},
	langSCSS:          {name: "scss", scan: scanCode, code: &scssSpec, exts: "scss"},
	langSass:          {name: "sass", scan: scanCode, code: &scssSpec, exts: "sass"},
	langNginx:         {name: "nginx", aliases: "nginx_configuration_file nginxconf", scan: scanCode, code: &nginxSpec, files: "nginx.conf"},
	langTeX:           {name: "tex", aliases: "latex", scan: scanCode, code: &texSpec, exts: "tex aux toc sty cls ltx"},
	langTypst:         {name: "typst", aliases: "typ", scan: scanCode, code: &typstSpec, exts: "typ"},
	langINI:           {name: "ini", aliases: "cfg dosini", scan: scanConf, conf: confINI, exts: "ini cfg inf gitconfig editorconfig desktop pylintrc", files: ".gitconfig .editorconfig setup.cfg tox.ini .npmrc .pypirc .coveragerc .flake8"},
	langProperties:    {name: "properties", aliases: "java-properties", scan: scanConf, conf: confProps, exts: "properties"},
	langSystemd:       {name: "systemd", aliases: "unit", scan: scanConf, conf: confINI, exts: "service socket device mount automount swap target path timer slice scope network netdev link container volume pod kube"},
	langDiff:          {name: "diff", aliases: "udiff patch", scan: scanDiff, exts: "diff patch rej"},
	langSession:       {name: "console", aliases: "bash-session shell-session sh-session", scan: scanSession, exts: "sh-session shell-session"},
	langHTML:          {name: "html", aliases: "htm xhtml", scan: scanMarkup, conf: mkEmbed, embed: langJavaScript, exts: "html htm xhtml shtml xht"},
	langXML:           {name: "xml", aliases: "svg plist xsd xsl xslt rss atom", scan: scanMarkup, exts: "xml svg plist xsd xsl xslt rss atom csproj fsproj vbproj props targets resx xaml wsdl storyboard xib kml gpx opml nuspec iml xliff xlf dtd"},
	langVue:           {name: "vue", scan: scanMarkup, conf: mkEmbed | mkInterp, embed: langTypeScript, exts: "vue"},
	langTempl:         {name: "templ", scan: scanCode, code: &templSpec, exts: "templ"},
	langGoTmpl:        {name: "go-text-template", aliases: "gotmpl go-template gotemplate tmpl", scan: scanTmpl, exts: "tmpl gotmpl gohtml tpl"},
	langCUDA:          {name: "cuda", aliases: "cu", scan: scanCode, code: &cudaSpec, exts: "cu cuh"},
	langLisp:          {name: "common-lisp", aliases: "lisp cl elisp emacs-lisp", scan: scanCode, code: &lispSpec, exts: "lisp lsp cl asd el", files: ".emacs"},
	langPureScript:    {name: "purescript", aliases: "purs", scan: scanCode, code: &purescriptSpec, exts: "purs"},
	langRaku:          {name: "raku", aliases: "perl6 pl6", scan: scanCode, code: &rakuSpec, exts: "raku rakumod rakutest rakudoc p6 pm6 pl6"},
	langMojo:          {name: "mojo", scan: scanCode, code: &mojoSpec, exts: "mojo 🔥"},
	langGDScript:      {name: "gdscript", aliases: "gd godot", scan: scanCode, code: &gdscriptSpec, exts: "gd"},
	langWGSL:          {name: "wgsl", scan: scanCode, code: &wgslSpec, exts: "wgsl"},
	langPrisma:        {name: "prisma", scan: scanCode, code: &prismaSpec, exts: "prisma"},
	langNu:            {name: "nushell", aliases: "nu", scan: scanCode, code: &nuSpec, exts: "nu"},
	langWat:           {name: "wat", aliases: "wast webassembly wasm", scan: scanCode, code: &watSpec, exts: "wat wast"},
	langLLVM:          {name: "llvm", aliases: "ll llvm-ir", scan: scanCode, code: &llvmSpec, exts: "ll"},
	langPascal:        {name: "pascal", aliases: "delphi objectpascal freepascal", scan: scanCode, code: &pascalSpec, exts: "pas dpr lpr dfm lfm"},
	langVB:            {name: "vb", aliases: "vbnet vb.net visualbasic vba vbscript", scan: scanCode, code: &vbSpec, exts: "vb vbs bas frm"},
	langMermaid:       {name: "mermaid", aliases: "mmd", scan: scanCode, code: &mermaidSpec, exts: "mmd mermaid"},
	langRST:           {name: "rst", aliases: "restructuredtext rest", scan: scanRST, exts: "rst rest"},
	langAsciidoc:      {name: "asciidoc", aliases: "adoc", scan: scanAsciidoc, exts: "adoc asciidoc"},
	langSvelte:        {name: "svelte", scan: scanMarkup, conf: mkEmbed, embed: langTypeScript, tmpl: &svelteTmpl, exts: "svelte"},
	langAstro:         {name: "astro", scan: scanMarkup, conf: mkEmbed, embed: langTypeScript, tmpl: &astroTmpl, exts: "astro"},
	langHEEx:          {name: "heex", aliases: "leex surface", scan: scanMarkup, conf: mkEmbed, embed: langJavaScript, tmpl: &heexTmpl, exts: "heex leex sface"},
	langERB:           {name: "erb", aliases: "rhtml html+erb", scan: scanMarkup, conf: mkEmbed, embed: langJavaScript, tmpl: &erbTmpl, exts: "erb rhtml"},
	langEJS:           {name: "ejs", scan: scanMarkup, conf: mkEmbed, embed: langJavaScript, tmpl: &ejsTmpl, exts: "ejs"},
	langJinja:         {name: "jinja", aliases: "jinja2 j2 django nunjucks njk twig", scan: scanMarkup, conf: mkPlain, tmpl: &jinjaTmpl, exts: "j2 jinja jinja2 njk twig"},
	langLiquid:        {name: "liquid", scan: scanMarkup, conf: mkEmbed, embed: langJavaScript, tmpl: &liquidTmpl, exts: "liquid"},
	langAda:           {name: "ada", aliases: "ada95 ada2005", scan: scanCode, code: &adaSpec, exts: "adb ads ada"},
	langBibTeX:        {name: "bibtex", aliases: "bib", scan: scanCode, code: &bibtexSpec, exts: "bib"},
	langBicep:         {name: "bicep", scan: scanCode, code: &bicepSpec, exts: "bicep bicepparam"},
	langCapnp:         {name: "capnp", aliases: "capnproto", scan: scanCode, code: &capnpSpec, exts: "capnp"},
	langDot:           {name: "dot", aliases: "graphviz gv", scan: scanCode, code: &dotSpec, exts: "dot gv"},
	langGitignore:     {name: "gitignore", aliases: "ignore", scan: scanCode, code: &gitignoreSpec, exts: "gitignore dockerignore npmignore", files: ".gitignore .dockerignore .npmignore .prettierignore .eslintignore .ignore .rgignore"},
	langGN:            {name: "gn", scan: scanCode, code: &gnSpec, exts: "gn gni"},
	langGoMod:         {name: "gomod", aliases: "go.mod go-mod gowork", scan: scanCode, code: &gomodSpec, files: "go.mod go.work"},
	langHaxe:          {name: "haxe", aliases: "hx hxsl", scan: scanCode, code: &haxeSpec, exts: "hx hxsl"},
	langHTTP:          {name: "http", aliases: "rest", scan: scanCode, code: &httpSpec, exts: "http"},
	langJust:          {name: "just", aliases: "justfile", scan: scanCode, code: &justSpec, exts: "just", files: "justfile Justfile .justfile"},
	langKconfig:       {name: "kconfig", scan: scanCode, code: &kconfigSpec, files: "Kconfig Kconfig.debug Config.in"},
	langLinker:        {name: "linkerscript", aliases: "ld lds", scan: scanCode, code: &linkerSpec, exts: "ld lds"},
	langNinja:         {name: "ninja", scan: scanCode, code: &ninjaSpec, exts: "ninja"},
	langPkl:           {name: "pkl", aliases: "pcf", scan: scanCode, code: &pklSpec, exts: "pkl pcf", files: "PklProject"},
	langRequirements:  {name: "requirements", aliases: "pip-requirements", scan: scanCode, code: &requirementsSpec, files: "requirements.txt requirements-dev.txt requirements-test.txt constraints.txt"},
	langReScript:      {name: "rescript", aliases: "res", scan: scanCode, code: &rescriptSpec, exts: "res resi"},
	langRON:           {name: "ron", scan: scanCode, code: &ronSpec, exts: "ron"},
	langScheme:        {name: "scheme", aliases: "scm guile racket rkt chicken", scan: scanCode, code: &schemeSpec, exts: "scm ss sld rkt"},
	langSSHConfig:     {name: "ssh_config", aliases: "ssh-config sshconfig sshd_config", scan: scanCode, code: &sshConfigSpec, files: "ssh_config sshd_config"},
	langTableGen:      {name: "tablegen", aliases: "td", scan: scanCode, code: &tablegenSpec, exts: "td"},
	langTextproto:     {name: "textproto", aliases: "pbtxt txtpb prototext", scan: scanCode, code: &textprotoSpec, exts: "textproto txtpb pbtxt textpb"},
	langTmux:          {name: "tmux", scan: scanCode, code: &tmuxSpec, files: ".tmux.conf tmux.conf"},
	langTurtle:        {name: "turtle", aliases: "ttl", scan: scanCode, code: &turtleSpec, exts: "ttl"},
	langStarlark:      {name: "starlark", aliases: "bazel bzl star", scan: scanCode, code: &starlarkSpec, exts: "bzl star bazel", files: "BUILD BUILD.bazel WORKSPACE WORKSPACE.bazel MODULE.bazel Tiltfile"},
	langHandlebars:    {name: "handlebars", aliases: "hbs mustache", scan: scanMarkup, conf: mkEmbed, embed: langJavaScript, tmpl: &hbsTmpl, exts: "hbs handlebars mustache"},
}

var goSpec = codeSpec{
	flags: fCall | fCharLit | fGoTypes | fProp,
	line:  []string{"//"},
	block: []blockPair{{open: "/*", close: "*/"}},
	strs: []strKind{
		{open: "\"", close: "\"", cls: String},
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
	flags:    fCall | fCharLit | fLifetime | fRustRaw | fRustAttr | fMacroBang | fCapsType | fCapsConst | fCapsCall | fProp | fKeyBrace,
	memberKw: "await",
	line:     []string{"//"},
	docs:     []string{"///", "//!"},
	block:    []blockPair{{open: "/**", close: "*/", nest: true, cls: CommentSpecial}, {open: "/*!", close: "*/", nest: true, cls: CommentSpecial}, {open: "/*", close: "*/", nest: true}},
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
		{c: NameBuiltinPseudo, words: "self", role: roleValue},
		{c: Keyword, words: "Self", role: roleValue},
		{c: KeywordConstant, words: "true false", role: roleValue},
		{c: KeywordType, words: "i8 i16 i32 i64 i128 isize u8 u16 u32 u64 u128 usize f32 f64 bool char str"},
		{c: NameClass, words: "Box Vec String Option Result"},
		{c: NameBuiltin, words: "drop"},
		{c: NameConstant, words: "Some None Ok Err", role: roleValue},
	},
}

const pyPrefixes = "r u f b t br rb fr rf R U F B T BR RB FR RF Rb bR rB Br fR Fr rF Rf"

var pythonSpec = codeSpec{
	flags:    fCall | fDecorator | fCapsConst | fCapsType | fProp,
	line:     []string{"#"},
	prefixes: pyPrefixes,
	strs: []strKind{
		{open: `"""`, close: `"""`, cls: StringDouble, flags: sMulti},
		{open: "'''", close: "'''", cls: StringSingle, flags: sMulti},
		{open: "\"", close: "\"", cls: StringDouble},
		{open: "'", close: "'", cls: StringSingle},
	},
	kw: []kwGroup{
		{c: Keyword, words: "assert async await break continue del elif else except finally for global if lambda nonlocal pass raise return try while with yield match case as"},
		{c: Keyword, words: "def", role: roleFunc},
		{c: Keyword, words: "class", role: roleType},
		{c: KeywordNamespace, words: "import from"},
		{c: OperatorWord, words: "and or not in is"},
		{c: KeywordConstant, words: "True False None", role: roleValue},
		{c: NameBuiltinPseudo, words: "self cls", role: roleValue},
		{c: NameBuiltin, words: "exec print abs all any ascii bin bool breakpoint bytearray bytes callable chr classmethod compile complex delattr dict dir divmod enumerate eval filter float format frozenset getattr globals hasattr hash help hex id input int isinstance issubclass iter len list locals map max memoryview min next object oct open ord pow property range repr reversed round set setattr slice sorted staticmethod str sum super tuple type vars zip __import__ NotImplemented Ellipsis __name__ __file__"},
		{c: NameException, words: "ArithmeticError AssertionError AttributeError BaseException BlockingIOError BrokenPipeError BufferError ConnectionError EOFError Exception FileExistsError FileNotFoundError FloatingPointError GeneratorExit ImportError IndentationError IndexError InterruptedError KeyError KeyboardInterrupt LookupError MemoryError ModuleNotFoundError NameError NotImplementedError OSError OverflowError PermissionError RecursionError ReferenceError RuntimeError StopAsyncIteration StopIteration SyntaxError SystemError SystemExit TabError TimeoutError TypeError UnboundLocalError UnicodeError ValueError Warning DeprecationWarning UserWarning ZeroDivisionError"},
	},
}

const jsFlags = fJS | fCall | fRegex | fCapsConst | fCapsType | fCapsCall | fProp | fKeyBrace

var jsSpec = codeSpec{flags: jsFlags, line: []string{"//"}, block: []blockPair{{open: "/*", close: "*/"}}, strs: []strKind{
	{open: "\"", close: "\"", cls: StringDouble},
	{open: "'", close: "'", cls: StringSingle},
	{open: "`", close: "`", cls: StringBacktick, flags: sMulti | sDollarBrace},
}, kw: []kwGroup{
	{c: Keyword, words: "break case catch continue debugger default delete do else finally for if in instanceof new of return switch throw try typeof void while with yield async await static get set as"},
	{c: KeywordDeclaration, words: "var let const"},
	{c: KeywordDeclaration, words: "function", role: roleFunc},
	{c: KeywordDeclaration, words: "class extends", role: roleType},
	{c: KeywordNamespace, words: "import export from"},
	{c: KeywordConstant, words: "true false null undefined NaN Infinity", role: roleValue},
	{c: NameBuiltinPseudo, words: "this super arguments", role: roleValue},
	{c: NameBuiltin, words: "Array Object String Number Boolean Map Set WeakMap WeakSet Promise JSON Math console window document globalThis require module exports Symbol Date RegExp Error TypeError RangeError BigInt Reflect Proxy parseInt parseFloat isNaN process"},
}, startX: "$", extra: "$"}
var tsSpec = codeSpec{flags: jsFlags, line: []string{"//"}, block: []blockPair{{open: "/*", close: "*/"}}, strs: []strKind{
	{open: "\"", close: "\"", cls: StringDouble},
	{open: "'", close: "'", cls: StringSingle},
	{open: "`", close: "`", cls: StringBacktick, flags: sMulti | sDollarBrace},
}, kw: []kwGroup{
	{c: Keyword, words: "break case catch continue debugger default delete do else finally for if in instanceof new of return switch throw try typeof void while with yield async await static get set as"},
	{c: KeywordDeclaration, words: "var let const"},
	{c: KeywordDeclaration, words: "function", role: roleFunc},
	{c: KeywordDeclaration, words: "class extends", role: roleType},
	{c: KeywordNamespace, words: "import export from"},
	{c: KeywordConstant, words: "true false null undefined NaN Infinity", role: roleValue},
	{c: NameBuiltinPseudo, words: "this super arguments", role: roleValue},
	{c: NameBuiltin, words: "Array Object String Number Boolean Map Set WeakMap WeakSet Promise JSON Math console window document globalThis require module exports Symbol Date RegExp Error TypeError RangeError BigInt Reflect Proxy parseInt parseFloat isNaN process"},
	{c: Keyword, words: "declare abstract implements private protected public readonly keyof infer is asserts satisfies override unique accessor"},
	{c: KeywordDeclaration, words: "interface type enum namespace module", role: roleType},
	{c: KeywordType, words: "any string number boolean void never unknown object bigint symbol"},
}, startX: "$", extra: "$"}
var jsxSpec = codeSpec{flags: jsFlags | fJSX, line: []string{"//"}, block: []blockPair{{open: "/*", close: "*/"}}, strs: []strKind{
	{open: "\"", close: "\"", cls: StringDouble},
	{open: "'", close: "'", cls: StringSingle},
	{open: "`", close: "`", cls: StringBacktick, flags: sMulti | sDollarBrace},
}, kw: []kwGroup{
	{c: Keyword, words: "break case catch continue debugger default delete do else finally for if in instanceof new of return switch throw try typeof void while with yield async await static get set as"},
	{c: KeywordDeclaration, words: "var let const"},
	{c: KeywordDeclaration, words: "function", role: roleFunc},
	{c: KeywordDeclaration, words: "class extends", role: roleType},
	{c: KeywordNamespace, words: "import export from"},
	{c: KeywordConstant, words: "true false null undefined NaN Infinity", role: roleValue},
	{c: NameBuiltinPseudo, words: "this super arguments", role: roleValue},
	{c: NameBuiltin, words: "Array Object String Number Boolean Map Set WeakMap WeakSet Promise JSON Math console window document globalThis require module exports Symbol Date RegExp Error TypeError RangeError BigInt Reflect Proxy parseInt parseFloat isNaN process"},
}, startX: "$", extra: "$"}
var tsxSpec = codeSpec{flags: jsFlags | fJSX, line: []string{"//"}, block: []blockPair{{open: "/*", close: "*/"}}, strs: []strKind{
	{open: "\"", close: "\"", cls: StringDouble},
	{open: "'", close: "'", cls: StringSingle},
	{open: "`", close: "`", cls: StringBacktick, flags: sMulti | sDollarBrace},
}, kw: []kwGroup{
	{c: Keyword, words: "break case catch continue debugger default delete do else finally for if in instanceof new of return switch throw try typeof void while with yield async await static get set as"},
	{c: KeywordDeclaration, words: "var let const"},
	{c: KeywordDeclaration, words: "function", role: roleFunc},
	{c: KeywordDeclaration, words: "class extends", role: roleType},
	{c: KeywordNamespace, words: "import export from"},
	{c: KeywordConstant, words: "true false null undefined NaN Infinity", role: roleValue},
	{c: NameBuiltinPseudo, words: "this super arguments", role: roleValue},
	{c: NameBuiltin, words: "Array Object String Number Boolean Map Set WeakMap WeakSet Promise JSON Math console window document globalThis require module exports Symbol Date RegExp Error TypeError RangeError BigInt Reflect Proxy parseInt parseFloat isNaN process"},
	{c: Keyword, words: "declare abstract implements private protected public readonly keyof infer is asserts satisfies override unique accessor"},
	{c: KeywordDeclaration, words: "interface type enum namespace module", role: roleType},
	{c: KeywordType, words: "any string number boolean void never unknown object bigint symbol"},
}, startX: "$", extra: "$"}
