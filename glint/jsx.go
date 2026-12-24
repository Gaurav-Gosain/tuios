package glint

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

func (c *cs) jsxRun(i, depth int, inTag bool) int {
	s := c.s
	c.mode = mCode
	for i < len(s) {
		b := s[i]
		if inTag {
			switch {
			case isSpace(b):
				j := skipSpace(s, i)
				c.emitHot(j, Text)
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
				i = c.jsxExpr(i, depth, inTag)
				if c.mode != mCode {
					return i
				}
			case isWord(b):
				j := i
				for j < len(s) && (isWord(s[j]) || s[j] == '-' || s[j] == ':') {
					j++
				}
				c.emitHot(j, NameAttribute)
				i = j
			default:
				c.emit(i+1, Text)
				i++
			}
			continue
		}
		switch b {
		case '{':
			i = c.jsxExpr(i, depth, inTag)
			if c.mode != mCode {
				return i
			}
		case '<':
			if hasAt(s, i, "</") {
				c.emit(i+2, Punctuation)
				j := c.tagName(i + 2)
				j = skipSpace(s, j)
				c.emitHot(j, Text)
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
			c.emitHot(j, Text)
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

func (c *cs) jsxExpr(i, depth int, inTag bool) int {
	c.emit(i+1, Punctuation)
	if c.depth >= 8 {
		return i + 1
	}
	val, role := c.val, c.role
	c.val, c.role = false, 0
	j := c.jsxBody(i+1, depth, inTag, 0)
	c.val, c.role = val, role
	return j
}

// Each 12-bit return frame holds five bits of element depth, a tag bit
// and six bits of expression nesting. The low frame resumes first.
func (c *cs) jsxBody(i, depth int, inTag bool, nesting int) int {
	saved, outer := c.depth0, c.aux
	c.depth0, c.aux = nesting, 0
	c.depth++
	j := c.codeLoop(i, '}')
	c.depth--
	nesting, c.depth0 = c.depth0, saved
	if j < len(c.s) {
		c.aux = outer
		c.emit(j+1, Punctuation)
		return j + 1
	}
	if c.mode == mCode {
		c.mode = mJSXExpr
	}
	frame := uint32(min(depth, 31)) | uint32(min(max(nesting, 0), 63))<<6
	if inTag {
		frame |= 32
	}
	if c.aux == 0 {
		c.aux = outer<<12 | frame
	} else if c.aux < 4096 {
		c.aux |= frame << 12
	}
	return j
}

func (c *cs) resumeJSX(i int) int {
	for c.mode == mCode && c.aux != 0 {
		frame := c.aux & 4095
		c.aux >>= 12
		depth, inTag := int(frame&31), frame&32 != 0
		i = c.jsxBody(i, depth, inTag, int(frame>>6))
		if c.mode == mCode {
			i = c.jsxRun(i, depth, inTag)
		}
	}
	return i
}
