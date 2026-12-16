package session

import "bytes"

func pasteForPane(data []byte, bracketed bool) []byte {
	if bracketed || len(data) < len(bracketedPasteStart)+len(bracketedPasteEnd) ||
		!bytes.HasPrefix(data, []byte(bracketedPasteStart)) || !bytes.HasSuffix(data, []byte(bracketedPasteEnd)) {
		return data
	}
	text := data[len(bracketedPasteStart) : len(data)-len(bracketedPasteEnd)]
	if bytes.Contains(text, []byte(bracketedPasteStart)) || bytes.Contains(text, []byte(bracketedPasteEnd)) {
		return data
	}
	return text
}
