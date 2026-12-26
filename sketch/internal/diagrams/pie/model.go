package pie

import (
	"tuios.dev/sketch/internal/diagrams/common"
	"tuios.dev/sketch/internal/js"
	"tuios.dev/sketch/internal/types"
)

type PieModel struct {
	title    string
	accTitle string
	accDescr string
	showData bool
	labels   []string
	values   map[string]float64
}

func buildPie(ast *PieAst, title string) *PieModel {
	model := &PieModel{showData: ast.showData, values: map[string]float64{}}
	for _, section := range ast.sections {
		label, value := section.label, section.value
		if value < 0 {
			types.Throw(`"`+label+`" has invalid value: `+js.Num(value)+`. Negative values are not allowed in pie charts. All slice values must be >= 0.`,
				types.CodeSemantic, types.ErrorInfo{Type: "pie"})
		}
		if _, ok := model.values[label]; !ok {
			model.labels = append(model.labels, label)
			model.values[label] = value
		}
	}
	model.title = ast.title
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
