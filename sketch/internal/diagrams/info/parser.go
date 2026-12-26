package info

import "tuios.dev/sketch/internal/diagrams/common"

const (
	T_showInfo = iota
	T_info
	T_accDescr
	T_accTitle
	T_title
	T_newline
)

var INFO_TOKENS = []*common.TokenType{
	common.Keyword("showInfo"),
	common.Keyword("info"),
	common.ACC_DESCR,
	common.ACC_TITLE,
	common.TITLE,
	common.NEWLINE,
	common.WHITESPACE,
	common.YAML,
	common.DIRECTIVE,
	common.SINGLE_LINE_COMMENT,
}

type InfoAst struct {
	metadata common.Metadata
}

func parseInfo(src string) *InfoAst {
	r := common.NewReader(common.Tokenize(src, INFO_TOKENS, "info"), INFO_TOKENS, "info")
	ast := &InfoAst{}

	r.SkipLines(T_newline)
	r.Expect(T_info)
	r.SkipLines(T_newline)
	if r.Accept(T_showInfo) {
		r.SkipLines(T_newline)
	}
	for r.Kind() != -1 {
		if !ast.metadata.Read(r, T_title, T_accTitle, T_accDescr) {
			r.Fail("a title or the end of input")
		}
		r.EndOfLine(T_newline)
	}
	return ast
}
