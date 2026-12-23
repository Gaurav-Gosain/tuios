package rows

import (
	"encoding/json"
	"errors"
	"strconv"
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
	sets := make(map[string][]any)
	var failure error
	sampleID := 0
	ids := map[string]bool{}
	doc.Walk(func(n *tml.Node, _ string) bool { ids[n.ID()] = true; return true })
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
		case "stat", "gauge", "progress":
			if !strings.Contains(n.AttrString("value"), "{") {
				if n.Type == "stat" {
					n.SetAttr("value", tml.StringValue("42"))
				} else {
					n.SetAttr("value", tml.NumberValue(0.5))
				}
				if n.ID() == "" {
					for {
						sampleID++
						id := "sample-" + strconv.Itoa(sampleID)
						if !ids[id] {
							n.SetAttr("id", tml.StringValue(id))
							break
						}
					}
				}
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
					sets[path] = combine(sets[path], data)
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
	if len(sets) > 0 {
		state, err := tml.NewStore(nil, nil)
		if err != nil {
			return nil, err
		}
		for path, data := range sets {
			if _, err := state.Set(path, data); err != nil {
				return nil, err
			}
		}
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
	s = strings.ToLower(s)
	return strings.ContainsAny(s, "/\\") || strings.Contains(s, "file:") || strings.Contains(s, ".csv") || strings.Contains(s, ".tsv") || strings.Contains(s, ".xlsx")
}

// A table and chart may read different columns from the same source.
func combine(old, data []any) []any {
	if len(old) != len(data) {
		return data
	}
	for i, item := range data {
		dst, ok := old[i].(map[string]any)
		if !ok {
			return data
		}
		src, _ := item.(map[string]any)
		for k, v := range src {
			if _, exists := dst[k]; !exists {
				dst[k] = v
			}
		}
	}
	return old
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
	case "list":
		item := n.AttrString("as")
		if item == "" {
			item = "item"
		}
		if !strings.Contains(string(tml.FormatXML(n)), item+".text") {
			return []any{"Sample A", "Sample B", "Sample C"}
		}
		label = "text"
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
