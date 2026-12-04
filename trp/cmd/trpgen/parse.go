package main

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

type file struct {
	pkg       string
	goPackage string
	enums     []*enum
	messages  []*message
	byName    map[string]any
}

type enum struct {
	name   string
	doc    []string
	values []*enumValue
}

type enumValue struct {
	name    string
	number  int32
	doc     []string
	trailer string
}

type message struct {
	name     string
	doc      []string
	fields   []*field
	reserved map[int]bool
}

type field struct {
	name     string
	typ      string
	number   int
	repeated bool
	doc      []string
	trailer  string
	enum     *enum
	message  *message
}

type token struct {
	text    string
	line    int
	str     bool
	doc     []string
	trailer string
}

func lex(src string) ([]token, error) {
	var toks []token
	var doc []string
	line := 1
	lastLine := 0
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case c == '\n':
			line++
			i++
			if len(doc) > 0 && i < len(src) && src[i] == '\n' {
				doc = nil
			}
		case c == ' ' || c == '\t' || c == '\r':
			i++
		case strings.HasPrefix(src[i:], "//"):
			end := strings.IndexByte(src[i:], '\n')
			if end < 0 {
				end = len(src) - i
			}
			text := strings.TrimPrefix(strings.TrimPrefix(src[i:i+end], "//"), " ")
			if len(toks) > 0 && lastLine == line {
				toks[len(toks)-1].trailer = text
			} else {
				doc = append(doc, text)
			}
			i += end
		case strings.HasPrefix(src[i:], "/*"):
			end := strings.Index(src[i+2:], "*/")
			if end < 0 {
				return nil, fmt.Errorf("line %d: unterminated comment", line)
			}
			line += strings.Count(src[i:i+end+4], "\n")
			i += end + 4
		case c == '"' || c == '\'':
			j := i + 1
			for j < len(src) && src[j] != c {
				if src[j] == '\\' {
					j++
				}
				j++
			}
			if j >= len(src) {
				return nil, fmt.Errorf("line %d: unterminated string", line)
			}
			s, err := strconv.Unquote("\"" + strings.ReplaceAll(src[i+1:j], "\"", "\\\"") + "\"")
			if err != nil {
				return nil, fmt.Errorf("line %d: %v", line, err)
			}
			toks = append(toks, token{text: s, line: line, str: true, doc: doc})
			doc, lastLine = nil, line
			i = j + 1
		case isIdent(rune(c)) || c == '-' || c == '.':
			j := i
			for j < len(src) && (isIdent(rune(src[j])) || src[j] == '.' || (j == i && src[j] == '-')) {
				j++
			}
			toks = append(toks, token{text: src[i:j], line: line, doc: doc})
			doc, lastLine = nil, line
			i = j
		default:
			toks = append(toks, token{text: string(c), line: line, doc: doc})
			doc, lastLine = nil, line
			i++
		}
	}
	return toks, nil
}

func isIdent(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

type parser struct {
	toks []token
	pos  int
}

func (p *parser) peek() token {
	if p.pos < len(p.toks) {
		return p.toks[p.pos]
	}
	return token{text: "<end of file>"}
}

func (p *parser) next() token {
	t := p.peek()
	p.pos++
	return t
}

func (p *parser) expect(s string) (token, error) {
	t := p.next()
	if t.text != s || t.str {
		return t, fmt.Errorf("line %d: want %q, got %q", t.line, s, t.text)
	}
	return t, nil
}

func (p *parser) ident() (token, error) {
	t := p.next()
	if t.str || t.text == "" || !isIdent(rune(t.text[0])) {
		return t, fmt.Errorf("line %d: want a name, got %q", t.line, t.text)
	}
	return t, nil
}

func (p *parser) number() (int64, token, error) {
	t := p.next()
	v, err := strconv.ParseInt(t.text, 0, 64)
	if err != nil || t.str {
		return 0, t, fmt.Errorf("line %d: want a number, got %q", t.line, t.text)
	}
	return v, t, nil
}

var scalars = map[string]bool{
	"double": true, "float": true, "int32": true, "int64": true, "uint32": true, "uint64": true,
	"sint32": true, "sint64": true, "fixed32": true, "fixed64": true, "sfixed32": true, "sfixed64": true,
	"bool": true, "string": true, "bytes": true,
}

func parse(src string) (*file, error) {
	toks, err := lex(src)
	if err != nil {
		return nil, err
	}
	p := &parser{toks: toks}
	f := &file{byName: map[string]any{}}
	sawSyntax := false
	for p.pos < len(p.toks) {
		t := p.next()
		switch t.text {
		case "syntax":
			if _, err := p.expect("="); err != nil {
				return nil, err
			}
			if v := p.next(); !v.str || v.text != "proto3" {
				return nil, fmt.Errorf("line %d: trpgen reads proto3 only", v.line)
			}
			if _, err := p.expect(";"); err != nil {
				return nil, err
			}
			sawSyntax = true
		case "package":
			n, err := p.ident()
			if err != nil {
				return nil, err
			}
			f.pkg = n.text
			if _, err := p.expect(";"); err != nil {
				return nil, err
			}
		case "option":
			n, err := p.ident()
			if err != nil {
				return nil, err
			}
			if _, err := p.expect("="); err != nil {
				return nil, err
			}
			v := p.next()
			if n.text == "go_package" {
				f.goPackage = v.text
			}
			if _, err := p.expect(";"); err != nil {
				return nil, err
			}
		case "enum":
			e, err := p.parseEnum(t)
			if err != nil {
				return nil, err
			}
			if err := f.add(e.name, e, t.line); err != nil {
				return nil, err
			}
			f.enums = append(f.enums, e)
		case "message":
			m, err := p.parseMessage(t)
			if err != nil {
				return nil, err
			}
			if err := f.add(m.name, m, t.line); err != nil {
				return nil, err
			}
			f.messages = append(f.messages, m)
		case "import", "service", "extend":
			return nil, fmt.Errorf("line %d: trpgen does not support %s", t.line, t.text)
		default:
			return nil, fmt.Errorf("line %d: unexpected %q", t.line, t.text)
		}
	}
	if !sawSyntax {
		return nil, fmt.Errorf("the file must declare syntax = \"proto3\"")
	}
	for _, m := range f.messages {
		for _, fl := range m.fields {
			if scalars[fl.typ] {
				continue
			}
			switch d := f.byName[fl.typ].(type) {
			case *enum:
				fl.enum = d
			case *message:
				fl.message = d
			default:
				return nil, fmt.Errorf("message %s: field %s has unknown type %s", m.name, fl.name, fl.typ)
			}
		}
	}
	if err := checkCycles(f); err != nil {
		return nil, err
	}
	return f, nil
}

func (f *file) add(name string, v any, line int) error {
	if _, ok := f.byName[name]; ok {
		return fmt.Errorf("line %d: %s is declared twice", line, name)
	}
	f.byName[name] = v
	return nil
}

func (p *parser) parseEnum(start token) (*enum, error) {
	n, err := p.ident()
	if err != nil {
		return nil, err
	}
	e := &enum{name: n.text, doc: start.doc}
	if _, err := p.expect("{"); err != nil {
		return nil, err
	}
	seen := map[int32]bool{}
	for p.peek().text != "}" {
		vn, err := p.ident()
		if err != nil {
			return nil, err
		}
		if vn.text == "option" || vn.text == "reserved" {
			return nil, fmt.Errorf("line %d: trpgen does not support %s in an enum", vn.line, vn.text)
		}
		if _, err := p.expect("="); err != nil {
			return nil, err
		}
		v, _, err := p.number()
		if err != nil {
			return nil, err
		}
		end, err := p.expect(";")
		if err != nil {
			return nil, err
		}
		if v < -1<<31 || v > 1<<31-1 {
			return nil, fmt.Errorf("line %d: enum value out of range", vn.line)
		}
		if len(e.values) == 0 && v != 0 {
			return nil, fmt.Errorf("line %d: the first value of a proto3 enum must be 0", vn.line)
		}
		if seen[int32(v)] {
			return nil, fmt.Errorf("line %d: enum value %d is used twice", vn.line, v)
		}
		seen[int32(v)] = true
		e.values = append(e.values, &enumValue{name: vn.text, number: int32(v), doc: vn.doc, trailer: end.trailer})
	}
	p.next()
	return e, nil
}

func (p *parser) parseMessage(start token) (*message, error) {
	n, err := p.ident()
	if err != nil {
		return nil, err
	}
	m := &message{name: n.text, doc: start.doc, reserved: map[int]bool{}}
	if _, err := p.expect("{"); err != nil {
		return nil, err
	}
	names := map[string]bool{}
	numbers := map[int]bool{}
	for p.peek().text != "}" {
		t := p.next()
		switch t.text {
		case "oneof", "map", "optional", "required", "message", "enum", "extensions", "option", "group":
			return nil, fmt.Errorf("line %d: trpgen does not support %s", t.line, t.text)
		case "reserved":
			for {
				x := p.next()
				if x.str {
					names[x.text] = true
				} else {
					v, err := strconv.Atoi(x.text)
					if err != nil {
						return nil, fmt.Errorf("line %d: bad reserved value %q", x.line, x.text)
					}
					m.reserved[v] = true
				}
				sep := p.next()
				if sep.text == ";" {
					break
				}
				if sep.text != "," {
					return nil, fmt.Errorf("line %d: trpgen reads reserved as a list of single numbers or names", sep.line)
				}
			}
			continue
		}
		fl := &field{doc: t.doc}
		typ := t
		if t.text == "repeated" {
			fl.repeated = true
			typ = p.next()
		}
		fl.typ = typ.text
		fn, err := p.ident()
		if err != nil {
			return nil, err
		}
		fl.name = fn.text
		if _, err := p.expect("="); err != nil {
			return nil, err
		}
		v, _, err := p.number()
		if err != nil {
			return nil, err
		}
		end := p.next()
		if end.text == "[" {
			return nil, fmt.Errorf("line %d: trpgen does not support field options", end.line)
		}
		if end.text != ";" {
			return nil, fmt.Errorf("line %d: want \";\", got %q", end.line, end.text)
		}
		fl.trailer = end.trailer
		if v < 1 || v > 1<<29-1 || (v >= 19000 && v <= 19999) {
			return nil, fmt.Errorf("line %d: field number %d is not valid", fn.line, v)
		}
		fl.number = int(v)
		if names[fl.name] || numbers[fl.number] || m.reserved[fl.number] {
			return nil, fmt.Errorf("line %d: field %s or its number %d is used twice or reserved", fn.line, fl.name, fl.number)
		}
		names[fl.name], numbers[fl.number] = true, true
		m.fields = append(m.fields, fl)
	}
	p.next()
	return m, nil
}

func checkCycles(f *file) error {
	state := map[*message]int{}
	var visit func(m *message) error
	visit = func(m *message) error {
		switch state[m] {
		case 1:
			return fmt.Errorf("message %s contains itself; trpgen does not support recursive messages", m.name)
		case 2:
			return nil
		}
		state[m] = 1
		for _, fl := range m.fields {
			if fl.message != nil {
				if err := visit(fl.message); err != nil {
					return err
				}
			}
		}
		state[m] = 2
		return nil
	}
	for _, m := range f.messages {
		if err := visit(m); err != nil {
			return err
		}
	}
	return nil
}
