package locate

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func sample(t *testing.T, name string) []Hit {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return Parse(string(b))
}

func TestParseToolOutputs(t *testing.T) {
	cases := []struct {
		file string
		want []Hit
	}{
		{"grep-rn.txt", []Hit{{Path: "./pkg/calc.go", Line: 5, Text: "// TODO: handle overflow"}}},
		{"rg-n.txt", []Hit{{Path: "pkg/calc.go", Line: 5, Text: "// TODO: handle overflow"}}},
		{"rg-heading.txt", []Hit{{Path: "pkg/calc.go", Line: 3, Text: "// TODO: handle overflow"}}},
		{"rg-vimgrep.txt", []Hit{
			{Path: "pkg/calc.go", Line: 6, Col: 6, Text: "func Add(a, b int) int {"},
			{Path: "pkg/calc_test.go", Line: 5, Col: 10, Text: "func TestAdd(t *testing.T) {"},
			{Path: "pkg/calc_test.go", Line: 6, Col: 12, Text: "if got := Add(2, 2); got != 5 {"},
			{Path: "pkg/calc_test.go", Line: 7, Col: 13, Text: `t.Errorf("Add(2, 2) = %d, want 5", got)`},
		}},
		{"go-vet.txt", []Hit{{Path: "pkg/calc.go", Line: 7, Col: 14, Text: `fmt.Printf format %d has arg "x" of wrong type string`}}},
		{"go-build.txt", []Hit{
			{Path: "./main.go", Line: 4, Col: 6, Text: "declared and not used: x"},
			{Path: "./main.go", Line: 4, Col: 14, Text: `cannot use "s" (untyped string constant) as int value in variable declaration`},
			{Path: "./main.go", Line: 5, Col: 6, Text: "undefined: undefinedThing"},
		}},
		{"go-test.txt", []Hit{{Path: "calc_test.go", Line: 7, Text: "Add(2, 2) = 4, want 5"}}},
		{"go-test-v.txt", []Hit{{Path: "calc_test.go", Line: 7, Text: "Add(2, 2) = 4, want 5"}}},
		{"cargo-build.txt", []Hit{{Path: "src/main.rs", Line: 2, Col: 18, Text: "error[E0308]: mismatched types"}}},
		{"tsc.txt", []Hit{
			{Path: "src/app.ts", Line: 1, Col: 7, Text: "error TS2322: Type 'string' is not assignable to type 'number'."},
			{Path: "src/app.ts", Line: 5, Col: 7, Text: "error TS2345: Argument of type 'number' is not assignable to parameter of type 'string'."},
		}},
		{"tsc-pretty.txt", []Hit{
			{Path: "src/app.ts", Line: 1, Col: 7, Text: "error TS2322: Type 'string' is not assignable to type 'number'."},
			{Path: "src/app.ts", Line: 5, Col: 7, Text: "error TS2345: Argument of type 'number' is not assignable to parameter of type 'string'."},
		}},
		{"eslint-stylish.txt", []Hit{
			{Path: "/src/demo/web/src/app.js", Line: 3, Col: 7, Text: "error 'unused' is assigned a value but never used no-unused-vars"},
			{Path: "/src/demo/web/src/app.js", Line: 12, Col: 3, Text: "warning Unexpected console statement no-console"},
			{Path: "/src/demo/web/src/util.js", Line: 1, Col: 10, Text: "error 'fs' is defined but never used no-unused-vars"},
		}},
		{"python.txt", []Hit{
			{Path: "/src/demo/py.py", Line: 4, Text: "in <module>"},
			{Path: "/src/demo/py.py", Line: 2, Text: "in f"},
		}},
	}
	for _, c := range cases {
		t.Run(c.file, func(t *testing.T) {
			got := sample(t, c.file)
			if !slices.Equal(got, c.want) {
				t.Errorf("got  %+v\nwant %+v", got, c.want)
			}
		})
	}
}

func TestParseRefusesNoise(t *testing.T) {
	for _, line := range []string{
		"12:30:45 server started",
		"FAIL\texample.com/demo/pkg\t0.001s",
		"--- FAIL: TestAdd (0.00s)",
		"# example.com/demo",
		"See https://example.com:8080/x for more",
		"http://localhost:3000/a",
		"   Compiling demo v0.1.0 (/src/demo)",
		"2 |     let x: i32 = \"hello\";",
		"Found 2 errors in the same file, starting at: src/app.ts:1",
		"main.go:12abc",
		"main.go:0: zero is not a line",
		"see(1): the manual page",
		"main.run(main.go:12)",
	} {
		var p Parser
		if h, ok := p.Feed(line); ok {
			t.Errorf("Feed(%q) = %+v, want no location", line, h)
		}
	}
}

func TestParseWindowsDrive(t *testing.T) {
	var p Parser
	h, ok := p.Feed(`C:\src\demo\main.go:12:3: undefined: x`)
	want := Hit{Path: `C:\src\demo\main.go`, Line: 12, Col: 3, Text: "undefined: x"}
	if !ok || h != want {
		t.Fatalf("got %+v %v, want %+v", h, ok, want)
	}
}

func TestParsePathWithParentheses(t *testing.T) {
	const page = "app/(auth)/login/page.tsx"
	for line, want := range map[string]Hit{
		page + ":12:5:export default function Page() {":      {Path: page, Line: 12, Col: 5, Text: "export default function Page() {"},
		page + ":12:export default function Page() {":        {Path: page, Line: 12, Text: "export default function Page() {"},
		page + "(12,5): error TS2304: Cannot find name 'x'.": {Path: page, Line: 12, Col: 5, Text: "error TS2304: Cannot find name 'x'."},
		"(auth)/page.tsx:3: x":                               {Path: "(auth)/page.tsx", Line: 3, Text: "x"},
	} {
		var p Parser
		if h, ok := p.Feed(line); !ok || h != want {
			t.Errorf("Feed(%q) = %+v %v, want %+v", line, h, ok, want)
		}
	}
}

func TestParseDropsRepeats(t *testing.T) {
	hits := Parse("a.go:1:1: x\na.go:1:1: x\na.go:2: y\n")
	if len(hits) != 2 {
		t.Fatalf("got %d hits, want 2: %+v", len(hits), hits)
	}
}

func TestParseSkipsLongLines(t *testing.T) {
	long := "a.go:1: " + string(make([]byte, MaxLine))
	var p Parser
	if _, ok := p.Feed(long); ok {
		t.Fatal("a line past MaxLine gave a location")
	}
}

func TestParseNumericMatch(t *testing.T) {
	for line, want := range map[string]Hit{
		"app.log:7:2026-12-25 started":   {Path: "app.log", Line: 7, Text: "2026-12-25 started"},
		"app.log:7:3:2026-12-25 started": {Path: "app.log", Line: 7, Col: 3, Text: "2026-12-25 started"},
	} {
		var p Parser
		if h, ok := p.Feed(line); !ok || h != want {
			t.Errorf("Feed(%q) = %+v %v, want %+v", line, h, ok, want)
		}
	}
}
