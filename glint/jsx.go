package glint

// jsx reads a JSX element that starts at i, where a value may start. It
// returns i when the < does not open an element.
func (c *cs) jsx(i int) int {
	s := c.s
	if i+1 >= len(s) {
		return i
	}
	b := s[i+1]
	if b != '>' && !isAlpha(b) && b != '_' {
		return i
	}
	if b != '>' {
		// "<T," and "<T extends" are type parameters, not elements.
		j := i + 1
		for j < len(s) && (isWord(s[j]) || s[j] == '.' || s[j] == '-' || s[j] == ':') {
			j++
		}
		k := skipSpace(s, j)
		if k < len(s) && (s[k] == ',' || hasAt(s, k, "extends")) {
			return i
		}
	}
	c.emit(i+1, Punctuation)
	j := c.tagName(i + 1)
	return c.jsxRun(j, 0, true)
}

func (c *cs) tagName(i int) int {
	s := c.s
	j := i
	for j < len(s) && (isWord(s[j]) || s[j] == '.' || s[j] == '-' || s[j] == ':') {
		j++
	}
	c.emit(j, NameTag)
	return j
}

// jsxRun scans JSX from i with depth open elements, inside a tag when
// inTag is set. It returns where code starts again.
func (c *cs) jsxRun(i, depth int, inTag bool) int {
	s := c.s
	for i < len(s) {
		b := s[i]
		if inTag {
			switch {
			case isSpace(b):
				j := skipSpace(s, i)
				c.emit(j, Text)
				i = j
			case hasAt(s, i, "//"):
				c.emit(len(s), CommentSingle)
				i = len(s)
			case hasAt(s, i, "/*"):
				j := indexAt(s, i+2, "*/")
				if j < 0 {
					j = len(s)
				} else {
					j += 2
				}
				c.emit(j, CommentMultiline)
				i = j
			case hasAt(s, i, "/>"):
				c.emit(i+2, Punctuation)
				i += 2
				inTag = false
				if depth == 0 {
					c.mode, c.val = mCode, true
					return i
				}
			case b == '>':
				c.emit(i+1, Punctuation)
				i++
				inTag = false
				if depth < 0x7FF {
					depth++
				}
			case b == '=':
				c.emit(i+1, Operator)
				i++
			case b == '"' || b == '\'':
				i = c.strTo(i+1, b, String)
			case b == '{':
				i = c.jsxExpr(i)
			case isWord(b):
				j := i
				for j < len(s) && (isWord(s[j]) || s[j] == '-' || s[j] == ':') {
					j++
				}
				c.emit(j, NameAttribute)
				i = j
			default:
				c.emit(i+1, Text)
				i++
			}
			continue
		}
		switch b {
		case '{':
			i = c.jsxExpr(i)
		case '<':
			if hasAt(s, i, "</") {
				c.emit(i+2, Punctuation)
				j := c.tagName(i + 2)
				j = skipSpace(s, j)
				c.emit(j, Text)
				if j < len(s) && s[j] == '>' {
					j++
					c.emit(j, Punctuation)
				}
				i = j
				depth--
				if depth <= 0 {
					c.mode, c.val = mCode, true
					return i
				}
				continue
			}
			if i+1 < len(s) && (isAlpha(s[i+1]) || s[i+1] == '>') {
				c.emit(i+1, Punctuation)
				i = c.tagName(i + 1)
				inTag = true
				continue
			}
			c.emit(i+1, Text)
			i++
		default:
			j := i + 1
			for j < len(s) && s[j] != '<' && s[j] != '{' {
				j++
			}
			c.emit(j, Text)
			i = j
		}
	}
	m := uint16(mJSX | depth)
	if inTag {
		m |= 0x800
	}
	c.mode = m
	return i
}

func (c *cs) jsxExpr(i int) int {
	c.emit(i+1, Punctuation)
	if c.depth >= 8 {
		return i + 1
	}
	c.depth++
	val, role := c.val, c.role
	c.val = false
	j := c.code(i+1, '}')
	c.val, c.role = val, role
	c.depth--
	if j < len(c.s) {
		c.emit(j+1, Punctuation)
		return j + 1
	}
	return j
}
