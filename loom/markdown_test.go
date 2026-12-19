package loom

import (
	"strings"
	"testing"

	"tuios.dev/tml"
)

func TestCodeAndMarkdownDrawThroughTheKit(t *testing.T) {
	src := "<tml version=\"1\"><col>" +
		"<code lang=\"go\">func main() {}</code>" +
		"<markdown>Intro\n\n```tml\n&lt;tml version=\"1\"&gt;&lt;stat label=\"Tests\" value=\"412\"/&gt;&lt;/tml&gt;\n```\n\n- **bold** item</markdown>" +
		"</col></tml>"
	doc, _, err := tml.Check([]byte(src), nil)
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := s.Render(60, 12).String()
	for _, want := range []string{"func main() {}", "Intro", "412 Tests", "• bold item"} {
		if !strings.Contains(got, want) {
			t.Fatalf("no %q in:\n%s", want, got)
		}
	}
	for _, bad := range []string{"<stat", "**", "```"} {
		if strings.Contains(got, bad) {
			t.Fatalf("%q shows as text:\n%s", bad, got)
		}
	}
}
