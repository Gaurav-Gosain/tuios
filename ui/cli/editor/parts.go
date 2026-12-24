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
	list string
}

const week = `[{"day":"Mon","value":3,"_sample":true},{"day":"Tue","value":5,"_sample":true},{"day":"Wed","value":4,"_sample":true},{"day":"Thu","value":7,"_sample":true},{"day":"Fri","value":6,"_sample":true}]`

const hills = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAABgAAAAMAgMAAAAFXpXmAAAADFBMVEV8yP//4Ho/rnRWxIyRzGuKAAAANElEQVR42mNgwACi2CgQ4P8DIhv+/z/AwMWw+v//DwyrGFbt//+fC0gBuauA1Kr1r1atAgCUARXZA3mTdQAAAABJRU5ErkJggg=="

var parts = []part{
	{"Number", "stat", "12", `<card title="Number" role="error"><stat id="sample-1" label="" value="128" role="error"/></card>`, ""},
	{"Bars", "bar", "▃▆", `<card title="Bars" role="warning"><bar h="fill" x="day" y="value" role="warning" data='` + week + `'/></card>`, ""},
	{"Ring", "pie", "◕", `<card title="Ring" role="success"><pie style="donut" h="fill" label="name" v="value" data='[{"name":"Done","value":7,"_sample":true},{"name":"To do","value":3,"_sample":true}]'/></card>`, ""},
	{"List", "list", "≡", `<card title="List" role="series5"><list items='[{"text":"Milk","_sample":true},{"text":"Bread","_sample":true},{"text":"Apples","_sample":true}]'><text><c role="success">●</c> {item.text}</text></list></card>`, ""},
	{"Table", "table", "┼┼", `<card title="Table" role="info"><table rows='[{"name":"Ana","score":12,"_sample":true},{"name":"Ben","score":9,"_sample":true},{"name":"Caro","score":7,"_sample":true}]'><column field="name" title="Name" w="fill"/><column field="score" title="Score" align="right"/></table></card>`, ""},
	{"Button", "button", "Go", `<button kind="primary">Go</button>`, ""},
	{"Switch", "toggle", "◉", `<toggle name="switch" label="Lights" value="true"/>`, ""},
	{"Checkbox", "checkbox", "✓", `<checkbox name="switch" label="Done"/>`, ""},
	{"Text box", "input", "I▏", `<card title="To do" role="success"><form on-submit="add('state.todo', 'text', form.todo); set('state.todo_new', '')"><row gap="2" align="center"><input name="todo" bind="state.todo_new" placeholder="Type, then Enter" w="fill"/><button submit="true" kind="primary">Add</button></row></form><list items="state.todo"><checkbox name="done" label="{item.text}" bind="item.done"/></list><spacer h="1"/><button on-press="remove('state.todo', 'done')">Remove ticked</button></card>`, "todo"},
	{"Words", "text", "Aa", `<text>Hello!</text>`, ""},
	{"Picture", "image", "▟▙", `<card title="Picture" role="info"><image id="sample-1" alt="A picture" h="fill" src="` + hills + `"/></card>`, ""},
	{"Level", "gauge", "━╸", `<card title="Level" role="series5"><gauge id="sample-1" value="60" max="100" role="series5"/></card>`, ""},
}

var words = map[string]string{
	"stat": "Number", "bar": "Bars", "line": "Lines", "area": "Hills", "pie": "Ring", "gauge": "Level", "progress": "Level",
	"list": "List", "kv": "List", "table": "Table", "button": "Button", "toggle": "Switch", "checkbox": "Checkbox",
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
	case "Title", "Label", "Note", "Code", "Page of words":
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
	{"Bars", chart("bar", "x", "y", "")},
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
