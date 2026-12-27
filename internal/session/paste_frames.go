package session

import "bytes"

// IsPasteFrame reports whether data has the delimiters that the daemon
// interprets only at the boundaries of a single input message.
func IsPasteFrame(data []byte) bool {
	return bytes.HasPrefix(data, []byte(bracketedPasteStart)) && bytes.HasSuffix(data, []byte(bracketedPasteEnd))
}

func pasteForPane(data []byte, bracketed bool) []byte {
	if bracketed || !IsPasteFrame(data) {
		return data
	}
	text := data[len(bracketedPasteStart) : len(data)-len(bracketedPasteEnd)]
	if bytes.Contains(text, []byte(bracketedPasteStart)) || bytes.Contains(text, []byte(bracketedPasteEnd)) {
		return data
	}
	return text
}
