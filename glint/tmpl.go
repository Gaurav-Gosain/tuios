package glint

// Go text templates: plain text with {{ }} actions.

var goTmplSpec = codeSpec{
	flags: fDollarVar,
	block: []blockPair{{open: "/*", close: "*/"}},
	strs:  []strKind{{open: "\"", close: "\"", cls: StringDouble}, {open: "`", close: "`", cls: StringBacktick, flags: sRaw | sMulti}},
	kw: []kwGroup{
		{c: Keyword, words: "if else end range with define template block break continue"},
		{c: KeywordConstant, words: "true false nil", role: roleValue},
		{c: NameBuiltin, words: "and or not len index slice print printf println html js urlquery call eq ne lt le gt ge"},
	},
}

var langTmplCode = langDef{scan: scanCode, code: &goTmplSpec}

func scanTmpl(l *langDef, st State, s string, toks []Token) (State, []Token) {
	x := lx{s: s, toks: toks}
	in := st.outer() != 0
	inner := mkState(st.mode(), 0, 0, st.aux())
	i := 0
	for i < len(s) {
		if !in {
			j := indexAt(s, i, "{{")
			if j < 0 {
				x.emit(len(s), Other)
				break
			}
			x.emit(j, Other)
			i = j + 2
			if i < len(s) && s[i] == '-' {
				i++
			}
			x.emit(i, CommentPreproc)
			in, inner = true, State{}
		}
		j := i
		for {
			j = indexAt(s, j, "}}")
			if j < 0 || inner.mode() != 0 || !inString(s[i:j]) {
				break
			}
			j += 2
		}
		end := j
		if j < 0 {
			end = len(s)
		} else if j > i && s[j-1] == '-' {
			end = j - 1
		}
		inner, x.toks = scanNested(&langTmplCode, inner, s[i:end], x.toks, i)
		x.end = end
		if j < 0 {
			return mkState(inner.mode(), 1, 0, inner.aux()), x.toks
		}
		i = j + 2
		x.emit(i, CommentPreproc)
		in = false
	}
	return State{}, x.toks
}

// inString reports whether s ends inside a double-quoted string.
func inString(s string) bool {
	in := false
	for k := 0; k < len(s); k++ {
		switch {
		case s[k] == '\\' && in:
			k++
		case s[k] == '"':
			in = !in
		}
	}
	return in
}
