package rows

import (
	"encoding/json"
	"errors"
	"strings"

	"tuios.dev/tml"
)

// Share makes an independent sample app. It keeps the design and its labels,
// removes actions and external resources, and rebuilds data from the fields
// that the parts use. It never copies a source's rows or its configuration.
func Share(doc *tml.Node) (*tml.Node, error) {
	if doc == nil || doc.Type != "tml" {
		return nil, errors.New("cannot copy this document. Open a TML app")
	}
	copyDoc := doc.Clone()
	state, err := tml.NewStore(nil, nil)
	if err != nil {
		return nil, err
	}
	var failure error
	copyDoc.Walk(func(n *tml.Node, _ string) bool {
		if failure != nil {
			return false
		}
		if n.IsText() {
			if pathText(n.Text) {
				n.Text = "Sample"
			}
			return false
		}
		children := n.Children[:0]
		for _, ch := range n.Children {
			if ch.Type != "data" {
				children = append(children, ch)
			}
		}
		n.Children = children
		switch n.Type {
		case "a":
			*n = *tml.TextNode("Sample")
			return false
		case "image", "code", "markdown", "diff", "mermaid":
			*n = tml.Node{Type: "text", Children: []*tml.Node{tml.TextNode("Sample")}}
			return false
		case "stat":
			if !strings.Contains(n.AttrString("value"), "{") {
				n.SetAttr("value", tml.StringValue("42"))
			}
		}
		attrs := n.Attrs[:0]
		for _, a := range n.Attrs {
			typ, _ := tml.AttrTypeOf(n.Type, a.Name)
			if typ == tml.TAction || a.Name == "cmd" || n.Type == "tml" && a.Name == "state" {
				continue
			}
			if typ == tml.TData {
				data := examples(n, a.Name)
				if a.Value.Kind == tml.KindArray {
					raw, err := json.Marshal(data)
					if err != nil {
						failure = err
						return false
					}
					a.Value.Raw = raw
				} else if path := a.Value.Text(); strings.HasPrefix(path, "state.") {
					if _, err := state.Set(path, data); err != nil {
						failure = err
						return false
					}
				}
			} else if a.Value.Kind == tml.KindString && pathText(a.Value.Str) {
				a.Value = tml.StringValue("Sample")
			}
			attrs = append(attrs, a)
		}
		n.Attrs = attrs
		return true
	})
	if failure != nil {
		return nil, failure
	}
	if len(state.State()) > 0 {
		raw, err := json.Marshal(state.State())
		if err != nil {
			return nil, err
		}
		copyDoc.SetAttr("state", tml.Value{Kind: tml.KindObject, Raw: raw})
	}
	limits := tml.PersonLimits()
	checked, _, err := tml.Check(tml.FormatXML(copyDoc), &tml.ValidateOptions{Limits: &limits})
	if err != nil {
		return nil, err
	}
	return checked, nil
}

func pathText(s string) bool {
	return strings.ContainsAny(s, "/\\") || strings.Contains(s, "file:")
}

func examples(n *tml.Node, attr string) []any {
	values := []any{8.0, 13.0, 5.0}
	if attr == "values" {
		return values
	}
	label, amount := n.AttrString("x"), n.AttrString("y")
	switch n.Type {
	case "pie":
		label, amount = n.AttrString("label"), n.AttrString("v")
	case "tree":
		label = n.AttrString("label")
		if label == "" {
			label = "name"
		}
	case "table":
	case "bar", "area", "line", "heatmap", "map":
		if label == "" && amount == "" {
			return values
		}
	default:
		return []any{"Sample A", "Sample B", "Sample C"}
	}
	data := make([]any, len(values))
	for i, value := range values {
		row := map[string]any{"_sample": true}
		name := "Sample " + string(rune('A'+i))
		if label != "" {
			row[label] = name
		}
		for key := range strings.SplitSeq(amount, ",") {
			if key = strings.TrimSpace(key); key != "" {
				row[key] = value
			}
		}
		if n.Type == "heatmap" {
			row[n.AttrString("v")] = value
		}
		for j, c := range n.Children {
			if c.Type == "column" {
				if j == 0 {
					row[c.AttrString("field")] = name
				} else {
					row[c.AttrString("field")] = value
				}
			}
		}
		data[i] = row
	}
	return data
}
