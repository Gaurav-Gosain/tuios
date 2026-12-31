// Command new starts a terminal app on tuios.dev/ui.
//
//	go run tuios.dev/ui/new@latest myapp
//	go run tuios.dev/ui/new@latest --kind tml dashboard
//	go run tuios.dev/ui/new@latest --kind script ask
package main

import (
	"embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"text/template"
)

//go:embed templates
var templates embed.FS

const usage = `Usage: new [FLAGS] NAME

Make the folder NAME with a terminal app in it, ready to run.

Kinds:
  app      A Go program on tuios.dev/ui and Bubble Tea (the default)
  tml      One TML file that tuios tml run or kit run shows
  script   A shell script that asks with kit

Flags:
`

var kinds = []string{"app", "tml", "script"}

var nameRE = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fl := flag.NewFlagSet("new", flag.ContinueOnError)
	fl.SetOutput(stderr)
	kind := fl.String("kind", "app", "the kind of app: app, tml or script")
	module := fl.String("module", "", "the Go module path of an app (default: NAME)")
	noTidy := fl.Bool("no-tidy", false, "do not run go mod tidy in a new app")
	fl.Usage = func() {
		fmt.Fprint(stderr, usage)
		fl.PrintDefaults()
	}
	if err := fl.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fl.NArg() != 1 {
		fl.Usage()
		return 2
	}
	dir := fl.Arg(0)
	name := filepath.Base(dir)
	if !nameRE.MatchString(name) {
		fmt.Fprintf(stderr, "new: %q is not a good name. Use lower case letters, digits, - and _.\n", name)
		return 2
	}
	if !contains(kinds, *kind) {
		fmt.Fprintf(stderr, "new: %q is not a kind. Use app, tml or script.\n", *kind)
		return 2
	}
	if _, err := os.Stat(dir); err == nil {
		fmt.Fprintf(stderr, "new: %s exists. Give a new folder name.\n", dir)
		return 1
	}
	if *module == "" {
		*module = name
	}
	data := map[string]string{"Name": name, "Title": title(name), "Module": *module}
	if *noTidy {
		data["NoTidy"] = "true"
	}
	if err := write(dir, *kind, data); err != nil {
		fmt.Fprintf(stderr, "new: %v\n", err)
		return 1
	}
	switch *kind {
	case "app":
		if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module "+*module+"\n\ngo 1.26.0\n"), 0o644); err != nil { //nolint:gosec
			fmt.Fprintf(stderr, "new: %v\n", err)
			return 1
		}
		if !*noTidy {
			if err := tidy(dir, stderr); err != nil {
				fmt.Fprintf(stderr, "new: %v. Run go mod tidy in %s when you are online.\n", err, dir)
				return 1
			}
		}
		if *noTidy {
			fmt.Fprintf(stdout, "Made %s. Fetch the dependencies and run the app.\n\n  cd %s && go mod tidy && go run .\n", dir, dir)
		} else {
			fmt.Fprintf(stdout, "Made %s. Run it:\n\n  cd %s && go run .\n", dir, dir)
		}
	case "tml":
		fmt.Fprintf(stdout, "Made %s. Run it:\n\n  cd %s && tuios tml run app.tml\n", dir, dir)
	case "script":
		fmt.Fprintf(stdout, "Made %s. Run it:\n\n  sh %s/run.sh\n", dir, dir)
	}
	return 0
}

func write(dir, kind string, data map[string]string) error {
	root := path.Join("templates", kind)
	return fs.WalkDir(templates, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		src, err := templates.ReadFile(p)
		if err != nil {
			return err
		}
		t, err := template.New(p).Parse(string(src))
		if err != nil {
			return err
		}
		out := filepath.Join(dir, filepath.FromSlash(strings.TrimSuffix(strings.TrimPrefix(p, root+"/"), ".tmpl")))
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil { //nolint:gosec
			return err
		}
		mode := os.FileMode(0o644)
		if strings.HasSuffix(out, ".sh") {
			mode = 0o755
		}
		f, err := os.OpenFile(out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if err != nil {
			return err
		}
		if err := t.Execute(f, data); err != nil {
			_ = f.Close()
			return err
		}
		return f.Close()
	})
}

func tidy(dir string, stderr io.Writer) error {
	for _, args := range [][]string{
		{"get", "tuios.dev/ui@latest", "tuios.dev/ui/tea@latest"},
		{"mod", "tidy"},
	} {
		c := exec.Command("go", args...)
		c.Dir, c.Stdout, c.Stderr = dir, stderr, stderr
		if err := c.Run(); err != nil {
			return fmt.Errorf("go %s failed", strings.Join(args, " "))
		}
	}
	return nil
}

func title(name string) string {
	words := strings.FieldsFunc(name, func(r rune) bool { return r == '-' || r == '_' })
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
