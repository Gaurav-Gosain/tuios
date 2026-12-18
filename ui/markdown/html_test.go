package markdown

import "testing"

func TestCleanKeepsAnInlineTagWithoutAPartnerAsWritten(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"<b>x</b>", "**x**"},
		{"<B>x</STRONG>", "**x**"},
		{"<i>x</i> and <code>y</code>", "*x* and `y`"},
		{"<b>", "<b>"},
		{"<b>x", "<b>x"},
		{"a <B> b", "a <B> b"},
		{"<code>", "<code>"},
		{"</s>x<s>", "</s>x<s>"},
		{"<s><s>x</s>", "<s>~~x~~"},
		{"<b>x</b> <b>y", "**x** <b>y"},
		{"<i></i>", ""},
		{"<code></code>", ""},
		{"Use `<b>` for bold", "Use `<b>` for bold"},
		{"`<b>` and <b>x</b>", "`<b>` and **x**"},
		{"<b>a\nb</b>", "**a\nb**"},
		{"<kbd>ctrl</kbd>+<kbd>c</kbd>", "`ctrl`+`c`"},
		{"<b title=\"http://evil.example/x\">click", "click"},
		{"<b class=\"`\">a `b` c", "a `b` c"},
		{"<b\n# heading>x", "x"},
	} {
		if got := clean(c.src, Options{}); got != c.want {
			t.Errorf("clean(%q) = %q, want %q", c.src, got, c.want)
		}
	}
}
