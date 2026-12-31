// Command score compares the recognizer and candidate corrections on the same recordings.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/tuios/voice"
)

var project = strings.Fields("Codex reviewer staging hotfix main main.go app.go server.go client.go README.md go.mod config.yaml test.json Dockerfile StartServer parseConfig LoadFile userID")
var vocab = voice.NewVocabulary(project...)
var lexicon = strings.Fields(strings.ToLower(strings.Join(project, " ") + " " + voice.Tools))

func words(s string) []string {
	var out []string
	for _, w := range strings.Fields(strings.ReplaceAll(strings.ToLower(s), "\n", " <nl> ")) {
		if t := strings.Trim(w, ".,!?;:\"“”'()…"); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func edits(a, b []string) int {
	d := make([]int, len(b)+1)
	for j := range d {
		d[j] = j
	}
	for i, x := range a {
		prev := d[0]
		d[0] = i + 1
		for j, y := range b {
			sub := prev
			if x != y {
				sub++
			}
			prev, d[j+1] = d[j+1], min(d[j]+1, d[j+1]+1, sub)
		}
	}
	return d[len(b)]
}

func rank(base string, alternatives ...string) string {
	best := base
	score := 0
	original := words(base)
	for _, s := range append([]string{base}, alternatives...) {
		ws := words(s)
		n := -edits(original, ws)
		for _, w := range ws {
			if slices.Contains(lexicon, w) {
				n += 3
			}
		}
		if n > score {
			best, score = s, n
		}
	}
	return best
}

func change(s string, punctuation bool) string {
	var b strings.Builder
	for _, p := range vocab.Correct(s, punctuation) {
		if p.Suggestion != "" {
			b.WriteString(p.Suggestion)
		} else {
			b.WriteString(p.Heard)
		}
	}
	return b.String()
}

type totals struct {
	count, n               int
	errors, changes, worse [6]int
}

func (t *totals) add(ref string, results []string) {
	t.count++
	ws := words(ref)
	t.n += len(ws)
	base := edits(ws, words(results[0]))
	for i, s := range results {
		e := edits(ws, words(s))
		t.errors[i] += e
		if s != results[0] {
			t.changes[i]++
		}
		if e > base {
			t.worse[i]++
		}
	}
}

func read(file string, ptr any) {
	data, e := os.ReadFile(file)
	if e != nil {
		panic(e)
	}
	if e = json.Unmarshal(data, ptr); e != nil {
		panic(e)
	}
}

func main() {
	table := map[string]*totals{}
	files, e := filepath.Glob("*.asr")
	if e != nil || len(files) == 0 {
		panic("No results. Run wordbench first.")
	}
	for _, file := range files {
		var sample struct {
			Voice, Ref string
			Plain      bool
		}
		var r struct{ Base, Alt, Bias string }
		read(file, &r)
		read(strings.TrimSuffix(file, ".asr")+".json", &sample)
		results := []string{r.Base, r.Bias, rank(r.Base, r.Alt, r.Bias), change(r.Base, false), change(r.Base, true), change(r.Bias, false)}
		groups := []string{sample.Voice, "all"}
		if sample.Plain {
			groups = []string{"plain"}
		}
		for _, g := range groups {
			if table[g] == nil {
				table[g] = &totals{}
			}
			table[g].add(sample.Ref, results)
		}
		fmt.Printf("%s %q | %q | %q | %q\n", file, sample.Ref, r.Base, results[3], r.Bias)
	}
	fmt.Println("voice clips words baseline hints reranked corrected punctuation hints+corrected")
	for _, g := range []string{"alba", "joe", "kristin", "ljspeech", "mike", "all", "plain"} {
		if t := table[g]; t != nil {
			fmt.Print(g, " ", t.count, " ", t.n)
			for _, v := range t.errors {
				fmt.Printf(" %d(%.2f%%)", v, 100*float64(v)/float64(t.n))
			}
			fmt.Println(" changed", t.changes, " worse", t.worse)
		}
	}
}
