package glint

var adaSpec = codeSpec{
	ci:    true,
	line:  []string{"--"},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble, flags: sDouble}},
	extra: "_",
	kw: []kwGroup{
		{c: Keyword, words: "abort abstract accept access aliased all array at begin body case constant declare delay delta digits do else elsif end entry exception exit for generic goto if interface is limited loop new null of others out overriding package pragma private protected raise range record renames requeue return reverse select separate some subtype synchronized tagged task terminate then type until use when while with"},
		{c: Keyword, words: "procedure function", role: roleFunc},
		{c: OperatorWord, words: "in and or not xor mod rem abs"},
	},
}

var bibtexSpec = codeSpec{
	line:   []string{"%"},
	strs:   []strKind{{open: "\"", close: "\"", cls: String, flags: sMulti}},
	extra:  "-",
	ops:    "=#",
	sigils: []sigil{{b: '@', cls: Keyword}},
}

var bicepSpec = codeSpec{
	flags:  fCall | fKeyColon | fKeyBrace,
	line:   []string{"//"},
	block:  []blockPair{{open: "/*", close: "*/"}},
	strs:   []strKind{{open: "'''", close: "'''", cls: StringSingle, flags: sMulti | sRaw}, {open: "'", close: "'", cls: StringSingle, flags: sDollarBrace}},
	sigils: []sigil{{b: '@', cls: NameAttribute}},
	kw: []kwGroup{
		{c: Keyword, words: "resource module param var output targetScope import existing for in if metadata type func with using extension assert"},
		{c: KeywordType, words: "string int bool object array"},
		{c: KeywordConstant, words: "true false", role: roleValue},
		{c: NameConstant, words: "null", role: roleValue},
	},
}

var capnpSpec = codeSpec{
	flags:  fCapsType,
	line:   []string{"#"},
	strs:   []strKind{{open: "\"", close: "\"", cls: StringDouble}},
	sigils: []sigil{{b: '@', cls: Text, loose: true}},
	kw: []kwGroup{
		{c: Keyword, words: "struct enum interface union group using import annotation extends"},
		{c: KeywordType, words: "const Void Bool Int8 Int16 Int32 Int64 UInt8 UInt16 UInt32 UInt64 Float32 Float64 Text Data List AnyPointer AnyStruct Capability"},
		{c: KeywordConstant, words: "true false", role: roleValue},
		{c: NameConstant, words: "void inf nan", role: roleValue},
	},
}

var dotSpec = codeSpec{
	ci:    true,
	line:  []string{"//", "#"},
	block: []blockPair{{open: "/*", close: "*/"}},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble, flags: sMulti}},
	kw:    []kwGroup{{c: Keyword, words: "graph digraph subgraph node edge strict"}},
}

var gitignoreSpec = codeSpec{
	flags:   fNameCls,
	nameCls: String,
	line:    []string{"#"},
	extra:   "-.",
	ops:     "!",
	punct:   "/",
}

var gnSpec = codeSpec{
	flags: fCall,
	line:  []string{"#"},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble}},
	kw: []kwGroup{
		{c: Keyword, words: "if else foreach"},
		{c: KeywordConstant, words: "true false", role: roleValue},
	},
}

var gomodSpec = codeSpec{
	line:  []string{"//"},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble}, {open: "`", close: "`", cls: StringBacktick}},
	extra: "-./",
	kw:    []kwGroup{{c: Keyword, words: "module go require replace exclude retract toolchain godebug tool ignore"}},
}

var haxeSpec = codeSpec{
	flags: fCall | fCapsType | fPreproc,
	line:  []string{"//"},
	block: []blockPair{{open: "/*", close: "*/"}},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble, flags: sMulti}, {open: "'", close: "'", cls: StringSingle, flags: sMulti | sDollarBrace}},
	kw: []kwGroup{
		{c: Keyword, words: "abstract break case cast catch class continue default do dynamic else enum extends extern final for if implements import in inline interface macro new operator overload override package private public return static switch throw try typedef untyped using var while"},
		{c: Keyword, words: "function", role: roleFunc},
		{c: KeywordType, words: "Int Float Bool String Void Dynamic Array Map"},
		{c: KeywordConstant, words: "true false", role: roleValue},
		{c: NameConstant, words: "null", role: roleValue},
		{c: NameBuiltinPseudo, words: "this super", role: roleValue},
	},
}

var httpSpec = codeSpec{
	line:  []string{"#", "//"},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble}},
	extra: "-",
	kw: []kwGroup{
		{c: NameFunction, words: "GET POST PUT DELETE PATCH HEAD OPTIONS CONNECT TRACE"},
	},
}

var justSpec = codeSpec{
	flags: fCall,
	line:  []string{"#"},
	strs: []strKind{
		{open: "'''", close: "'''", cls: StringSingle, flags: sMulti | sRaw},
		{open: "\"\"\"", close: "\"\"\"", cls: StringDouble, flags: sMulti},
		{open: "'", close: "'", cls: StringSingle, flags: sRaw},
		{open: "\"", close: "\"", cls: StringDouble},
		{open: "`", close: "`", cls: StringBacktick},
	},
	extra: "-",
	kw: []kwGroup{
		{c: Keyword, words: "set export import mod alias if else"},
		{c: KeywordConstant, words: "true false", role: roleValue},
	},
}

var kconfigSpec = codeSpec{
	flags: fCapsConst,
	line:  []string{"#"},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble}, {open: "'", close: "'", cls: StringSingle}},
	kw: []kwGroup{
		{c: Keyword, words: "config menuconfig choice endchoice comment menu endmenu if endif source mainmenu depends on select imply default range help prompt visible option modules optional transitional"},
		{c: KeywordType, words: "bool tristate string hex int def_bool def_tristate"},
	},
}

var linkerSpec = codeSpec{
	flags: fCapsConst,
	line:  []string{"//"},
	block: []blockPair{{open: "/*", close: "*/"}},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble}},
	kw: []kwGroup{
		{c: Keyword, words: "SECTIONS MEMORY ENTRY OUTPUT_FORMAT OUTPUT_ARCH INCLUDE PROVIDE PROVIDE_HIDDEN ASSERT INPUT GROUP OUTPUT SEARCH_DIR STARTUP PHDRS VERSION INSERT AFTER BEFORE"},
		{c: KeywordType, words: "NOLOAD DSECT COPY INFO OVERLAY"},
		{c: NameBuiltin, words: "KEEP SORT SORT_BY_NAME SORT_BY_ALIGNMENT FILL"},
	},
}

var ninjaSpec = codeSpec{
	flags:    fCmdFirst | fNameCls,
	firstCls: NameConstant,
	nameCls:  String,
	line:     []string{"#"},
	extra:    "-./+",
	sigils:   []sigil{{b: '$', cls: NameConstant}},
	kw: []kwGroup{
		{c: Keyword, words: "build default pool include subninja"},
		{c: Keyword, words: "rule", role: roleFunc},
		{c: NameBuiltin, words: "phony"},
	},
}

var pklSpec = codeSpec{
	flags: fCall,
	line:  []string{"//"},
	docs:  []string{"///"},
	block: []blockPair{{open: "/*", close: "*/"}},
	strs: []strKind{
		{open: "#\"\"\"", close: "\"\"\"#", cls: String, flags: sMulti | sRaw},
		{open: "\"\"\"", close: "\"\"\"", cls: String, flags: sMulti},
		{open: "#\"", close: "\"#", cls: String, flags: sRaw},
		{open: "\"", close: "\"", cls: String},
	},
	kw: []kwGroup{
		{c: Keyword, words: "amends import as extends module class typealias function local hidden fixed const abstract open external new let if else for when in is out throws read trace"},
		{c: KeywordConstant, words: "true false", role: roleValue},
		{c: NameConstant, words: "null", role: roleValue},
		{c: NameBuiltinPseudo, words: "this outer super", role: roleValue},
	},
}

var requirementsSpec = codeSpec{
	line:  []string{"#"},
	extra: "-.",
}

var rescriptSpec = codeSpec{
	flags: fCall | fProp,
	line:  []string{"//"},
	block: []blockPair{{open: "/*", close: "*/"}},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble}, {open: "`", close: "`", cls: StringBacktick, flags: sMulti | sDollarBrace}},
	kw: []kwGroup{
		{c: Keyword, words: "let rec type and module open include external if else switch when try catch exception for while in to downto mutable private constraint as assert lazy async await"},
		{c: KeywordType, words: "int float string bool unit array list option char"},
		{c: KeywordConstant, words: "true false", role: roleValue},
	},
}

var ronSpec = codeSpec{
	flags: fCapsType,
	line:  []string{"//"},
	block: []blockPair{{open: "/*", close: "*/", nest: true}},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble, flags: sMulti}},
	kw:    []kwGroup{{c: KeywordConstant, words: "true false", role: roleValue}},
}

var schemeSpec = codeSpec{
	flags:  fLispCall,
	line:   []string{";"},
	block:  []blockPair{{open: "#|", close: "|#", nest: true}},
	strs:   []strKind{{open: "\"", close: "\"", cls: String, flags: sMulti}},
	extra:  "-?!*+<>=/.%&:",
	startX: "*+!-?<>=/&%",
	ops:    "'`,@",
	punct:  "()[]",
	kw: []kwGroup{
		{c: Keyword, words: "define define-syntax define-record-type define-values define-module lambda let let* letrec letrec* let-values let*-values if cond case else when unless begin do set! quote quasiquote unquote and or delay syntax-rules import export library use-modules"},
		{c: NameConstant, words: "#t #f #true #false", role: roleValue},
		{c: NameBuiltin, words: "car cdr cons list append map for-each null? pair? eq? eqv? equal? length reverse display newline not apply vector vector-ref string-append error"},
	},
}

var sshConfigSpec = codeSpec{
	flags:    fCmdFirst,
	firstCls: Keyword,
	line:     []string{"#"},
	strs:     []strKind{{open: "\"", close: "\"", cls: StringDouble}},
}

var tablegenSpec = codeSpec{
	flags:  fTypeAfterColon | fPreproc,
	line:   []string{"//"},
	block:  []blockPair{{open: "/*", close: "*/", nest: true}},
	strs:   []strKind{{open: "[{", close: "}]", cls: StringOther, flags: sMulti | sRaw}, {open: "\"", close: "\"", cls: StringDouble}},
	sigils: []sigil{{b: '$', cls: NameTag}},
	kw: []kwGroup{
		{c: Keyword, words: "def defm defset defvar class multiclass let in include foreach if then else field assert dump"},
		{c: KeywordType, words: "bit bits int string list dag code"},
		{c: KeywordConstant, words: "true false", role: roleValue},
	},
}

var textprotoSpec = codeSpec{
	flags:   fNameCls,
	nameCls: NameAttribute,
	line:    []string{"#"},
	strs:    []strKind{{open: "\"", close: "\"", cls: StringDouble}, {open: "'", close: "'", cls: StringSingle}},
	kw:      []kwGroup{{c: KeywordConstant, words: "true false True False", role: roleValue}},
}

var tmuxSpec = codeSpec{
	flags:    fCmdFirst | fNameCls,
	nameCls:  NameProperty,
	firstCls: Keyword,
	line:     []string{"#"},
	strs:     []strKind{{open: "\"", close: "\"", cls: StringDouble}, {open: "'", close: "'", cls: StringSingle}},
	extra:    "-",
	sigils:   []sigil{{b: '@', cls: NameProperty}, {b: '-', cls: NameAttribute}},
}

var turtleSpec = codeSpec{
	line:   []string{"#"},
	strs:   []strKind{{open: "\"\"\"", close: "\"\"\"", cls: String, flags: sMulti}, {open: "'''", close: "'''", cls: String, flags: sMulti}, {open: "\"", close: "\"", cls: String}, {open: "'", close: "'", cls: String}},
	sigils: []sigil{{b: '@', cls: Keyword}},
	kw: []kwGroup{
		{c: Keyword, words: "PREFIX BASE"},
		{c: KeywordConstant, words: "true false", role: roleValue},
	},
}

var starlarkSpec = codeSpec{
	flags:    pythonSpec.flags &^ fProp,
	line:     pythonSpec.line,
	prefixes: pyPrefixes,
	strs:     pythonSpec.strs,
	kw:       pythonSpec.kw,
}
