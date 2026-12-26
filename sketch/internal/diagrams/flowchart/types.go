// Package flowchart parses and draws Mermaid flowcharts.
package flowchart

import "tuios.dev/sketch/internal/types"

type LabelType = string

type FlowText struct {
	Text string
	Type LabelType
}

type FlowNode struct {
	ID         string
	Text       *string
	LabelType  LabelType
	Type       string
	Styles     []string
	Classes    []string
	Dir        string
	Props      map[string]string
	Link       *string
	LinkTarget *string
	Icon       string
	Form       string
	Pos        string
	Img        string
	Constraint string
	// nil for none.
	AssetWidth  *float64
	AssetHeight *float64
}

type FlowEdge struct {
	Start     string
	End       string
	Type      *string
	Text      string
	LabelType LabelType
	Stroke    *string
	Length    *int
	Style     []string
	Classes   []string
	ID        string
	// IsUserDefinedId is true when the author gave the edge its id.
	IsUserDefinedId bool
	Interpolate     string
	Animate         *bool
	Animation       *string
}

type FlowClassDef struct {
	ID         string
	Styles     []string
	TextStyles []string
}

type FlowSubgraph struct {
	ID        string
	Nodes     []string
	Title     string
	Classes   []string
	Dir       string
	LabelType LabelType
	// nil for none.
	Metadata map[string]types.YamlValue
}

type LinkInfo struct {
	Type   string
	Stroke string
	Length *int
	Text   *FlowText
	ID     *string
}

// DocItem is a string, a list of strings, or a `direction` statement.
type DocItem struct {
	Str   string
	List  []string
	IsDir bool
	// Value is the direction of a `direction` statement.
	Value  string
	IsList bool
}
