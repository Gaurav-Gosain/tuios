// Package edit changes a TML document in place. Each operation rewrites only
// the bytes it must, so comments, blank lines and attribute order stay as the
// author wrote them. Every operation leaves a valid document or changes
// nothing, and Undo restores the exact earlier text.
package edit

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"tuios.dev/tml"
)

// The reasons an operation is refused. The document is unchanged.
var (
	ErrNoPart = errors.New("there is no part at this place")
	ErrInside = errors.New("a part cannot move into itself")
	ErrRoot   = errors.New("the root cannot be moved or removed")
	ErrJSON   = errors.New("the document is JSON; convert it to TML text first")
)

// Doc is a TML text document under edit. It is not safe for concurrent use.
type Doc struct {
	src        []byte
	root       *tml.Node
	undo, redo []change
}

type change struct {
	off      int
	old, new []byte
}

type splice struct {
	from, to int
	text     []byte
}

// Open parses src, which must be a valid document in TML text.
func Open(src []byte) (*Doc, error) {
	if tml.IsJSON(src) {
		return nil, ErrJSON
	}
	root, err := check(src)
	if err != nil {
		return nil, err
	}
	return &Doc{src: bytes.Clone(src), root: root}, nil
}

// Source returns a copy of the text.
func (d *Doc) Source() []byte { return bytes.Clone(d.src) }

// Root returns the parsed tree. The caller must not change it. An operation
// replaces it.
func (d *Doc) Root() *tml.Node { return d.root }

// CanUndo reports whether Undo has a change to take back.
func (d *Doc) CanUndo() bool { return len(d.undo) > 0 }

// CanRedo reports whether Redo has a change to bring back.
func (d *Doc) CanRedo() bool { return len(d.redo) > 0 }

// Undo takes back the last operation. It reports whether there was one.
func (d *Doc) Undo() bool { return d.step(&d.undo, &d.redo) }

// Redo brings back the last operation that Undo took back.
func (d *Doc) Redo() bool { return d.step(&d.redo, &d.undo) }

func (d *Doc) step(from, to *[]change) bool {
	if len(*from) == 0 {
		return false
	}
	c := (*from)[len(*from)-1]
	src := slices.Concat(d.src[:c.off], c.old, d.src[c.off+len(c.new):])
	root, err := check(src)
	if err != nil {
		return false
	}
	*from = (*from)[:len(*from)-1]
	*to = append(*to, change{off: c.off, old: c.new, new: c.old})
	d.src, d.root = src, root
	return true
}

const utf8BOM = "\xef\xbb\xbf"

// Group runs several operations as one: Undo takes all of them back in one
// step. When do returns an error, the document is as it was before.
func (d *Doc) Group(do func() error) error {
	before := *d
	if err := do(); err != nil {
		*d = before
		return err
	}
	src, root := d.src, d.root
	*d = before
	d.commit(src, root)
	return nil
}

// Amend runs do as a part of the last step, so one Undo takes both back. With
// no step to take back it is Group.
func (d *Doc) Amend(do func() error) error {
	if len(d.undo) == 0 {
		return d.Group(do)
	}
	before := *d
	if err := do(); err != nil {
		*d = before
		return err
	}
	src, root := d.src, d.root
	*d = before
	if !d.Undo() {
		return ErrNoPart
	}
	d.commit(src, root)
	return nil
}

// Insert adds one part, written as TML text, as child index of parent. An
// index past the end adds it last. It returns the pointer of the new part.
func (d *Doc) Insert(parent string, index int, part string) (string, error) {
	p, err := d.part(parent)
	if err != nil {
		return "", err
	}
	part = strings.TrimPrefix(part, utf8BOM)
	text := normalizeNewlines([]byte(strings.TrimSpace(part)), d.newline())
	n, err := tml.ParseXML(text, nil)
	if err != nil {
		return "", err
	}
	s, at := d.place(p, index, text, n.Pos.Offset, "", hasLiteralLines(text, n))
	return d.applyAt(at, s)
}

// Remove deletes a part, with the comment directly above it.
func (d *Doc) Remove(pointer string) error {
	if pointer == "" {
		return ErrRoot
	}
	n, p, idx, err := d.partWithParent(pointer)
	if err != nil {
		return err
	}
	return d.apply(d.cut(n, d.boundBefore(p, idx)))
}

// Move puts a part at child index of parent, with the comment directly above
// it. parent and index name places in the document before the move. It returns
// the new pointer of the part.
func (d *Doc) Move(pointer, parent string, index int) (string, error) {
	if pointer == "" {
		return "", ErrRoot
	}
	n, origParent, origIdx, err := d.partWithParent(pointer)
	if err != nil {
		return "", err
	}
	p, err := d.part(parent)
	if err != nil {
		return "", err
	}
	if containsNode(n, p) {
		return "", ErrInside
	}
	index = min(max(index, 0), len(p.Children))
	if i := slices.Index(p.Children, n); i >= 0 && (index == i || index == i+1) {
		return pointer, nil
	}
	bound := d.boundBefore(origParent, origIdx)
	out := d.cut(n, bound)
	lead := d.leadIn(bound, n.Pos.Offset)
	in, at := d.place(p, index, d.src[lead:d.end(n)], n.Pos.Offset-lead, d.indent(lead), hasLiteralLines(d.src, n))
	if out.from < in.from {
		at -= out.to - out.from
	}
	return d.applyAt(at, in, out)
}

// Replace puts one part, written as TML text, in the place of another. The
// comment above it stays.
func (d *Doc) Replace(pointer, part string) error {
	if pointer == "" {
		return ErrRoot
	}
	n, err := d.part(pointer)
	if err != nil {
		return err
	}
	text := normalizeNewlines([]byte(strings.TrimSpace(part)), d.newline())
	p, err := tml.ParseXML(text, nil)
	if err != nil {
		return err
	}
	from := n.Pos.Offset
	return d.apply(splice{from, d.end(n), reindent(text, "", d.indent(from), hasLiteralLines(text, p))})
}

// Rewrite puts src in the place of the whole document, as one step.
func (d *Doc) Rewrite(src []byte) error {
	if tml.IsJSON(src) {
		return ErrJSON
	}
	return d.apply(splice{0, len(d.src), src})
}

// Inner returns the text between the tags of a part, as the author wrote it.
func (d *Doc) Inner(pointer string) (string, error) {
	n, err := d.part(pointer)
	if err != nil {
		return "", err
	}
	if open, in := d.inner(n); open {
		return string(d.src[in.from:in.to]), nil
	}
	return "", nil
}

// Duplicate adds a copy of a part after it. The copy has no id, because an id
// names one part. It returns the pointer of the copy.
func (d *Doc) Duplicate(pointer string) (string, error) {
	if pointer == "" {
		return "", ErrRoot
	}
	n, err := d.part(pointer)
	if err != nil {
		return "", err
	}
	cut := strings.LastIndex(pointer, "/children/")
	i, err := strconv.Atoi(pointer[cut+len("/children/"):])
	if err != nil {
		return "", ErrNoPart
	}
	p, err := d.part(pointer[:cut])
	if err != nil {
		return "", err
	}
	var ids []splice
	n.Walk(func(c *tml.Node, _ string) bool {
		for _, a := range c.Attrs {
			if a.Name == "id" && d.isTag(c) {
				from, to := d.attr(a)
				ids = append(ids, splice{from: from - n.Pos.Offset, to: to - n.Pos.Offset})
			}
		}
		return true
	})
	text := join(d.src[n.Pos.Offset:d.end(n)], ids)
	s, at := d.place(p, i+1, text, 0, d.indent(n.Pos.Offset), hasLiteralLines(d.src, n))
	return d.applyAt(at, s)
}

// Wrap puts a part inside a new part. box is the type of the new part, with
// its attributes, such as row or row gap="2". It returns the pointer of the
// new outer part, which is the old pointer.
func (d *Doc) Wrap(pointer, box string) (string, error) {
	if pointer == "" {
		return "", ErrRoot
	}
	typ, _, _ := strings.Cut(box, " ")
	if p, err := tml.ParseXML([]byte("<"+box+"/>"), nil); err != nil || p.Type != typ || len(p.Children) > 0 {
		return "", fmt.Errorf("invalid part name: %q", box)
	}
	n, err := d.part(pointer)
	if err != nil {
		return "", err
	}
	from, to := n.Pos.Offset, d.end(n)
	open, end := "<"+box+">", "</"+typ+">"
	text := slices.Concat([]byte(open), d.src[from:to], []byte(end))
	if in := d.indent(from); d.ownLine(from) {
		nl := d.newline()
		step := d.indentStep(in)
		body := reindent(d.src[from:to], in, in+step, hasLiteralLines(d.src, n))
		text = slices.Concat([]byte(open+nl+in+step), body, []byte(nl+in+end))
	}
	return d.applyAt(from, splice{from, to, text})
}

// Set gives an attribute a value, in the text form of TML.
func (d *Doc) Set(pointer, name, value string) error {
	if !validName(name) {
		return fmt.Errorf("invalid attribute name: %q", name)
	}
	n, err := d.part(pointer)
	if err != nil {
		return err
	}
	for _, a := range n.Attrs {
		if a.Name != name {
			continue
		}
		if d.isAttr(a) {
			from, to := d.attr(a)
			for isSpace(d.src[from]) {
				from++
			}
			return d.apply(splice{from, to, []byte(Attr(name, value))})
		}
		if d.isStateElem(a) {
			open, inner := d.inner(&tml.Node{Type: "state", Pos: a.Pos})
			body := escapeRaw(value)
			if open {
				return d.apply(splice{inner.from, inner.to, []byte(body)})
			}
			return d.apply(splice{inner.from, inner.to, []byte(">" + body + "</state>")})
		}
	}
	text := Attr(name, value)
	at := n.Pos.Offset + 1 + len(n.Type)
	for _, a := range n.Attrs {
		if d.isAttr(a) {
			_, to := d.attr(a)
			at = max(at, to)
		}
	}
	return d.apply(splice{at, at, []byte(" " + text)})
}

// Unset removes an attribute. An attribute that is not there is no error.
func (d *Doc) Unset(pointer, name string) error {
	n, err := d.part(pointer)
	if err != nil {
		return err
	}
	for _, a := range n.Attrs {
		if a.Name != name {
			continue
		}
		if d.isAttr(a) {
			from, to := d.attr(a)
			return d.apply(splice{from: from, to: to})
		}
		if d.isStateElem(a) {
			return d.apply(d.cutRange(a.Pos.Offset, d.endAt(a.Pos.Offset)))
		}
	}
	return nil
}

// SetText replaces everything inside a part with plain text.
func (d *Doc) SetText(pointer, text string) error {
	n, err := d.part(pointer)
	if err != nil {
		return err
	}
	body := escape(text)
	if tml.ContentOf(n.Type) == tml.ContentRaw {
		body = escapeRaw(text)
	}
	open, inner := d.inner(n)
	if open {
		return d.apply(splice{inner.from, inner.to, []byte(body)})
	}
	return d.apply(splice{inner.from, inner.to, []byte(">" + body + "</" + n.Type + ">")})
}

func check(src []byte) (*tml.Node, error) {
	limits := tml.PersonLimits()
	root, _, err := tml.Check(src, &tml.ValidateOptions{Limits: &limits})
	return root, err
}

func containsNode(root, target *tml.Node) bool {
	if root == target {
		return true
	}
	for _, c := range root.Children {
		if containsNode(c, target) {
			return true
		}
	}
	return false
}

func (d *Doc) part(pointer string) (*tml.Node, error) {
	n := d.root.At(pointer)
	if n == nil || !d.isTag(n) {
		return nil, fmt.Errorf("%w: %q", ErrNoPart, pointer)
	}
	return n, nil
}

func (d *Doc) partWithParent(pointer string) (*tml.Node, *tml.Node, int, error) {
	n, err := d.part(pointer)
	if err != nil {
		return nil, nil, 0, err
	}
	cut := strings.LastIndex(pointer, "/children/")
	if cut < 0 {
		return nil, nil, 0, fmt.Errorf("%w: %q", ErrNoPart, pointer)
	}
	idx, err := strconv.Atoi(pointer[cut+len("/children/"):])
	if err != nil {
		return nil, nil, 0, fmt.Errorf("%w: %q", ErrNoPart, pointer)
	}
	p, err := d.part(pointer[:cut])
	if err != nil {
		return nil, nil, 0, err
	}
	return n, p, idx, nil
}

func (d *Doc) isTag(n *tml.Node) bool {
	return isTagIn(d.src, n)
}

func isTagIn(src []byte, n *tml.Node) bool {
	if n.IsText() || n.Pos.Offset < 0 || n.Pos.Offset+1+len(n.Type) > len(src) {
		return false
	}
	if src[n.Pos.Offset] != '<' || !bytes.HasPrefix(src[n.Pos.Offset+1:], []byte(n.Type)) {
		return false
	}
	end := n.Pos.Offset + 1 + len(n.Type)
	return end < len(src) && (isSpace(src[end]) || src[end] == '>' || src[end] == '/')
}

func (d *Doc) isAttr(a tml.Attr) bool {
	return isAttrIn(d.src, a)
}

func isAttrIn(src []byte, a tml.Attr) bool {
	if a.Pos.Offset < 0 || a.Pos.Offset+len(a.Name) >= len(src) {
		return false
	}
	if !bytes.HasPrefix(src[a.Pos.Offset:], []byte(a.Name)) {
		return false
	}
	next := src[a.Pos.Offset+len(a.Name)]
	return isSpace(next) || next == '='
}

func (d *Doc) isStateElem(a tml.Attr) bool {
	return a.Name == "state" && isTagIn(d.src, &tml.Node{Type: "state", Pos: a.Pos})
}

func validName(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	c := s[0]
	if !(c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')) {
		return false
	}
	for i := 1; i < len(s); i++ {
		c = s[i]
		if !(c == '_' || c == '-' || c == '.' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')) {
			return false
		}
	}
	return true
}

func (d *Doc) apply(edits ...splice) error {
	src := join(d.src, edits)
	if bytes.Equal(src, d.src) {
		return nil
	}
	root, err := check(src)
	if err != nil {
		return err
	}
	d.commit(src, root)
	return nil
}

func (d *Doc) commit(src []byte, root *tml.Node) {
	if bytes.Equal(src, d.src) {
		return
	}
	a, b := 0, 0
	for a < len(src) && a < len(d.src) && src[a] == d.src[a] {
		a++
	}
	for b < len(src)-a && b < len(d.src)-a && src[len(src)-1-b] == d.src[len(d.src)-1-b] {
		b++
	}
	d.undo = append(slices.Clip(d.undo), change{a, bytes.Clone(d.src[a : len(d.src)-b]), bytes.Clone(src[a : len(src)-b])})
	d.redo = nil
	d.src, d.root = src, root
}

func (d *Doc) applyAt(at int, edits ...splice) (string, error) {
	src := join(d.src, edits)
	same := bytes.Equal(src, d.src)
	root := d.root
	if !same {
		var err error
		root, err = check(src)
		if err != nil {
			return "", err
		}
	}
	ptr, ok := "", false
	root.Walk(func(n *tml.Node, p string) bool {
		if !ok && n.Pos.Offset == at && isTagIn(src, n) {
			ptr, ok = p, true
		}
		return !ok
	})
	if !ok {
		return "", ErrNoPart
	}
	if !same {
		d.commit(src, root)
	}
	return ptr, nil
}

func join(src []byte, edits []splice) []byte {
	if len(edits) == 0 {
		return bytes.Clone(src)
	}
	if len(edits) > 1 {
		edits = slices.Clone(edits)
		sort.SliceStable(edits, func(i, j int) bool { return edits[i].from < edits[j].from })
	}
	total := len(src)
	for _, e := range edits {
		total += len(e.text) - (e.to - e.from)
	}
	out := make([]byte, 0, max(total, 0))
	at := 0
	for _, e := range edits {
		out = append(out, src[at:e.from]...)
		out = append(out, e.text...)
		at = e.to
	}
	return append(out, src[at:]...)
}

func (d *Doc) place(p *tml.Node, index int, text []byte, tag int, from string, literal bool) (splice, int) {
	put := func(at int, before, indent, after string) (splice, int) {
		body := reindent(text, from, indent, literal)
		off := at + len(before) + len(reindent(text[:tag+1], from, indent, literal)) - 1
		return splice{at, at, slices.Concat([]byte(before), body, []byte(after))}, off
	}
	nl := d.newline()
	index = min(max(index, 0), len(p.Children))
	if index > 0 && d.isTag(p.Children[index-1]) {
		c := p.Children[index-1]
		end := d.end(c)
		if at, ok := d.lineEndAfter(end); ok && d.ownLine(c.Pos.Offset) {
			in := d.indent(c.Pos.Offset)
			return put(at, nl+in, in, "")
		}
		return put(end, "", "", "")
	}
	if index < len(p.Children) {
		at := p.Children[index].Pos.Offset
		if d.isTag(p.Children[index]) {
			at = d.leadIn(d.boundBefore(p, index), at)
		}
		if d.ownLine(at) {
			in := d.indent(at)
			return put(at, "", in, nl+in)
		}
		return put(at, "", "", "")
	}
	open, inner := d.inner(p)
	if tml.ContentOf(p.Type) == tml.ContentInline {
		if !open {
			s, off := put(inner.from, ">", "", "</"+p.Type+">")
			s.to = inner.to
			return s, off
		}
		at := inner.to
		for at > inner.from && isSpace(d.src[at-1]) {
			at--
		}
		return put(at, "", "", "")
	}
	in := d.indent(p.Pos.Offset)
	step := d.indentStep(in)
	if !open {
		s, off := put(inner.from, ">"+nl+in+step, in+step, nl+in+"</"+p.Type+">")
		s.to = inner.to
		return s, off
	}
	at := inner.to
	for at > inner.from && isSpace(d.src[at-1]) {
		at--
	}
	after := ""
	if !bytes.Contains(d.src[at:inner.to], []byte("\n")) {
		after = nl + in
	}
	return put(at, nl+in+step, in+step, after)
}

func (d *Doc) lineEndAfter(end int) (int, bool) {
	pos, after := end, end
	for pos < len(d.src) {
		for pos < len(d.src) && (d.src[pos] == ' ' || d.src[pos] == '\t') {
			pos++
		}
		if bytes.HasPrefix(d.src[pos:], []byte("<!--")) {
			i := bytes.Index(d.src[pos+4:], []byte("-->"))
			if i < 0 {
				return end, false
			}
			pos += 4 + i + 3
			after = pos
			continue
		}
		break
	}
	if pos == len(d.src) || d.src[pos] == '\n' || (d.src[pos] == '\r' && pos+1 < len(d.src) && d.src[pos+1] == '\n') {
		return after, true
	}
	return end, false
}

func (d *Doc) cut(n *tml.Node, bound int) splice {
	return d.cutRange(d.leadIn(bound, n.Pos.Offset), d.end(n))
}

func (d *Doc) cutRange(from, to int) splice {
	line := to
	for line < len(d.src) && (d.src[line] == ' ' || d.src[line] == '\t' || d.src[line] == '\r') {
		line++
	}
	if d.ownLine(from) && line < len(d.src) && d.src[line] == '\n' {
		return splice{from: from - len(d.indent(from)), to: line + 1}
	}
	return splice{from: from, to: to}
}

func (d *Doc) boundBefore(p *tml.Node, index int) int {
	if index > 0 {
		prev := p.Children[index-1]
		if d.isTag(prev) {
			return d.end(prev)
		}
		return prev.Pos.Offset
	}
	return d.tagEnd(p.Pos.Offset)
}

func (d *Doc) leadIn(bound, at int) int {
	i := at
	for i > bound && isSpace(d.src[i-1]) {
		i--
	}
	if bytes.Count(d.src[i:at], []byte("\n")) != 1 || !bytes.HasSuffix(d.src[:i], []byte("-->")) {
		return at
	}
	type span struct{ from, to int }
	var comments []span
	for pos := bound; pos < at; {
		if isSpace(d.src[pos]) {
			pos++
			continue
		}
		if bytes.HasPrefix(d.src[pos:], []byte("<!--")) {
			end := bytes.Index(d.src[pos+4:at], []byte("-->"))
			if end < 0 {
				return at
			}
			to := pos + 4 + end + 3
			comments = append(comments, span{pos, to})
			pos = to
			continue
		}
		if d.src[pos] == '<' {
			end := d.endAt(pos)
			if end > at {
				return at
			}
			comments = comments[:0]
			pos = end
			continue
		}
		comments = comments[:0]
		next := bytes.IndexByte(d.src[pos:at], '<')
		if next < 0 {
			break
		}
		pos += next
	}
	for j := len(comments) - 1; j >= 0; j-- {
		c := comments[j]
		if bytes.Count(d.src[c.to:at], []byte("\n")) != 1 || !d.ownLine(c.from) {
			break
		}
		at = c.from
	}
	return at
}

func (d *Doc) newline() string {
	if bytes.Contains(d.src, []byte("\r\n")) {
		return "\r\n"
	}
	return "\n"
}

func (d *Doc) indentStep(in string) string {
	if strings.Contains(in, "\t") {
		return "\t"
	}
	if in == "" && (bytes.Contains(d.src, []byte("\n\t")) || bytes.HasPrefix(bytes.TrimPrefix(d.src, []byte(utf8BOM)), []byte("\t"))) {
		return "\t"
	}
	return "  "
}

func normalizeNewlines(b []byte, nl string) []byte {
	b = bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
	if nl == "\r\n" {
		b = bytes.ReplaceAll(b, []byte("\n"), []byte("\r\n"))
	}
	return b
}

func (d *Doc) isLineStart(i int) bool {
	return i == 0 || d.src[i-1] == '\n' || (i == len(utf8BOM) && bytes.HasPrefix(d.src, []byte(utf8BOM)))
}

func (d *Doc) ownLine(at int) bool {
	i := at - len(d.indent(at))
	return i > 0 && d.src[i-1] == '\n'
}

func (d *Doc) indent(at int) string {
	i := at
	for i > 0 && (d.src[i-1] == ' ' || d.src[i-1] == '\t') {
		i--
	}
	if !d.isLineStart(i) {
		return ""
	}
	return string(d.src[i:at])
}

func (d *Doc) attr(a tml.Attr) (int, int) {
	from := a.Pos.Offset
	i := from + len(a.Name)
	for d.src[i] != '"' && d.src[i] != '\'' {
		i++
	}
	end := i + 1 + bytes.IndexByte(d.src[i+1:], d.src[i]) + 1
	for from > 0 && isSpace(d.src[from-1]) {
		from--
	}
	return from, end
}

func (d *Doc) tagEnd(at int) int {
	for {
		switch c := d.src[at]; c {
		case '"', '\'':
			at += 1 + bytes.IndexByte(d.src[at+1:], c)
		case '>':
			return at + 1
		}
		at++
	}
}

func (d *Doc) end(n *tml.Node) int {
	return d.endAt(n.Pos.Offset)
}

func (d *Doc) endAt(at int) int {
	depth := 0
	for {
		at += bytes.IndexByte(d.src[at:], '<')
		if bytes.HasPrefix(d.src[at:], []byte("<!--")) {
			at += 4 + bytes.Index(d.src[at+4:], []byte("-->")) + 3
			continue
		}
		closing := d.src[at+1] == '/'
		at = d.tagEnd(at)
		switch {
		case closing:
			depth--
		case d.src[at-2] != '/':
			depth++
		}
		if depth == 0 {
			return at
		}
	}
}

func (d *Doc) inner(n *tml.Node) (open bool, in splice) {
	from, end := d.tagEnd(n.Pos.Offset), d.end(n)
	if from == end {
		at := from - 2
		for isSpace(d.src[at-1]) {
			at--
		}
		return false, splice{from: at, to: end}
	}
	return true, splice{from: from, to: bytes.LastIndex(d.src[:end], []byte("</"))}
}

func hasLiteralLines(src []byte, n *tml.Node) bool {
	found := false
	n.Walk(func(c *tml.Node, _ string) bool {
		if c.IsText() && strings.Contains(c.Text, "\n") {
			found = true
		}
		for _, a := range c.Attrs {
			if strings.Contains(a.Value.Text(), "\n") {
				found = true
				break
			}
			if isAttrIn(src, a) {
				i := a.Pos.Offset + len(a.Name)
				for src[i] != '"' && src[i] != '\'' {
					i++
				}
				end := i + 1 + bytes.IndexByte(src[i+1:], src[i])
				if bytes.IndexByte(src[i+1:end], '\n') >= 0 {
					found = true
					break
				}
			}
		}
		return !found
	})
	return found
}

func reindent(text []byte, from, to string, literal bool) []byte {
	if literal || from == to {
		return text
	}
	lines := bytes.Split(text, []byte("\n"))
	for i := 1; i < len(lines); i++ {
		if rest, ok := bytes.CutPrefix(lines[i], []byte(from)); ok && len(bytes.TrimSpace(rest)) > 0 {
			lines[i] = append([]byte(to), rest...)
		}
	}
	return bytes.Join(lines, []byte("\n"))
}

// Attr returns name="value" as TML text. A value with double quotes, such as
// a list of rows, goes in single quotes so a person can read it.
func Attr(name, value string) string {
	if strings.Contains(value, `"`) && !strings.Contains(value, "'") {
		return name + "='" + strings.ReplaceAll(escape(value), "&quot;", `"`) + "'"
	}
	return name + `="` + escape(value) + `"`
}

// Text returns s as the text inside a part.
func Text(s string) string { return escape(s) }

func escape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "\n", "&#10;", "\t", "&#9;", "\r", "&#13;").Replace(s)
}

func escapeRaw(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", "\r", "&#13;").Replace(s)
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }
