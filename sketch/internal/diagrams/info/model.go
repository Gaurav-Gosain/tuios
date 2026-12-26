package info

import "tuios.dev/sketch/internal/diagrams/common"

type InfoModel struct {
	metadata common.Metadata
}

func buildInfo(ast *InfoAst, title string) *InfoModel {
	return &InfoModel{metadata: ast.metadata.Resolve(title)}
}
