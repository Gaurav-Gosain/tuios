package glint

var crystalSpec = codeSpec{
	flags: rubySpec.flags&^(fRubyDoc|fPercentLit) | fCharLit,
	line:  []string{"#"},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble, flags: sMulti | sHash}, {open: "`", close: "`", cls: StringBacktick, flags: sMulti | sHash}},
	extra: "?!",
	kw: []kwGroup{
		{c: Keyword, words: "abstract alias annotation as asm begin break case do else elsif end ensure enum extend for if in include lib macro next of out private protected require rescue return select sizeof struct super then typeof uninitialized union unless until verbatim when while with yield"},
		{c: Keyword, words: "def fun", role: roleFunc},
		{c: Keyword, words: "class module", role: roleType},
		{c: KeywordConstant, words: "true false nil", role: roleValue},
		{c: KeywordPseudo, words: "self", role: roleValue},
		{c: NameBuiltin, words: "puts print p pp raise property getter setter"},
	},
}

var elixirSpec = codeSpec{
	flags: fCall | fNoCallSpace | fAtVar | fSymbol | fKeySym | fCapsType,
	line:  []string{"#"},
	strs: []strKind{
		{open: "\"\"\"", close: "\"\"\"", cls: StringDoc, flags: sMulti | sHash},
		{open: "'''", close: "'''", cls: StringDoc, flags: sMulti | sHash},
		{open: "\"", close: "\"", cls: StringDouble, flags: sMulti | sHash},
		{open: "'", close: "'", cls: StringSingle, flags: sHash},
	},
	extra: "?!",
	kw: []kwGroup{
		{c: Keyword, words: "after case catch cond do else end fn for if import quote raise receive require rescue super throw try unless unquote use when with alias"},
		{c: KeywordDeclaration, words: "def defp defmacro defmacrop defguard defdelegate defstruct defexception defimpl defprotocol defoverridable", role: roleFunc},
		{c: KeywordDeclaration, words: "defmodule", role: roleType},
		{c: OperatorWord, words: "and or not in"},
		{c: KeywordConstant, words: "true false nil", role: roleValue},
		{c: NameBuiltinPseudo, words: "__MODULE__ __DIR__ __ENV__ __CALLER__", role: roleValue},
	},
}

var erlangSpec = codeSpec{
	flags:  fCall | fLowerConst,
	sigils: []sigil{{b: '?', cls: CommentPreproc}, {b: '#', cls: NameClass}, {b: '-', cls: CommentPreproc, first: true}},
	line:   []string{"%"},
	strs:   []strKind{{open: "\"", close: "\"", cls: StringDouble}},
	kw: []kwGroup{
		{c: Keyword, words: "after begin case catch cond end fun if let maybe of query receive try when else"},
		{c: OperatorWord, words: "and andalso band bnot bor bsl bsr bxor div not or orelse rem xor"},
		{c: NameBuiltin, words: "abs apply atom_to_list binary_to_list element erlang hd length list_to_atom list_to_binary is_atom is_binary is_integer is_list is_pid is_tuple self spawn spawn_link tl tuple_size throw exit error"},
		{c: KeywordConstant, words: "true false undefined ok", role: roleValue},
	},
}

var haskellSpec = codeSpec{
	flags: fCharLit | fCapsType | fCmdFirst,
	line:  []string{"--"},
	docs:  []string{"-- |", "-- ^", "-- $", "-- *", "--|", "--^"},
	block: []blockPair{{open: "{- |", close: "-}", nest: true, cls: CommentSpecial}, {open: "{-", close: "-}", nest: true}},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble}},
	extra: "'",
	kw: []kwGroup{
		{c: KeywordReserved, words: "case class data default deriving do else family forall foreign if import in infix infixl infixr instance let mdo module newtype of proc qualified rec then type where hiding as"},
		{c: KeywordConstant, words: "True False Nothing Just Left Right LT EQ GT otherwise", role: roleValue},
	},
}

var elmSpec = codeSpec{
	flags: fCharLit | fCapsType,
	line:  []string{"--"},
	block: []blockPair{{open: "{-", close: "-}", nest: true}},
	strs:  []strKind{{open: "\"\"\"", close: "\"\"\"", cls: String, flags: sMulti}, {open: "\"", close: "\"", cls: String}},
	kw: []kwGroup{
		{c: KeywordReserved, words: "alias as case else exposing if import in infix let module of port then type where effect command subscription"},
		{c: KeywordConstant, words: "True False Nothing Just", role: roleValue},
	},
}

var ocamlSpec = codeSpec{
	flags: fCharLit | fCapsType | fTypeAfterColon | fCmdFirst,
	block: []blockPair{{open: "(*", close: "*)", nest: true}},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble}},
	extra: "'",
	kw: []kwGroup{
		{c: Keyword, words: "and as assert begin class constraint do done downto else end exception external for fun function functor if in include inherit initializer lazy match method module mutable new nonrec object of open private rec sig struct then to try val virtual when while with"},
		{c: Keyword, words: "let", role: roleFunc},
		{c: Keyword, words: "type", role: roleType},
		{c: OperatorWord, words: "asr land lor lsl lsr lxor mod or not"},
		{c: KeywordType, words: "int float bool char string unit list array option ref exn bytes"},
		{c: KeywordConstant, words: "true false", role: roleValue},
	},
}

var fsharpSpec = codeSpec{
	flags:    fCall | fCharLit | fCapsType | fPreproc,
	line:     []string{"//"},
	block:    []blockPair{{open: "(*", close: "*)", nest: true}},
	prefixes: "@ $ $@ @$",
	strs:     []strKind{{open: "\"\"\"", close: "\"\"\"", cls: String, flags: sMulti | sRaw}, {open: "\"", close: "\"", cls: String, flags: sMulti}},
	extra:    "'",
	kw: []kwGroup{
		{c: Keyword, words: "abstract and as assert base begin class default delegate do done downcast downto elif else end exception extern for fun function global if in inherit inline interface internal lazy let match member module mutable namespace new not of open or override private public rec return select sig static struct then to try type upcast use val void when while with yield"},
		{c: KeywordType, words: "bool byte sbyte int16 uint16 int uint32 int64 uint64 nativeint unativeint char string decimal unit void float32 single float double bigint obj list seq option array"},
		{c: KeywordConstant, words: "true false null", role: roleValue},
	},
}

var gleamSpec = codeSpec{
	flags: fCall | fCapsType | fDecorator | fProp,
	line:  []string{"//"},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble, flags: sMulti}},
	kw: []kwGroup{
		{c: Keyword, words: "as assert case const echo if let panic todo use opaque pub"},
		{c: KeywordDeclaration, words: "fn", role: roleFunc},
		{c: KeywordDeclaration, words: "type", role: roleType},
		{c: KeywordNamespace, words: "import"},
		{c: KeywordConstant, words: "True False Nil", role: roleValue},
	},
}

var odinSpec = codeSpec{
	flags:  fCall | fCharLit | fCapsType | fProp,
	line:   []string{"//"},
	block:  []blockPair{{open: "/*", close: "*/", nest: true}},
	strs:   []strKind{{open: "\"", close: "\"", cls: String}, {open: "`", close: "`", cls: StringBacktick, flags: sRaw | sMulti}},
	startX: "#@",
	kw: []kwGroup{
		{c: Keyword, words: "asm auto_cast bit_set break case cast context continue defer distinct do dynamic else enum fallthrough for foreign if import in map not_in or_else or_return package proc return struct switch transmute typeid union using when where"},
		{c: KeywordType, words: "bool b8 b16 b32 b64 int i8 i16 i32 i64 i128 uint u8 u16 u32 u64 u128 uintptr f16 f32 f64 complex64 complex128 quaternion128 quaternion256 rune string cstring rawptr any byte"},
		{c: KeywordConstant, words: "true false nil", role: roleValue},
	},
}

var vSpec = codeSpec{
	flags:    fCall | fCharLit | fCapsType | fProp,
	line:     []string{"//"},
	block:    []blockPair{{open: "/*", close: "*/", nest: true}},
	strs:     []strKind{{open: "\"", close: "\"", cls: StringDouble, flags: sDollarBrace}, {open: "'", close: "'", cls: StringSingle, flags: sDollarBrace}},
	prefixes: "r c",
	kw: []kwGroup{
		{c: Keyword, words: "as asm assert atomic break const continue defer else enum for go goto if import in interface is isreftype lock match module mut none or pub return rlock select shared sizeof spawn static struct type typeof union unsafe volatile"},
		{c: KeywordDeclaration, words: "fn", role: roleFunc},
		{c: KeywordType, words: "bool string i8 i16 int i64 i128 u8 u16 u32 u64 u128 rune f32 f64 isize usize voidptr any"},
		{c: KeywordConstant, words: "true false nil", role: roleValue},
	},
}

var cueSpec = codeSpec{
	flags: fCapsType,
	line:  []string{"//"},
	strs:  []strKind{{open: "\"\"\"", close: "\"\"\"", cls: String, flags: sMulti}, {open: "\"", close: "\"", cls: String}, {open: "'", close: "'", cls: StringSingle}},
	kw: []kwGroup{
		{c: Keyword, words: "for if in let package import"},
		{c: KeywordType, words: "bool string bytes int float number null uint int8 int16 int32 int64 uint8 uint16 uint32 uint64"},
		{c: KeywordConstant, words: "true false null", role: roleValue},
	},
}

var jsonnetSpec = codeSpec{
	flags: fCall,
	line:  []string{"//", "#"},
	block: []blockPair{{open: "/*", close: "*/"}},
	strs:  []strKind{{open: "|||", close: "|||", cls: String, flags: sMulti | sRaw}, {open: "\"", close: "\"", cls: StringDouble}, {open: "'", close: "'", cls: StringSingle}},
	kw: []kwGroup{
		{c: Keyword, words: "assert else error for function if import importstr importbin in local tailstrict then"},
		{c: KeywordConstant, words: "true false null", role: roleValue},
		{c: KeywordPseudo, words: "self super std", role: roleValue},
	},
}

var kdlSpec = codeSpec{
	line:  []string{"//"},
	block: []blockPair{{open: "/*", close: "*/", nest: true}},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble}},
	extra: "-.",
	kw:    []kwGroup{{c: KeywordConstant, words: "true false null", role: roleValue}},
}

var graphqlSpec = codeSpec{
	flags: fCapsType | fDollarVar | fDecorator,
	line:  []string{"#"},
	strs:  []strKind{{open: "\"\"\"", close: "\"\"\"", cls: StringDoc, flags: sMulti}, {open: "\"", close: "\"", cls: String}},
	kw: []kwGroup{
		{c: Keyword, words: "query mutation subscription fragment on extend schema implements repeatable directive"},
		{c: KeywordDeclaration, words: "type interface union enum scalar input", role: roleType},
		{c: KeywordType, words: "Int Float String Boolean ID"},
		{c: KeywordConstant, words: "true false null", role: roleValue},
	},
}

var thriftSpec = codeSpec{
	flags: fCapsType,
	line:  []string{"//", "#"},
	docs:  []string{"///"},
	block: []blockPair{{open: "/*", close: "*/"}},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble}, {open: "'", close: "'", cls: StringSingle}},
	kw: []kwGroup{
		{c: Keyword, words: "namespace include cpp_include required optional oneway throws extends void"},
		{c: KeywordDeclaration, words: "struct union exception enum service typedef const senum", role: roleType},
		{c: KeywordType, words: "bool byte i8 i16 i32 i64 double string binary slist map list set"},
		{c: KeywordConstant, words: "true false", role: roleValue},
	},
}

var juliaSpec = codeSpec{
	flags: fCall | fNoCallSpace | fCharLit | fCapsType | fDecorator | fSymbol | fProp,
	line:  []string{"#"},
	block: []blockPair{{open: "#=", close: "=#", nest: true}},
	strs:  []strKind{{open: "\"\"\"", close: "\"\"\"", cls: String, flags: sMulti | sDollar}, {open: "\"", close: "\"", cls: String, flags: sDollar}, {open: "`", close: "`", cls: StringBacktick, flags: sDollar}},
	extra: "!",
	kw: []kwGroup{
		{c: Keyword, words: "baremodule begin break catch const continue do else elseif end export finally for global if import in isa let local macro module quote return try using where while"},
		{c: KeywordDeclaration, words: "function", role: roleFunc},
		{c: KeywordDeclaration, words: "struct mutable abstract primitive type", role: roleType},
		{c: KeywordType, words: "Any Bool Char Int Int8 Int16 Int32 Int64 Int128 UInt UInt8 UInt16 UInt32 UInt64 Float16 Float32 Float64 String Symbol Nothing Vector Matrix Array Dict Tuple"},
		{c: KeywordConstant, words: "true false nothing missing NaN Inf", role: roleValue},
	},
}

var nimSpec = codeSpec{
	flags:    fCall | fCharLit | fCapsType,
	line:     []string{"#"},
	docs:     []string{"##"},
	block:    []blockPair{{open: "##[", close: "]##", nest: true, cls: CommentSpecial}, {open: "#[", close: "]#", nest: true}},
	prefixes: "r R",
	strs:     []strKind{{open: "\"\"\"", close: "\"\"\"", cls: String, flags: sMulti | sRaw}, {open: "\"", close: "\"", cls: String}},
	kw: []kwGroup{
		{c: Keyword, words: "addr asm bind block break case cast concept const continue converter defer discard distinct do elif else end enum except export finally for from func if import include interface iterator let macro method mixin nil object of out ptr raise ref return static template try tuple type using var when while yield"},
		{c: KeywordDeclaration, words: "proc", role: roleFunc},
		{c: OperatorWord, words: "and or not xor shl shr div mod in notin is isnot"},
		{c: KeywordType, words: "int int8 int16 int32 int64 uint uint8 uint16 uint32 uint64 float float32 float64 bool char string cstring pointer seq array set void auto untyped typed"},
		{c: KeywordConstant, words: "true false", role: roleValue},
	},
}

var rSpec = codeSpec{
	flags: fCall,
	line:  []string{"#"},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble, flags: sMulti}, {open: "'", close: "'", cls: StringSingle, flags: sMulti}, {open: "`", close: "`", cls: StringBacktick}},
	extra: ".",
	kw: []kwGroup{
		{c: Keyword, words: "if else repeat while function for in next break return switch"},
		{c: KeywordConstant, words: "TRUE FALSE NULL NA NA_integer_ NA_real_ NA_character_ Inf NaN T F", role: roleValue},
		{c: NameBuiltin, words: "library require c list vector matrix data.frame print paste paste0 cat length names seq rep apply lapply sapply"},
	},
}

var matlabSpec = codeSpec{
	flags: fCall,
	line:  []string{"%"},
	block: []blockPair{{open: "%{", close: "%}"}},
	strs:  []strKind{{open: "\"", close: "\"", cls: String, flags: sDouble}},
	kw: []kwGroup{
		{c: Keyword, words: "break case catch classdef continue else elseif end for function global if otherwise parfor persistent return spmd switch try while arguments properties methods events enumeration"},
		{c: KeywordConstant, words: "true false pi Inf NaN eps", role: roleValue},
		{c: NameBuiltin, words: "disp fprintf sprintf zeros ones size length numel error warning plot figure"},
	},
}

var nixSpec = codeSpec{
	flags: fCall,
	line:  []string{"#"},
	block: []blockPair{{open: "/*", close: "*/"}},
	strs:  []strKind{{open: "''", close: "''", cls: StringDouble, flags: sMulti | sDollarBrace}, {open: "\"", close: "\"", cls: StringDouble, flags: sMulti | sDollarBrace}},
	extra: "-'",
	kw: []kwGroup{
		{c: Keyword, words: "assert else if in inherit let or rec then with"},
		{c: KeywordConstant, words: "true false null", role: roleValue},
		{c: NameBuiltin, words: "import builtins derivation abort throw baseNameOf dirOf fetchTarball map removeAttrs toString"},
	},
}

var hclSpec = codeSpec{
	flags: fHeredoc,
	line:  []string{"#", "//"},
	block: []blockPair{{open: "/*", close: "*/"}},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble, flags: sDollarBrace}},
	extra: "-",
	kw: []kwGroup{
		{c: Keyword, words: "for in if else endif endfor"},
		{c: KeywordDeclaration, words: "resource data variable output locals module provider terraform backend required_providers moved import check removed"},
		{c: KeywordConstant, words: "true false null", role: roleValue},
		{c: KeywordType, words: "string number bool list map set object tuple any"},
	},
}

var regoSpec = codeSpec{
	flags: fCall,
	line:  []string{"#"},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble}, {open: "`", close: "`", cls: StringBacktick, flags: sRaw}},
	kw: []kwGroup{
		{c: Keyword, words: "as default else every if in not some with contains"},
		{c: KeywordNamespace, words: "package import"},
		{c: KeywordConstant, words: "true false null", role: roleValue},
		{c: NameBuiltinPseudo, words: "input data", role: roleValue},
	},
}

var sqlSpec = codeSpec{
	ci:    true,
	line:  []string{"--"},
	block: []blockPair{{open: "/*", close: "*/"}},
	strs:  []strKind{{open: "'", close: "'", cls: StringSingle, flags: sMulti | sDouble}, {open: "\"", close: "\"", cls: StringDouble}, {open: "`", close: "`", cls: StringBacktick}},
	kw: []kwGroup{
		{c: Keyword, words: "add all alter and any as asc begin between by case cascade check column commit constraint create cross database default delete desc distinct drop else end exists explain foreign from full function grant group having if in index inner insert intersect into is join key left like limit not null offset on or order outer primary procedure references replace returning revoke right rollback schema select set table then to transaction trigger truncate union unique update using values view when where with recursive over partition window"},
		{c: KeywordType, words: "bigint binary bit blob bool boolean char date datetime decimal double float int integer interval json jsonb money numeric real serial smallint text time timestamp timestamptz uuid varchar"},
		{c: KeywordConstant, words: "true false", role: roleValue},
	},
}

const verilogKw = "always always_comb always_ff always_latch and assign automatic begin case casex casez default defparam disable else end endcase endfunction endgenerate endmodule endprimitive endspecify endtable endtask for forever fork function generate genvar if initial inout input join localparam module negedge nor not or output parameter posedge primitive reg repeat specify supply0 supply1 table task tri wait wand while wire wor xor"

var verilogSpec = codeSpec{
	flags:  fCall | fPreproc,
	line:   []string{"//"},
	block:  []blockPair{{open: "/*", close: "*/"}},
	strs:   []strKind{{open: "\"", close: "\"", cls: StringDouble}},
	startX: "$`",
	kw:     []kwGroup{{c: Keyword, words: verilogKw}, {c: KeywordType, words: "integer real time realtime logic bit byte shortint int longint signed unsigned"}},
}

var svSpec = codeSpec{
	flags:  fCall | fPreproc,
	line:   []string{"//"},
	block:  []blockPair{{open: "/*", close: "*/"}},
	strs:   []strKind{{open: "\"", close: "\"", cls: StringDouble}},
	startX: "$`",
	kw: []kwGroup{
		{c: Keyword, words: verilogKw + " assert assume class constraint cover covergroup endclass endgroup endinterface endpackage endprogram enum extends import interface modport package program property rand randc return sequence static struct typedef union unique virtual void"},
		{c: KeywordType, words: "integer real time realtime logic bit byte shortint int longint signed unsigned string chandle event"},
	},
}

var vhdlSpec = codeSpec{
	ci:    true,
	line:  []string{"--"},
	block: []blockPair{{open: "/*", close: "*/"}},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble}},
	kw: []kwGroup{
		{c: Keyword, words: "abs access after alias all and architecture array assert attribute begin block body buffer bus case component configuration constant disconnect downto else elsif end entity exit file for function generate generic group guarded if impure in inertial inout is label library linkage literal loop map mod nand new next nor not null of on open or others out package port postponed procedure process pure range record register reject rem report return rol ror select severity signal shared sla sll sra srl subtype then to transport type unaffected units until use variable wait when while with xnor xor"},
		{c: KeywordType, words: "bit bit_vector boolean character integer natural positive real std_logic std_logic_vector std_ulogic signed unsigned string time"},
		{c: KeywordConstant, words: "true false", role: roleValue},
	},
}

var fortranSpec = codeSpec{
	flags: fCall,
	ci:    true,
	line:  []string{"!"},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble, flags: sDouble}, {open: "'", close: "'", cls: StringSingle, flags: sDouble}},
	kw: []kwGroup{
		{c: Keyword, words: "allocate allocatable call case close contains continue cycle deallocate default dimension do else elseif end enddo endif exit forall format function go goto if implicit in inout intent interface module none only open out parameter pointer print private procedure program public read recursive result return save select stop subroutine target then to type use where while write"},
		{c: KeywordType, words: "integer real double precision complex character logical"},
		{c: KeywordConstant, words: ".true. .false.", role: roleValue},
	},
}

var nasmSpec = codeSpec{
	ci:     true,
	line:   []string{";"},
	strs:   []strKind{{open: "\"", close: "\"", cls: String}, {open: "'", close: "'", cls: String}, {open: "`", close: "`", cls: String}},
	startX: ".%$",
	kw: []kwGroup{
		{c: Keyword, words: "section segment global extern bits org align times equ db dw dd dq dt resb resw resd resq incbin default rel abs"},
		{c: NameBuiltin, words: "rax rbx rcx rdx rsi rdi rbp rsp r8 r9 r10 r11 r12 r13 r14 r15 eax ebx ecx edx esi edi ebp esp ax bx cx dx si di bp sp al bl cl dl ah bh ch dh"},
		{c: KeywordType, words: "byte word dword qword tword oword yword zword ptr"},
	},
}

var tclSpec = codeSpec{
	flags: fDollarVar,
	line:  []string{"#"},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble, flags: sMulti}},
	kw: []kwGroup{
		{c: Keyword, words: "after append array break catch cd close concat continue else elseif error eval exec exit expr for foreach format gets glob global if incr info join lappend lindex linsert list llength lrange lreplace lsearch lsort namespace open package puts pwd regexp regsub rename return scan set source split string switch then trace unset update uplevel upvar variable vwait while"},
		{c: KeywordDeclaration, words: "proc", role: roleFunc},
	},
}

var powershellSpec = codeSpec{
	flags: fCall | fDollarVar | fCmdFirst,
	ci:    true,
	line:  []string{"#"},
	block: []blockPair{{open: "<#", close: "#>"}},
	strs:  []strKind{{open: "@\"", close: "\"@", cls: StringHeredoc, flags: sMulti | sDollar}, {open: "@'", close: "'@", cls: StringHeredoc, flags: sMulti | sRaw}, {open: "\"", close: "\"", cls: StringDouble, flags: sMulti | sDollar}, {open: "'", close: "'", cls: StringSingle, flags: sMulti | sRaw | sDouble}},
	extra: "-",
	kw: []kwGroup{
		{c: Keyword, words: "begin break catch class continue data define do dynamicparam else elseif end enum exit filter finally for foreach from if in param process return switch throw trap try until using var while workflow"},
		{c: KeywordDeclaration, words: "function", role: roleFunc},
		{c: OperatorWord, words: "-and -or -not -xor -eq -ne -gt -ge -lt -le -like -notlike -match -notmatch -contains -notcontains -in -notin -replace -is -isnot -as -band -bor -f"},
		{c: KeywordConstant, words: "$true $false $null", role: roleValue},
	},
}

var awkSpec = codeSpec{
	flags: fCall | fRegex | fDollarVar,
	line:  []string{"#"},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble}},
	kw: []kwGroup{
		{c: Keyword, words: "BEGIN END BEGINFILE ENDFILE if else while for do break continue next nextfile exit return delete in getline print printf"},
		{c: KeywordDeclaration, words: "function func", role: roleFunc},
		{c: NameBuiltin, words: "NR NF FS OFS RS ORS FILENAME FNR SUBSEP RSTART RLENGTH ENVIRON ARGC ARGV length substr index split sub gsub match sprintf tolower toupper system close int sqrt exp log sin cos atan2 rand srand"},
	},
}

var vhsSpec = codeSpec{
	line: []string{"#"},
	strs: []strKind{{open: "\"", close: "\"", cls: StringDouble}, {open: "'", close: "'", cls: StringSingle}, {open: "`", close: "`", cls: StringBacktick}},
	kw: []kwGroup{
		{c: Keyword, words: "Output Set Type Sleep Hide Show Require Source Screenshot Copy Paste Env Wait Backspace Down Enter Escape Left Right Space Tab Up PageUp PageDown Ctrl Alt Shift"},
		{c: NameBuiltin, words: "Shell FontFamily FontSize Framerate PlaybackSpeed Height LetterSpacing TypingSpeed LineHeight Padding Theme LoopOffset Width BorderRadius Margin MarginFill WindowBar WindowBarSize CursorBlink"},
	},
}

var vimSpec = codeSpec{
	flags: fCall | fCmtFirst,
	line:  []string{"\""},
	strs:  []strKind{{open: "'", close: "'", cls: StringSingle, flags: sRaw | sDouble}, {open: "\"", close: "\"", cls: StringDouble}},
	extra: "#:",
	kw: []kwGroup{
		{c: Keyword, words: "if else elseif endif for endfor while endwhile try catch finally endtry return call let unlet set setlocal augroup autocmd au command execute exe echo echom echomsg normal silent map nmap vmap imap nnoremap vnoremap inoremap noremap source runtime syntax highlight hi filetype break continue"},
		{c: KeywordDeclaration, words: "function function! endfunction def enddef", role: roleFunc},
	},
}

var mesonSpec = codeSpec{
	flags: fCall,
	line:  []string{"#"},
	strs:  []strKind{{open: "'''", close: "'''", cls: String, flags: sMulti}, {open: "'", close: "'", cls: String}},
	kw: []kwGroup{
		{c: Keyword, words: "if elif else endif foreach endforeach break continue"},
		{c: OperatorWord, words: "and or not in"},
		{c: KeywordConstant, words: "true false", role: roleValue},
		{c: NameBuiltin, words: "project executable library shared_library static_library dependency declare_dependency subdir configure_file custom_target find_program files include_directories install_headers message error test meson"},
	},
}

var cmakeSpec = codeSpec{
	flags: fCall | fLuaLong,
	ci:    true,
	line:  []string{"#"},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble, flags: sMulti | sDollarBrace}},
	kw: []kwGroup{
		{c: Keyword, words: "if elseif else endif foreach endforeach while endwhile function endfunction macro endmacro return break continue"},
		{c: OperatorWord, words: "AND OR NOT STREQUAL EQUAL LESS GREATER MATCHES DEFINED EXISTS VERSION_LESS VERSION_GREATER"},
	},
}
