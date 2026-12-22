package review

import (
	"bufio"
	"bytes"
	"io"
	"strings"
)

type unifiedReader struct {
	files []File
	lim   Limits

	idx       int
	cur       *File
	inHunk    bool
	oldLeft   int
	newLeft   int
	oldLine   int
	newLine   int
	fileLines int
	skipping  bool
	total     int
	truncated bool
}

func readUnified(r io.Reader, files []File, lim Limits) (truncated, stopped bool, err error) {
	u := &unifiedReader{files: files, lim: lim, idx: -1}
	br := bufio.NewReaderSize(r, 64<<10)
	for {
		raw, rerr := readLine(br, max(lim.Bytes-u.total, 0))
		if rerr == errTooLarge {
			u.cutRest(max(u.idx, 0))
			return u.truncated, true, nil
		}
		if raw != "" {
			if stop := u.line(raw); stop {
				return u.truncated, true, nil
			}
		}
		if rerr != nil {
			if rerr == io.EOF {
				return u.truncated, false, nil
			}
			return u.truncated, false, rerr
		}
	}
}

func readLine(br *bufio.Reader, limit int) (string, error) {
	part, err := br.ReadSlice('\n')
	if err != bufio.ErrBufferFull {
		return string(part), err
	}
	line := bytes.Clone(part)
	for err == bufio.ErrBufferFull {
		if len(line) > limit {
			return "", errTooLarge
		}
		part, err = br.ReadSlice('\n')
		line = append(line, part...)
	}
	return string(line), err
}

func (u *unifiedReader) cutRest(i int) {
	for j := i; j < len(u.files); j++ {
		if !u.files[j].Binary {
			u.files[j].Truncated = true
			u.files[j].Hunks = nil
			u.truncated = true
		}
	}
}

func (u *unifiedReader) line(raw string) bool {
	u.total += len(raw)
	full := strings.TrimSuffix(raw, "\n")
	text := strings.TrimSuffix(full, "\r")

	if !u.inHunk && strings.HasPrefix(text, "diff --git ") {
		u.idx++
		if u.idx >= len(u.files) {
			return true
		}
		if u.idx >= u.lim.Files || u.total > u.lim.Bytes {
			u.cutRest(u.idx)
			return true
		}
		u.cur = &u.files[u.idx]
		u.fileLines = 0
		u.skipping = u.cur.Binary
		return false
	}
	if u.cur == nil {
		return false
	}
	if u.total > u.lim.Bytes {
		u.cutRest(u.idx)
		return true
	}

	if !u.inHunk {
		switch {
		case strings.HasPrefix(text, "@@ "):
			os, ol, ns, nl, err := ParseHunkHeader(text)
			if err != nil {
				return false
			}
			u.inHunk = ol > 0 || nl > 0
			u.oldLeft, u.newLeft = ol, nl
			u.oldLine, u.newLine = os, ns
			if !u.skipping {
				u.cur.Hunks = append(u.cur.Hunks, Hunk{Header: text, OldStart: os, OldLines: ol, NewStart: ns, NewLines: nl, Lines: []Line{}})
			}
		case strings.HasPrefix(text, "\\"):
			u.markNoNewline()
		case strings.HasPrefix(text, "Binary files ") || text == "GIT binary patch":
			u.cur.Binary = true
			u.cur.Hunks = nil
			u.skipping = true
		}
		return false
	}

	var op string
	switch {
	case strings.HasPrefix(text, "\\"):
		u.markNoNewline()
		return false
	case strings.HasPrefix(text, "-"):
		op = OpDelete
	case strings.HasPrefix(text, "+"):
		op = OpAdd
	default:
		op = OpContext
	}
	body := text
	if body != "" {
		body = body[1:]
	}
	if !u.skipping {
		u.fileLines++
		if u.fileLines > u.lim.LinesPerFile {
			u.cur.Truncated = true
			u.cur.Hunks = nil
			u.truncated = true
			u.skipping = true
		}
	}
	ln := Line{Op: op, Text: body}
	if full != "" {
		ln.raw = full[1:]
	}
	switch op {
	case OpDelete:
		ln.Old = u.oldLine
		u.oldLine++
		u.oldLeft--
	case OpAdd:
		ln.New = u.newLine
		u.newLine++
		u.newLeft--
	default:
		ln.Old, ln.New = u.oldLine, u.newLine
		u.oldLine++
		u.newLine++
		u.oldLeft--
		u.newLeft--
	}
	if !u.skipping {
		h := &u.cur.Hunks[len(u.cur.Hunks)-1]
		h.Lines = append(h.Lines, ln)
	}
	if u.oldLeft <= 0 && u.newLeft <= 0 {
		u.inHunk = false
	}
	return false
}

func (u *unifiedReader) markNoNewline() {
	if u.skipping || u.cur == nil || len(u.cur.Hunks) == 0 {
		return
	}
	h := &u.cur.Hunks[len(u.cur.Hunks)-1]
	if len(h.Lines) > 0 {
		h.Lines[len(h.Lines)-1].NoNewline = true
	}
}
