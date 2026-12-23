package editor

import (
	"strings"

	"tuios.dev/tml"
	"tuios.dev/tml/edit"
)

type part struct {
	name string
	kind string
	mini string
	tml  string
}

const week = `[{"day":"Mon","value":3},{"day":"Tue","value":5},{"day":"Wed","value":4},{"day":"Thu","value":7},{"day":"Fri","value":6}]`

var parts = []part{
	{"Number", "stat", "12", `<card border="true" title="Number" role="error"><stat big="true" label="" value="128" role="error"/></card>`},
	{"Bars", "bar", "▃▆", `<card border="true" title="Bars" role="warning"><bar axis="false" h="fill" x="day" y="value" role="warning" data='` + week + `'/></card>`},
	{"Ring", "pie", "◕", `<card border="true" title="Ring" role="success"><pie style="donut" h="fill" label="name" v="value" data='[{"name":"Done","value":7},{"name":"To do","value":3}]'/></card>`},
	{"List", "list", "≡", `<card border="true" title="List" role="series5"><list items='["Milk","Bread","Apples"]'><text><c role="success">●</c> {item}</text></list></card>`},
	{"Table", "table", "┼┼", `<card border="true" title="Table" role="info"><table rows='[{"name":"Ana","score":12},{"name":"Ben","score":9},{"name":"Caro","score":7}]'><column field="name" title="Name" w="fill"/><column field="score" title="Score" align="right"/></table></card>`},
	{"Button", "button", "Go", `<button kind="primary">Go</button>`},
	{"Switch", "toggle", "◉", `<toggle name="switch" label="Lights" value="true"/>`},
	{"Words", "text", "Aa", `<text>Hello!</text>`},
	{"Level", "gauge", "━╸", `<card border="true" title="Level" role="series5"><gauge value="60" max="100" role="series5"/></card>`},
}

var words = map[string]string{
	"stat": "Number", "bar": "Bars", "line": "Lines", "area": "Hills", "pie": "Ring", "gauge": "Level", "progress": "Level",
	"list": "List", "kv": "List", "table": "Table", "button": "Button", "toggle": "Switch", "checkbox": "Switch",
	"text": "Words", "heading": "Title", "image": "Picture", "sparkline": "Little bars", "card": "Box", "input": "Text box",
	"textarea": "Text box", "select": "Choices", "radio": "Choices", "badge": "Label", "alert": "Note", "row": "Row", "col": "Column",
	"grid": "Grid", "tabs": "Tabs", "markdown": "Page of words", "code": "Code", "spacer": "Space",
}

func word(kind string) string {
	if w, ok := words[kind]; ok {
		return w
	}
	if kind == "" {
		return ""
	}
	w := strings.ReplaceAll(kind, "-", " ")
	return strings.ToUpper(w[:1]) + w[1:]
}

func tileOf(kind string) string {
	w := word(kind)
	switch w {
	case "Lines", "Hills", "Little bars":
		return "Bars"
	case "Title", "Label", "Note", "Code", "Page of words", "Text box":
		return "Words"
	case "Choices":
		return "Button"
	}
	for _, p := range parts {
		if p.name == w {
			return w
		}
	}
	return "Table"
}

type looks struct {
	name string
	make func(n *tml.Node, d series, inner string) string
}

type series struct{ data, label, value string }

func seriesOf(n *tml.Node) series {
	switch n.Type {
	case "bar", "line", "area":
		return series{n.AttrString("data"), n.AttrString("x"), n.AttrString("y")}
	case "pie":
		return series{n.AttrString("data"), n.AttrString("label"), n.AttrString("v")}
	case "table":
		s := series{data: n.AttrString("rows")}
		for _, c := range n.Children {
			switch {
			case c.Type != "column":
			case s.label == "":
				s.label = c.AttrString("field")
			case s.value == "":
				s.value = c.AttrString("field")
			}
		}
		return s
	}
	return series{}
}

func rest(n *tml.Node) string {
	out := ""
	for _, name := range []string{"id", "role", "w", "h", "grow", "if"} {
		if v := n.AttrString(name); v != "" {
			out += " " + edit.Attr(name, v)
		}
	}
	return out
}

func chart(tag, label, value, more string) func(*tml.Node, series, string) string {
	return func(n *tml.Node, d series, _ string) string {
		return "<" + tag + more + " " + edit.Attr(label, d.label) + " " + edit.Attr(value, d.value) + rest(n) + " " + edit.Attr("data", d.data) + "/>"
	}
}

func wordsAs(tag, more string) func(*tml.Node, series, string) string {
	return func(n *tml.Node, _ series, inner string) string {
		return "<" + tag + more + rest(n) + ">" + inner + "</" + tag + ">"
	}
}

var chartLooks = []looks{
	{"Bars", chart("bar", "x", "y", ` axis="false"`)},
	{"Lines", chart("line", "x", "y", ` axis="true"`)},
	{"Hills", chart("area", "x", "y", "")},
	{"Ring", chart("pie", "label", "v", ` style="donut"`)},
	{"Table", func(n *tml.Node, d series, _ string) string {
		size := ""
		if h := n.AttrString("h"); h != "" {
			size = " " + edit.Attr("h", h)
		}
		return "<table" + size + " " + edit.Attr("rows", d.data) + "><column " + edit.Attr("field", d.label) + " " + edit.Attr("title", word(d.label)) +
			` w="fill"/><column ` + edit.Attr("field", d.value) + " " + edit.Attr("title", word(d.value)) + ` align="right"/></table>`
	}},
}

var wordLooks = []looks{
	{"Words", wordsAs("text", "")},
	{"Title", wordsAs("heading", "")},
}

func looksOf(n *tml.Node) []looks {
	switch n.Type {
	case "bar", "line", "area", "pie", "table":
		if s := seriesOf(n); s.label != "" && s.value != "" {
			return chartLooks
		}
	case "text", "heading":
		return wordLooks
	}
	return nil
}
