package glint

// Class is the kind of a token. The set is chroma's token types, so a theme
// written for chroma's CSS classes colours glint's tokens too. CSS gives the
// short class name.
type Class uint8

// The classes, grouped by category. Category gives the first class of a
// group.
const (
	Text Class = iota
	Error
	Other

	Keyword
	KeywordConstant
	KeywordDeclaration
	KeywordNamespace
	KeywordPseudo
	KeywordReserved
	KeywordType

	Name
	NameAttribute
	NameBuiltin
	NameBuiltinPseudo
	NameClass
	NameConstant
	NameDecorator
	NameEntity
	NameException
	NameFunction
	NameFunctionMagic
	NameProperty
	NameLabel
	NameNamespace
	NameOther
	NameTag
	NameVariable
	NameVariableClass
	NameVariableGlobal
	NameVariableInstance
	NameVariableMagic

	Literal
	LiteralDate

	String
	StringAffix
	StringBacktick
	StringChar
	StringDelimiter
	StringDoc
	StringDouble
	StringEscape
	StringHeredoc
	StringInterpol
	StringOther
	StringRegex
	StringSingle
	StringSymbol

	Number
	NumberBin
	NumberFloat
	NumberHex
	NumberInteger
	NumberIntegerLong
	NumberOct

	Operator
	OperatorWord

	Punctuation

	Comment
	CommentHashbang
	CommentMultiline
	CommentPreproc
	CommentPreprocFile
	CommentSingle
	CommentSpecial

	Generic
	GenericDeleted
	GenericEmph
	GenericError
	GenericHeading
	GenericInserted
	GenericOutput
	GenericPrompt
	GenericStrong
	GenericSubheading
	GenericTraceback
	GenericUnderline

	classCount
)

const cssNames = "" +
	"err" + "x" +
	"k" + "kc" + "kd" + "kn" + "kp" + "kr" + "kt" +
	"n" + "na" + "nb" + "bp" + "nc" + "no" + "nd" + "ni" + "ne" + "nf" + "fm" + "py" + "nl" + "nn" + "nx" + "nt" + "nv" + "vc" + "vg" + "vi" + "vm" +
	"l" + "ld" +
	"s" + "sa" + "sb" + "sc" + "dl" + "sd" + "s2" + "se" + "sh" + "si" + "sx" + "sr" + "s1" + "ss" +
	"m" + "mb" + "mf" + "mh" + "mi" + "il" + "mo" +
	"o" + "ow" +
	"p" +
	"c" + "ch" + "cm" + "cp" + "cpf" + "c1" + "cs" +
	"g" + "gd" + "ge" + "gr" + "gh" + "gi" + "go" + "gp" + "gs" + "gu" + "gt" + "gl"

// cssEnd holds the end of each class's name in cssNames.
var cssEnd = [classCount]uint16{
	0, 3, 4,
	5, 7, 9, 11, 13, 15, 17,
	18, 20, 22, 24, 26, 28, 30, 32, 34, 36, 38, 40, 42, 44, 46, 48, 50, 52, 54, 56, 58,
	59, 61,
	62, 64, 66, 68, 70, 72, 74, 76, 78, 80, 82, 84, 86, 88,
	89, 91, 93, 95, 97, 99, 101,
	102, 104,
	105,
	106, 108, 110, 112, 115, 117, 119,
	120, 122, 124, 126, 128, 130, 132, 134, 136, 138, 140, 142,
}

// CSS returns chroma's short CSS class name for c: "k" for a keyword, "s2"
// for a double-quoted string. Text has the empty name.
func (c Class) CSS() string {
	if c == Text || c >= classCount {
		return ""
	}
	return cssNames[cssEnd[c-1]:cssEnd[c]]
}

var categoryOf = [classCount]Class{}

func init() {
	cat := Text
	for c := Text; c < classCount; c++ {
		switch c {
		case Keyword, Name, Literal, String, Number, Operator, Punctuation, Comment, Generic:
			cat = c
		case Text, Error, Other:
			cat = c
		}
		categoryOf[c] = cat
	}
}

// Category returns the first class of c's group: Keyword for KeywordType,
// String for StringDouble, Comment for CommentSingle.
func (c Class) Category() Class {
	if c >= classCount {
		return Text
	}
	return categoryOf[c]
}
