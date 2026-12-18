package glint

var cudaSpec = codeSpec{
	flags:    cFamily | fCppRaw | fCapsConst | fProp,
	line:     []string{"//"},
	block:    []blockPair{{open: "/*", close: "*/"}},
	strs:     []strKind{{open: "\"", close: "\"", cls: StringDouble}},
	prefixes: "L u U u8 R LR uR UR u8R",
	kw: []kwGroup{
		{c: Keyword, words: cKwBase + " catch try throw new delete alignas alignof static_assert static_cast dynamic_cast const_cast reinterpret_cast typeid noexcept decltype operator"},
		{c: KeywordReserved, words: "auto const constexpr extern inline mutable register static thread_local typedef volatile virtual explicit friend override final public private protected template typename __global__ __device__ __host__ __shared__ __constant__ __managed__ __restrict__ __forceinline__ __noinline__ __launch_bounds__ __grid_constant__"},
		{c: KeywordDeclaration, words: "struct union enum class", role: roleType},
		{c: KeywordNamespace, words: "namespace using"},
		{c: KeywordType, words: "char double float int long short signed unsigned void bool size_t int8_t int16_t int32_t int64_t uint8_t uint16_t uint32_t uint64_t dim3 half half2 float2 float3 float4 int2 int3 int4 uint2 uint3 uint4 double2 cudaError_t cudaStream_t cudaEvent_t"},
		{c: KeywordConstant, words: "nullptr NULL true false", role: roleValue},
		{c: KeywordPseudo, words: "this", role: roleValue},
		{c: NameBuiltin, words: "threadIdx blockIdx blockDim gridDim warpSize __syncthreads __syncwarp __shfl_sync __shfl_down_sync __shfl_xor_sync atomicAdd atomicSub atomicMax atomicMin atomicCAS atomicExch __ldg"},
	},
}

var lispSpec = codeSpec{
	flags:  fSymbol | fLispCall,
	line:   []string{";"},
	block:  []blockPair{{open: "#|", close: "|#", nest: true}},
	strs:   []strKind{{open: "\"", close: "\"", cls: String, flags: sMulti}},
	extra:  "-?!*+<>=/.%&",
	startX: "*+!-?<>=/&%",
	ops:    "'`,@#",
	punct:  "()",
	sigils: []sigil{{b: '*', cls: NameBuiltinPseudo}},
	kw: []kwGroup{
		{c: NameBuiltin, words: "defun defmacro defgeneric defmethod", role: roleFunc},
		{c: NameBuiltin, words: "defclass defstruct deftype define-condition", role: roleType},
		{c: NameBuiltin, words: "defvar defparameter defconstant defpackage in-package lambda let let* flet labels macrolet symbol-macrolet if when unless cond case ecase typecase etypecase loop do do* dolist dotimes progn prog1 prog2 return return-from block tagbody go setf setq psetf incf decf push pop handler-case handler-bind restart-case ignore-errors unwind-protect declare declaim proclaim the function quote eval-when multiple-value-bind multiple-value-list destructuring-bind with-slots with-accessors with-open-file and or not catch throw error signal assert check-type"},
		{c: KeywordConstant, words: "t nil", role: roleValue},
		{c: NameBuiltin, words: "car cdr cons list append mapcar mapc reduce remove member length reverse nth first rest second third last format print princ prin1 terpri funcall apply make-instance make-hash-table gethash eq eql equal equalp null listp consp numberp stringp symbolp concatenate subseq intern"},
	},
}

var purescriptSpec = codeSpec{
	flags: fCharLit | fCapsType | fCmdFirst,
	line:  []string{"--"},
	block: []blockPair{{open: "{-", close: "-}", nest: true}},
	strs:  []strKind{{open: "\"\"\"", close: "\"\"\"", cls: StringDouble, flags: sMulti | sRaw}, {open: "\"", close: "\"", cls: StringDouble}},
	extra: "'",
	kw: []kwGroup{
		{c: KeywordReserved, words: "ado as case class data derive do else forall foreign hiding if import in infix infixl infixr instance let module newtype of then type where"},
		{c: KeywordConstant, words: "true false", role: roleValue},
	},
}

var rakuSpec = codeSpec{
	flags:  fCall | fRegex | fHeredoc,
	line:   []string{"#"},
	strs:   []strKind{{open: "\"", close: "\"", cls: StringDouble, flags: sMulti | sDollar | sBrace}, {open: "'", close: "'", cls: StringSingle, flags: sMulti}, {open: "｢", close: "｣", cls: String, flags: sMulti | sRaw}},
	extra:  "-'",
	sigils: []sigil{{b: '$', cls: NameVariable}, {b: '@', cls: NameVariable}, {b: '%', cls: NameVariable}, {b: '&', cls: NameVariable}},
	kw: []kwGroup{
		{c: Keyword, words: "if elsif else unless with orwith without while until loop repeat for given when default return last next redo die fail try CATCH CONTROL LEAVE ENTER KEEP UNDO FIRST NEXT LAST BEGIN END INIT start gather take do once lazy react supply whenever emit done so not and or xor andthen orelse eq ne lt gt le ge cmp leg x xx but does is handles of where as"},
		{c: KeywordDeclaration, words: "my our has state constant let temp anon augment supersede unit use need import require export proto multi only"},
		{c: KeywordDeclaration, words: "sub method submethod macro token rule regex", role: roleFunc},
		{c: KeywordDeclaration, words: "class role grammar module package enum subset", role: roleType},
		{c: KeywordConstant, words: "True False Nil Any Mu Inf NaN Empty", role: roleValue},
		{c: KeywordPseudo, words: "self callframe", role: roleValue},
		{c: KeywordType, words: "Int Str Num Rat Bool Array Hash List Map Set Bag Seq Range Pair Callable Code Block Routine Sub Method Regex Match IO Buf Blob Promise Channel Supply Cool Numeric Real Stringy Positional Associative"},
		{c: NameBuiltin, words: "say print put note printf sprintf dd elems keys values kv pairs map grep sort reverse join split push pop shift unshift splice slurp spurt lines words chars comb trim uc lc tc defined exit sleep"},
	},
}

var mojoSpec = codeSpec{
	flags:    fCall | fDecorator | fCapsConst | fProp,
	line:     []string{"#"},
	prefixes: pyPrefixes,
	strs: []strKind{
		{open: `"""`, close: `"""`, cls: StringDouble, flags: sMulti},
		{open: "'''", close: "'''", cls: StringSingle, flags: sMulti},
		{open: "\"", close: "\"", cls: StringDouble},
		{open: "'", close: "'", cls: StringSingle},
	},
	kw: []kwGroup{
		{c: Keyword, words: "assert async await break continue del elif else except finally for global if lambda nonlocal pass raise raises return try while with yield match case as capturing"},
		{c: KeywordDeclaration, words: "var let alias comptime inout owned borrowed mut out ref read deinit"},
		{c: Keyword, words: "def fn", role: roleFunc},
		{c: Keyword, words: "class struct trait", role: roleType},
		{c: KeywordNamespace, words: "import from"},
		{c: OperatorWord, words: "and or not in is"},
		{c: KeywordConstant, words: "True False None", role: roleValue},
		{c: NameBuiltinPseudo, words: "self Self", role: roleValue},
		{c: NameBuiltin, words: "print len range abs min max str int float bool list dict set tuple type isinstance"},
		{c: KeywordType, words: "Int Int8 Int16 Int32 Int64 UInt UInt8 UInt16 UInt32 UInt64 Float16 Float32 Float64 BFloat16 Bool String StringLiteral StringRef SIMD DType Scalar List Dict Optional Pointer UnsafePointer Tensor"},
	},
}

var gdscriptSpec = codeSpec{
	flags: fCall | fDecorator | fCapsConst | fCapsType | fProp,
	line:  []string{"#"},
	strs: []strKind{
		{open: `"""`, close: `"""`, cls: StringDouble, flags: sMulti},
		{open: "\"", close: "\"", cls: StringDouble},
		{open: "'", close: "'", cls: StringSingle},
	},
	sigils: []sigil{{b: '$', cls: StringOther}, {b: '%', cls: StringOther}},
	kw: []kwGroup{
		{c: Keyword, words: "if elif else for while match when break continue pass return in is as await yield breakpoint assert setget tool onready export remote master puppet remotesync mastersync puppetsync static"},
		{c: KeywordDeclaration, words: "var const enum signal extends class_name"},
		{c: KeywordDeclaration, words: "func", role: roleFunc},
		{c: KeywordDeclaration, words: "class", role: roleType},
		{c: OperatorWord, words: "and or not"},
		{c: KeywordConstant, words: "true false null PI TAU INF NAN", role: roleValue},
		{c: KeywordPseudo, words: "self super", role: roleValue},
		{c: KeywordType, words: "void bool int float"},
		{c: NameBuiltin, words: "preload load print push_error push_warning len range str abs clamp lerp min max randi randf sqrt sin cos is_instance_valid typeof get_node"},
	},
}

var wgslSpec = codeSpec{
	flags: fCall | fDecorator | fProp,
	line:  []string{"//"},
	block: []blockPair{{open: "/*", close: "*/", nest: true}},
	kw: []kwGroup{
		{c: Keyword, words: "if else loop for while break continue continuing return switch case default discard fallthrough"},
		{c: KeywordDeclaration, words: "var let const override alias enable requires diagnostic"},
		{c: KeywordDeclaration, words: "fn", role: roleFunc},
		{c: KeywordDeclaration, words: "struct", role: roleType},
		{c: KeywordConstant, words: "true false", role: roleValue},
		{c: KeywordType, words: "bool f16 f32 i32 u32 vec2 vec3 vec4 vec2f vec3f vec4f vec2i vec3i vec4i vec2u vec3u vec4u vec2h vec3h vec4h mat2x2 mat2x3 mat2x4 mat3x2 mat3x3 mat3x4 mat4x2 mat4x3 mat4x4 mat2x2f mat3x3f mat4x4f mat4x4h array atomic ptr sampler sampler_comparison texture_1d texture_2d texture_2d_array texture_3d texture_cube texture_cube_array texture_multisampled_2d texture_storage_1d texture_storage_2d texture_storage_2d_array texture_storage_3d texture_depth_2d texture_depth_2d_array texture_depth_cube texture_depth_multisampled_2d texture_external"},
		{c: KeywordReserved, words: "function private workgroup uniform storage read write read_write"},
	},
}

var prismaSpec = codeSpec{
	flags: fCall | fDecorator | fCapsType,
	line:  []string{"//"},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble}},
	kw: []kwGroup{
		{c: KeywordDeclaration, words: "model enum type view", role: roleType},
		{c: KeywordDeclaration, words: "datasource generator"},
		{c: KeywordConstant, words: "true false null", role: roleValue},
		{c: KeywordType, words: "String Int Float Boolean DateTime Json Bytes Decimal BigInt Unsupported"},
	},
}

var nuSpec = codeSpec{
	flags:    fDollarVar | fCmdFirst,
	firstCls: NameFunction,
	line:     []string{"#"},
	strs:     []strKind{{open: "\"", close: "\"", cls: StringDouble}, {open: "'", close: "'", cls: StringSingle, flags: sRaw}, {open: "`", close: "`", cls: StringBacktick, flags: sRaw}},
	extra:    "-",
	kw: []kwGroup{
		{c: Keyword, words: "if else for in loop while match break continue return try catch do where each par-each error make"},
		{c: KeywordDeclaration, words: "let mut const alias extern source source-env overlay hide"},
		{c: KeywordDeclaration, words: "def def-env", role: roleFunc},
		{c: KeywordNamespace, words: "use export module export-env"},
		{c: OperatorWord, words: "and or not xor mod bit-and bit-or bit-xor bit-shl bit-shr starts-with ends-with like not-like in not-in"},
		{c: KeywordConstant, words: "true false null", role: roleValue},
	},
}

var watSpec = codeSpec{
	flags:  fLispCall,
	line:   []string{";;"},
	block:  []blockPair{{open: "(;", close: ";)", nest: true}},
	strs:   []strKind{{open: "\"", close: "\"", cls: StringDouble}},
	extra:  "._",
	sigils: []sigil{{b: '$', cls: NameVariable}},
	punct:  "()",
	kw: []kwGroup{
		{c: Keyword, words: "module func param result local global memory table elem data type import export start mut offset declare item block loop if then else end br br_if br_table return call call_indirect return_call return_call_indirect drop select unreachable nop rec sub final struct field array"},
		{c: KeywordType, words: "i32 i64 f32 f64 v128 funcref externref anyref eqref i31ref structref arrayref nullref"},
		{c: NameBuiltin, words: "local.get local.set local.tee global.get global.set memory.size memory.grow memory.copy memory.fill i32.const i64.const f32.const f64.const i32.add i32.sub i32.mul i32.div_s i32.div_u i32.and i32.or i32.xor i32.shl i32.shr_s i32.shr_u i32.eq i32.ne i32.eqz i32.lt_s i32.lt_u i32.gt_s i32.gt_u i32.le_s i32.le_u i32.ge_s i32.ge_u i32.load i32.store i32.load8_u i32.load8_s i32.store8 i64.add i64.sub i64.mul i64.load i64.store i64.eq i64.eqz f32.add f64.add f64.mul f64.sub f64.div ref.null ref.func ref.is_null ref.cast ref.test struct.new struct.get struct.set array.new array.get array.set array.len"},
	},
}

var llvmSpec = codeSpec{
	flags:  fCall,
	line:   []string{";"},
	strs:   []strKind{{open: "\"", close: "\"", cls: StringDouble}},
	extra:  "._-$",
	sigils: []sigil{{b: '%', cls: NameVariable, loose: true}, {b: '@', cls: NameVariable, loose: true}, {b: '!', cls: NameAttribute, loose: true}, {b: '#', cls: NameAttribute, loose: true}},
	kw: []kwGroup{
		{c: Keyword, words: "define declare global constant private internal external linkonce linkonce_odr weak weak_odr common appending extern_weak available_externally hidden protected default dso_local dso_preemptable unnamed_addr local_unnamed_addr align section type opaque target datalayout triple attributes source_filename personality comdat any thread_local alias ifunc gc prefix prologue to label nuw nsw exact inbounds volatile atomic unordered monotonic acquire release acq_rel seq_cst syncscope nnan ninf nsz arcp contract afn reassoc fast tail musttail notail cleanup catch filter within unwind"},
		{c: OperatorWord, words: "ret br switch indirectbr invoke resume unreachable callbr fneg add fadd sub fsub mul fmul udiv sdiv fdiv urem srem frem shl lshr ashr and or xor extractelement insertelement shufflevector extractvalue insertvalue alloca load store fence cmpxchg atomicrmw getelementptr trunc zext sext fptrunc fpext fptoui fptosi uitofp sitofp ptrtoint inttoptr bitcast addrspacecast icmp fcmp phi select call va_arg landingpad catchpad cleanuppad catchswitch catchret cleanupret freeze eq ne ugt uge ult ule sgt sge slt sle oeq ogt oge olt ole one ord ueq une uno"},
		{c: KeywordType, words: "void i1 i8 i16 i32 i64 i128 half bfloat float double fp128 x86_fp80 ppc_fp128 ptr label metadata token x86_amx"},
		{c: KeywordConstant, words: "null undef poison zeroinitializer true false none", role: roleValue},
	},
}

var pascalSpec = codeSpec{
	flags: fCall,
	ci:    true,
	line:  []string{"//"},
	block: []blockPair{{open: "{", close: "}"}, {open: "(*", close: "*)"}},
	strs:  []strKind{{open: "'", close: "'", cls: StringSingle, flags: sDouble}},
	kw: []kwGroup{
		{c: Keyword, words: "and array as asm begin case class const constructor destructor div do downto else end except exports file finalization finally for goto if implementation in inherited initialization inline interface is label library mod not object of on or out packed program property raise record repeat resourcestring set shl shr then threadvar to try type unit until uses var while with xor override virtual abstract private protected public published strict overload reintroduce dynamic message forward external cdecl stdcall register safecall default read write index specialize generic absolute"},
		{c: Keyword, words: "function procedure", role: roleFunc},
		{c: KeywordType, words: "integer cardinal shortint smallint longint int64 byte word longword qword boolean bytebool wordbool longbool char ansichar widechar string ansistring widestring unicodestring shortstring real single double extended currency comp pointer pchar variant tobject"},
		{c: KeywordConstant, words: "true false nil self result", role: roleValue},
	},
}

var vbSpec = codeSpec{
	flags: fCall | fPreproc,
	ci:    true,
	line:  []string{"'"},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble, flags: sDouble}},
	kw: []kwGroup{
		{c: CommentSingle, words: "rem"},
		{c: Keyword, words: "addhandler addressof alias and andalso as byref byval call case catch class const continue declare default delegate dim directcast do each else elseif end endif enum erase error event exit finally for friend function get gettype global goto handles if implements imports in inherits interface is isnot let lib like loop me mod module mustinherit mustoverride mybase myclass namespace narrowing new next not of on operator option optional or orelse overloads overridable overrides paramarray partial private property protected public raiseevent readonly redim removehandler resume return select set shadows shared static step stop structure sub synclock then throw to try trycast typeof until using wend when while widening with withevents writeonly xor async await iterator yield key from where"},
		{c: KeywordType, words: "boolean byte char date decimal double integer long object sbyte short single string uinteger ulong ushort variant"},
		{c: KeywordConstant, words: "true false nothing", role: roleValue},
	},
}

var mermaidSpec = codeSpec{
	line:  []string{"%%"},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble}},
	ops:   "-=>.|<xo~*+&",
	punct: "()[]{},;:",
	kw: []kwGroup{
		{c: Keyword, words: "graph flowchart sequenceDiagram classDiagram stateDiagram stateDiagram-v2 erDiagram gantt pie journey gitGraph mindmap timeline quadrantChart requirementDiagram C4Context sankey-beta xychart-beta block-beta architecture-beta packet-beta kanban"},
		{c: Keyword, words: "participant actor loop alt else opt par and critical break rect note over left right of end subgraph direction class classDef style linkStyle click callback call href title section dateFormat axisFormat excludes includes todayMarker autonumber activate deactivate state as commit branch checkout merge cherry-pick showData accTitle accDescr"},
		{c: KeywordConstant, words: "TB TD BT RL LR", role: roleValue},
	},
}

var jinjaSpec = codeSpec{
	flags: fCall,
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble}, {open: "'", close: "'", cls: StringSingle}},
	kw: []kwGroup{
		{c: Keyword, words: "if elif else endif for endfor in block endblock extends include import from macro endmacro call endcall set endset with endwith filter endfilter raw endraw autoescape endautoescape trans endtrans pluralize as recursive ignore missing without context scoped required break continue do"},
		{c: OperatorWord, words: "and or not is"},
		{c: KeywordConstant, words: "true false none True False None", role: roleValue},
		{c: NameBuiltin, words: "loop super self varargs kwargs caller range lipsum dict cycler joiner namespace"},
	},
}

var liquidSpec = codeSpec{
	strs: []strKind{{open: "\"", close: "\"", cls: StringDouble}, {open: "'", close: "'", cls: StringSingle}},
	kw: []kwGroup{
		{c: Keyword, words: "if elsif else endif unless endunless case when endcase for endfor in break continue cycle tablerow endtablerow assign capture endcapture increment decrement include render layout section sections schema endschema style endstyle javascript endjavascript form endform paginate endpaginate raw endraw comment endcomment liquid echo with as by limit offset reversed"},
		{c: OperatorWord, words: "and or contains"},
		{c: KeywordConstant, words: "true false nil null empty blank", role: roleValue},
	},
}

var hbsSpec = codeSpec{
	strs:   []strKind{{open: "\"", close: "\"", cls: StringDouble}, {open: "'", close: "'", cls: StringSingle}},
	extra:  "-",
	sigils: []sigil{{b: '#', cls: Keyword}, {b: '/', cls: Keyword}, {b: '@', cls: NameVariable}, {b: '>', cls: Keyword}},
	kw: []kwGroup{
		{c: Keyword, words: "if unless each with else lookup log let in as yield outlet component"},
		{c: KeywordConstant, words: "true false null undefined", role: roleValue},
		{c: KeywordPseudo, words: "this", role: roleValue},
	},
}

var (
	langJinjaCode  = langDef{scan: scanCode, code: &jinjaSpec}
	langLiquidCode = langDef{scan: scanCode, code: &liquidSpec}
	langHbsCode    = langDef{scan: scanCode, code: &hbsSpec}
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

func init() {
	for i := range langTable {
		if t := langTable[i].tmpl; t != nil {
			t.init()
		}
	}
}
