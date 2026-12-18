package markdown

import (
	"strings"
	"testing"
)

func TestAnHTMLLinkBecomesALinkTheParserReads(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"<A href=\"0 0\"></A>", ""},
		{"<a href=\"u\"></a>", ""},
		{"<a href=\"u\"><b></b></a>", ""},
		{"foo<a href=\"u\"> </a>bar", "foo bar"},
		{"<a href=\"a b\">x</a>", "[x](a%20b)"},
		{"<a href=\"f(1\">x</a>", "[x](f%281)"},
		{"<a href=\"a\nb\">x</a>", "[x](a%0Ab)"},
		{"<a href=\"a\x01b\">x</a>", "[x](a%01b)"},
		{"<a href=\"<ab\">x</a>", "[x](%3Cab)"},
		{"<a href=\"https://e.com/a\\\">x</a>", "[x](https://e.com/a%5C)"},
		{"<a href=\" https://e.com/a \">x</a>", "[x](https://e.com/a)"},
		{"<a href=\"https://e.com/wiki/Go_(language)\">Go</a>", "[Go](https://e.com/wiki/Go_(language))"},
		{"<a href=\"https://e.com/a?b=c\">x</a>", "[x](https://e.com/a?b=c)"},
		{"<a href=\"a<1\">x</a>", "[x](a<1)"},
		{"<a href=\"a<b\">x</a>", "[x](a%3Cb)"},
		{"<a href=\"`\">`</a>", "[`](%60)"},
		{"<a href=\"a<img>\">x</a>", "[x](a%3Cimg>)"},
		{"<a href=\"a<br>\">x</a>", "[x](a%3Cbr>)"},
		{"<a href=\"https://e.com/a\\b\">x</a>", "[x](https://e.com/a\\b)"},
		{"<a href=\"u\"><img alt=\"p\"></a>", "[\\[Image: p\\]](u)"},
		{"<a href=\"u\"><code>c[0]</code></a>", "[`c[0]`](u)"},
		{"<a href=\"a" + strings.Repeat("<", 342) + "\">x</a>", "[x](a" + strings.Repeat("<", 342) + ")"},
		{"line one<a href=\"u\"><br></a>line two", "line one  \nline two"},
		{"<a href=\"a\\(\">x</a>", "[x](a\\()"},
		{"<a href=\"(a\\)\">x</a>", "[x](%28a\\%29)"},
		{"<a href=\"a\\\\\">x</a>", "[x](a\\\\)"},
		{"foo<a href=\"u\"></br></a>bar", "foo  \nbar"},
	} {
		if got := clean(c.src, Options{}); got != c.want {
			t.Errorf("clean(%q) = %q, want %q", c.src, got, c.want)
		}
	}
}
