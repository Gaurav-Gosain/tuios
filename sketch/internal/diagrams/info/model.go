package info

import (
	"tuios.dev/sketch/internal/diagrams/common"
	"tuios.dev/sketch/internal/js"
)

type InfoModel struct {
	title    string
	accTitle string
	accDescr string
}

func buildInfo(ast *InfoAst, title string) *InfoModel {
	model := &InfoModel{title: ast.title}
	if model.title == "" {
		model.title = title
	}
	if ast.accTitle != "" {
		model.accTitle = js.TrimStart(ast.accTitle)
	}
	if ast.accDescr != "" {
		model.accDescr = common.DedentDescription(ast.accDescr)
	}
	return model
}
