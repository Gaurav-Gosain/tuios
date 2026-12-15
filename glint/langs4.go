package glint

// Languages on the shared scanners: config files, build files and Lisp.

var dockerSpec = codeSpec{
	flags: fDollarVar,
	ci:    true,
	line:  []string{"#"},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble}, {open: "'", close: "'", cls: StringSingle}},
	kw: []kwGroup{
		{c: Keyword, words: "from as run cmd label maintainer expose env add copy entrypoint volume user workdir arg onbuild stopsignal healthcheck shell"},
	},
}

var makeSpec = codeSpec{
	flags: fDollarVar,
	line:  []string{"#"},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble}, {open: "'", close: "'", cls: StringSingle}},
	extra: "-.",
	kw: []kwGroup{
		{c: Keyword, words: "ifeq ifneq ifdef ifndef else endif include -include sinclude define endef export unexport override vpath private"},
		{c: NameBuiltin, words: ".PHONY .SUFFIXES .DEFAULT .PRECIOUS .INTERMEDIATE .SECONDARY .DELETE_ON_ERROR .SILENT .ONESHELL .NOTPARALLEL"},
	},
}

var batchSpec = codeSpec{
	ci:    true,
	line:  []string{"::"},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble}},
	extra: "-",
	kw: []kwGroup{
		{c: CommentSingle, words: "rem"},
		{c: Keyword, words: "call cd chdir cls copy del dir echo endlocal erase exit for goto if in md mkdir move not path pause popd pushd rd ren rename rmdir set setlocal shift start title type do else exist defined errorlevel equ neq lss leq gtr geq"},
		{c: KeywordConstant, words: "on off nul con", role: roleValue},
	},
}

var sedSpec = codeSpec{
	flags: fRegex,
	line:  []string{"#"},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble}, {open: "'", close: "'", cls: StringSingle}},
}

var clojureSpec = codeSpec{
	flags:  fSymbol | fCharLit | fLispCall,
	line:   []string{";"},
	strs:   []strKind{{open: "\"", close: "\"", cls: String, flags: sMulti}},
	extra:  "-?!*+<>=/.'",
	startX: "*+!-?<>=/&.",
	ops:    "@^~#'`",
	punct:  "()[]{},",
	kw: []kwGroup{
		{c: Keyword, words: "defn defn- defmacro defmulti", role: roleFunc},
		{c: Keyword, words: "def defmethod defprotocol defrecord deftype defonce fn fn* let letfn loop recur if if-not when when-not when-let if-let cond condp case do doseq dotimes for try catch finally throw quote var ns require import use binding and or not -> ->> some-> as-> doto new set!"},
		{c: KeywordConstant, words: "true false nil", role: roleValue},
		{c: NameBuiltin, words: "map filter reduce first rest cons conj assoc dissoc get get-in update update-in str println print count seq vec vector list hash-map keys vals apply partial comp identity atom swap! reset! deref"},
	},
}

var cssSpec = codeSpec{
	flags:  fCall | fDecorator,
	block:  []blockPair{{open: "/*", close: "*/"}},
	strs:   []strKind{{open: "\"", close: "\"", cls: StringDouble}, {open: "'", close: "'", cls: StringSingle}},
	extra:  "-",
	startX: "-",
	kw: []kwGroup{
		{c: Keyword, words: "!important"},
		{c: KeywordConstant, words: "auto none inherit initial unset revert transparent currentColor solid dashed dotted block inline flex grid absolute relative fixed sticky hidden visible bold normal center left right top bottom", role: roleValue},
	},
}

var scssSpec = codeSpec{
	flags:  fCall | fDecorator | fDollarVar,
	line:   []string{"//"},
	block:  []blockPair{{open: "/*", close: "*/"}},
	strs:   []strKind{{open: "\"", close: "\"", cls: StringDouble, flags: sHash}, {open: "'", close: "'", cls: StringSingle, flags: sHash}},
	extra:  "-",
	startX: "-",
	kw: []kwGroup{
		{c: Keyword, words: "!important"},
		{c: KeywordConstant, words: "auto none inherit initial unset revert transparent currentColor solid dashed dotted block inline flex grid absolute relative fixed sticky hidden visible bold normal center left right top bottom", role: roleValue},
	},
}

var nginxSpec = codeSpec{
	flags: fDollarVar,
	line:  []string{"#"},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble}, {open: "'", close: "'", cls: StringSingle}},
	extra: "-.",
	kw: []kwGroup{
		{c: Keyword, words: "http server location upstream events stream map types if return rewrite include listen server_name root index alias try_files proxy_pass proxy_set_header fastcgi_pass add_header set error_page access_log error_log worker_processes worker_connections ssl_certificate ssl_certificate_key gzip keepalive_timeout client_max_body_size user pid"},
		{c: KeywordConstant, words: "on off", role: roleValue},
	},
}

var texSpec = codeSpec{
	flags: fBackslashCmd,
	line:  []string{"%"},
	ops:   "&^_~=",
	punct: "()[]{},;.:",
	strs:  []strKind{{open: "$$", close: "$$", cls: StringOther, flags: sMulti | sRaw}, {open: "$", close: "$", cls: StringOther, flags: sRaw}},
}

var typstSpec = codeSpec{
	flags:  fCall,
	line:   []string{"//"},
	block:  []blockPair{{open: "/*", close: "*/"}},
	strs:   []strKind{{open: "\"", close: "\"", cls: StringDouble}},
	startX: "#",
	extra:  "-",
	kw: []kwGroup{
		{c: Keyword, words: "#let #set #show #import #include #if #else #for #while #return #context let set show import include if else for while return in not and or none auto"},
		{c: KeywordConstant, words: "true false", role: roleValue},
	},
}
