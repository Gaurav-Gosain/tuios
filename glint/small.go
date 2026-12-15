package glint

// Small line scanners: diffs and shell sessions.

func scanDiff(l *langDef, st State, s string, toks []Token) (State, []Token) {
	x := lx{s: s, toks: toks}
	cls := Text
	if s != "" {
		switch s[0] {
		case '!':
			cls = GenericStrong
		case '+', '>':
			cls = GenericInserted
		case '-', '<':
			cls = GenericDeleted
			if hasAt(s, 0, "---") {
				cls = GenericStrong
			}
		case '@':
			cls = GenericSubheading
		case '=':
			cls = GenericHeading
		case 'd', 'I', 'i':
			if hasAt(s, 0, "diff") || hasAt(s, 0, "Index") || hasAt(s, 0, "index") {
				cls = GenericHeading
			}
		}
	}
	x.emit(len(s), cls)
	return State{}, x.toks
}

// scanSession reads a shell session: a line that starts with a prompt
// holds a command, and the lines after it are its output.
func scanSession(l *langDef, st State, s string, toks []Token) (State, []Token) {
	sh := &langs[langBash]
	if st != (State{}) {
		// The command on the last prompt line goes on.
		return scanNested(sh, mkState(st.mode()-1, 0, 0, st.aux()), s, toks, 0)
	}
	p := 0
	for p < len(s) && p < 32 && s[p] != '$' && s[p] != '#' && s[p] != '%' && s[p] != '>' && s[p] != ' ' {
		p++
	}
	if p < len(s) && s[p] != ' ' && (p+1 == len(s) || s[p+1] == ' ') {
		x := lx{s: s, toks: toks}
		x.emit(p+1, GenericPrompt)
		out, t := scanNested(sh, State{}, s[p+1:], x.toks, p+1)
		if out != (State{}) {
			out = mkState(out.mode()+1, 0, 0, out.aux())
		}
		return out, t
	}
	x := lx{s: s, toks: toks}
	x.emit(len(s), GenericOutput)
	return State{}, x.toks
}
