package glint

import "strings"

// ByName returns the language a name or alias names, as a Markdown fence
// names it: "go", "ts", "py", "shell". It ignores case and returns the zero
// Lang for an unknown name.
func ByName(name string) Lang {
	if name == "" || len(name) > 32 {
		return 0
	}
	var buf [32]byte
	n := copy(buf[:], name)
	for i := 0; i < n; i++ {
		if buf[i] >= 'A' && buf[i] <= 'Z' {
			buf[i] += 'a' - 'A'
		}
	}
	key := string(buf[:n])
	for i := 1; i < len(langs); i++ {
		if langs[i].name == key || hasWord(langs[i].aliases, key) {
			return Lang(i)
		}
	}
	if l := byExt(key); l != 0 {
		return l
	}
	return 0
}

// Detect returns the language of a file from its name and its first line.
// It reads the file name, then the extension, then a shebang, then marks in
// the first line. It returns the zero Lang when it finds none.
func Detect(name, firstLine string) Lang {
	if i := strings.LastIndexAny(name, "/\\"); i >= 0 {
		name = name[i+1:]
	}
	if l := byFileName(name); l != 0 {
		return l
	}
	if hasAt(name, 0, "Dockerfile.") || hasAt(name, 0, "Containerfile.") {
		return langDocker
	}
	if dot := strings.LastIndexByte(name, '.'); dot >= 0 {
		var buf [16]byte
		ext := name[dot+1:]
		if len(ext) <= len(buf) {
			n := copy(buf[:], ext)
			for i := 0; i < n; i++ {
				if buf[i] >= 'A' && buf[i] <= 'Z' {
					buf[i] += 'a' - 'A'
				}
			}
			if l := byExt(string(buf[:n])); l != 0 {
				return l
			}
		}
	}
	return byFirstLine(firstLine)
}

func byExt(ext string) Lang {
	switch ext {
	case "go":
		return langGo
	case "rs":
		return langRust
	case "py", "pyw", "pyi", "py3", "bzl", "star", "gyp", "sconscript", "tac":
		return langPython
	case "js", "mjs", "cjs":
		return langJavaScript
	case "ts", "mts", "cts":
		return langTypeScript
	case "jsx":
		return langJSX
	case "tsx":
		return langTSX
	case "sh", "bash", "ksh", "ebuild", "eclass", "exheres-0", "exlib", "bats", "command":
		return langBash
	case "zsh", "zsh-theme":
		return langZsh
	case "fish":
		return langFish
	case "json", "jsonc", "json5", "jsonl", "ndjson", "geojson", "avsc", "webmanifest", "har", "ipynb":
		return langJSON
	case "yaml", "yml":
		return langYAML
	case "toml":
		return langTOML
	case "md", "mkd", "mkdn", "markdown", "mdx", "mdown":
		return langMarkdown
	case "c", "h":
		return langC
	case "cpp", "cc", "cxx", "c++", "hpp", "hh", "hxx", "h++", "ino", "ipp", "tpp", "inl", "cu", "cuh":
		return langCpp
	case "m", "mm":
		return langObjC
	case "cs", "csx":
		return langCSharp
	case "java":
		return langJava
	case "kt", "kts":
		return langKotlin
	case "scala", "sc", "sbt":
		return langScala
	case "swift":
		return langSwift
	case "dart":
		return langDart
	case "groovy", "gradle", "gvy", "jenkinsfile":
		return langGroovy
	case "d", "di":
		return langD
	case "glsl", "vert", "frag", "geom", "comp", "tesc", "tese":
		return langGLSL
	case "hlsl", "hlsli", "fx", "fxh":
		return langHLSL
	case "sol":
		return langSolidity
	case "proto":
		return langProto
	case "zig", "zon":
		return langZig
	case "php", "php3", "php4", "php5", "php8", "phtml":
		return langPHP
	case "rb", "rake", "gemspec", "ru", "rbw", "podspec", "thor", "jbuilder":
		return langRuby
	case "lua", "luau", "rockspec":
		return langLua
	case "pl", "pm", "t", "perl":
		return langPerl
	case "html", "htm", "xhtml", "shtml", "xht":
		return langHTML
	case "xml", "svg", "plist", "xsd", "xsl", "xslt", "rss", "atom", "csproj", "fsproj", "vbproj", "props", "targets", "resx", "xaml", "wsdl", "storyboard", "xib", "kml", "gpx", "opml", "nuspec", "iml", "xliff", "xlf", "dtd":
		return langXML
	case "vue":
		return langVue
	case "templ":
		return langTempl
	case "tmpl", "gotmpl", "gohtml", "tpl":
		return langGoTmpl
	case "dockerfile", "containerfile":
		return langDocker
	case "mk", "mak", "make":
		return langMake
	case "bat", "cmd":
		return langBatch
	case "sed":
		return langSed
	case "clj", "cljs", "cljc", "edn":
		return langClojure
	case "css":
		return langCSS
	case "scss":
		return langSCSS
	case "sass":
		return langSass
	case "tex", "aux", "toc", "sty", "cls", "ltx", "bib":
		return langTeX
	case "typ":
		return langTypst
	case "ini", "cfg", "inf", "gitconfig", "editorconfig", "desktop", "pylintrc":
		return langINI
	case "properties":
		return langProperties
	case "service", "socket", "device", "mount", "automount", "swap", "target", "path", "timer", "slice", "scope", "network", "netdev", "link", "container", "volume", "pod", "kube":
		return langSystemd
	case "diff", "patch", "rej":
		return langDiff
	case "sh-session", "shell-session":
		return langSession
	case "cr":
		return langCrystal
	case "ex", "exs":
		return langElixir
	case "erl", "hrl", "es", "escript":
		return langErlang
	case "hs", "lhs":
		return langHaskell
	case "elm":
		return langElm
	case "ml", "mli", "mll", "mly":
		return langOCaml
	case "fs", "fsi", "fsx":
		return langFSharp
	case "gleam":
		return langGleam
	case "odin":
		return langOdin
	case "v", "vsh":
		return langV
	case "cue":
		return langCue
	case "jsonnet", "libsonnet":
		return langJsonnet
	case "kdl":
		return langKDL
	case "graphql", "graphqls", "gql":
		return langGraphQL
	case "thrift":
		return langThrift
	case "jl":
		return langJulia
	case "nim", "nims", "nimble":
		return langNim
	case "r", "rprofile":
		return langR
	case "nix":
		return langNix
	case "hcl", "nomad":
		return langHCL
	case "tf", "tfvars", "tofu":
		return langTerraform
	case "rego":
		return langRego
	case "sql", "psql", "ddl":
		return langSQL
	case "vh":
		return langVerilog
	case "sv", "svh":
		return langSystemVerilog
	case "vhd", "vhdl":
		return langVHDL
	case "f90", "f95", "f03", "f08", "f", "for", "ftn":
		return langFortran
	case "asm", "nasm":
		return langNASM
	case "tcl", "tk":
		return langTcl
	case "ps1", "psm1", "psd1":
		return langPowerShell
	case "awk":
		return langAwk
	case "tape":
		return langVHS
	case "vim", "vimrc":
		return langVim
	case "cmake":
		return langCMake
	}
	return 0
}

func byFileName(name string) Lang {
	switch name {
	case ".bashrc", ".bash_profile", ".bash_login", ".bash_logout", ".profile", "bashrc", "PKGBUILD", "APKBUILD", ".envrc":
		return langBash
	case ".zshrc", ".zshenv", ".zprofile", ".zlogin", ".zlogout", "zshrc":
		return langZsh
	case "Cargo.lock", "Pipfile", "poetry.lock", "uv.lock", "flake.lock":
		if name == "flake.lock" {
			return langJSON
		}
		return langTOML
	case ".clang-format", ".clang-tidy", ".gemrc":
		return langYAML
	case "BUILD", "BUILD.bazel", "WORKSPACE", "MODULE.bazel", "Tiltfile", "SConstruct", "SConscript":
		return langPython
	case "Gemfile", "Rakefile", "Guardfile", "Podfile", "Brewfile", "Vagrantfile", "Fastfile", "Appfile", "Dangerfile", ".pryrc", ".irbrc", "Gemfile.lock":
		if name == "Gemfile.lock" {
			return 0
		}
		return langRuby
	case "Jenkinsfile":
		return langGroovy
	case "Dockerfile", "Containerfile", "dockerfile":
		return langDocker
	case "Makefile", "makefile", "GNUmakefile", "BSDmakefile":
		return langMake
	case "nginx.conf":
		return langNginx
	case ".gitconfig", ".editorconfig", "setup.cfg", "tox.ini", ".npmrc", ".pypirc", ".coveragerc", ".flake8":
		return langINI
	case "meson.build", "meson_options.txt", "meson.options":
		return langMeson
	case "CMakeLists.txt":
		return langCMake
	case ".vimrc", "_vimrc", ".gvimrc", ".exrc":
		return langVim
	case "rebar.config", "sys.config":
		return langErlang
	case "mix.lock":
		return langElixir
	case ".babelrc", ".eslintrc", ".prettierrc", "composer.lock", ".jshintrc":
		return langJSON
	}
	return 0
}

func byFirstLine(line string) Lang {
	if strings.HasPrefix(line, "#!") {
		return byShebang(line[2:])
	}
	if strings.HasPrefix(line, "<?xml") {
		return langXML
	}
	if hasFold(line, "<!doctype html") || hasFold(line, "<html") {
		return langHTML
	}
	return 0
}

func byShebang(s string) Lang {
	s = strings.TrimSpace(s)
	prog, rest, _ := strings.Cut(s, " ")
	if i := strings.LastIndexByte(prog, '/'); i >= 0 {
		prog = prog[i+1:]
	}
	if prog == "env" {
		rest = strings.TrimSpace(rest)
		for strings.HasPrefix(rest, "-") {
			_, rest, _ = strings.Cut(rest, " ")
			rest = strings.TrimSpace(rest)
		}
		prog, _, _ = strings.Cut(rest, " ")
	}
	for len(prog) > 0 && (isDigit(prog[len(prog)-1]) || prog[len(prog)-1] == '.') {
		prog = prog[:len(prog)-1]
	}
	switch prog {
	case "make", "gmake":
		return langMake
	case "sed", "gsed":
		return langSed
	case "sh", "bash", "dash", "ksh", "mksh", "ash":
		return langBash
	case "zsh":
		return langZsh
	case "fish":
		return langFish
	case "python", "pypy":
		return langPython
	case "node", "nodejs":
		return langJavaScript
	case "deno", "bun", "ts-node", "tsx":
		return langTypeScript
	case "ruby", "jruby", "rbx":
		return langRuby
	case "perl":
		return langPerl
	case "elixir":
		return langElixir
	case "escript":
		return langErlang
	case "julia":
		return langJulia
	case "Rscript":
		return langR
	case "awk", "gawk", "mawk", "nawk":
		return langAwk
	case "tclsh", "wish":
		return langTcl
	case "pwsh":
		return langPowerShell
	case "php":
		return langPHP
	case "lua", "luajit":
		return langLua
	case "groovy":
		return langGroovy
	}
	return 0
}
