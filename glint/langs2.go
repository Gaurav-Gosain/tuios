package glint

const cFamily = fCall | fCharLit | fPreproc

const cKwBase = "break case continue default do else for goto if return switch while sizeof"

var cSpec = codeSpec{
	flags: cFamily | fCapsConst | fProp,
	line:  []string{"//"},
	block: []blockPair{{open: "/*", close: "*/"}},
	strs: []strKind{
		{open: "\"", close: "\"", cls: StringDouble},
	},
	kw: []kwGroup{
		{c: Keyword, words: cKwBase + " _Alignas _Alignof _Generic _Static_assert _Noreturn _Atomic"},
		{c: KeywordReserved, words: "auto const extern inline register restrict static typedef volatile"},
		{c: KeywordDeclaration, words: "struct union enum", role: roleType},
		{c: KeywordType, words: "char double float int long short signed unsigned void _Bool _Complex bool size_t ssize_t ptrdiff_t intptr_t uintptr_t int8_t int16_t int32_t int64_t uint8_t uint16_t uint32_t uint64_t wchar_t FILE"},
		{c: KeywordConstant, words: "NULL true false", role: roleValue},
	},
}

var cppSpec = codeSpec{
	flags: cFamily | fCppRaw | fCapsConst | fProp,
	line:  []string{"//"},
	block: []blockPair{{open: "/*", close: "*/"}},
	strs: []strKind{
		{open: "\"", close: "\"", cls: StringDouble},
	},
	prefixes: "L u U u8 R LR uR UR u8R",
	kw: []kwGroup{
		{c: Keyword, words: cKwBase + " catch try throw new delete co_await co_return co_yield alignas alignof asm static_assert static_cast dynamic_cast const_cast reinterpret_cast typeid requires noexcept decltype operator"},
		{c: KeywordReserved, words: "auto const constexpr consteval constinit extern inline mutable register static thread_local typedef volatile virtual explicit friend override final public private protected template typename export concept"},
		{c: KeywordDeclaration, words: "struct union enum class", role: roleType},
		{c: KeywordNamespace, words: "namespace using import module"},
		{c: KeywordType, words: "char char8_t char16_t char32_t double float int long short signed unsigned void bool wchar_t size_t int8_t int16_t int32_t int64_t uint8_t uint16_t uint32_t uint64_t"},
		{c: KeywordConstant, words: "nullptr NULL true false", role: roleValue},
		{c: KeywordPseudo, words: "this", role: roleValue},
	},
}

var objcSpec = codeSpec{
	flags: cFamily | fCapsType | fProp,
	line:  []string{"//"},
	block: []blockPair{{open: "/*", close: "*/"}},
	strs: []strKind{
		{open: "\"", close: "\"", cls: StringDouble},
	},
	prefixes: "@",
	kw: []kwGroup{
		{c: Keyword, words: cKwBase + " @try @catch @finally @throw @synchronized @autoreleasepool @selector @encode @protocol in"},
		{c: KeywordReserved, words: "const extern inline static typedef volatile @interface @implementation @end @property @synthesize @dynamic @class @public @private @protected @package @optional @required nonatomic atomic strong weak copy assign readonly readwrite"},
		{c: KeywordDeclaration, words: "struct union enum", role: roleType},
		{c: KeywordType, words: "char double float int long short signed unsigned void BOOL id instancetype SEL IMP Class NSInteger NSUInteger CGFloat"},
		{c: KeywordConstant, words: "nil Nil NULL YES NO true false", role: roleValue},
		{c: NameBuiltinPseudo, words: "self super", role: roleValue},
	},
	startX: "@",
}

var csSpec = codeSpec{
	flags:    fCall | fCharLit | fPreproc | fCapsType,
	line:     []string{"//"},
	block:    []blockPair{{open: "/*", close: "*/"}},
	prefixes: "@ $ $@ @$",
	startX:   "@",
	strs: []strKind{
		{open: "\"\"\"", close: "\"\"\"", cls: String, flags: sMulti | sRaw},
		{open: "\"", close: "\"", cls: String},
	},
	kw: []kwGroup{
		{c: Keyword, words: "as base break case catch checked continue default do else finally fixed for foreach goto if in is lock new return sizeof stackalloc switch throw try typeof unchecked unsafe using when while yield await async get set init add remove value where select from orderby group by into join let on equals ascending descending nameof"},
		{c: KeywordReserved, words: "abstract const event explicit extern implicit internal operator override params private protected public readonly ref out sealed static virtual volatile partial required file scoped"},
		{c: KeywordDeclaration, words: "class struct interface enum delegate record", role: roleType},
		{c: KeywordNamespace, words: "namespace"},
		{c: KeywordType, words: "bool byte char decimal double dynamic float int long object sbyte short string uint ulong ushort var void nint nuint"},
		{c: KeywordConstant, words: "true false null", role: roleValue},
		{c: KeywordPseudo, words: "this", role: roleValue},
	},
}

const javaKw = "assert break case catch continue default do else finally for if instanceof new return switch throw try while yield"

var javaSpec = codeSpec{
	flags: fCall | fCharLit | fDecorator | fCapsType | fCapsConst | fCapsCall,
	line:  []string{"//"},
	block: []blockPair{{open: "/*", close: "*/"}},
	strs: []strKind{
		{open: "\"\"\"", close: "\"\"\"", cls: String, flags: sMulti},
		{open: "\"", close: "\"", cls: String},
	},
	kw: []kwGroup{
		{c: Keyword, words: javaKw},
		{c: KeywordDeclaration, words: "abstract const final native private protected public static strictfp synchronized transient volatile throws extends implements sealed permits var"},
		{c: KeywordDeclaration, words: "class interface enum record", role: roleType},
		{c: KeywordNamespace, words: "package import"},
		{c: KeywordType, words: "boolean byte char double float int long short void"},
		{c: KeywordConstant, words: "true false null", role: roleValue},
		{c: NameBuiltinPseudo, words: "this super", role: roleValue},
	},
}

var kotlinSpec = codeSpec{
	flags: fCall | fCharLit | fDecorator | fCapsType | fCapsConst | fCapsCall | fProp,
	line:  []string{"//"},
	block: []blockPair{{open: "/*", close: "*/", nest: true}},
	strs:  []strKind{{open: "\"\"\"", close: "\"\"\"", cls: String, flags: sMulti | sRaw | sDollar}, {open: "\"", close: "\"", cls: String, flags: sDollar}},
	kw: []kwGroup{
		{c: Keyword, words: "as break continue do else for if in is return throw try catch finally when while by get set where"},
		{c: KeywordDeclaration, words: "abstract actual annotation companion const crossinline data enum expect external final infix inline inner internal lateinit noinline open operator out override private protected public reified sealed suspend tailrec vararg val var constructor init"},
		{c: KeywordDeclaration, words: "fun", role: roleFunc},
		{c: KeywordDeclaration, words: "class interface object typealias", role: roleType},
		{c: KeywordNamespace, words: "package import"},
		{c: KeywordConstant, words: "true false null", role: roleValue},
		{c: Keyword, words: "this super it", role: roleValue},
	},
}

var scalaSpec = codeSpec{
	flags:    fCall | fCharLit | fDecorator | fCapsType | fCapsCall | fNoMemberCall | fProp,
	line:     []string{"//"},
	block:    []blockPair{{open: "/*", close: "*/", nest: true}},
	strs:     []strKind{{open: "\"\"\"", close: "\"\"\"", cls: String, flags: sMulti | sRaw}, {open: "\"", close: "\"", cls: String}},
	prefixes: "s f raw",
	kw: []kwGroup{
		{c: Keyword, words: "case catch do else finally for forSome if match new return throw try while yield then end derives using given with extends"},
		{c: KeywordDeclaration, words: "abstract final implicit lazy override private protected sealed val var inline opaque transparent open export"},
		{c: KeywordDeclaration, words: "def", role: roleFunc},
		{c: KeywordDeclaration, words: "class object trait type enum", role: roleType},
		{c: KeywordNamespace, words: "package import"},
		{c: KeywordConstant, words: "true false null", role: roleValue},
		{c: Keyword, words: "this super", role: roleValue},
	},
}

var swiftSpec = codeSpec{
	flags: fCall | fDecorator | fSwiftRaw | fCapsType | fCapsCall | fProp,
	line:  []string{"//"},
	docs:  []string{"///"},
	block: []blockPair{{open: "/**", close: "*/", nest: true, cls: CommentSpecial}, {open: "/*", close: "*/", nest: true}},
	strs:  []strKind{{open: "\"\"\"", close: "\"\"\"", cls: String, flags: sMulti | sParen}, {open: "\"", close: "\"", cls: String, flags: sParen}},
	kw: []kwGroup{
		{c: Keyword, words: "as break case catch continue default defer do else fallthrough for guard if in is repeat return rethrows switch throw throws try where while async await some any"},
		{c: KeywordDeclaration, words: "associatedtype convenience deinit dynamic fileprivate final indirect init inout internal lazy let mutating nonisolated nonmutating open optional override private public required static subscript unowned var weak willSet didSet get set"},
		{c: KeywordDeclaration, words: "func", role: roleFunc},
		{c: KeywordDeclaration, words: "class struct enum protocol extension typealias actor", role: roleType},
		{c: KeywordNamespace, words: "import"},
		{c: KeywordConstant, words: "true false nil", role: roleValue},
		{c: Keyword, words: "self Self super", role: roleValue},
	},
}

var dartSpec = codeSpec{
	flags:    fCall | fDecorator | fCapsType | fCapsCall,
	line:     []string{"//"},
	block:    []blockPair{{open: "/*", close: "*/", nest: true}},
	prefixes: "r",
	strs: []strKind{
		{open: "\"\"\"", close: "\"\"\"", cls: StringDouble, flags: sMulti | sDollar},
		{open: "'''", close: "'''", cls: StringSingle, flags: sMulti | sDollar},
		{open: "\"", close: "\"", cls: StringDouble, flags: sDollar},
		{open: "'", close: "'", cls: StringSingle, flags: sDollar},
	},
	kw: []kwGroup{
		{c: Keyword, words: "assert async await break case catch continue default do else finally for if in is new on rethrow return switch throw try while yield sync when"},
		{c: KeywordDeclaration, words: "abstract base const covariant dynamic external factory final get interface late operator required sealed set static var extends implements with mixin"},
		{c: KeywordDeclaration, words: "class enum extension typedef", role: roleType},
		{c: KeywordNamespace, words: "import export library part of show hide as deferred"},
		{c: KeywordType, words: "bool double int num void Object String List Map Set Future Stream Never Null Function"},
		{c: KeywordConstant, words: "true false null", role: roleValue},
		{c: Keyword, words: "this super", role: roleValue},
	},
}

var groovySpec = codeSpec{
	flags: fCall | fDecorator | fCapsType | fCapsCall | fRegex,
	line:  []string{"//"},
	block: []blockPair{{open: "/**", close: "*/", cls: CommentSpecial}, {open: "/*", close: "*/"}},
	strs: []strKind{
		{open: "\"\"\"", close: "\"\"\"", cls: StringDouble, flags: sMulti | sDollar},
		{open: "'''", close: "'''", cls: StringSingle, flags: sMulti | sRaw},
		{open: "\"", close: "\"", cls: StringDouble, flags: sDollar},
		{open: "'", close: "'", cls: StringSingle},
	},
	kw: []kwGroup{
		{c: Keyword, words: javaKw + " as in def trait"},
		{c: KeywordDeclaration, words: "abstract final private protected public static synchronized transient volatile throws extends implements"},
		{c: KeywordDeclaration, words: "class interface enum", role: roleType},
		{c: KeywordNamespace, words: "package import"},
		{c: KeywordType, words: "boolean byte char double float int long short void"},
		{c: KeywordConstant, words: "true false null", role: roleValue},
		{c: NameBuiltinPseudo, words: "this super it", role: roleValue},
	},
}

var dSpec = codeSpec{
	flags:    fCall | fCharLit | fDecorator | fCapsType,
	line:     []string{"//"},
	block:    []blockPair{{open: "/*", close: "*/"}, {open: "/+", close: "+/", nest: true}},
	prefixes: "r q x",
	strs:     []strKind{{open: "\"", close: "\"", cls: String, flags: sMulti}, {open: "`", close: "`", cls: StringBacktick, flags: sMulti | sRaw}},
	kw: []kwGroup{
		{c: Keyword, words: "assert break case cast catch continue default delete do else finally for foreach foreach_reverse goto if in is new return switch throw try typeid typeof while with asm mixin scope"},
		{c: KeywordDeclaration, words: "abstract alias align auto const debug deprecated export extern final immutable inout lazy nothrow out override package pragma private protected public pure ref shared static synchronized version __gshared"},
		{c: KeywordDeclaration, words: "class struct interface enum union template", role: roleType},
		{c: KeywordNamespace, words: "module import"},
		{c: KeywordType, words: "bool byte cdouble cent cfloat char creal dchar double float idouble ifloat int ireal long real short ubyte ucent uint ulong ushort void wchar string size_t"},
		{c: KeywordConstant, words: "true false null", role: roleValue},
		{c: Keyword, words: "this super", role: roleValue},
	},
}

var glslSpec = codeSpec{
	flags: cFamily | fProp,
	line:  []string{"//"},
	block: []blockPair{{open: "/*", close: "*/"}},
	strs: []strKind{
		{open: "\"", close: "\"", cls: StringDouble},
	},
	kw: []kwGroup{
		{c: Keyword, words: "break case continue default discard do else for if return switch while"},
		{c: KeywordReserved, words: "attribute const uniform varying buffer shared coherent volatile restrict readonly writeonly centroid flat smooth noperspective patch sample in out inout layout invariant precise lowp mediump highp precision subroutine"},
		{c: KeywordDeclaration, words: "struct", role: roleType},
		{c: KeywordType, words: "void bool int uint float double vec2 vec3 vec4 dvec2 dvec3 dvec4 bvec2 bvec3 bvec4 ivec2 ivec3 ivec4 uvec2 uvec3 uvec4 mat2 mat3 mat4 mat2x2 mat2x3 mat2x4 mat3x2 mat3x3 mat3x4 mat4x2 mat4x3 mat4x4 sampler1D sampler2D sampler3D samplerCube sampler2DShadow sampler2DArray image2D atomic_uint"},
		{c: KeywordConstant, words: "true false", role: roleValue},
		{c: NameBuiltin, words: "gl_Position gl_FragCoord gl_FragColor gl_VertexID gl_InstanceID gl_FragDepth gl_PointSize gl_GlobalInvocationID gl_LocalInvocationID gl_WorkGroupID"},
	},
}

var hlslSpec = codeSpec{
	flags: cFamily | fProp,
	line:  []string{"//"},
	block: []blockPair{{open: "/*", close: "*/"}},
	strs: []strKind{
		{open: "\"", close: "\"", cls: StringDouble},
	},
	kw: []kwGroup{
		{c: Keyword, words: "break case continue default discard do else for if return switch while"},
		{c: KeywordReserved, words: "const extern static uniform volatile inline shared groupshared nointerpolation precise in out inout row_major column_major register packoffset linear centroid noperspective sample globallycoherent"},
		{c: KeywordDeclaration, words: "struct class interface cbuffer tbuffer typedef namespace", role: roleType},
		{c: KeywordType, words: "void bool int uint half float double min16float min10float min16int min12int min16uint float2 float3 float4 float2x2 float3x3 float4x4 int2 int3 int4 uint2 uint3 uint4 half2 half3 half4 bool2 bool3 bool4 matrix vector Texture2D Texture3D TextureCube SamplerState SamplerComparisonState RWTexture2D Buffer RWBuffer StructuredBuffer RWStructuredBuffer ByteAddressBuffer"},
		{c: KeywordConstant, words: "true false NULL", role: roleValue},
	},
}

var soliditySpec = codeSpec{
	flags:    fCall | fCapsType | fProp,
	line:     []string{"//"},
	block:    []blockPair{{open: "/*", close: "*/"}},
	prefixes: "hex unicode",
	strs:     []strKind{{open: "\"", close: "\"", cls: StringDouble}, {open: "'", close: "'", cls: StringSingle}},
	kw: []kwGroup{
		{c: Keyword, words: "break continue delete do else emit for if new return revert try catch while assembly unchecked using is"},
		{c: KeywordDeclaration, words: "abstract anonymous constant external immutable indexed internal override payable private public pure view virtual memory storage calldata returns modifier event error constructor receive fallback"},
		{c: KeywordDeclaration, words: "function", role: roleFunc},
		{c: KeywordDeclaration, words: "contract interface library struct enum type", role: roleType},
		{c: KeywordNamespace, words: "import pragma as from"},
		{c: KeywordType, words: "address bool string bytes byte int uint int8 int16 int32 int64 int128 int256 uint8 uint16 uint32 uint64 uint128 uint256 bytes1 bytes2 bytes4 bytes8 bytes16 bytes32 mapping fixed ufixed"},
		{c: KeywordConstant, words: "true false wei gwei ether seconds minutes hours days weeks", role: roleValue},
		{c: NameBuiltin, words: "msg block tx abi this super require assert keccak256 sha256 ecrecover addmod mulmod selfdestruct gasleft blockhash"},
	},
}

var protoSpec = codeSpec{
	flags: fCapsType,
	line:  []string{"//"},
	block: []blockPair{{open: "/*", close: "*/"}},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble}, {open: "'", close: "'", cls: StringSingle}},
	kw: []kwGroup{
		{c: Keyword, words: "returns stream to max reserved optional repeated required oneof extensions extend option weak public default json_name"},
		{c: KeywordDeclaration, words: "message enum service rpc group", role: roleType},
		{c: KeywordNamespace, words: "syntax edition package import"},
		{c: KeywordType, words: "double float int32 int64 uint32 uint64 sint32 sint64 fixed32 fixed64 sfixed32 sfixed64 bool string bytes map"},
		{c: KeywordConstant, words: "true false", role: roleValue},
	},
}

var zigSpec = codeSpec{
	flags:   fCall | fCharLit | fCapsType | fProp,
	line:    []string{"//"},
	docs:    []string{"//!"},
	lineStr: "\\\\",
	strs:    []strKind{{open: "\"", close: "\"", cls: String}},
	startX:  "@",
	kw: []kwGroup{
		{c: Keyword, words: "break catch continue defer else errdefer for if orelse resume return suspend switch try unreachable while async await nosuspend and or asm"},
		{c: KeywordReserved, words: "align allowzero anyframe callconv comptime const export extern inline linksection noalias noinline packed pub threadlocal usingnamespace var volatile"},
		{c: KeywordDeclaration, words: "fn", role: roleFunc},
		{c: KeywordDeclaration, words: "struct enum union error opaque test"},
		{c: KeywordType, words: "i8 i16 i32 i64 i128 isize u1 u8 u16 u32 u64 u128 usize f16 f32 f64 f80 f128 bool void noreturn type anyerror anytype anyopaque comptime_int comptime_float c_int c_uint c_long c_ulong c_char"},
		{c: KeywordConstant, words: "true false null undefined", role: roleValue},
	},
}

var phpSpec = codeSpec{
	flags: fCall | fDollarVar | fPHPHeredoc | fCapsType | fCapsCall,
	line:  []string{"//", "#"},
	block: []blockPair{{open: "/*", close: "*/"}},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble, flags: sMulti | sDollar}, {open: "'", close: "'", cls: StringSingle, flags: sMulti}, {open: "`", close: "`", cls: StringBacktick, flags: sMulti}},
	ci:    true,
	kw: []kwGroup{
		{c: Keyword, words: "and as break case catch clone continue declare default die do echo else elseif empty enddeclare endfor endforeach endif endswitch endwhile eval exit finally fn for foreach global goto if include include_once instanceof insteadof isset list match new or print require require_once return switch throw try unset while xor yield"},
		{c: KeywordDeclaration, words: "abstract const final private protected public readonly static var extends implements"},
		{c: KeywordDeclaration, words: "function", role: roleFunc},
		{c: KeywordDeclaration, words: "class interface trait enum", role: roleType},
		{c: KeywordNamespace, words: "namespace use"},
		{c: KeywordType, words: "array bool callable float int iterable mixed never object string void"},
		{c: KeywordConstant, words: "true false null", role: roleValue},
		{c: KeywordPseudo, words: "self parent static", role: roleValue},
	},
}

var rubySpec = codeSpec{
	flags: fCall | fNoCallSpace | fAtVar | fDollarVar | fSymbol | fKeySym | fHeredoc | fRegex | fRubyDoc | fPercentLit | fCapsType,
	line:  []string{"#"},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble, flags: sMulti | sHash}, {open: "'", close: "'", cls: StringSingle, flags: sMulti}, {open: "`", close: "`", cls: StringBacktick, flags: sMulti | sHash}},
	extra: "?!",
	kw: []kwGroup{
		{c: Keyword, words: "alias and begin break case defined? do else elsif end ensure for if in loop next not or redo rescue retry return then undef unless until when while yield raise require require_relative include extend prepend attr_reader attr_writer attr_accessor private protected public"},
		{c: Keyword, words: "def", role: roleFunc},
		{c: Keyword, words: "class module", role: roleType},
		{c: KeywordConstant, words: "true false nil", role: roleValue},
		{c: KeywordPseudo, words: "self super __FILE__ __LINE__ __method__", role: roleValue},
		{c: NameBuiltin, words: "puts print p pp lambda proc"},
	},
}

var luaSpec = codeSpec{
	flags: fCall | fLuaLong | fProp,
	line:  []string{"--"},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble}, {open: "'", close: "'", cls: StringSingle}, {open: "`", close: "`", cls: StringBacktick, flags: sBrace}},
	ops:   "+-*/%^#&~|<>=",
	punct: "()[]{},;.:",
	kw: []kwGroup{
		{c: Keyword, words: "break do else elseif end for goto if in repeat return then until while"},
		{c: KeywordDeclaration, words: "local"},
		{c: KeywordDeclaration, words: "function", role: roleFunc},
		{c: OperatorWord, words: "and or not"},
		{c: KeywordConstant, words: "true false nil", role: roleValue},
		{c: NameBuiltin, words: "assert collectgarbage dofile error getmetatable ipairs load loadfile next pairs pcall print rawequal rawget rawlen rawset require select setmetatable tonumber tostring type xpcall self string table math io os coroutine debug utf8 package _G _ENV"},
	},
}

var perlSpec = codeSpec{
	flags: fCall | fDollarVar | fHeredoc | fRegex | fPerlQuote,
	line:  []string{"#"},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble, flags: sMulti | sDollar}, {open: "'", close: "'", cls: StringSingle, flags: sMulti}, {open: "`", close: "`", cls: StringBacktick, flags: sMulti}},
	kw: []kwGroup{
		{c: Keyword, words: "continue do else elsif for foreach goto if last next redo return unless until while given when default and or not xor eq ne lt gt le ge cmp die eval exit wantarray"},
		{c: KeywordDeclaration, words: "my our local state use no require package BEGIN END"},
		{c: KeywordDeclaration, words: "sub", role: roleFunc},
		{c: NameBuiltin, words: "print printf say open close chomp chop push pop shift unshift splice split join keys values each exists delete defined length substr index sprintf sort reverse map grep ref bless scalar warn local lc uc"},
	},
}

var templSpec = codeSpec{
	flags: fCall | fCharLit | fGoTypes | fJSX,
	line:  []string{"//"},
	block: []blockPair{{open: "/*", close: "*/"}},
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
		{c: KeywordDeclaration, words: "templ css script", role: roleFunc},
	},
}
