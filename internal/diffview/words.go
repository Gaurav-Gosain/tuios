package diffview

import "github.com/Gaurav-Gosain/tuios/internal/linediff"

const wordsMax = 2000

// Words finds the parts of a line that changed between old and new, word by
// word: each run of letters and digits, each run of spaces and each other
// character is a word, the two lines are diffed as lists of words, and each
// run of changed words is one range. Two runs with only a space between them
// are one range. Both lists are empty when the lines have too little in
// common for the marks to mean anything, as with Changed.
func Words(old, new string) ([]Range, []Range) {
	if len(old) > wordsMax || len(new) > wordsMax {
		o, n := Changed(old, new)
		return oneRange(o), oneRange(n)
	}
	ow, nw := splitWords(old), splitWords(new)
	ra, rb := linediff.Changes(texts(old, ow), texts(new, nw))
	kept := 0
	for i, w := range ow {
		if !ra[i] {
			kept += w.End - w.Start
		}
	}
	indent := 0
	for indent < len(old) && indent < len(new) && old[indent] == new[indent] && (old[indent] == ' ' || old[indent] == '\t') {
		indent++
	}
	shorter := min(len(old), len(new)) - indent
	if shorter <= 0 || (kept-indent)*3 < shorter {
		return nil, nil
	}
	return runs(old, ow, ra), runs(new, nw, rb)
}

func oneRange(r Range) []Range {
	if r.Empty() {
		return nil
	}
	return []Range{r}
}

func splitWords(s string) []Range {
	var out []Range
	for i := 0; i < len(s); {
		j := i + 1
		switch {
		case wordByte(s[i]):
			for j < len(s) && wordByte(s[j]) {
				j++
			}
		case s[i] == ' ' || s[i] == '\t':
			for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
				j++
			}
		}
		out = append(out, Range{i, j})
		i = j
	}
	return out
}

func texts(s string, words []Range) []string {
	out := make([]string, len(words))
	for i, w := range words {
		out[i] = s[w.Start:w.End]
	}
	return out
}

func runs(s string, words []Range, changed []bool) []Range {
	var out []Range
	for i := 0; i < len(words); {
		if !changed[i] {
			i++
			continue
		}
		r := Range{words[i].Start, words[i].End}
		i++
		for i < len(words) {
			switch {
			case changed[i]:
				r.End = words[i].End
				i++
				continue
			case i+1 < len(words) && changed[i+1] && isSpace(s[words[i].Start]):
				r.End = words[i+1].End
				i += 2
				continue
			}
			break
		}
		out = append(out, r)
	}
	return out
}

func isSpace(b byte) bool { return b == ' ' || b == '\t' }
